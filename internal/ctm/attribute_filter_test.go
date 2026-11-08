package ctm

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestAttributeFiltersOnStoredDocuments(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/a.md", "---\nstatus: done\ncount: 7\nflag: true\nowner: {name: agent}\ntags: [go, ctm, extra]\nlabel: 'A & B'\npipe: 'A | B'\npipeTags: ['A | B']\nmixed: 'A & B | C'\nquoted: 'A \" & B'\nampTags: ['A & B', ctm]\nnullable: null\nempty: ''\n'a.b': literal\n'0': zero\n'a/b': { '~key': slash }\n'quote\"key': quoted\n\"x' OR true --\": literal\n---\n# A\nfilterprobe filterprobe filterprobe\n")
	writeTest(t, l, "workspaces/alpha/b.md", "---\nstatus: todo\ncount: '7'\nflag: 'true'\nowner: {name: other}\ntags: [ctm, go]\nnullable: text\n---\n# B\nfilterprobe\n")
	writeTest(t, l, "workspaces/alpha/c.md", "---\nstatus: todo\ncount: 7.0\nowner: {name: agent}\ntags: [null, ctm]\n---\n# C\nfilterprobe other words\n")
	writeTest(t, l, "workspaces/alpha/d.md", "# D\nfilterprobe\n")
	writeTest(t, l, "workspaces/beta/a.md", "---\nstatus: todo\n---\n# Beta\nfilterprobe\n")
	writeTest(t, l, "shared/a.md", "---\nstatus: todo\n---\n# Shared\nfilterprobe\n")
	analyzer, err := NewAnalyzer(l)
	check(t, err)
	defer analyzer.Close()
	snapshot, err := BuildSnapshot(l, analyzer, nil)
	check(t, err)
	defer snapshot.Engine.Close()
	scope := Scope{Workspaces: []string{"alpha"}}
	paths := func(filter string, scope Scope) []string {
		t.Helper()
		result, err := snapshot.Execute(l, Query{Kind: "Search", Filter: filter, Limit: 1000}, scope, analyzer)
		check(t, err)
		out := []string{}
		for _, doc := range result.([]Hit) {
			out = append(out, doc.Path)
		}
		return out
	}
	alpha := func(names ...string) []string {
		out := []string{}
		for _, name := range names {
			out = append(out, "workspaces/alpha/"+name+".md")
		}
		return out
	}
	for _, tc := range []struct {
		name   string
		filter string
		want   []string
	}{
		{"strings", "status=todo", alpha("b", "c")},
		{"and", "status=todo & /owner/name=agent", alpha("c")},
		{"or", "status=done | status=todo", alpha("a", "b", "c")},
		{"or-overlap", `status=todo | tags=["go"]`, alpha("a", "b", "c")},
		{"or-missing", "absent=null | status=todo", alpha("b", "c")},
		{"or-no-spaces", "status=done|status=todo", alpha("a", "b", "c")},
		{"or-three", "status=done | status=todo | absent=null", alpha("a", "b", "c")},
		{"contradiction", "status=todo & status=done", alpha()},
		{"integer", "count=7", alpha("a")},
		{"string-number", `count="7"`, alpha("b")},
		{"fraction", "count=7.0", alpha("c")},
		{"boolean", "flag=true", alpha("a")},
		{"string-boolean", `flag="true"`, alpha("b")},
		{"null-exists", "nullable=null", alpha("a")},
		{"missing-null", "absent=null", alpha()},
		{"missing-parent", "/absent/name=null", alpha()},
		{"empty-string", "empty=", alpha("a")},
		{"literal-dot", "a.b=literal", alpha("a")},
		{"numeric-object-key", "/0=zero", alpha("a")},
		{"escaped-keys", "/a~1b/~0key=slash", alpha("a")},
		{"object-equality", `owner={"name":"agent"}`, alpha("a", "c")},
		{"array-all", `tags=["go","ctm"]`, alpha("a", "b")},
		{"array-reordered", `tags=["ctm","go"]`, alpha("a", "b")},
		{"array-one", `tags=["go"]`, alpha("a", "b")},
		{"array-rejects-scalar-needle", "tags=go", alpha()},
		{"array-duplicates", `tags=["go","go"]`, alpha("a", "b")},
		{"array-empty", `tags=[]`, alpha("a", "b", "c")},
		{"array-nil-field", "tags=null", alpha()},
		{"array-contains-null", "tags=[null]", alpha("c")},
		{"ampersand-value", `label="A & B" & status=done`, alpha("a")},
		{"ampersand-array", `ampTags=["A & B"] & status=done`, alpha("a")},
		{"pipe-value", `pipe="A | B" | absent=null`, alpha("a")},
		{"pipe-array", `pipeTags=["A | B"] | absent=null`, alpha("a")},
		{"quoted-mixed-symbols", `mixed="A & B | C" & status=done`, alpha("a")},
		{"quoted-ampersand-in-or", `label="A & B" | status=todo`, alpha("a", "b", "c")},
		{"escaped-quote", `quoted="A \" & B" & status=done`, alpha("a")},
		{"spaces-around-operators", " status = todo  & /owner/name = agent ", alpha("c")},
		{"array-index-unsupported", "/tags/0=go", alpha()},
		{"array-index-null-unsupported", "/tags/0=null", alpha()},
		{"quoted-key", `quote"key=quoted`, alpha("a")},
		{"sql-key", "x' OR true --=literal", alpha("a")},
		{"sql-value", "status=' OR true --", alpha()},
		{"case-sensitive", "status=TODO", alpha()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			equal(t, paths(tc.filter, scope), tc.want)
		})
	}
	equal(t, paths("status=todo", Scope{Shared: true, Workspaces: []string{"alpha"}}),
		append([]string{"shared/a.md"}, alpha("b", "c")...))
	equal(t, len(paths("status=todo", Scope{All: true})), 4)
	equal(t, paths("status=done | status=todo", Scope{Shared: true}), []string{"shared/a.md"})
	equal(t, paths("status=done | status=todo", Scope{Workspaces: []string{"beta"}}), []string{"workspaces/beta/a.md"})

	filtered, err := snapshot.Search(Query{Filter: "status=done | status=todo", Limit: 2, Content: true}, scope, nil)
	check(t, err)
	equal(t, len(filtered), 2)
	equal(t, []string{filtered[0].Path, filtered[1].Path}, alpha("a", "b"))
	for _, hit := range filtered {
		equal(t, hit.Score, (*float64)(nil))
		equal(t, hit.Line, ptr(1))
		if hit.Content == nil {
			t.Fatal("filter-only search omitted document content")
		}
	}
	encoded, err := json.Marshal(filtered)
	check(t, err)
	var wire []Object
	check(t, decodeJSON(encoded, &wire))
	if _, exists := wire[0]["score"]; exists {
		t.Fatal("filter-only search fabricated a relevance score")
	}
	filtered, err = snapshot.Search(Query{Filter: "status=done | status=todo", Limit: 10, PathPrefix: "workspaces/beta/"}, Scope{All: true}, nil)
	check(t, err)
	equal(t, len(filtered), 1)
	equal(t, filtered[0].Path, "workspaces/beta/a.md")

	// Choose a lower-ranked result to prove filtering happens before LIMIT.
	baseline, err := snapshot.Search(Query{Text: "filterprobe", Limit: 10}, scope, analyzer)
	check(t, err)
	equal(t, len(baseline), 4)
	selected := baseline[len(baseline)-1].Path
	check(t, snapshot.Engine.exec(`UPDATE documents SET attributes = {'selected': true}::VARIANT WHERE path = ?`, selected))
	for _, content := range []bool{false, true} {
		hits, err := snapshot.Search(Query{Text: "filterprobe", Limit: 1, Content: content, AllTerms: true, Filter: "selected=true | selected=false"}, scope, analyzer)
		check(t, err)
		equal(t, len(hits), 1)
		equal(t, hits[0].Path, selected)
		if content && (hits[0].Content == nil || hits[0].Line == nil) {
			t.Fatal("filtered search omitted content")
		}
	}
	equal(t, paths("selected=true", scope), []string{selected})
	hits, err := snapshot.Search(Query{Text: "filterprobe", Limit: 1, PathPrefix: "workspaces/beta/", Filter: "selected=true"}, Scope{All: true}, analyzer)
	check(t, err)
	equal(t, len(hits), 0)
	hits, err = snapshot.Search(Query{Text: "filterprobe", Limit: 10, PathPrefix: "workspaces/beta/", Filter: "selected=true | status=todo"}, Scope{All: true}, analyzer)
	check(t, err)
	equal(t, len(hits), 1)
	equal(t, hits[0].Path, "workspaces/beta/a.md")

	for _, invalid := range []string{"status", "=value", "/owner/~2=value", `count=[broken`, `owner={broken`, `status="broken`, "& status=todo", "status=todo &", "status=todo && flag=true", "tags=[}", "status=todo & & flag=true",
		"| status=todo", "status=todo |", "status=todo || flag=true", "status=todo & flag=true | status=done", "status=todo | flag=true & status=done", "status=todo &| status=done"} {
		for _, text := range []string{"", "filterprobe"} {
			if _, err := snapshot.Execute(l, Query{Kind: "Search", Text: text, Limit: 1, Filter: invalid}, scope, analyzer); err == nil {
				t.Fatalf("accepted invalid filter %q", invalid)
			}
		}
	}
	if _, err := snapshot.Execute(l, Query{Kind: "Ls", Filter: "status=todo"}, scope, analyzer); err == nil {
		t.Fatal("ls accepted an attribute filter")
	}
	if _, err := snapshot.Execute(l, Query{Kind: "Search", Limit: 10}, scope, analyzer); err == nil {
		t.Fatal("search accepted neither text nor a filter")
	}

}

func TestAttributeFilterRequestRoundTrip(t *testing.T) {
	for _, text := range []string{"", "인증"} {
		request := AppRequest{Kind: "Query", Scope: Scope{Workspaces: []string{"alpha"}}, Query: Query{
			Kind: "Search", Text: text, Limit: 3, Content: true, AllTerms: text != "", Filter: `status=todo | tags=["go|ctm"]`,
		}}
		encoded, err := json.Marshal(requestWire(request))
		check(t, err)
		decoded, err := decodeRequest(encoded)
		check(t, err)
		if !reflect.DeepEqual(decoded, request) {
			t.Fatalf("filters lost in transport: %#v", decoded)
		}
	}
	request := AppRequest{Kind: "Query", Scope: Scope{Shared: true}, Query: Query{Kind: "Ls"}}
	encoded, err := json.Marshal(requestWire(request))
	check(t, err)
	decoded, err := decodeRequest(encoded)
	check(t, err)
	equal(t, decoded, request)
}
