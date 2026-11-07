package ctm

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func handoffData(t *testing.T, title, next string) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(Object{
		"title":      title,
		"request":    "Implement the approved parser only; deployment awaits approval.",
		"current":    "On feature/parser; parser.go has outstanding changes.",
		"decisions":  []string{"Keep Markdown as the source of truth."},
		"blockers":   []string{"Deployment approval is pending."},
		"remaining":  []string{"Review the integration diff."},
		"next":       next,
		"references": []string{"[Decision](../decision.md)"},
	})
	check(t, err)
	return data
}

func handoffRead(t *testing.T, m *MemoryService, path string) Object {
	t.Helper()
	return execute(t, m, Query{Kind: "Read", Target: path}, "alpha").(Object)
}

func TestHandoffSaveRefreshesReadableRecordAndLinks(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
	writeTest(t, l, "workspaces/alpha/decision.md", "# Decision\nApproved scope.\n")
	m := openTest(t, l)
	result, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: handoffData(t, "Parser: approved scope", "Review parser.go before changing integration.")})
	check(t, err)
	equal(t, result.Status, "active")
	if !strings.HasPrefix(result.Path, "workspaces/alpha/handoffs/h-") || !strings.HasSuffix(result.Path, ".md") {
		t.Fatalf("unexpected generated document path: %s", result.Path)
	}
	doc := handoffRead(t, m, result.Path)
	metadata := doc["metadata"].(Object)
	equal(t, metadata["kind"], "handoff")
	equal(t, metadata["title"], result.Title)
	equal(t, metadata["status"], "active")
	for _, field := range []string{"id", "priority", "execution", "task_id", "data"} {
		if _, exists := metadata[field]; exists {
			t.Fatalf("handoff leaked %s metadata", field)
		}
	}
	content := doc["content"].(string)
	for _, text := range []string{"Implement the approved parser only; deployment awaits approval.", "On feature/parser; parser.go has outstanding changes.", "Keep Markdown as the source of truth.", "Deployment approval is pending.", "Review the integration diff.", result.Next, "[Decision](../decision.md)"} {
		if !strings.Contains(content, text) {
			t.Fatalf("saved record omitted %q", text)
		}
	}
	context := handoffRead(t, m, "workspaces/alpha/context.md")
	if !strings.HasPrefix(context["content"].(string), contextTemplate) {
		t.Fatal("save replaced the default entry guidance")
	}
	links := execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)
	equal(t, len(links), 1)
	equal(t, links[0].Resolution.Status, "resolved")
	equal(t, *links[0].Resolution.Path, result.Path)
	references := doc["links"].([]Edge)
	equal(t, len(references), 1)
	equal(t, *references[0].Resolution.Path, "workspaces/alpha/decision.md")
}

