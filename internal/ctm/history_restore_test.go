package ctm

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRestorePreservesUnrecordedContentsAndOnlyChangesOneFile(t *testing.T) {
	l := testLayout(t)
	name := "workspaces/alpha/복원.md"
	writeTest(t, l, name, "# First\n")
	writeTest(t, l, "shared/other.md", "# Other\n")
	h := historyTest(t, l)
	_, e := h.Record()
	check(t, e)
	page, e := h.List(name, 20, 0)
	check(t, e)
	first := page.Items[0].Revision
	writeTest(t, l, name, "# Not yet recorded\n")
	writeTest(t, l, "shared/other.md", "# Unrelated pending edit\n")
	result, e := h.Restore(name, first)
	check(t, e)
	equal(t, result.Changed, true)
	equal(t, result.Warning, (*string)(nil))
	current, e := os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(name)))
	check(t, e)
	equal(t, string(current), "# First\n")
	backup, e := h.Read(name, result.BeforeRevision)
	check(t, e)
	equal(t, backup.Content, "# Not yet recorded\n")
	preserved, e := os.ReadFile(filepath.Join(l.Home, "shared/other.md"))
	check(t, e)
	equal(t, string(preserved), "# Unrelated pending edit\n")
	otherHistory, e := h.List("shared/other.md", 20, 0)
	check(t, e)
	equal(t, len(otherHistory.Items), 1)
	equal(t, otherHistory.Pending, true)
	// The backup is an ordinary selectable record and can itself be restored.
	_, e = h.Restore(name, result.BeforeRevision)
	check(t, e)
	current, e = os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(name)))
	check(t, e)
	equal(t, string(current), backup.Content)
	again, e := h.Restore(name, result.BeforeRevision)
	check(t, e)
	equal(t, again.Changed, false)
}
func TestRestoreDeletedFileLatestContentsAndBackupFailure(t *testing.T) {
	l := testLayout(t)
	name := "shared/복원.md"
	writeTest(t, l, name, "# Original\n")
	h := historyTest(t, l)
	_, e := h.Record()
	check(t, e)
	page, e := h.List(name, 20, 0)
	check(t, e)
	first := page.Items[0].Revision
	writeTest(t, l, name, "# External edit\n")
	restored, e := h.Restore(name, first)
	check(t, e)
	latestBackup, e := h.Read(name, restored.BeforeRevision)
	check(t, e)
	equal(t, latestBackup.Content, "# External edit\n")
	writeTest(t, l, name, "# Preserve me\n")
	check(t, os.WriteFile(filepath.Join(h.dir, "index.lock"), []byte("test lock"), 0600))
	_, e = h.Restore(name, first)
	if e == nil {
		t.Fatal("restored without preserving current content")
	}
	current, e := os.ReadFile(filepath.Join(l.Home, name))
	check(t, e)
	equal(t, string(current), "# Preserve me\n")
	check(t, os.Remove(filepath.Join(h.dir, "index.lock")))
	check(t, os.Remove(filepath.Join(l.Home, name)))
	_, e = h.Record()
	check(t, e)
	page, e = h.List(name, 20, 0)
	check(t, e)
	_, e = h.Restore(name, page.Items[0].Revision)
	if e == nil {
		t.Fatal("restored an absent document version")
	}
	_, e = h.Restore(name, first)
	check(t, e)
	current, e = os.ReadFile(filepath.Join(l.Home, name))
	check(t, e)
	equal(t, string(current), "# Original\n")
	for _, path := range []string{"../outside.md", "shared/.hidden.md", "system/private.md"} {
		_, e = h.Restore(path, first)
		if !errors.Is(e, ErrInvalidPath) {
			t.Fatalf("%s: %v", path, e)
		}
	}
	outside := t.TempDir()
	check(t, os.WriteFile(filepath.Join(outside, "secret.md"), []byte("secret"), 0600))
	check(t, os.Symlink(outside, filepath.Join(l.Home, "shared/link")))
	_, e = h.Restore("shared/link/secret.md", first)
	equal(t, e, ErrInvalidPath)
}
func TestRestoreHTTPUsesPostAndPreservesLatestContents(t *testing.T) {
	l := testLayout(t)
	name := "shared/note.md"
	writeTest(t, l, name, "# Original\n")
	m := openTest(t, l)
	page, e := m.history.List(name, 20, 0)
	check(t, e)
	first := page.Items[0].Revision
	writeTest(t, l, name, "# Changed\n")
	app := &WebApplication{Layout: l, Memory: m, Instance: "test"}
	call := func(method string, request HistoryRequest) *httptest.ResponseRecorder {
		body, e := json.Marshal(request)
		check(t, e)
		out := httptest.NewRecorder()
		app.ServeHTTP(out, httptest.NewRequest(method, "/api/viewer/history-restore", strings.NewReader(string(body))))
		return out
	}
	equal(t, call("GET", HistoryRequest{}).Code, 404)
	result := call("POST", HistoryRequest{Path: name, Revision: first})
	equal(t, result.Code, 200)
	read := execute(t, m, Query{Kind: "Read", Target: name}, "all").(Object)
	equal(t, read["content"], "# Original\n")
	var restored HistoryRestore
	check(t, json.Unmarshal(result.Body.Bytes(), &restored))
	backup, e := m.history.Read(name, restored.BeforeRevision)
	check(t, e)
	equal(t, backup.Content, "# Changed\n")
}
func TestRestoreReportsRefreshFailureAfterApplyingTheFile(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/note.md", "# Original\n")
	m := openTest(t, l)
	page, e := m.history.List("shared/note.md", 20, 0)
	check(t, e)
	writeTest(t, l, "shared/note.md", "# Current\n")
	check(t, os.WriteFile(filepath.Join(l.Home, "shared/invalid.md"), []byte{0xff}, 0644))
	value, e := m.History(HistoryRequest{Operation: "restore", Path: "shared/note.md", Revision: page.Items[0].Revision})
	check(t, e)
	result := value.(HistoryRestore)
	if result.Warning == nil || !result.Changed {
		t.Fatal(result)
	}
	content, e := os.ReadFile(filepath.Join(l.Home, "shared/note.md"))
	check(t, e)
	equal(t, string(content), "# Original\n")
	backup, e := m.history.Read("shared/note.md", result.BeforeRevision)
	check(t, e)
	equal(t, backup.Content, "# Current\n")
}
