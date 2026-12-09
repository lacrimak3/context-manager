package core

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBindingStoreMissingFileCreatesNothing(t *testing.T) {
	root := t.TempDir()
	storeDir := filepath.Join(root, "nested", "state")
	storeFile := filepath.Join(storeDir, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	items, err := BindingList()
	check(t, err)
	equal(t, len(items), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingList must not create directory: %v", err)
	}

	pruned, err := BindingPrune(true)
	check(t, err)
	equal(t, len(pruned), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingPrune(true) must not create directory: %v", err)
	}

	pruned, err = BindingPrune(false)
	check(t, err)
	equal(t, len(pruned), 0)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingPrune(false) with empty store must not create directory: %v", err)
	}

	_, err = BindingRemove(root)
	fails(t, err, "등록된 바인딩이 없습니다")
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
	check(t, os.MkdirAll(dirB, 0755))
	check(t, os.MkdirAll(dirA, 0755))

	linkA := filepath.Join(root, "link-a")
	check(t, os.Symlink(dirA, linkA))

	realA, err := filepath.EvalSymlinks(dirA)
	check(t, err)
	realB, err := filepath.EvalSymlinks(dirB)
	check(t, err)

	b1, err := BindingSet("ws-one", filepath.Join(dirB, ".", "..", "proj-b"))
	check(t, err)
	equal(t, b1.Path, realB)
	equal(t, b1.Workspace, "ws-one")
	equal(t, b1.Exists, true)

	b2, err := BindingSet("ws-one", linkA)
	check(t, err)
	equal(t, b2.Path, realA)
	equal(t, b2.Workspace, "ws-one")

	items, err := BindingList()
	check(t, err)
	equal(t, len(items), 2)
	equal(t, items[0].Path, realA)
	equal(t, items[0].Workspace, "ws-one")
	equal(t, items[1].Path, realB)
	equal(t, items[1].Workspace, "ws-one")

	updated, err := BindingSet("ws-two", dirA)
	check(t, err)
	equal(t, updated.Path, realA)
	equal(t, updated.Workspace, "ws-two")

	items, err = BindingList()
	check(t, err)
	equal(t, len(items), 2)
	equal(t, items[0].Workspace, "ws-two")
	equal(t, items[1].Workspace, "ws-one")

	removed, err := BindingRemove(linkA)
	check(t, err)
	equal(t, removed.Path, realA)
	equal(t, removed.Workspace, "ws-two")

	items, err = BindingList()
	check(t, err)
	equal(t, len(items), 1)
	equal(t, items[0].Path, realB)
	equal(t, items[0].Workspace, "ws-one")
}

func TestBindingPruneAndDeletedDirRemove(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	keepDir := filepath.Join(root, "keep")
	goneDir := filepath.Join(root, "gone")
	goneDir2 := filepath.Join(root, "gone-2")
	check(t, os.MkdirAll(keepDir, 0755))
	check(t, os.MkdirAll(goneDir, 0755))
	check(t, os.MkdirAll(goneDir2, 0755))

	bKeep, err := BindingSet("ws-keep", keepDir)
	check(t, err)
	bGone, err := BindingSet("ws-gone", goneDir)
	check(t, err)
	bGone2, err := BindingSet("ws-gone", goneDir2)
	check(t, err)

	check(t, os.RemoveAll(goneDir))
	check(t, os.RemoveAll(goneDir2))

	items, err := BindingList()
	check(t, err)
	equal(t, len(items), 3)
	for _, item := range items {
		if item.Path == bKeep.Path {
			equal(t, item.Exists, true)
		} else {
			equal(t, item.Exists, false)
		}
	}

	beforeBytes, err := os.ReadFile(storeFile)
	check(t, err)

	dry, err := BindingPrune(true)
	check(t, err)
	equal(t, len(dry), 2)
	equal(t, dry[0].Path, bGone.Path)
	equal(t, dry[1].Path, bGone2.Path)

	afterDryBytes, err := os.ReadFile(storeFile)
	check(t, err)
	equal(t, string(afterDryBytes), string(beforeBytes))

	removed, err := BindingRemove(goneDir2)
	check(t, err)
	equal(t, removed.Path, bGone2.Path)
	equal(t, removed.Exists, false)

	pruned, err := BindingPrune(false)
	check(t, err)
	equal(t, len(pruned), 1)
	equal(t, pruned[0].Path, bGone.Path)

	items, err = BindingList()
	check(t, err)
	equal(t, len(items), 1)
	equal(t, items[0].Path, bKeep.Path)
}

func TestBindingValidationAndCorruptedJSON(t *testing.T) {
	root := t.TempDir()
	storeFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_BINDINGS", storeFile)

	validDir := filepath.Join(root, "ok")
	check(t, os.MkdirAll(validDir, 0755))
	regularFile := filepath.Join(root, "file.txt")
	check(t, os.WriteFile(regularFile, []byte("hello"), 0644))

	for _, badWS := range []string{"", "shared", "all", "bad name", "../x"} {
		_, err := BindingSet(badWS, validDir)
		fails(t, err, "워크스페이스 이름")
	}

	_, err := BindingSet("demo", filepath.Join(root, "missing"))
	fails(t, err, "존재하지 않습니다")

	_, err = BindingSet("demo", regularFile)
	fails(t, err, "디렉터리가 아닙니다")

	for _, corrupt := range []string{"{not-json", "null", "[]"} {
		check(t, os.WriteFile(storeFile, []byte(corrupt), 0644))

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
		check(t, readErr)
		equal(t, string(after), corrupt)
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
		check(t, os.MkdirAll(d, 0755))
	}

	_, found, err := BindingLookup(appDir)
	check(t, err)
	equal(t, found, false)
	if _, err := os.Stat(storeDir); !os.IsNotExist(err) {
		t.Fatalf("BindingLookup on missing file must not create dir: %v", err)
	}

	bApp, err := BindingSet("ws-app", appDir)
	check(t, err)
	bWeb, err := BindingSet("ws-web", webDir)
	check(t, err)

	got, found, err := BindingLookup(appDir)
	check(t, err)
	equal(t, found, true)
	equal(t, got.Workspace, "ws-app")
	equal(t, got.Path, bApp.Path)

	got, found, err = BindingLookup(appOtherSub)
	check(t, err)
	equal(t, found, true)
	equal(t, got.Workspace, "ws-app")

	got, found, err = BindingLookup(webSrcDir)
	check(t, err)
	equal(t, found, true)
	equal(t, got.Workspace, "ws-web")
	equal(t, got.Path, bWeb.Path)

	_, found, err = BindingLookup(appV2Dir)
	check(t, err)
	equal(t, found, false)

	_, found, err = BindingLookup(unrelatedDir)
	check(t, err)
	equal(t, found, false)

	check(t, os.WriteFile(storeFile, []byte("{corrupt"), 0644))
	_, _, err = BindingLookup(appDir)
	if err == nil {
		t.Fatal("BindingLookup should fail on corrupted JSON")
	}
}