func TestHandoffMultipleRecordsSelectiveUpdateAndClosePreserveSource(t *testing.T) {
	l := testLayout(t)
	original := strings.ReplaceAll(contextTemplate, "\n", "\r\n") +
		"Personal note: keep  two spaces.\r\n\r\n" +
		"## 이어갈 일\r\n\r\n- [Unrelated decision](decision.md) — leave this alone\r\n\r\n" +
		"## Notes\r\n\r\nUnterminated final line"
	writeTest(t, l, "workspaces/alpha/context.md", original)
	writeTest(t, l, "workspaces/alpha/decision.md", "# Decision\n")
	task := taskSource("existing", "doing", "high", "manual")
	writeTest(t, l, "workspaces/alpha/tasks/existing.md", task)
	m := openTest(t, l)
	first, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: handoffData(t, "First handoff", "Inspect first change.")})
	check(t, err)
	second, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: handoffData(t, "Second handoff", "Inspect second change.")})
	check(t, err)
	secondContent := handoffRead(t, m, second.Path)["content"].(string)
	before := handoffRead(t, m, "context.md")["content"].(string)
	// An external edit after the last snapshot must survive the next save.
	latest := strings.Replace(before, "Personal note:", "Latest personal note:", 1)
	writeTest(t, l, "workspaces/alpha/context.md", latest)
	updated, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: first.Path, Data: handoffData(t, "First handoff revised", "Review the revised diff.")})
	check(t, err)
	equal(t, updated.Path, first.Path)
	equal(t, handoffRead(t, m, second.Path)["content"], secondContent)
	context := handoffRead(t, m, "context.md")["content"].(string)
	if !strings.Contains(context, "Latest personal note: keep  two spaces.\r\n") || strings.Contains(context, "Inspect first change") {
		t.Fatal("update lost latest context or retained the stale summary")
	}
	if strings.Count(context, "](./handoffs/"+filepath.Base(first.Path)+")") != 1 {
		t.Fatal("update duplicated its active link")
	}
	firstBody := handoffRead(t, m, first.Path)["content"].(string)
	closed, err := m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: first.Path})
	check(t, err)
	equal(t, closed.Status, "closed")
	equal(t, closed.Next, updated.Next)
	closedDoc := handoffRead(t, m, first.Path)
	equal(t, closedDoc["metadata"].(Object)["status"], "closed")
	closedContent := closedDoc["content"].(string)
	equal(t, closedContent[frontmatterEnd(closedContent):], firstBody[frontmatterEnd(firstBody):])
	equal(t, handoffRead(t, m, second.Path)["content"], secondContent)
	context = handoffRead(t, m, "context.md")["content"].(string)
	for _, preserved := range []string{"- [Unrelated decision](decision.md) — leave this alone\r\n", "## Notes\r\n\r\nUnterminated final line", "Latest personal note: keep  two spaces.\r\n"} {
		if !strings.Contains(context, preserved) {
			t.Fatalf("lifecycle changed unrelated context bytes: %q", preserved)
		}
	}
	if strings.Contains(context, "](./handoffs/"+filepath.Base(first.Path)+")") || !strings.Contains(context, "](./handoffs/"+filepath.Base(second.Path)+")") {
		t.Fatal("close removed the wrong active entry")
	}
	equal(t, handoffRead(t, m, "workspaces/alpha/tasks/existing.md")["content"], task)
	_, err = m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: first.Path})
	check(t, err)
	equal(t, handoffRead(t, m, "context.md")["content"], context)
	equal(t, handoffRead(t, m, first.Path)["content"], closedContent)
	_, err = m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: first.Path, Data: handoffData(t, "Reopen attempt", "Do not reopen.")})
	if err == nil {
		t.Fatal("save silently reopened a closed record")
	}
	equal(t, handoffRead(t, m, first.Path)["content"], closedContent)
	equal(t, handoffRead(t, m, "context.md")["content"], context)
}

