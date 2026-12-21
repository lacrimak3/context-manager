package store

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func testStore(t *testing.T) Store {
	t.Helper()
	s := Store{Dir: filepath.Join(t.TempDir(), "home")}
	if err := s.Open(nil); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestFrontmatterLosslessAndMetaFilters(t *testing.T) {
	raw := "---\ntype: task\nunknown_key: keep-me\nnested:\n  flag: true\n  owner: alice\nx-covers:\n  - R1\n  - R2\n---\n\n# Hello\n"
	updated, err := UpdateFrontmatter(raw, func(m *yaml.Node) error {
		SetMappingNode(m, "x-priority", AnyToYAMLNode("high"))
		SetMappingNode(m, "x-count", AnyToYAMLNode(3))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"unknown_key: keep-me", "x-priority: high", "x-count: 3"} {
		if !strings.Contains(updated, want) {
			t.Fatalf("missing %q in:\n%s", want, updated)
		}
	}
	head, _ := SplitFrontmatter(updated)
	meta, err := ParseMeta(head)
	if err != nil {
		t.Fatal(err)
	}
	if !MatchesMetaFilters(meta, map[string][]string{
		"nested.owner": {"ALICE"},
		"nested.flag":  {"true"},
		"x-covers":     {"r2", "r9"},
		"x-count":      {"3"},
		"x-empty":      {""},
	}) {
		t.Fatalf("expected meta filters to match %#v", meta)
	}
	if MatchesMetaFilters(meta, map[string][]string{"x-covers": {"R9"}}) {
		t.Fatal("unexpected match for missing slice element")
	}
	if MatchesMetaFilters(meta, map[string][]string{"unknown_key": {""}}) {
		t.Fatal("unexpected empty match for non-empty field")
	}
}

func TestLinksAndSearchMetaInline(t *testing.T) {
	s := testStore(t)
	if err := s.EnsureSpace("demo"); err != nil {
		t.Fatal(err)
	}
	a := "---\ntype: task\nstatus: todo\nx-spec: auth\nx-owner: kim lee\nx-covers:\n  - R1\ntags:\n  - ops\n---\n\n# Auth Task\n\nSee [spec](/workspaces/demo/auth.md) and [outside](/specs/demo/old.md) and `http://example.com`.\nCall agent:codex at 12:30.\n"
	b := "---\ntype: spec\nstatus: active\n---\n\n# Auth Spec\n\nDetails.\n"
	if err := WriteFile(s.Path("knowledge/workspaces/demo/task-a.md"), a); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(s.Path("knowledge/workspaces/demo/auth.md"), b); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("seed", "knowledge"); err != nil {
		t.Fatal(err)
	}
	docA, err := s.Read("task-a.md", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(docA.Links, []string{"knowledge/specs/demo/old.md", "knowledge/workspaces/demo/auth.md"}) {
		t.Fatalf("links: %#v", docA.Links)
	}

	res, _, err := s.Search(SearchOptions{
		Query: "type:task [x-spec:auth] [x-covers:R1,R2] agent:codex 12:30",
		Scope: Scope{Spaces: []string{"demo", ""}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Total != 1 || res.Items[0].Path != "knowledge/workspaces/demo/task-a.md" {
		t.Fatalf("search result: %+v", res)
	}
	if res.Parsed.Text != "agent:codex 12:30" {
		t.Fatalf("parsed text should keep non-filter colons, got %q", res.Parsed.Text)
	}

	existsRes, _, err := s.Search(SearchOptions{Query: "[x-spec]", Scope: Scope{Spaces: []string{"demo"}}})
	if err != nil {
		t.Fatal(err)
	}
	if existsRes.Total != 1 || existsRes.Items[0].Path != "knowledge/workspaces/demo/task-a.md" || !reflect.DeepEqual(existsRes.Parsed.MetaExists, []string{"x-spec"}) {
		t.Fatalf("exists search: %+v", existsRes)
	}

	emptyRes, _, err := s.Search(SearchOptions{Query: "[x-spec:]", Scope: Scope{Spaces: []string{"demo"}}})
	if err != nil {
		t.Fatal(err)
	}
	if emptyRes.Total != 1 || emptyRes.Items[0].Path != "knowledge/workspaces/demo/auth.md" {
		t.Fatalf("empty meta search: %+v", emptyRes)
	}

	ownerRes, _, err := s.Search(SearchOptions{Query: `[x-owner:"kim lee"]`, Scope: Scope{Spaces: []string{"demo"}}})
	if err != nil {
		t.Fatal(err)
	}
	if ownerRes.Total != 1 || ownerRes.Items[0].Path != "knowledge/workspaces/demo/task-a.md" {
		t.Fatalf("quoted bracket value search: %+v", ownerRes)
	}

	_, quotedParsed, err := ResolveSearchOptions(SearchOptions{Query: `"[x-spec:auth]"`})
	if err != nil || len(quotedParsed.Meta) != 0 || len(quotedParsed.MetaExists) != 0 {
		t.Fatalf("quoted literal should not parse as meta filter: %+v err=%v", quotedParsed, err)
	}

	_, unclosedParsed, err := ResolveSearchOptions(SearchOptions{Query: "[x-spec [foo bar]"})
	if err != nil || len(unclosedParsed.MetaExists) != 0 || len(unclosedParsed.Meta) != 0 || unclosedParsed.Text != "[x-spec [foo bar]" {
		t.Fatalf("unclosed/spaced brackets should fall back to text: %+v err=%v", unclosedParsed, err)
	}

	_, legacyParsed, err := ResolveSearchOptions(SearchOptions{Query: "meta.x-spec:auth"})
	if err != nil || len(legacyParsed.Meta) != 0 {
		t.Fatalf("legacy meta. prefix should not parse as meta filter: %+v err=%v", legacyParsed, err)
	}

	list, err := s.List(ListOptions{
		Scope:     Scope{Spaces: []string{"demo"}},
		Meta:      map[string][]string{"x-spec": {"auth"}},
		Recursive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Docs) != 1 || list.Docs[0].Path != "knowledge/workspaces/demo/task-a.md" {
		t.Fatalf("list result: %+v", list)
	}
	listHTTP, _, err := s.Search(SearchOptions{Query: "http://example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if listHTTP.Parsed.Text != "http://example.com" {
		t.Fatalf("url should remain free text, got %q", listHTTP.Parsed.Text)
	}
}

func TestMergeMetaAndBody(t *testing.T) {
	s := testStore(t)
	conflicts := []string{}
	set, unset := MergeMetaMap(
		map[string]any{"a": "new", "b": "same"},
		[]string{"c"},
		map[string]any{"a": "old", "b": "same", "c": "gone"},
		map[string]any{"a": "old", "b": "other", "c": "gone"},
		&conflicts,
	)
	if len(conflicts) != 0 || set["a"] != "new" || len(unset) != 1 || unset[0] != "c" {
		t.Fatalf("merge meta: set=%#v unset=%#v conflicts=%#v", set, unset, conflicts)
	}
	conflicts = nil
	_, _ = MergeMetaMap(
		map[string]any{"a": "mine"},
		nil,
		map[string]any{"a": "base"},
		map[string]any{"a": "theirs"},
		&conflicts,
	)
	if len(conflicts) != 1 || conflicts[0] != "a" {
		t.Fatalf("expected conflict on a, got %#v", conflicts)
	}
	conflicts = nil
	base := "line1\nline2\nline3\nline4\nline5\nline6\nline7"
	incoming := "line1\nline2-new\nline3\nline4\nline5\nline6\nline7"
	current := "line1\nline2\nline3\nline4\nline5\nline6\nline7-theirs"
	merged, err := s.MergeBodyField(Some(incoming), base, current, &conflicts)
	if err != nil || len(conflicts) != 0 || !merged.Set || !strings.Contains(merged.Value, "line2-new") || !strings.Contains(merged.Value, "line7-theirs") {
		t.Fatalf("merge body: merged=%+v conflicts=%v err=%v", merged, conflicts, err)
	}
	_ = os.RemoveAll(s.Dir)
}

func TestSearchSuggest(t *testing.T) {
	s := testStore(t)
	write := func(rel, src string) {
		t.Helper()
		if err := WriteFile(s.Path(rel), src); err != nil {
			t.Fatal(err)
		}
	}
	write("knowledge/workspaces/demo/a.md", "---\ntype: task\nstatus: todo\ntags:\n  - ui\n  - ops\nx-spec: auth\nx-covers:\n  - R1\n  - R2\n---\n\n# A\n")
	write("knowledge/workspaces/demo/b.md", "---\ntype: task\nstatus: done\ntags:\n  - ui\nx-spec: auth\nx-covers:\n  - R2\n---\n\n# B\n")
	write("knowledge/workspaces/demo/c.md", "---\ntype: concept\nstatus: active\ntags:\n  - ops\n  - sub-ui\nx-owner: human\n---\n\n# C\n")

	scope := Scope{Spaces: []string{"demo"}}
	types, err := s.Suggest(SuggestOptions{Scope: scope, Field: "type"})
	if err != nil || len(types) != 2 || types[0].Value != "task" || types[0].Count != 2 {
		t.Fatalf("suggest type: %+v err=%v", types, err)
	}
	statuses, err := s.Suggest(SuggestOptions{Scope: scope, Field: "status"})
	if err != nil || len(statuses) != 3 {
		t.Fatalf("suggest status: %+v err=%v", statuses, err)
	}
	tags, err := s.Suggest(SuggestOptions{Scope: scope, Field: "tag", Prefix: "ui"})
	if err != nil || len(tags) != 2 || tags[0].Value != "ui" || tags[1].Value != "sub-ui" {
		t.Fatalf("suggest tag prefix ranking: %+v err=%v", tags, err)
	}
	keys, err := s.Suggest(SuggestOptions{Scope: scope, Field: "meta-key"})
	if err != nil || len(keys) != 3 || keys[0].Value != "x-covers" || keys[1].Value != "x-spec" || keys[2].Value != "x-owner" {
		t.Fatalf("suggest meta-key: %+v err=%v", keys, err)
	}
	vals, err := s.Suggest(SuggestOptions{Scope: scope, Field: "meta-val", Key: "x-covers"})
	if err != nil || len(vals) != 2 || vals[0].Value != "R2" || vals[0].Count != 2 || vals[1].Value != "R1" {
		t.Fatalf("suggest meta-val slice: %+v err=%v", vals, err)
	}
	limited, err := s.Suggest(SuggestOptions{Scope: scope, Field: "tag", Limit: 1})
	if err != nil || len(limited) != 1 {
		t.Fatalf("suggest limit: %+v err=%v", limited, err)
	}
	if _, err := s.Suggest(SuggestOptions{Scope: scope, Field: "invalid"}); err == nil {
		t.Fatal("expected error for invalid field")
	}
	if _, err := s.Suggest(SuggestOptions{Scope: scope, Field: "meta-val"}); err == nil {
		t.Fatal("expected error for empty meta-val key")
	}
}

func TestMergeMetaMapTypeNormalization(t *testing.T) {
	conflicts := []string{}
	set, unset := MergeMetaMap(
		map[string]any{
			"covers": []string{"R1", "R2"},
			"rank":   float64(1),
		},
		nil,
		map[string]any{
			"covers": []any{"R1", "R2"},
			"rank":   int(1),
		},
		map[string]any{
			"covers": []any{"R1", "R3"},
			"rank":   int(2),
		},
		&conflicts,
	)
	if len(conflicts) != 0 || len(set) != 0 || len(unset) != 0 {
		t.Fatalf("expected no change and no conflict, got set=%#v unset=%#v conflicts=%#v", set, unset, conflicts)
	}

	conflicts = nil
	set, unset = MergeMetaMap(
		map[string]any{"rank": float64(2), "covers": []string{"R1"}},
		nil,
		map[string]any{"rank": int(1), "covers": []any{"R1", "R2"}},
		map[string]any{"rank": int(2), "covers": []any{"R1"}},
		&conflicts,
	)
	if len(conflicts) != 0 || len(set) != 0 || len(unset) != 0 {
		t.Fatalf("expected identical incoming/current normalized values to converge, got set=%#v unset=%#v conflicts=%#v", set, unset, conflicts)
	}
}
