package client

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func checkErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func assertEq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func assertErrContains(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("expected error containing %q, got %v", part, err)
	}
}

func TestBindingStoreMissingFileCreatesNothing(t *testing.T) {
	root := t.TempDir()
	storeDir := filepath.Join(root, "nested", "state")
	storeFile := filepath.Join(storeDir, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	items, err := BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingList must not create directory: %v", err)
	}

	pruned, err := BindingPrune(true)
	checkErr(t, err)
	assertEq(t, len(pruned), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingPrune(true) must not create directory: %v", err)
	}

	pruned, err = BindingPrune(false)
	checkErr(t, err)
	assertEq(t, len(pruned), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingPrune(false) with empty store must not create directory: %v", err)
	}

	_, err = BindingRemove(root)
	assertErrContains(t, err, "등록된 바인딩이 없습니다")
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingRemove on missing store must not create directory: %v", err)
	}
}

func TestBindingSetListRemoveAndSymlinkNormalization(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "cfg", "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	dirB := filepath.Join(root, "proj-b")
	dirA := filepath.Join(root, "proj-a")
	checkErr(t, os.MkdirAll(dirB, 0755))
	checkErr(t, os.MkdirAll(dirA, 0755))

	linkA := filepath.Join(root, "link-a")
	checkErr(t, os.Symlink(dirA, linkA))

	realA, err := filepath.EvalSymlinks(dirA)
	checkErr(t, err)
	realB, err := filepath.EvalSymlinks(dirB)
	checkErr(t, err)

	b1, err := BindingSet("ws-one", filepath.Join(dirB, ".", "..", "proj-b"))
	checkErr(t, err)
	assertEq(t, b1.Path, realB)
	assertEq(t, b1.Workspace, "ws-one")
	assertEq(t, b1.Exists, true)

	b2, err := BindingSet("ws-one", linkA)
	checkErr(t, err)
	assertEq(t, b2.Path, realA)
	assertEq(t, b2.Workspace, "ws-one")

	items, err := BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 2)
	assertEq(t, items[0].Path, realA)
	assertEq(t, items[0].Workspace, "ws-one")
	assertEq(t, items[1].Path, realB)
	assertEq(t, items[1].Workspace, "ws-one")

	updated, err := BindingSet("ws-two", dirA)
	checkErr(t, err)
	assertEq(t, updated.Path, realA)
	assertEq(t, updated.Workspace, "ws-two")

	items, err = BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 2)
	assertEq(t, items[0].Workspace, "ws-two")
	assertEq(t, items[1].Workspace, "ws-one")

	removed, err := BindingRemove(linkA)
	checkErr(t, err)
	assertEq(t, removed.Path, realA)
	assertEq(t, removed.Workspace, "ws-two")

	items, err = BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 1)
	assertEq(t, items[0].Path, realB)
	assertEq(t, items[0].Workspace, "ws-one")
}

func TestBindingPruneAndDeletedDirRemove(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	keepDir := filepath.Join(root, "keep")
	goneDir := filepath.Join(root, "gone")
	goneDir2 := filepath.Join(root, "gone-2")
	checkErr(t, os.MkdirAll(keepDir, 0755))
	checkErr(t, os.MkdirAll(goneDir, 0755))
	checkErr(t, os.MkdirAll(goneDir2, 0755))

	bKeep, err := BindingSet("ws-keep", keepDir)
	checkErr(t, err)
	bGone, err := BindingSet("ws-gone", goneDir)
	checkErr(t, err)
	bGone2, err := BindingSet("ws-gone", goneDir2)
	checkErr(t, err)

	checkErr(t, os.RemoveAll(goneDir))
	checkErr(t, os.RemoveAll(goneDir2))

	items, err := BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 3)
	for _, item := range items {
		if item.Path == bKeep.Path {
			assertEq(t, item.Exists, true)
		} else {
			assertEq(t, item.Exists, false)
		}
	}

	beforeBytes, err := os.ReadFile(storeFile)
	checkErr(t, err)

	dry, err := BindingPrune(true)
	checkErr(t, err)
	assertEq(t, len(dry), 2)
	assertEq(t, dry[0].Path, bGone.Path)
	assertEq(t, dry[1].Path, bGone2.Path)

	afterDryBytes, err := os.ReadFile(storeFile)
	checkErr(t, err)
	assertEq(t, string(afterDryBytes), string(beforeBytes))

	removed, err := BindingRemove(goneDir2)
	checkErr(t, err)
	assertEq(t, removed.Path, bGone2.Path)
	assertEq(t, removed.Exists, false)

	pruned, err := BindingPrune(false)
	checkErr(t, err)
	assertEq(t, len(pruned), 1)
	assertEq(t, pruned[0].Path, bGone.Path)

	items, err = BindingList()
	checkErr(t, err)
	assertEq(t, len(items), 1)
	assertEq(t, items[0].Path, bKeep.Path)
}

