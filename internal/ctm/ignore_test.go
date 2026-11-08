package ctm

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestIgnoreRulesAcrossRuntime(t *testing.T) {
	l := testLayout(t)
	const note = "workspaces/alpha/Quick Note.md"
	const original = "# alphaquicksentinel\n"
	const updated = "# updatedquicksentinel\n"
	const global = "**/scratch/\n*.draft.md\n"
	const local = "/scratchpad.md\n/inbox/\n!keep.draft.md\n"
	const withNote = local + "/Quick Note.md\n"
	writeTest(t, l, ".gitignore", global)
	writeTest(t, l, "workspaces/alpha/.gitignore", local)
	writeTest(t, l, note, original)
	writeTest(t, l, "workspaces/alpha/inbox/note.md", "# alphainboxsentinel\n")
	writeTest(t, l, "workspaces/alpha/visible.md", "# Visible\n\n[[Quick Note]]\n[보관함](inbox/note.md)\n")
	writeTest(t, l, "workspaces/alpha/scratchpad.md", "# localgitignoresentinel\n")
	writeTest(t, l, "workspaces/alpha/keep.draft.md", "# keptdraftsentinel\n")
	writeTest(t, l, "workspaces/beta/Quick Note.md", "# betasentinel\n")
	writeTest(t, l, "workspaces/beta/skip.draft.md", "# globalgitignoresentinel\n")
	writeTest(t, l, "shared/nested/scratch/entry.md", "# scratchsentinel\n")
	m, err := OpenMemoryWithPolicy(l, RefreshPolicy{ScanInterval: time.Hour, RescanInterval: time.Hour})
	check(t, err)
	defer m.Close()
	app := &WebApplication{Memory: m}
	for _, token := range []string{"alphaquicksentinel", "alphainboxsentinel", "scratchsentinel", "globalgitignoresentinel", "localgitignoresentinel"} {
		equal(t, len(searchTest(t, m, token)), 1)
	}
	equal(t, len(execute(t, m, Query{Kind: "List"}, "all").([]*Document)), 8)
	for _, path := range []string{"workspaces/alpha/inbox/note.md", "workspaces/alpha/scratchpad.md", "workspaces/beta/skip.draft.md", "shared/nested/scratch/entry.md"} {
		page, err := m.history.List(path, 10, 0)
		check(t, err)
		equal(t, len(page.Items), 0)
		equal(t, page.Pending, false)
	}
	page, err := m.history.List("workspaces/alpha/keep.draft.md", 10, 0)
	check(t, err)
	equal(t, len(page.Items), 1)

	before := m.Status()
	initialHistory, err := m.history.head()
	check(t, err)
	rules, err := m.ignoreDocument("alpha")
	check(t, err)
	equal(t, rules.Text, local)
	post := func(text, version string) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(Object{"workspace": "alpha", "text": text, "version": version})
		check(t, err)
		recorder := httptest.NewRecorder()
		req := httptest.NewRequest("POST", "/api/viewer/ignore", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		app.ServeHTTP(recorder, req)
		return recorder
	}
	equal(t, post("\x00", rules.Version).Code, 400)
	equal(t, post(withNote, rules.Version).Code, 200)
	equal(t, post(local, rules.Version).Code, 409)
	text, _, err := readIgnoreFile(filepath.Join(l.Home, "workspaces", "alpha", ".gitignore"))
	check(t, err)
	equal(t, text, withNote)
	equal(t, m.Status().PID, before.PID)
	equal(t, m.Status().Generation, before.Generation)
	equal(t, len(searchTest(t, m, "alphaquicksentinel")), 1)
	links := execute(t, m, Query{Kind: "Links", Target: "visible"}, "alpha").([]Edge)
	equal(t, len(links), 2)
	for _, link := range links {
		equal(t, link.Resolution.Status, "resolved")
	}
	entries, err := m.files.List("workspaces/alpha")
	check(t, err)
	equal(t, len(entries), 5)

	writeTest(t, l, note, updated)
	changed, err := m.history.Record()
	check(t, err)
	equal(t, changed, false)
	page, err = m.history.List(note, 10, 0)
	check(t, err)
	equal(t, page.Pending, false)
	equal(t, len(page.Items), 1)
	content, err := m.history.Read(note, initialHistory)
	check(t, err)
	equal(t, content.Content, original)
	_, err = m.history.Restore(note, initialHistory)
	equal(t, errors.Is(err, ErrHistoryExcluded), true)

	_, err = m.history.Delete(note)
	check(t, err)
	page, err = m.history.List(note, 10, 0)
	check(t, err)
	equal(t, page.Deleted, true)
	equal(t, page.Pending, false)
	equal(t, len(page.Items), 1)
	writeTest(t, l, note, updated)
	writeTest(t, l, "workspaces/alpha/.gitignore", local)
	changed, err = m.history.Record()
	check(t, err)
	equal(t, changed, true)
	page, err = m.history.List(note, 10, 0)
	check(t, err)
	equal(t, len(page.Items), 2)

	head, err := m.history.head()
	check(t, err)
	_, err = m.DeleteEntry("workspaces/alpha/inbox")
	check(t, err)
	_, err = m.DeleteEntry("workspaces/beta/skip.draft.md")
	check(t, err)
	after, err := m.history.head()
	check(t, err)
	equal(t, after, head)
}