func TestHandoffInvalidInputAndMissingDocumentsDoNotMutate(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate+"Untouched notes.\n")
	writeTest(t, l, "workspaces/beta/context.md", contextTemplate+"Beta stays unchanged.\n")
	m := openTest(t, l)
	valid := handoffData(t, "Existing record", "Inspect existing work.")
	saved, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: valid})
	check(t, err)
	beforeContext := handoffRead(t, m, "context.md")["content"]
	beforeRecord := handoffRead(t, m, saved.Path)["content"]
	beforeDocuments := execute(t, m, Query{Kind: "List"}, "all")
	var fields map[string]json.RawMessage
	check(t, json.Unmarshal(valid, &fields))
	var cases []struct {
		name string
		data json.RawMessage
	}
	for _, field := range []string{"title", "request", "current", "decisions", "blockers", "remaining", "next", "references"} {
		for _, mode := range []string{"missing", "null", "wrong-type"} {
			changed := map[string]json.RawMessage{}
			for key, value := range fields {
				changed[key] = value
			}
			switch mode {
			case "missing":
				delete(changed, field)
			case "null":
				changed[field] = json.RawMessage("null")
			case "wrong-type":
				changed[field] = json.RawMessage("42")
			}
			raw, err := json.Marshal(changed)
			check(t, err)
			cases = append(cases, struct {
				name string
				data json.RawMessage
			}{field + "-" + mode, raw})
		}
	}
	for _, patch := range []struct{ name, field, value string }{
		{"blank-title", "title", `"  "`}, {"blank-request", "request", `" \n "`},
		{"blank-current", "current", `""`}, {"blank-next", "next", `"\t"`},
		{"multiline-title", "title", `"One\nTwo"`},
		{"long-title", "title", `"` + strings.Repeat("가", 201) + `"`},
		{"blank-decision", "decisions", `[" "]`}, {"null-blocker", "blockers", `[null]`},
		{"blank-remaining", "remaining", `[""]`}, {"blank-reference", "references", `["\n"]`},
		{"removed-verification", "verification", `[]`},
	} {
		changed := map[string]json.RawMessage{}
		for key, value := range fields {
			changed[key] = value
		}
		changed[patch.field] = json.RawMessage(patch.value)
		raw, err := json.Marshal(changed)
		check(t, err)
		cases = append(cases, struct {
			name string
			data json.RawMessage
		}{patch.name, raw})
	}
	cases = append(cases,
		struct {
			name string
			data json.RawMessage
		}{"unknown-field", append(append(json.RawMessage{}, valid[:len(valid)-1]...), []byte(`,"unknown":true}`)...)},
		struct {
			name string
			data json.RawMessage
		}{"duplicate-field", append(append(json.RawMessage{}, valid[:len(valid)-1]...), []byte(`,"title":"other"}`)...)},
		struct {
			name string
			data json.RawMessage
		}{"trailing-object", append(append(json.RawMessage{}, valid...), []byte(` {}`)...)},
		struct {
			name string
			data json.RawMessage
		}{"array", json.RawMessage(`[]`)},
		struct {
			name string
			data json.RawMessage
		}{"malformed", json.RawMessage(`{"title":`)},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			for _, target := range []string{"", saved.Path} {
				if _, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: target, Data: tc.data}); err == nil {
					t.Fatal("invalid structured input was accepted")
				}
			}
			equal(t, handoffRead(t, m, "context.md")["content"], beforeContext)
			equal(t, handoffRead(t, m, saved.Path)["content"], beforeRecord)
			equal(t, execute(t, m, Query{Kind: "List"}, "all"), beforeDocuments)
		})
	}
	for _, request := range []HandoffRequest{
		{Workspace: "alpha", Target: "missing.md", Data: valid},
		{Workspace: "beta", Target: saved.Path, Data: valid},
		{Workspace: "alpha", Target: "../escape", Data: valid},
		{Workspace: "alpha,beta", Data: valid},
		{Workspace: "shared", Data: valid},
		{Workspace: "../escape", Data: valid},
	} {
		if _, err := m.SaveHandoff(request); err == nil {
			t.Fatalf("accepted invalid target: %+v", request)
		}
		request.Data = nil
		if _, err := m.CloseHandoff(request); err == nil {
			t.Fatalf("closed invalid target: %+v", request)
		}
	}
	_, err = m.Refresh()
	check(t, err)
	equal(t, handoffRead(t, m, "context.md")["content"], beforeContext)
	equal(t, handoffRead(t, m, saved.Path)["content"], beforeRecord)
	equal(t, len(execute(t, m, Query{Kind: "List"}, "all").([]*Document)), 3)
}

