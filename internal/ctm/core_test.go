package ctm

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var testSupport string

func TestMain(m *testing.M) {
	var e error
	testSupport, e = os.MkdirTemp("", "ctm-go-tests-")
	if e != nil {
		panic(e)
	}
	if os.Getenv("KIWI_MODEL_PATH") == "" {
		l, e := Discover("")
		if e == nil {
			var p string
			p, e = modelPath(l)
			if e == nil {
				e = os.Setenv("KIWI_MODEL_PATH", p)
			}
		}
		if e != nil {
			fmt.Fprintln(os.Stderr, e)
			os.RemoveAll(testSupport)
			os.Exit(1)
		}
	}
	code := m.Run()
	os.RemoveAll(testSupport)
	os.Exit(code)
}
func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}
func writeTest(t *testing.T, l Layout, p, s string) {
	t.Helper()
	dest := filepath.Join(l.Home, filepath.FromSlash(p))
	check(t, os.MkdirAll(filepath.Dir(dest), 0755))
	check(t, os.WriteFile(dest, []byte(s), 0644))
}
func testLayout(t *testing.T) Layout {
	return Layout{Home: filepath.Join(t.TempDir(), "memory"), System: testSupport}
}
func openTest(t *testing.T, l Layout) *MemoryService {
	t.Helper()
	m, e := OpenMemory(l)
	check(t, e)
	t.Cleanup(m.Close)
	return m
}
func execute(t *testing.T, m *MemoryService, q Query, scope string) any {
	t.Helper()
	s, e := ParseScope(scope)
	check(t, e)
	v, e := m.Execute(q, s)
	check(t, e)
	return v
}
func searchTest(t *testing.T, m *MemoryService, s string) []Hit {
	return execute(t, m, Query{Kind: "Search", Text: s, Limit: 10, Content: true}, "all").([]Hit)
}
func waitTest(t *testing.T, m *MemoryService, predicate func(Status) bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if predicate(m.Status()) {
			return
		}
		time.Sleep(30 * time.Millisecond)
	}
	t.Fatalf("status timeout: %+v", m.Status())
}

