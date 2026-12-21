package web_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/core"
	"ctm/internal/plugins/spec"
	"ctm/internal/plugins/task"
	"ctm/internal/web"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	reg := core.NewRegistry(spec.New(), task.New())
	h := core.Home{Dir: filepath.Join(root, "home")}.WithPlugins(reg)
	check(t, h.Open())
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		check(t, os.MkdirAll(filepath.Dir(full), 0o755))
		check(t, os.WriteFile(full, []byte(content), 0o644))
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "init"}} {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	return dir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n본문\n"
}

func apiCaller(t *testing.T, server *httptest.Server) func(method, target, body string, header bool) (int, map[string]any) {
	t.Helper()
	return func(method, target, body string, header bool) (int, map[string]any) {
		var reader io.Reader
		if body != "" {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, server.URL+target, reader)
		check(t, err)
		if header {
			req.Header.Set("X-CTM", "1")
		}
		res, err := server.Client().Do(req)
		check(t, err)
		defer res.Body.Close()
		out := map[string]any{}
		_ = json.NewDecoder(res.Body).Decode(&out)
		return res.StatusCode, out
	}
}

func TestWebGenericAndPluginAPIs(t *testing.T) {
	h := testHome(t)
	server := httptest.NewServer(&web.Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, _ := call("POST", "/api/doc-create", `{"space":"demo","title":"No Header"}`, false)
	equal(t, status, http.StatusForbidden)

	status, createdSpec := call("POST", "/api/doc-create", `{"space":"demo","path":"specs/auth/spec.md","type":"spec","title":"Auth Spec","status":"active","meta":{"x-id":"auth"},"body":"# Auth\n\n## 요구사항\n- **R1**: login\n\n## 미정 사항\n- [ ] **Q1**: TTL?\n","by":"human"}`, true)
	equal(t, status, http.StatusOK)
	specPath := createdSpec["path"].(string)

	status, createdTask := call("POST", "/api/doc-create", `{"space":"demo","path":"tasks/t1.md","type":"task","title":"Login","status":"todo","meta":{"x-id":"t1","x-spec":"auth","x-covers":["R1"]},"body":"# Login\n\n## 완료 조건\n- [ ] pass tests\n","by":"human"}`, true)
	equal(t, status, http.StatusOK)
	taskPath := createdTask["path"].(string)

	status, docRes := call("GET", "/api/doc?path="+specPath, "", false)
	equal(t, status, http.StatusOK)
	if len(docRes["inspect"].([]any)) != 1 {
		t.Fatalf("expected spec inspect payload, got %+v", docRes["inspect"])
	}

	status, treeRes := call("GET", "/api/tree?id=demo", "", false)
	equal(t, status, http.StatusOK)
	if len(treeRes["nodes"].([]any)) < 2 {
		t.Fatalf("expected at least 2 top-level nodes in tree, got %+v", treeRes["nodes"])
	}
	if _, hasTypes := treeRes["types"]; hasTypes {
		t.Fatalf("tree response must not include types: %+v", treeRes)
	}

	status, docsRes := call("GET", "/api/docs?scope=demo&type=task&meta=x-spec%3Dauth&recursive=1", "", false)
	equal(t, status, http.StatusOK)
	if len(docsRes["docs"].([]any)) != 1 {
		t.Fatalf("expected 1 filtered task, got %+v", docsRes)
	}

	status, blocked := call("POST", "/api/doc-update", `{"path":"`+taskPath+`","status":"done"}`, true)
	equal(t, status, http.StatusConflict)
	equal(t, blocked["code"].(string), "write_blocked")

	status, checkRes := call("POST", "/api/plugins/task/check", `{"path":"`+taskPath+`","items":[{"index":1}],"checked":true}`, true)
	equal(t, status, http.StatusOK)
	equal(t, int(checkRes["check_done"].(float64)), 1)

	status, _ = call("POST", "/api/doc-update", `{"path":"`+taskPath+`","status":"done"}`, true)
	equal(t, status, http.StatusOK)

	status, _ = call("POST", "/api/plugins/spec/resolve", `{"path":"`+specPath+`","qid":"Q1","answer":"7d"}`, true)
	equal(t, status, http.StatusOK)

	status, _ = call("POST", "/api/doc-update", `{"path":"`+specPath+`","status":"done"}`, true)
	equal(t, status, http.StatusOK)

	status, boardRes := call("GET", "/api/plugins/spec/board?space=demo", "", false)
	equal(t, status, http.StatusOK)
	if len(boardRes["specs"].([]any)) != 1 {
		t.Fatalf("expected 1 spec on board, got %+v", boardRes)
	}

	status, guidesRes := call("GET", "/api/guides", "", false)
	equal(t, status, http.StatusOK)
	if len(guidesRes["guides"].([]any)) != 2 {
		t.Fatalf("expected 2 plugin guides, got %+v", guidesRes)
	}

	status, _ = call("POST", "/api/spec-update", `{"path":"`+specPath+`"}`, true)
	equal(t, status, http.StatusNotFound)
}

func TestWebSkillAPIs(t *testing.T) {
	h := testHome(t)
	origin := gitRepo(t, map[string]string{
		"skills/tdd/SKILL.md":  skillFile("tdd", "테스트 우선"),
		"skills/tdd/notes.txt": "plain text",
		"skills/tdd/bin.md":    "bad\x00md",
	})
	_, err := h.SkillAdd(origin, "pack")
	check(t, err)

	server := httptest.NewServer(&web.Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, browsed := call("GET", "/api/skill-browse", "", false)
	equal(t, status, 200)
	equal(t, browsed["path"].(string), "skills")

	status, skillFileRes := call("GET", "/api/skill-file?path=skills/vendor/pack/skills/tdd/SKILL.md", "", false)
	equal(t, status, 200)
	if !strings.Contains(skillFileRes["html"].(string), "<p>본문</p>") {
		t.Fatalf("expected skill markdown html: %+v", skillFileRes)
	}
	if len(skillFileRes["meta"].([]any)) < 2 {
		t.Fatalf("expected skill meta fields: %+v", skillFileRes)
	}

	status, forkRes := call("POST", "/api/skill-fork", `{"id":"pack/tdd"}`, true)
	equal(t, status, 200)
	equal(t, forkRes["path"].(string), "skills/own/tdd")
}

func TestWebBasePath(t *testing.T) {
	for _, invalid := range []string{"/ctm?x=1", "/ctm/../x", "/ctm/."} {
		if _, err := web.NormalizeBasePath(invalid); err == nil {
			t.Fatalf("NormalizeBasePath(%q) expected error", invalid)
		}
	}

	h := testHome(t)
	rootHandler := &web.Web{Home: h}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	rootHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
	rootBody := rec.Body.String()
	for _, want := range []string{`<meta name="ctm-base" content="">`, `src="/theme.js"`, `src="./app.js"`, `href="./app.css"`} {
		_ = want
	}
	if !strings.Contains(rootBody, `<meta name="ctm-base" content="">`) {
		t.Fatalf("root index missing ctm-base:\n%s", rootBody)
	}

	subHandler := &web.Web{Home: h, BasePath: "/ctm/"}
	req = httptest.NewRequest(http.MethodGet, "/ctm?ws=shared", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, http.StatusPermanentRedirect)
	equal(t, rec.Header().Get("Location"), "/ctm/?ws=shared")

	for _, badPath := range []string{"/", "/api/overview", "/ctm2/"} {
		req = httptest.NewRequest(http.MethodGet, badPath, nil)
		rec = httptest.NewRecorder()
		subHandler.ServeHTTP(rec, req)
		equal(t, rec.Code, http.StatusNotFound)
	}

	req = httptest.NewRequest(http.MethodGet, "/ctm/", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
	subBody := rec.Body.String()
	for _, want := range []string{`<meta name="ctm-base" content="/ctm">`, `src="/ctm/theme.js"`, `src="/ctm/app.js"`, `href="/ctm/app.css"`} {
		if !strings.Contains(subBody, want) {
			t.Fatalf("subpath index missing %s:\n%s", want, subBody)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/ctm/api/overview", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
}

func TestWebEventsSSE(t *testing.T) {
	h := testHome(t)
	srv := httptest.NewServer(&web.Web{Home: h})
	defer srv.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	check(t, err)
	res, err := srv.Client().Do(req)
	check(t, err)
	defer res.Body.Close()
	equal(t, res.StatusCode, 200)

	revs := make(chan string, 4)
	go func() {
		scanner := bufio.NewScanner(res.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if data, ok := strings.CutPrefix(line, "data: "); ok {
				revs <- data
			}
		}
	}()

	var first string
	select {
	case first = <-revs:
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial revision")
	}

	postReq, err := http.NewRequest(http.MethodPost, srv.URL+"/api/doc-create", strings.NewReader(`{"space":"demo","type":"concept","title":"SSE 테스트","body":"초기 본문","by":"human"}`))
	check(t, err)
	postReq.Header.Set("X-CTM", "1")
	postRes, err := srv.Client().Do(postReq)
	check(t, err)
	postRes.Body.Close()
	equal(t, postRes.StatusCode, 200)

	select {
	case next := <-revs:
		if next == "" || next == first {
			t.Fatalf("expected updated revision different from %q, got %q", first, next)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for updated revision event")
	}
}

func TestWebHelpSeparatesCoreAndPlugins(t *testing.T) {
	h := testHome(t)
	srv := httptest.NewServer(&web.Web{
		Home: h,
		Help: []web.HelpPage{
			{Command: "ctm skill", Group: "스킬", Content: "skill help"},
			{Command: "ctm spec", Group: "플러그인", Plugin: "spec", Content: "spec help"},
			{Command: "ctm task", Group: "플러그인", Plugin: "task", Content: "task help"},
			{Command: "ctm task next", Group: "플러그인", Parent: "ctm task", Plugin: "task", Content: "next help"},
		},
	})
	defer srv.Close()
	call := apiCaller(t, srv)

	status, res := call("GET", "/api/help", "", false)
	equal(t, status, http.StatusOK)

	pages := res["pages"].([]any)
	equal(t, len(pages), 1)
	equal(t, pages[0].(map[string]any)["command"].(string), "ctm skill")

	plugins := res["plugins"].([]any)
	equal(t, len(plugins), 2)

	specEntry := plugins[0].(map[string]any)
	equal(t, specEntry["name"].(string), "spec")
	if specEntry["guide"] == nil {
		t.Fatalf("expected spec guide in help response: %+v", specEntry)
	}
	specCmds := specEntry["commands"].([]any)
	equal(t, len(specCmds), 1)
	equal(t, specCmds[0].(map[string]any)["command"].(string), "ctm spec")

	taskEntry := plugins[1].(map[string]any)
	equal(t, taskEntry["name"].(string), "task")
	if taskEntry["guide"] == nil {
		t.Fatalf("expected task guide in help response: %+v", taskEntry)
	}
	taskCmds := taskEntry["commands"].([]any)
	equal(t, len(taskCmds), 2)
	equal(t, taskCmds[0].(map[string]any)["command"].(string), "ctm task")
	equal(t, taskCmds[1].(map[string]any)["command"].(string), "ctm task next")
}

func TestWebSearchSuggest(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "specs/auth/spec.md", core.DocInput{
		Type:  core.Some("spec"),
		Title: core.Some("Auth"),
		Meta:  map[string]any{"x-id": "auth"},
	})
	check(t, err)
	_, err = h.WriteDoc("demo", "tasks/t1.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("T1"),
		Status: core.Some("todo"),
		Tags:   core.Some([]string{"ui", "auth"}),
		Meta:   map[string]any{"x-spec": "auth", "x-covers": []string{"R1"}},
	})
	check(t, err)
	srv := httptest.NewServer(&web.Web{Home: h})
	defer srv.Close()
	call := apiCaller(t, srv)

	for _, tc := range []struct {
		query string
		want  string
	}{
		{"scope=demo&field=type", "spec"},
		{"scope=demo&field=tag&prefix=u", "ui"},
		{"scope=demo&field=meta-key", "x-covers"},
		{"scope=demo&field=meta-val&key=x-spec", "auth"},
	} {
		status, res := call("GET", "/api/search-suggest?"+tc.query, "", false)
		equal(t, status, http.StatusOK)
		items := res["items"].([]any)
		if len(items) == 0 || items[0].(map[string]any)["value"].(string) != tc.want {
			t.Fatalf("%s: got %+v, want first=%q", tc.query, items, tc.want)
		}
	}

	status, _ := call("GET", "/api/search-suggest?scope=demo&field=bad", "", false)
	equal(t, status, http.StatusBadRequest)
}
