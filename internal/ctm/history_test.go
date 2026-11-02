package ctm

import (
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func historyTest(t *testing.T, l Layout) *History {
	t.Helper()
	check(t, l.Ensure())
	h, e := OpenHistory(l)
	check(t, e)
	t.Cleanup(h.Close)
	return h
}
func TestHistoryRecordsRawDocumentsAndPersists(t *testing.T) {
	l := testLayout(t)
	name := "workspaces/alpha/설계 [초안]\n기록.md"
	writeTest(t, l, name, "# 첫 기록\r\n원문\r\n")
	writeTest(t, l, "shared/empty.md", "")
	writeTest(t, l, "shared/.hidden.md", "private")
	writeTest(t, l, "shared/.hidden/note.md", "private")
	writeTest(t, l, "shared/image.png", "attachment")
	writeTest(t, l, "system/private.md", "private")
	writeTest(t, l, "workspaces/invalid.name/note.md", "invalid workspace")
	writeTest(t, l, ".gitattributes", "* text eol=lf\n")
	outside := t.TempDir()
	check(t, os.WriteFile(filepath.Join(outside, "secret.md"), []byte("private"), 0644))
	check(t, os.Symlink(outside, filepath.Join(l.Home, "shared/outside")))
	h := historyTest(t, l)
	changed, e := h.Record()
	check(t, e)
	equal(t, changed, true)
	page, e := h.List(name, 20, 0)
	check(t, e)
	equal(t, len(page.Items), 1)
	equal(t, page.Items[0].Change, "A")
	equal(t, page.Pending, false)
	first := page.Items[0].Revision
	doc, e := h.Read(name, first[:10])
	check(t, e)
	equal(t, doc.Content, "# 첫 기록\r\n원문\r\n")
	diff, e := h.Diff(name, "", first)
	check(t, e)
	if !strings.Contains(diff.Diff, "+# 첫 기록") {
		t.Fatal(diff)
	}
	changed, e = h.Record()
	check(t, e)
	equal(t, changed, false)
	b, e := h.run(nil, "ls-tree", "-r", "--name-only", "-z", historyRef)
	check(t, e)
	if strings.Count(string(b), "\x00") != 2 {
		t.Fatalf("unexpected files: %q", b)
	}
	if _, e := os.Stat(filepath.Join(l.Home, ".git")); !os.IsNotExist(e) {
		t.Fatal("document root contains .git")
	}
	writeTest(t, l, name, "# 두 번째\n수정\n")
	page, e = h.List(name, 20, 0)
	check(t, e)
	equal(t, page.Pending, true)
	changed, e = h.Record()
	check(t, e)
	equal(t, changed, true)
	page, e = h.List(name, 1, 0)
	check(t, e)
	equal(t, page.Items[0].Change, "M")
	equal(t, *page.NextCursor, 1)
	second := page.Items[0].Revision
	older, e := h.List(name, 1, *page.NextCursor)
	check(t, e)
	equal(t, older.Items[0].Revision, first)
	diff, e = h.Diff(name, first, second)
	check(t, e)
	if !strings.Contains(diff.Diff, "-# 첫 기록") || !strings.Contains(diff.Diff, "+# 두 번째") {
		t.Fatal(diff)
	}
	check(t, os.Remove(filepath.Join(l.Home, filepath.FromSlash(name))))
	changed, e = h.Record()
	check(t, e)
	equal(t, changed, true)
	page, e = h.List(name, 20, 0)
	check(t, e)
	equal(t, page.Deleted, true)
	equal(t, page.Pending, false)
	equal(t, page.Items[0].Change, "D")
	doc, e = h.Read(name, page.Items[0].Revision)
	check(t, e)
	equal(t, doc.Exists, false)
	doc, e = h.Read(name, first)
	check(t, e)
	equal(t, doc.Exists, true)
	deleted, e := h.Deleted("workspaces/alpha", 20, 0)
	check(t, e)
	equal(t, deleted["items"].([]Object)[0]["path"], name)
	h.Close()
	reopened := historyTest(t, l)
	changed, e = reopened.Record()
	check(t, e)
	equal(t, changed, false)
	page, e = reopened.List(name, 20, 0)
	check(t, e)
	equal(t, len(page.Items), 3)
	// Recreating the path removes it from deleted-document browsing.
	writeTest(t, l, name, "# Restored\n")
	deleted, e = reopened.Deleted("", 20, 0)
	check(t, e)
	equal(t, len(deleted["items"].([]Object)), 0)
	for _, path := range []string{"../escape.md", "shared/../escape.md", "system/private.md", "shared/.hidden.md", "shared/outside/secret.md"} {
		_, e = reopened.List(path, 20, 0)
		if !errors.Is(e, ErrInvalidPath) {
			t.Fatalf("%q: %v", path, e)
		}
	}
	for _, rev := range []string{"HEAD", "--help", first + "~1", "../bad"} {
		if _, e = reopened.Read(name, rev); e == nil {
			t.Fatalf("accepted revision %q", rev)
		}
	}
	// Memory homes sharing one installation must never share document history.
	other := historyTest(t, testLayout(t))
	otherPage, e := other.List(name, 20, 0)
	check(t, e)
	equal(t, len(otherPage.Items), 0)
}
func TestHistoryPeriodicRecordingAndFailedScanRecovery(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/note.md", "# Original\n")
	m, e := openMemory(l, RefreshPolicy{time.Hour, 0, time.Hour}, 100*time.Millisecond)
	check(t, e)
	defer m.Close()
	page, e := m.history.List("shared/note.md", 20, 0)
	check(t, e)
	equal(t, len(page.Items), 1)
	// Invalid UTF-8 fails document interpretation, but must still be preserved.
	check(t, os.WriteFile(filepath.Join(l.Home, "shared/note.md"), []byte{0xff, 0xfe}, 0644))
	waitTest(t, m, func(s Status) bool {
		p, e := m.history.List("shared/note.md", 20, 0)
		return e == nil && len(p.Items) == 2
	})
	if _, e := m.Refresh(); e == nil {
		t.Fatal("invalid document parsed successfully")
	}
	check(t, os.Rename(filepath.Join(l.Home, "shared"), filepath.Join(l.Home, "unavailable")))
	_, e = m.history.Record()
	if e == nil || m.Status().History.LastError == nil {
		t.Fatal("failed scan not reported")
	}
	check(t, os.Rename(filepath.Join(l.Home, "unavailable"), filepath.Join(l.Home, "shared")))
	writeTest(t, l, "shared/note.md", "# Recovered\n")
	waitTest(t, m, func(s Status) bool {
		p, e := m.history.List("shared/note.md", 20, 0)
		return e == nil && len(p.Items) == 3 && s.History.LastError == nil
	})
}

func TestHistoryLeavesExistingRepositoryAndIndexUntouched(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/note.md", "# User repository\n")
	for _, args := range [][]string{{"init", "--initial-branch=main"}, {"add", "."}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = l.Home
		if b, e := cmd.CombinedOutput(); e != nil {
			t.Fatalf("%v: %v: %s", args, e, b)
		}
	}
	index := filepath.Join(l.Home, ".git", "index")
	original, e := os.ReadFile(index)
	check(t, e)
	foreignIndex := filepath.Join(t.TempDir(), "foreign-index")
	t.Setenv("GIT_INDEX_FILE", foreignIndex)
	t.Setenv("GIT_DIR", filepath.Join(l.Home, ".git"))
	h := historyTest(t, l)
	_, e = h.Record()
	check(t, e)
	after, e := os.ReadFile(index)
	check(t, e)
	equal(t, string(after), string(original))
	if _, e := os.Stat(foreignIndex); !os.IsNotExist(e) {
		t.Fatal("inherited Git index was used")
	}
	head, e := os.ReadFile(filepath.Join(l.Home, ".git", "HEAD"))
	check(t, e)
	equal(t, string(head), "ref: refs/heads/main\n")
}
func TestHistoryWebAndCommandUseSameResults(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/note.md", "# Original\n")
	m := openTest(t, l)
	first, e := m.history.List("shared/note.md", 20, 0)
	check(t, e)
	writeTest(t, l, "shared/note.md", "# Changed\n")
	_, e = m.history.Record()
	check(t, e)
	page, e := m.history.List("shared/note.md", 20, 0)
	check(t, e)
	app := &WebApplication{Layout: l, Memory: m, Instance: "history-test"}
	for _, request := range []HistoryRequest{
		{Operation: "list", Path: "shared/note.md", Limit: 20},
		{Operation: "show", Path: "shared/note.md", Revision: first.Items[0].Revision},
		{Operation: "diff", Path: "shared/note.md", Before: first.Items[0].Revision, After: page.Items[0].Revision},
		{Operation: "deleted", Limit: 20},
	} {
		wire, e := json.Marshal(requestWire(AppRequest{Kind: "History", History: request}))
		check(t, e)
		decoded, e := decodeRequest(wire)
		check(t, e)
		equal(t, decoded.History, request)
		commandBody, e := json.Marshal(Object{"instance": app.Instance, "request": requestWire(decoded)})
		check(t, e)
		commandResult, e := app.command(commandBody)
		check(t, e)
		operation := "history"
		if request.Operation != "list" {
			operation += "-" + request.Operation
		}
		params := url.Values{"path": {request.Path}, "limit": {"20"}, "revision": {request.Revision}, "before": {request.Before}, "after": {request.After}}
		response := httptest.NewRecorder()
		app.ServeHTTP(response, httptest.NewRequest("GET", "/api/viewer/"+operation+"?"+params.Encode(), nil))
		equal(t, response.Code, 200)
		expected, e := json.Marshal(commandResult)
		check(t, e)
		equal(t, strings.TrimSpace(response.Body.String()), string(expected))
	}
}