func TestHandoffEmptyArraysCreateWorkspaceContext(t *testing.T) {
	l := testLayout(t)
	m := openTest(t, l)
	var data Object
	check(t, json.Unmarshal(handoffData(t, "New workspace handoff", "Review the pending work."), &data))
	for _, field := range []string{"decisions", "blockers", "remaining", "references"} {
		data[field] = []any{}
	}
	raw, err := json.Marshal(data)
	check(t, err)
	result, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: raw})
	check(t, err)
	doc := handoffRead(t, m, result.Path)
	equal(t, doc["title"], data["title"])
	context := handoffRead(t, m, "context.md")
	if !strings.HasPrefix(context["content"].(string), contextTemplate) {
		t.Fatal("missing workspace did not receive the normal context entry")
	}
	links := execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)
	equal(t, len(links), 1)
	equal(t, *links[0].Resolution.Path, result.Path)
	closed, err := m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: result.Path})
	check(t, err)
	equal(t, closed.Status, "closed")
	equal(t, len(execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)), 0)
}

func TestHandoffConcurrentSavesPreserveEveryActiveLink(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate+"Keep this note.\n")
	m := openTest(t, l)
	const count = 4
	requests := make([]HandoffRequest, count)
	for i := range requests {
		requests[i] = HandoffRequest{Workspace: "alpha", Data: handoffData(t, fmt.Sprintf("Concurrent %d", i), fmt.Sprintf("Inspect change %d.", i))}
	}
	results := make([]HandoffResult, count)
	errors := make([]error, count)
	var group sync.WaitGroup
	for i := range requests {
		group.Add(1)
		go func(i int) {
			defer group.Done()
			results[i], errors[i] = m.SaveHandoff(requests[i])
		}(i)
	}
	group.Wait()
	links := execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)
	equal(t, len(links), count)
	paths := map[string]bool{}
	for _, link := range links {
		equal(t, link.Resolution.Status, "resolved")
		paths[*link.Resolution.Path] = true
	}
	for i, result := range results {
		check(t, errors[i])
		if !paths[result.Path] {
			t.Fatalf("concurrent save lost %s", result.Path)
		}
		equal(t, handoffRead(t, m, result.Path)["title"], result.Title)
	}
	if !strings.Contains(handoffRead(t, m, "context.md")["content"].(string), "Keep this note.\n") {
		t.Fatal("concurrent saves lost unrelated context")
	}
}

func TestHandoffConfinedPathsRejectSymlinksWithoutMutation(t *testing.T) {
	for _, target := range []string{"context.md", "handoffs"} {
		t.Run(target, func(t *testing.T) {
			l := testLayout(t)
			writeTest(t, l, "workspaces/alpha/note.md", "# Note\n")
			outside := t.TempDir()
			destination := outside
			if target == "context.md" {
				destination = filepath.Join(outside, "context.md")
				check(t, os.WriteFile(destination, []byte("Outside content.\n"), 0644))
			}
			check(t, os.Symlink(destination, filepath.Join(l.Home, "workspaces/alpha", target)))
			m := openTest(t, l)
			_, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: handoffData(t, "Confined", "Stay within the workspace.")})
			if err == nil {
				t.Fatal("save followed a symlink")
			}
			_, err = m.Refresh()
			check(t, err)
			equal(t, len(execute(t, m, Query{Kind: "List"}, "alpha").([]*Document)), 1)
			if target == "context.md" {
				outsideContent, err := os.ReadFile(destination)
				check(t, err)
				equal(t, string(outsideContent), "Outside content.\n")
			} else {
				entries, err := os.ReadDir(outside)
				check(t, err)
				equal(t, len(entries), 0)
			}
		})
	}
}

func TestHandoffRefreshFailureReportsPersistedDocuments(t *testing.T) {
	l := testLayout(t)
	m := openTest(t, l)
	// A newly discovered invalid document makes refresh fail after both writes.
	writeTest(t, l, "workspaces/alpha/invalid.md", string([]byte{0xff}))
	result, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Data: handoffData(t, "Persist before refresh", "Read the saved file directly.")})
	if err == nil || !strings.Contains(err.Error(), result.Path) || !strings.Contains(err.Error(), "workspaces/alpha/context.md") {
		t.Fatalf("refresh failure hid saved work: result=%+v error=%v", result, err)
	}
	source, readErr := os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(result.Path)))
	check(t, readErr)
	if !strings.Contains(string(source), "Read the saved file directly.") {
		t.Fatal("partial result did not retain the captured record")
	}
	context, readErr := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/context.md"))
	check(t, readErr)
	if !strings.Contains(string(context), "](./handoffs/"+filepath.Base(result.Path)+")") {
		t.Fatal("partial result incorrectly reported persisted context")
	}
}