func TestScopesResolutionAndMarkdown(t *testing.T) {
	for _, s := range []string{"", "../escape", "alpha,,shared", "workspaces/../escape"} {
		if _, e := ParseScope(s); e == nil {
			t.Fatalf("accepted %q", s)
		}
	}
	s, e := ParseScope("alpha, shared,workspaces/alpha")
	check(t, e)
	equal(t, s, Scope{Shared: true, Workspaces: []string{"alpha"}})
	source := "\ufeff---\naliases: ['[[metadata]]']\n---\n# `API` 사용\n[[actual]]\n`[[inline]]`\n~~~md\n[[fenced]]\n~~~\n    [[indented]]\n## 중복\ntext\n## 중복\nlast\n"
	p := ParseMarkdown(source)
	for _, fake := range []string{"[[metadata]]", "[[inline]]", "[[fenced]]", "[[indented]]"} {
		if strings.Contains(p.Wiki, fake) {
			t.Errorf("unmasked %s", fake)
		}
	}
	equal(t, p.Headings[0].Title, "API 사용")
	equal(t, p.Headings[0].Line, 4)
	equal(t, p.Headings[2].Slug, "중복-1")
	c := &Catalog{}
	for _, f := range []struct{ p, a, s string }{{"shared/common.md", "공통", "# Common\n"}, {"shared/design.md", "", "# Shared\n"}, {"workspaces/alpha/design.md", "설계", "# Design\n## 검색 기준\n본문\n### 하위\n내용\n## 다음\n끝\n"}, {"workspaces/beta/design.md", "", "# Beta\n"}, {"workspaces/alpha/nested/source.md", "", "# Source\n"}} {
		space, w := ownership(f.p)
		c.Documents = append(c.Documents, &Document{Path: f.p, AbsolutePath: "/memory/" + f.p, Space: space, Workspace: w, Aliases: []string{f.a}, Source: f.s, Headings: ParseMarkdown(f.s).Headings})
	}
	l := Layout{Home: "/memory"}
	r := Resolve(c, l, s, "설계#검색 기준", nil, "wiki", nil)
	equal(t, r.Status, "resolved")
	equal(t, *r.Path, "workspaces/alpha/design.md")
	equal(t, *r.Line, 2)
	equal(t, *r.EndLine, 5)
	from := c.Document("workspaces/alpha/nested/source.md")
	for _, kind := range []string{"wiki", "markdown"} {
		r = Resolve(c, l, s, "../design.md#검색%20기준", from, kind, nil)
		equal(t, r.Status, "resolved")
		equal(t, *r.Path, "workspaces/alpha/design.md")
	}
	for target, status := range map[string]string{"../../../../escape.md": "outside_data", "https://example.com": "external", "../design.md#없음": "missing_fragment"} {
		equal(t, Resolve(c, l, s, target, from, "markdown", nil).Status, status)
	}
	c.Documents = append(c.Documents, &Document{Path: "workspaces/alpha/other/design.md", Space: "workspace", Workspace: ptr("alpha")})
	r = Resolve(c, l, s, "design", nil, "wiki", nil)
	equal(t, r.Status, "ambiguous")
	equal(t, len(r.Candidates), 2)
}
func TestMemoryQueriesSearchAndViews(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/preferences.md", "---\naliases: [선호]\n---\n# Preferences\n공용 기억을 참고한다.\n")
	writeTest(t, l, "workspaces/alpha/design.md", "---\ntitle: Search decisions\naliases: [설계, Architecture]\ntags: [go, 한국어]\nowner:\n  name: agent\n---\n# Design\n## 검색 규칙\n기억을 검색하고 이전 결정을 확인한다. node.js C++ read_yaml_frontmatter HTTPServer getUserId\n### 예시\n본문 예시\n## 다른 내용\n나머지\n")
	writeTest(t, l, "workspaces/alpha/overview.md", "# Overview\n[[설계#검색 규칙|검색 기준]]\n[공용](../../shared/preferences.md)\n[설계 원문][design]\n\n[design]: ./design.md\n\n`[[fake-inline]]`\n\n~~~md\n[[fake-fenced]]\n~~~\n")
	writeTest(t, l, "workspaces/beta/design.md", "---\naliases: [설계]\n---\n# Beta\nexclusiveBeta zebra\n")
	writeTest(t, l, "system/private.md", "# Private\ninternalsentinel\n")
	m := openTest(t, l)
	scope := "alpha,shared"
	for sc, count := range map[string]int{scope: 3, "alpha": 2, "shared": 1, "all": 4} {
		equal(t, len(execute(t, m, Query{Kind: "Ls"}, sc).([]*Document)), count)
	}
	read := execute(t, m, Query{Kind: "Read", Target: "설계#검색 규칙"}, scope).(Object)
	equal(t, read["path"], "workspaces/alpha/design.md")
	if strings.Contains(str(read["content"]), "## 다른 내용") || !strings.Contains(str(read["content"]), "### 예시") {
		t.Fatal(read)
	}
	var metadata Object
	check(t, decodeJSON(execute(t, m, Query{Kind: "Read", Target: "Architecture"}, scope).(Object)["metadata"].(json.RawMessage), &metadata))
	equal(t, metadata["owner"].(map[string]any)["name"], "agent")
	links := execute(t, m, Query{Kind: "Links", Target: "overview"}, scope).([]Edge)
	equal(t, len(links), 3)
	for _, edge := range links {
		equal(t, edge.Resolution.Status, "resolved")
	}
	equal(t, len(execute(t, m, Query{Kind: "Backlinks", Target: "설계"}, scope).([]Edge)), 2)
	view := execute(t, m, Query{Kind: "Read", Target: "overview"}, scope).(Object)
	h := str(view["content_html"])
	if !strings.Contains(h, "<code>[[fake-inline]]</code>") || !strings.Contains(h, "/?file=workspaces%2Falpha%2Fdesign.md&amp;anchor=") {
		t.Fatal(h)
	}
	equal(t, execute(t, m, Query{Kind: "Check"}, scope).(Object)["ok"], true)
	for _, term := range []string{"node.js", "C++", "read_yaml_frontmatter", "기억을"} {
		hits := execute(t, m, Query{Kind: "Search", Text: term, Limit: 10, Content: true}, "alpha").([]Hit)
		if len(hits) == 0 || hits[0].Path != "workspaces/alpha/design.md" {
			t.Fatalf("%s: %+v", term, hits)
		}
	}
	equal(t, len(execute(t, m, Query{Kind: "Search", Text: "exclusiveBeta", Limit: 1}, scope).([]Hit)), 0)
	equal(t, len(searchTest(t, m, "exclusiveBeta")), 1)
	equal(t, len(searchTest(t, m, "internalsentinel")), 0)
	all := execute(t, m, Query{Kind: "Search", Text: "node.js C++", AllTerms: true, Limit: 10}, scope).([]Hit)
	equal(t, len(all), 1)
	ts := execute(t, m, Query{Kind: "Tokens", Text: "read_yaml_frontmatter getUserId HTTPServer C++ C# node.js BM25 src/foo.py token token"}, scope).(Object)["tokens"].([]string)
	for _, term := range []string{"read_yaml_frontmatter", "getuserid", "httpserver", "c++", "c#", "node.js", "bm25", "src/foo.py", "frontmatter", "user", "id"} {
		if !contains(ts, term) {
			t.Errorf("missing %s: %v", term, ts)
		}
	}
	count := 0
	for _, term := range ts {
		if term == "token" {
			count++
		}
	}
	equal(t, count, 2)
	writeTest(t, l, "workspaces/alpha/invalid.md", "---\ntags: [broken\n---\n# Invalid\n[[missing-document]]\n")
	_, e := m.Refresh()
	check(t, e)
	diagnostics := execute(t, m, Query{Kind: "Check"}, scope).(Object)["diagnostics"].([]Diagnostic)
	found := map[string]bool{}
	for _, d := range diagnostics {
		found[d.Kind] = true
	}
	if !found["invalid_frontmatter"] || !found["missing"] {
		t.Fatal(diagnostics)
	}
	equal(t, len(execute(t, m, Query{Kind: "Ls"}, scope).([]*Document)), 4)
}
func TestIndexedQueriesUseStoredDocuments(t *testing.T) {
	l := testLayout(t)
	const path = "workspaces/alpha/tasks/example.md"
	const source = "---\nkind: task\nid: indexed-task\nstatus: doing\ndue: 2026-11-12\nschedule:\n  starts: [2026-11-12T09:00:00+09:00]\n  ends: null\n---\n# Example\n\n## Goal\nIndexed sentence.\n"
	writeTest(t, l, path, source)
	analyzer, err := NewAnalyzer(l)
	check(t, err)
	defer analyzer.Close()
	snapshot, err := BuildSnapshot(l, analyzer, nil)
	check(t, err)
	defer snapshot.Engine.Close()
	scope := Scope{Workspaces: []string{"alpha"}}
	query := Query{Kind: "Read", Target: path + "#Goal"}
	before, err := snapshot.Execute(l, query, scope, analyzer)
	check(t, err)
	var attributes Object
	check(t, decodeJSON(before.(Object)["metadata"].(json.RawMessage), &attributes))
	equal(t, attributes["due"], "2026-11-12")
	schedule := attributes["schedule"].(Object)
	equal(t, schedule["starts"], []any{"2026-11-12T09:00:00+09:00"})
	value, present := schedule["ends"]
	equal(t, present, true)
	equal(t, value, nil)
	offset, err := snapshot.Engine.text("SELECT variant_extract(attributes.schedule.starts, 1)::VARCHAR FROM documents WHERE path = ?", path)
	check(t, err)
	equal(t, offset, "2026-11-12T09:00:00+09:00")

	check(t, os.Remove(filepath.Join(l.Home, filepath.FromSlash(path))))
	result, err := snapshot.Execute(l, query, scope, analyzer)
	check(t, err)
	equal(t, result, before)
	hits, err := snapshot.Search(Query{Text: "sentence", Limit: 1, Content: true}, scope, analyzer)
	check(t, err)
	equal(t, len(hits), 1)
	if hits[0].Line == nil {
		t.Fatal("search hit has no indexed line")
	}
	equal(t, *hits[0].Line, 13)

	check(t, snapshot.Engine.exec("UPDATE documents SET attributes = json_merge_patch(attributes::JSON, ?::JSON)::VARIANT WHERE path = ?", `{"status":"done"}`, path))
	board, err := snapshot.taskBoard("alpha")
	check(t, err)
	equal(t, len(board.Items), 1)
	equal(t, board.Items[0].Status, "done")

	writeTest(t, l, path, source)
	rebuilt, err := BuildSnapshot(l, analyzer, nil)
	check(t, err)
	defer rebuilt.Engine.Close()
	result, err = rebuilt.Execute(l, query, scope, analyzer)
	check(t, err)
	equal(t, result, before)
}