func TestBindingValidationAndCorruptedJSON(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	validDir := filepath.Join(root, "ok")
	checkErr(t, os.MkdirAll(validDir, 0755))
	regularFile := filepath.Join(root, "file.txt")
	checkErr(t, os.WriteFile(regularFile, []byte("hello"), 0644))

	for _, badWS := range []string{"", "shared", "all", "bad name", "../x"} {
		_, err := BindingSet(badWS, validDir)
		assertErrContains(t, err, "워크스페이스 이름")
	}

	_, err := BindingSet("demo", filepath.Join(root, "missing"))
	assertErrContains(t, err, "존재하지 않습니다")

	_, err = BindingSet("demo", regularFile)
	assertErrContains(t, err, "디렉터리가 아닙니다")

	for _, corrupt := range []string{"{not-json", "null", "[]"} {
		checkErr(t, os.WriteFile(storeFile, []byte(corrupt), 0644))

		_, err = BindingList()
		if err == nil {
			t.Fatalf("BindingList should fail on %q", corrupt)
		}
		_, err = BindingSet("demo", validDir)
		if err == nil {
			t.Fatalf("BindingSet should fail on %q", corrupt)
		}
		_, err = BindingRemove(validDir)
		if err == nil {
			t.Fatalf("BindingRemove should fail on %q", corrupt)
		}
		_, err = BindingPrune(false)
		if err == nil {
			t.Fatalf("BindingPrune should fail on %q", corrupt)
		}

		after, readErr := os.ReadFile(storeFile)
		checkErr(t, readErr)
		assertEq(t, string(after), corrupt)
	}
}

func TestBindingLookupLongestPrefix(t *testing.T) {
	root := t.TempDir()
	storeDir := filepath.Join(root, "state")
	storeFile := filepath.Join(storeDir, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	appDir := filepath.Join(root, "app")
	webDir := filepath.Join(appDir, "web")
	webSrcDir := filepath.Join(webDir, "src")
	appOtherSub := filepath.Join(appDir, "api")
	appV2Dir := filepath.Join(root, "app-v2")
	unrelatedDir := filepath.Join(root, "other")
	for _, d := range []string{webSrcDir, appOtherSub, appV2Dir, unrelatedDir} {
		checkErr(t, os.MkdirAll(d, 0755))
	}

	_, found, err := BindingLookup(appDir)
	checkErr(t, err)
	assertEq(t, found, false)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingLookup on missing file must not create dir: %v", err)
	}

	bApp, err := BindingSet("ws-app", appDir)
	checkErr(t, err)
	bWeb, err := BindingSet("ws-web", webDir)
	checkErr(t, err)

	got, found, err := BindingLookup(appDir)
	checkErr(t, err)
	assertEq(t, found, true)
	assertEq(t, got.Workspace, "ws-app")
	assertEq(t, got.Path, bApp.Path)

	got, found, err = BindingLookup(appOtherSub)
	checkErr(t, err)
	assertEq(t, found, true)
	assertEq(t, got.Workspace, "ws-app")

	got, found, err = BindingLookup(webSrcDir)
	checkErr(t, err)
	assertEq(t, found, true)
	assertEq(t, got.Workspace, "ws-web")
	assertEq(t, got.Path, bWeb.Path)

	_, found, err = BindingLookup(appV2Dir)
	checkErr(t, err)
	assertEq(t, found, false)

	_, found, err = BindingLookup(unrelatedDir)
	checkErr(t, err)
	assertEq(t, found, false)

	checkErr(t, os.WriteFile(storeFile, []byte("{corrupt"), 0644))
	_, _, err = BindingLookup(appDir)
	if err == nil {
		t.Fatal("BindingLookup should fail on corrupted JSON")
	}
}

func TestBindingLegacyNestedMigration(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	sharedDir := filepath.Join(root, "shared-proj")
	remoteOnlyDir := filepath.Join(root, "remote-proj")
	newDir := filepath.Join(root, "new-proj")
	for _, d := range []string{sharedDir, remoteOnlyDir, newDir} {
		checkErr(t, os.MkdirAll(d, 0755))
	}
	realShared, err := filepath.EvalSymlinks(sharedDir)
	checkErr(t, err)
	realRemote, err := filepath.EvalSymlinks(remoteOnlyDir)
	checkErr(t, err)

	legacy := map[string]map[string]string{
		"remote": {
			realShared: "ws-remote",
			realRemote: "ws-remote-only",
		},
		"local": {
			realShared: "ws-local",
		},
	}
	raw, err := json.MarshalIndent(legacy, "", "  ")
	checkErr(t, err)
	checkErr(t, os.WriteFile(storeFile, raw, 0644))

	got, found, err := BindingLookup(sharedDir)
	checkErr(t, err)
	assertEq(t, found, true)
	assertEq(t, got.Workspace, "ws-local")

	gotRemote, found, err := BindingLookup(remoteOnlyDir)
	checkErr(t, err)
	assertEq(t, found, true)
	assertEq(t, gotRemote.Workspace, "ws-remote-only")

	_, err = BindingSet("ws-new", newDir)
	checkErr(t, err)

	savedRaw, err := os.ReadFile(storeFile)
	checkErr(t, err)
	var flat map[string]string
	if err := json.Unmarshal(savedRaw, &flat); err != nil {
		t.Fatalf("expected flat map[string]string on write, got %s: %v", string(savedRaw), err)
	}
	assertEq(t, flat[realShared], "ws-local")
	assertEq(t, flat[realRemote], "ws-remote-only")
}