func TestHandoffIndexMutationsMatchLeadingDocument(t *testing.T) {
	for _, operation := range []string{"update", "close"} {
		t.Run(operation, func(t *testing.T) {
			l := testLayout(t)
			const selected = "workspaces/alpha/handoffs/selected.md"
			const other = "workspaces/alpha/handoffs/other.md"
			source := "---\nkind: handoff\ntitle: Selected\nstatus: active\n---\n\n# Selected\n\n## 다음 행동\n\nOld selected summary.\n"
			otherSource := strings.ReplaceAll(source, "Selected", "Other")
			writeTest(t, l, selected, source)
			writeTest(t, l, other, otherSource)
			prefix := contextTemplate + "\n## 이어갈 일\n\n"
			otherEntry := "- [Other](./handoffs/other.md) — Compare with [Selected](./handoffs/selected.md).\n"
			selectedEntry := "* [Selected](./handoffs/selected.md) — Old selected summary.\n"
			writeTest(t, l, "workspaces/alpha/context.md", prefix+otherEntry+selectedEntry)
			m := openTest(t, l)
			request := HandoffRequest{Workspace: "alpha", Target: selected}
			if operation == "update" {
				request.Data = handoffData(t, "Selected revised", "Review the selected revision.")
				_, err := m.SaveHandoff(request)
				check(t, err)
				context := handoffRead(t, m, "context.md")["content"].(string)
				if !strings.Contains(context, otherEntry) || strings.Contains(context, "Old selected summary.") ||
					strings.Count(context, "](./handoffs/selected.md)") != 2 {
					t.Fatal("update changed a secondary-link entry or failed to replace the selected list entry")
				}
			} else {
				_, err := m.CloseHandoff(request)
				check(t, err)
				equal(t, handoffRead(t, m, "context.md")["content"], prefix+otherEntry)
			}
			equal(t, handoffRead(t, m, other)["content"], otherSource)
		})
	}
}