func TestRefreshRecoveryAndPeriodicDetection(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/source.md", "# Source\nalphasentinel\n[[Destination]]\n")
	m, e := OpenMemoryWithPolicy(l, RefreshPolicy{50 * time.Millisecond, 20 * time.Millisecond, 300 * time.Millisecond})
	check(t, e)
	defer m.Close()
	equal(t, m.Status().Generation, uint64(1))
	writeTest(t, l, "shared/target.md", "---\naliases: [Destination]\n---\n# Target\n한국어 기억\n")
	waitTest(t, m, func(s Status) bool { return s.Documents == 2 })
	equal(t, len(searchTest(t, m, "기억")), 1)
	before := m.Status().Generation
	check(t, os.WriteFile(filepath.Join(l.Home, "shared/target.md"), []byte{0xff, 0xfe}, 0644))
	waitTest(t, m, func(s Status) bool { return s.LastError != nil })
	equal(t, m.Status().Generation, before)
	equal(t, len(searchTest(t, m, "기억")), 1)
	if _, e = m.Refresh(); e == nil {
		t.Fatal("invalid UTF-8 refresh succeeded")
	}
	writeTest(t, l, "shared/target.md", "---\naliases: [Destination]\n---\n# Target\nupdatedtoken\n")
	_, e = m.Refresh()
	check(t, e)
	equal(t, m.Status().LastError, (*string)(nil))
	equal(t, len(searchTest(t, m, "기억")), 0)
	check(t, os.Rename(filepath.Join(l.Home, "shared/target.md"), filepath.Join(l.Home, "shared/renamed.md")))
	_, e = m.Refresh()
	check(t, e)
	back := execute(t, m, Query{Kind: "Backlinks", Target: "Destination"}, "all").([]Edge)
	equal(t, *back[0].Resolution.Path, "shared/renamed.md")
	check(t, os.Remove(filepath.Join(l.Home, "shared/renamed.md")))
	waitTest(t, m, func(s Status) bool { return s.Documents == 1 })
	equal(t, len(searchTest(t, m, "updatedtoken")), 0)
	p := filepath.Join(l.Home, "shared/source.md")
	info, e := os.Stat(p)
	check(t, e)
	writeTest(t, l, "shared/source.md", "# Source\nbravosentinel\n[[Destination]]\n")
	check(t, os.Chtimes(p, info.ModTime(), info.ModTime()))
	waitTest(t, m, func(s Status) bool { return len(searchTest(t, m, "bravosentinel")) > 0 })
	equal(t, len(searchTest(t, m, "alphasentinel")), 0)
}
func TestFilesConfinementAndConflicts(t *testing.T) {
	l := testLayout(t)
	check(t, l.Ensure())
	f, e := NewMemoryFiles(l.Home)
	check(t, e)
	for _, name := range []string{"../escape.md", "system/private.md", "shared/.private.md", "shared/../escape.md", "workspaces/../escape.md", "shared\\escape.md", "/shared/note.md"} {
		if e = f.Write(name, "bad", nil, true); !errors.Is(e, ErrInvalidPath) {
			t.Fatalf("%s: %v", name, e)
		}
	}
	check(t, f.Write("shared/nested/note.md", "original", nil, true))
	equal(t, f.Write("shared/nested/note.md", "overwrite", nil, true), ErrExists)
	equal(t, f.Write("shared/nested/note.md", "overwrite", ptr("wrong"), false), ErrConflict)
	check(t, f.Write("shared/nested/note.md", "updated", ptr(FileVersion("original")), false))
	outside := t.TempDir()
	check(t, os.WriteFile(filepath.Join(outside, "private.md"), []byte("secret"), 0644))
	check(t, os.Symlink(outside, filepath.Join(l.Home, "shared/outside")))
	_, e = f.Asset("shared/outside/private.md")
	equal(t, e, ErrInvalidPath)
	items, e := f.List("shared")
	check(t, e)
	equal(t, len(items), 1)
}
func TestWebOperationsUseSharedMemory(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/target.md", "---\naliases: [대상]\n---\n# Target\n## 자세히\n기억을 검색한다.\n## Other\n끝\n")
	writeTest(t, l, "workspaces/alpha/source.md", "# Source\n[[대상#자세히|이동]]\n[원문](../../shared/target.md)\n")
	m := openTest(t, l)
	app := &WebApplication{Layout: l, Memory: m, Instance: "test", Help: []HelpPage{{"ctm", "help"}}}
	call := func(method, path string, body any) (int, any) {
		t.Helper()
		var data strings.Reader
		if body != nil {
			b, e := json.Marshal(body)
			check(t, e)
			data = *strings.NewReader(string(b))
		}
		r := httptest.NewRequest(method, path, &data)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		var value any
		if strings.Contains(w.Header().Get("Content-Type"), "application/json") {
			check(t, json.Unmarshal(w.Body.Bytes(), &value))
		}
		return w.Code, value
	}
	for _, p := range []string{"/", "/viewer/app.js", "/viewer/app.css", "/viewer/theme.js"} {
		status, _ := call("GET", p, nil)
		equal(t, status, 200)
	}
	status, v := call("GET", "/api/viewer/list", nil)
	equal(t, status, 200)
	equal(t, len(v.(Object)["items"].([]any)), 2)
	status, v = call("GET", "/api/viewer/read?path=shared%2Ftarget.md", nil)
	equal(t, status, 200)
	version := v.(Object)["version"]
	status, _ = call("POST", "/api/viewer/write", Object{"path": "shared/target.md", "content": "# Updated\nupdatedsentinel\n", "version": "wrong"})
	equal(t, status, 409)
	status, _ = call("POST", "/api/viewer/write", Object{"path": "shared/target.md", "content": "# Updated\nupdatedsentinel\n", "version": version})
	equal(t, status, 200)
	equal(t, len(searchTest(t, m, "updatedsentinel")), 1)
	status, _ = call("GET", "/api/viewer/list?path=..", nil)
	equal(t, status, 400)
	status, v = call("POST", "/api/command", Object{"instance": "wrong", "request": "Status"})
	equal(t, status, 200)
	if _, ok := v.(Object)["error"]; !ok {
		t.Fatal(v)
	}
	status, v = call("POST", "/api/command", Object{"instance": "test", "request": requestWire(AppRequest{Kind: "Query", Query: Query{Kind: "Search", Text: "updatedsentinel", Limit: 10}, Scope: Scope{All: true}})})
	equal(t, status, 200)
	equal(t, len(v.(Object)["result"].([]any)), 1)
}
