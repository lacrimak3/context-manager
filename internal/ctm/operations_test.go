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

func TestDirectoryCreationAndProtectedRoots(t *testing.T) {
	l := testLayout(t)
	h := historyTest(t, l)
	for _, path := range []string{"", "shared", "workspaces"} {
		equal(t, h.files.CreateDirectory(path), ErrProtectedPath)
		_, e := h.Delete(path)
		equal(t, e, ErrProtectedPath)
	}
	for _, path := range []string{"../escape", "shared/../escape", "system/private", "shared/.hidden", "workspaces/invalid.name"} {
		if e := h.files.CreateDirectory(path); !errors.Is(e, ErrInvalidPath) {
			t.Fatalf("%s: %v", path, e)
		}
	}
	check(t, h.files.CreateDirectory("shared/folder"))
	equal(t, h.files.CreateDirectory("shared/folder"), ErrExists)
	check(t, h.files.CreateDirectory("workspaces/new-workspace"))
	equal(t, h.files.CreateDirectory("shared/missing/child"), ErrNotFound)
	outside := t.TempDir()
	check(t, os.Symlink(outside, filepath.Join(l.Home, "shared/link")))
	equal(t, h.files.CreateDirectory("shared/link/child"), ErrInvalidPath)
	_, e := h.Delete("shared/link")
	equal(t, e, ErrInvalidPath)
}
func TestDeletePreservesLatestDocumentsWithoutTouchingOtherFiles(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "shared/folder/문서.md", "# Original\n")
	writeTest(t, l, "shared/other.md", "# Other\n")
	h := historyTest(t, l)
	_, e := h.Record()
	check(t, e)
	writeTest(t, l, "shared/folder/문서.md", "# Latest pending\n")
	writeTest(t, l, "shared/folder/nested/new.md", "# New pending\n")
	writeTest(t, l, "shared/folder/asset.png", "attachment")
	writeTest(t, l, "shared/other.md", "# Unrelated pending\n")
	outside := t.TempDir()
	check(t, os.WriteFile(filepath.Join(outside, "keep.md"), []byte("outside"), 0644))
	check(t, os.Symlink(outside, filepath.Join(l.Home, "shared/folder/outside")))
	result, e := h.Delete("shared/folder")
	check(t, e)
	equal(t, result.Type, "directory")
	equal(t, result.Warning, (*string)(nil))
	if _, e := os.Stat(filepath.Join(l.Home, "shared/folder")); !os.IsNotExist(e) {
		t.Fatal("folder remains", e)
	}
	content, e := os.ReadFile(filepath.Join(outside, "keep.md"))
	check(t, e)
	equal(t, string(content), "outside")
	page, e := h.List("shared/folder/문서.md", 20, 0)
	check(t, e)
	equal(t, page.Deleted, true)
	equal(t, page.Pending, false)
	equal(t, page.Items[0].Change, "D")
	old, e := h.Read(page.Path, page.Items[1].Revision)
	check(t, e)
	equal(t, old.Content, "# Latest pending\n")
	fresh, e := h.List("shared/folder/nested/new.md", 20, 0)
	check(t, e)
	equal(t, len(fresh.Items), 2)
	deleted, e := h.Deleted("shared", 20, 0)
	check(t, e)
	equal(t, len(deleted["items"].([]Object)), 2)
	other, e := h.List("shared/other.md", 20, 0)
	check(t, e)
	equal(t, len(other.Items), 1)
	equal(t, other.Pending, true)
	_, e = h.Restore(page.Path, page.Items[1].Revision)
	check(t, e)
	content, e = os.ReadFile(filepath.Join(l.Home, filepath.FromSlash(page.Path)))
	check(t, e)
	equal(t, string(content), "# Latest pending\n")
	// A failure to record the latest source must leave the selected file intact.
	writeTest(t, l, "shared/failure.md", "# Do not delete\n")
	check(t, os.WriteFile(filepath.Join(h.dir, "index.lock"), []byte("test"), 0600))
	_, e = h.Delete("shared/failure.md")
	if e == nil {
		t.Fatal("deleted without recording source")
	}
	content, e = os.ReadFile(filepath.Join(l.Home, "shared/failure.md"))
	check(t, e)
	equal(t, string(content), "# Do not delete\n")
}
func TestFileOperationHTTP(t *testing.T) {
	l := testLayout(t)
	m := openTest(t, l)
	app := &WebApplication{Layout: l, Memory: m, Instance: "test"}
	call := func(method, op, path string) *httptest.ResponseRecorder {
		b, e := json.Marshal(Object{"path": path})
		check(t, e)
		out := httptest.NewRecorder()
		app.ServeHTTP(out, httptest.NewRequest(method, "/api/viewer/"+op, strings.NewReader(string(b))))
		return out
	}
	for _, root := range []string{"", "shared", "workspaces"} {
		equal(t, call("POST", "mkdir", root).Code, 403)
		equal(t, call("POST", "delete", root).Code, 403)
	}
	equal(t, call("GET", "mkdir", "shared/folder").Code, 404)
	equal(t, call("POST", "mkdir", "shared/folder").Code, 200)
	equal(t, call("POST", "mkdir", "shared/folder").Code, 409)
	check(t, m.files.Write("shared/folder/new.md", "# Unrecorded\n", nil, true))
	equal(t, call("POST", "delete", "shared/folder/new.md").Code, 200)
	page, e := m.history.List("shared/folder/new.md", 20, 0)
	check(t, e)
	equal(t, page.Deleted, true)
	equal(t, len(page.Items), 2)
	equal(t, call("POST", "delete", "shared/folder").Code, 200)
	equal(t, call("POST", "delete", "shared/folder").Code, 404)
}