func TestHandoffDocumentSelectionMatchesPublicResolve(t *testing.T) {
	const path = "workspaces/alpha/records/selected.md"
	for _, tc := range []struct {
		name, target string
		from         *string
	}{
		{"canonical", path, nil},
		{"explicit-root", "/" + path, nil},
		{"filename", "selected.md", nil},
		{"filename-without-extension", "selected", nil},
		{"alias", "Resume parser", nil},
		{"relative", "./records/selected.md", ptr("workspaces/alpha/context.md")},
		{"relative-from-alias", "./records/selected.md", ptr("Workspace entry")},
		{"section", path + "#다음-행동", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := testLayout(t)
			source := "---\nkind: handoff\ntitle: Original\nstatus: active\naliases: [Resume parser]\nid: ordinary-user-metadata\ncustom:\n  keep: true\n---\n\n# Original\n\n## 다음 행동\n\nOriginal next action.\n"
			writeTest(t, l, path, source)
			writeTest(t, l, "workspaces/alpha/context.md", "---\naliases: [Workspace entry]\n---\n\n"+contextTemplate)
			m := openTest(t, l)
			if tc.name == "relative" {
				// The normal query layer also accepts an absolute --from source.
				tc.from = ptr(filepath.Join(l.Home, "workspaces/alpha/context.md"))
			}
			resolved := execute(t, m, Query{Kind: "Resolve", Target: tc.target, From: tc.from}, "alpha").(Resolution)
			equal(t, resolved.Status, "resolved")
			equal(t, *resolved.Path, path)
			updated, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: tc.target, From: tc.from, Data: handoffData(t, "Updated", "Inspect latest change.")})
			check(t, err)
			equal(t, updated.Path, *resolved.Path)
			doc := handoffRead(t, m, path)
			metadata := doc["metadata"].(Object)
			equal(t, metadata["aliases"], []any{"Resume parser"})
			equal(t, metadata["id"], "ordinary-user-metadata")
			equal(t, metadata["custom"], Object{"keep": true})
			links := execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)
			equal(t, len(links), 1)
			equal(t, links[0].Resolution.Status, "resolved")
			equal(t, *links[0].Resolution.Path, path)
			beforeClose := doc["content"].(string)
			// Alias selection must remain available after the update.
			alias := execute(t, m, Query{Kind: "Resolve", Target: "Resume parser"}, "alpha").(Resolution)
			equal(t, alias.Status, "resolved")
			equal(t, *alias.Path, path)
			closed, err := m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: tc.target, From: tc.from})
			check(t, err)
			equal(t, closed.Path, path)
			equal(t, closed.Next, updated.Next)
			afterClose := handoffRead(t, m, path)
			equal(t, afterClose["content"].(string)[frontmatterEnd(afterClose["content"].(string)):], beforeClose[frontmatterEnd(beforeClose):])
			equal(t, afterClose["metadata"].(Object)["aliases"], []any{"Resume parser"})
			equal(t, afterClose["metadata"].(Object)["custom"], Object{"keep": true})
			equal(t, len(execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)), 0)
			// User metadata called id has no document-selection meaning.
			identity := execute(t, m, Query{Kind: "Resolve", Target: "ordinary-user-metadata"}, "alpha").(Resolution)
			equal(t, identity.Status, "missing")
		})
	}
}

func TestHandoffDocumentResolutionFailuresNeverMutate(t *testing.T) {
	for _, tc := range []struct {
		name, target string
		from         *string
	}{
		{"missing", "missing.md", nil},
		{"ambiguous-filename", "duplicate.md", nil},
		{"ambiguous-alias", "Duplicate alias", nil},
		{"wrong-workspace", "workspaces/beta/record.md", nil},
		{"shared", "shared/record.md", nil},
		{"unrelated", "workspaces/alpha/unrelated.md", nil},
		{"invalid-status", "workspaces/alpha/invalid-status.md", nil},
		{"invalid-title", "workspaces/alpha/invalid-title.md", nil},
		{"missing-from", "./record.md", ptr("missing.md")},
		{"wrong-workspace-from", "./record.md", ptr("workspaces/beta/context.md")},
		{"no-implicit-context-base", "handoffs/record.md", nil},
		{"missing-fragment", "workspaces/alpha/handoffs/record.md#missing", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := testLayout(t)
			handoff := "---\nkind: handoff\ntitle: Keep\nstatus: active\n---\n\n# Keep\n\n## 다음 행동\n\nKeep this action.\n"
			sources := map[string]string{
				"workspaces/alpha/context.md":         contextTemplate + "\n## 이어갈 일\n\n- [Keep](./handoffs/record.md) — Keep this action.\n",
				"workspaces/alpha/handoffs/record.md": handoff,
				"workspaces/alpha/one/duplicate.md":   strings.Replace(handoff, "status: active", "status: active\naliases: [Duplicate alias]", 1),
				"workspaces/alpha/two/duplicate.md":   strings.Replace(handoff, "status: active", "status: active\naliases: [Duplicate alias]", 1),
				"workspaces/beta/record.md":           handoff,
				"workspaces/beta/context.md":          contextTemplate,
				"shared/record.md":                    handoff,
				"workspaces/alpha/unrelated.md":       "# Ordinary user document\n",
				"workspaces/alpha/invalid-status.md":  strings.Replace(handoff, "status: active", "status: pending", 1),
				"workspaces/alpha/invalid-title.md":   strings.Replace(handoff, "title: Keep", "title: ' '", 1),
			}
			for path, source := range sources {
				writeTest(t, l, path, source)
			}
			m := openTest(t, l)
			resolved, resolutionErr := m.Execute(Query{Kind: "Resolve", Target: tc.target, From: tc.from}, Scope{Workspaces: []string{"alpha"}})
			if resolutionErr == nil {
				resolutionErr = requireResolved(resolved.(Resolution))
			}
			request := HandoffRequest{Workspace: "alpha", Target: tc.target, From: tc.from, Data: handoffData(t, "Must not save", "Must not change.")}
			_, saveErr := m.SaveHandoff(request)
			if saveErr == nil {
				t.Fatal("invalid selection was saved")
			}
			if resolutionErr != nil {
				equal(t, saveErr.Error(), resolutionErr.Error())
			}
			request.Data = nil
			_, closeErr := m.CloseHandoff(request)
			if closeErr == nil {
				t.Fatal("invalid selection was closed")
			}
			if resolutionErr != nil {
				equal(t, closeErr.Error(), resolutionErr.Error())
			}
			for path, source := range sources {
				actual, err := os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(path)))
				check(t, err)
				equal(t, string(actual), source)
			}
		})
	}
}

func TestHandoffMovedDocumentIndexUsesResolvedLinks(t *testing.T) {
	const moved = "workspaces/alpha/archive/renamed.md"
	for _, link := range []string{
		"[Old title](./archive/renamed.md)",
		"[[Resume moved|Old title]]",
	} {
		t.Run(link, func(t *testing.T) {
			l := testLayout(t)
			original := "workspaces/alpha/handoffs/old.md"
			source := "---\nkind: handoff\ntitle: Original\nstatus: active\naliases: [Resume moved]\n---\n\n# Original\n\n## 다음 행동\n\nOld next.\n"
			writeTest(t, l, original, source)
			other := "workspaces/alpha/handoffs/other.md"
			writeTest(t, l, other, strings.Replace(source, "Resume moved", "Other record", 1))
			writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
			m := openTest(t, l)
			check(t, os.MkdirAll(filepath.Join(l.Home, "workspaces/alpha/archive"), 0755))
			check(t, os.Rename(filepath.Join(l.Home, filepath.FromSlash(original)), filepath.Join(l.Home, filepath.FromSlash(moved))))
			prefix := contextTemplate + "\n## 이어갈 일\n\n"
			otherEntry := "- [Other](./handoffs/other.md) — Keep other summary.\n"
			// The latest index is not part of the current snapshot yet.
			writeTest(t, l, "workspaces/alpha/context.md", prefix+"- "+link+" — Old next.\n"+otherEntry)
			_, err := m.Refresh()
			check(t, err)
			resolved := execute(t, m, Query{Kind: "Resolve", Target: "Resume moved"}, "alpha").(Resolution)
			equal(t, *resolved.Path, moved)
			// A post-refresh edit must be used by the index mutation.
			tail := "\n## Personal\n\nLatest local note without newline"
			writeTest(t, l, "workspaces/alpha/context.md", prefix+"- "+link+" — Old next.\n"+otherEntry+tail)
			updated, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: "Resume moved", Data: handoffData(t, "Moved and updated", "Review moved source.")})
			check(t, err)
			equal(t, updated.Path, moved)
			context := handoffRead(t, m, "context.md")["content"].(string)
			if !strings.Contains(context, otherEntry) || !strings.HasSuffix(context, tail) || strings.Contains(context, "Old next.") {
				t.Fatal("update lost latest source, another entry, or retained the selected stale entry")
			}
			links := execute(t, m, Query{Kind: "Links", Target: "context.md"}, "alpha").([]Edge)
			equal(t, len(links), 2)
			for _, edge := range links {
				equal(t, edge.Resolution.Status, "resolved")
			}
			_, err = m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: "./archive/renamed.md", From: ptr("context.md")})
			check(t, err)
			equal(t, handoffRead(t, m, "context.md")["content"], prefix+otherEntry+tail)
			equal(t, handoffRead(t, m, other)["content"], strings.Replace(source, "Resume moved", "Other record", 1))
		})
	}
}

func TestHandoffMutationReadsLatestMetadataAndRejectsReplacedSource(t *testing.T) {
	for _, replacement := range []string{
		"---\nkind: handoff\ntitle: Latest\nstatus: active\naliases: [Latest alias]\ncustom: latest\n---\n\n# Latest\n",
		"# Replaced with an unrelated document\n",
	} {
		t.Run(replacement, func(t *testing.T) {
			l := testLayout(t)
			const path = "workspaces/alpha/record.md"
			writeTest(t, l, path, "---\nkind: handoff\ntitle: Old\nstatus: active\n---\n\n# Old\n")
			writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
			m := openTest(t, l)
			writeTest(t, l, path, replacement)
			result, err := m.SaveHandoff(HandoffRequest{Workspace: "alpha", Target: "record.md", Data: handoffData(t, "Updated", "Read latest metadata.")})
			if strings.HasPrefix(replacement, "#") {
				if err == nil {
					t.Fatal("overwrote latest unrelated source")
				}
				actual, err := os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(path)))
				check(t, err)
				equal(t, string(actual), replacement)
				return
			}
			check(t, err)
			equal(t, result.Path, path)
			metadata := handoffRead(t, m, path)["metadata"].(Object)
			equal(t, metadata["aliases"], []any{"Latest alias"})
			equal(t, metadata["custom"], "latest")
			_, err = m.CloseHandoff(HandoffRequest{Workspace: "alpha", Target: "Latest alias"})
			check(t, err)
		})
	}
}

func TestHandoffFromRequiresDocumentWithoutMutation(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
	m := openTest(t, l)
	request := HandoffRequest{Workspace: "alpha", From: ptr("context.md"), Data: handoffData(t, "Must not create", "Select a document.")}
	if _, err := m.SaveHandoff(request); err == nil {
		t.Fatal("save ignored --from without a selected document")
	}
	request.Data = nil
	if _, err := m.CloseHandoff(request); err == nil {
		t.Fatal("close ignored --from without a selected document")
	}
	actual, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/context.md"))
	check(t, err)
	equal(t, string(actual), contextTemplate)
	_, err = m.Refresh()
	check(t, err)
	equal(t, len(execute(t, m, Query{Kind: "List"}, "alpha").([]*Document)), 1)
}

func TestHandoffSelectedSourceSymlinkCannotEscapeWorkspace(t *testing.T) {
	for _, close := range []bool{false, true} {
		t.Run(fmt.Sprint(close), func(t *testing.T) {
			l := testLayout(t)
			const path = "workspaces/alpha/record.md"
			source := "---\nkind: handoff\ntitle: Original\nstatus: active\n---\n\n# Original\n"
			writeTest(t, l, path, source)
			writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
			m := openTest(t, l)
			outside := filepath.Join(t.TempDir(), "outside.md")
			check(t, os.WriteFile(outside, []byte(source), 0644))
			selected := filepath.Join(l.Home, filepath.FromSlash(path))
			check(t, os.Remove(selected))
			check(t, os.Symlink(outside, selected))
			request := HandoffRequest{Workspace: "alpha", Target: path}
			var err error
			if close {
				_, err = m.CloseHandoff(request)
			} else {
				request.Data = handoffData(t, "Must not save", "Do not follow links.")
				_, err = m.SaveHandoff(request)
			}
			if err == nil {
				t.Fatal("mutation followed a replaced source symlink")
			}
			actual, err := os.ReadFile(outside)
			check(t, err)
			equal(t, string(actual), source)
			context, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/context.md"))
			check(t, err)
			equal(t, string(context), contextTemplate)
		})
	}
}
