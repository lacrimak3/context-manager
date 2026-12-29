package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPureGoVCSLifecycle(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	s := Store{Dir: dir}
	if err := s.Open(func(st Store) error {
		return WriteFile(st.Path("knowledge/index.md"), "# Root\n")
	}); err != nil {
		t.Fatal(err)
	}
	head1, err := s.HeadCommit()
	if err != nil || len(head1) != 40 {
		t.Fatalf("head1=%q err=%v", head1, err)
	}
	if s.IsTracked("knowledge/index.md") {
		t.Fatal("expected knowledge/index.md to be excluded from tracking")
	}

	docRel := "knowledge/workspaces/demo/note.md"
	if err := WriteFile(s.Path(docRel), "line1\nline2\nline3\n"); err != nil {
		t.Fatal(err)
	}
	changes, err := s.Status()
	if err != nil || len(changes) != 1 || changes[0].Path != docRel || changes[0].Kind != "added" {
		t.Fatalf("status added: %+v err=%v", changes, err)
	}
	if err := s.Commit("add note\nextra detail", docRel); err != nil {
		t.Fatal(err)
	}
	head2, err := s.HeadCommit()
	if err != nil || head2 == head1 {
		t.Fatalf("head2=%q head1=%q err=%v", head2, head1, err)
	}

	if err := WriteFile(s.Path(docRel), "line1\nline2-mod\nline3\n"); err != nil {
		t.Fatal(err)
	}
	d, err := s.Diff(docRel)
	if err != nil || !strings.Contains(d, "-line2") || !strings.Contains(d, "+line2-mod") {
		t.Fatalf("diff: %q err=%v", d, err)
	}
	if err := s.Commit("update note", docRel); err != nil {
		t.Fatal(err)
	}
	head3, _ := s.HeadCommit()

	if err := WriteFile(s.Path(docRel), "dirty"); err != nil {
		t.Fatal(err)
	}
	if err := s.Restore(docRel); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path(docRel))
	if err != nil || string(raw) != "line1\nline2-mod\nline3\n" {
		t.Fatalf("restore: %q err=%v", string(raw), err)
	}

	old, ok, err := s.FileAt(head2[:8], docRel)
	if err != nil || !ok || old != "line1\nline2\nline3\n" {
		t.Fatalf("fileAt prefix: ok=%v old=%q err=%v", ok, old, err)
	}

	hist, err := s.History("", docRel, 10)
	if err != nil || len(hist) != 2 || hist[0].Subject != "update note" || hist[1].Body != "extra detail" {
		t.Fatalf("history: %+v err=%v", hist, err)
	}

	_, _, rdiff, err := s.DocRangeDiff(docRel, head2[:10], head3[:10])
	if err != nil || !strings.Contains(rdiff, "+line2-mod") {
		t.Fatalf("range diff: %q err=%v", rdiff, err)
	}

	if _, err := s.RevertCommit(head3, false, nil); err != nil {
		t.Fatalf("revert head3: %v", err)
	}
	raw, _ = os.ReadFile(s.Path(docRel))
	if string(raw) != "line1\nline2\nline3\n" {
		t.Fatalf("after revert: %q", string(raw))
	}

	if err := WriteFile(s.Path(docRel), "line1\nline2-conflict\nline3\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("conflict edit", docRel); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RevertCommit(head3, false, nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	if _, err := s.RevertCommit(head3, true, nil); err != nil {
		t.Fatalf("force revert head3: %v", err)
	}
	raw, _ = os.ReadFile(s.Path(docRel))
	if string(raw) != "line1\nline2\nline3\n" {
		t.Fatalf("after force revert: %q", string(raw))
	}
	if err := WriteFile(s.Path(docRel), "line1\nline2-conflict\nline3\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("conflict edit 2", docRel); err != nil {
		t.Fatal(err)
	}

	if err := os.RemoveAll(s.State("")); err != nil {
		t.Fatal(err)
	}
	if err := s.Open(nil); err != nil {
		t.Fatal(err)
	}
	rebuilt, ok, err := s.Approved(docRel)
	if err != nil || !ok || rebuilt != "line1\nline2-conflict\nline3\n" {
		t.Fatalf("rebuild after .ctm loss: ok=%v content=%q err=%v", ok, rebuilt, err)
	}
}

func TestDiff3Merge(t *testing.T) {
	base := "a\nb\nc\nd\ne\nf\ng\n"
	cur := "a\nb-cur\nc\nd\ne\nf\ng\n"
	inc := "a\nb\nc\nd\ne\nf-inc\ng\n"
	merged, conflict := Diff3Merge(cur, base, inc)
	if conflict || !strings.Contains(merged, "b-cur") || !strings.Contains(merged, "f-inc") {
		t.Fatalf("non-overlapping merge failed: conflict=%v merged=%q", conflict, merged)
	}

	incConflict := "a\nb-other\nc\nd\ne\nf\ng\n"
	_, conflict = Diff3Merge(cur, base, incConflict)
	if !conflict {
		t.Fatal("expected conflict for overlapping different edits")
	}

	merged, conflict = Diff3Merge(cur, base, cur)
	if conflict || merged != cur {
		t.Fatalf("identical edits should converge: conflict=%v merged=%q", conflict, merged)
	}
}

func TestOpenLeavesExistingDotGitUntouched(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	sentinel := filepath.Join(dir, ".git", "sentinel")
	if err := WriteFile(sentinel, "keep"); err != nil {
		t.Fatal(err)
	}
	s := Store{Dir: dir}
	if err := s.Open(func(st Store) error {
		return WriteFile(st.Path("knowledge/index.md"), "# Root\n")
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(sentinel)
	if err != nil || string(raw) != "keep" {
		t.Fatalf("existing .git sentinel was modified: %q err=%v", string(raw), err)
	}
}

func TestCTMIgnoreRulesAndInternalExclusions(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	s := Store{Dir: dir}
	if err := s.Open(func(st Store) error {
		return WriteFile(st.Path("knowledge/index.md"), "# Root\n")
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := os.Stat(s.Path(ignoreFile)); !os.IsNotExist(err) {
		t.Fatalf("expected no auto-created .ctmignore, got err=%v", err)
	}

	if err := WriteFile(s.Path("custom/note.md"), "hello\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(s.Path("skills/vendor/ext/SKILL.md"), "ignored\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(s.Path(".git/config"), "x\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(s.Path("nested/.git/HEAD"), "x\n"); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(s.Path("custom/.ctm-save-123"), "x\n"); err != nil {
		t.Fatal(err)
	}
	changes, err := s.Status()
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) != 1 || changes[0].Path != "custom/note.md" {
		t.Fatalf("expected only custom/note.md in status, got %+v", changes)
	}
	if err := s.Commit("add custom", "custom"); err != nil {
		t.Fatal(err)
	}
	if !s.IsTracked("custom/note.md") || s.IsTracked("skills/vendor/ext/SKILL.md") {
		t.Fatal("custom/note.md should be tracked and skills/vendor always excluded")
	}

	rules := "!/skills/vendor/ext/SKILL.md\n/scratch/\n!/scratch/keep.md\n*.tmp\n!keep.tmp\n"
	if err := WriteFile(s.Path(ignoreFile), rules); err != nil {
		t.Fatal(err)
	}
	for rel, body := range map[string]string{
		"scratch/a.md":    "skip\n",
		"scratch/keep.md": "keep\n",
		"drop.tmp":        "skip\n",
		"keep.tmp":        "keep\n",
	} {
		if err := WriteFile(s.Path(rel), body); err != nil {
			t.Fatal(err)
		}
	}
	changes, err = s.Status()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, c := range changes {
		got[c.Path] = true
	}
	for _, want := range []string{ignoreFile, "scratch/keep.md", "keep.tmp"} {
		if !got[want] {
			t.Fatalf("expected %s in status, got %+v", want, changes)
		}
	}
	for _, skip := range []string{"skills/vendor/ext/SKILL.md", "scratch/a.md", "drop.tmp", ".git/config", "nested/.git/HEAD", "custom/.ctm-save-123"} {
		if got[skip] {
			t.Fatalf("expected %s to be excluded, got %+v", skip, changes)
		}
	}

	if err := s.Open(nil); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.Path(ignoreFile))
	if err != nil || string(raw) != rules {
		t.Fatalf("user .ctmignore should not be overwritten on Open: %q err=%v", string(raw), err)
	}

	reversed := "!/scratch/keep.md\n/scratch/\n"
	if err := WriteFile(s.Path(ignoreFile), reversed); err != nil {
		t.Fatal(err)
	}
	if !s.loadIgnore().ignored("scratch/keep.md", false) {
		t.Fatal("last-match-wins failed: later /scratch/ should ignore scratch/keep.md")
	}

	if err := WriteFile(s.Path(ignoreFile), "/custom/note.md\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("ignore custom note", "custom/note.md"); err != nil {
		t.Fatal(err)
	}
	if s.IsTracked("custom/note.md") {
		t.Fatal("single-file Commit should remove newly ignored tracked file from HEAD")
	}
}

func TestDeltaRevisionsAndLegacyCompatibility(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "home")
	s := Store{Dir: dir}
	if err := os.MkdirAll(s.State(objectsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(s.State(revsDir), 0o755); err != nil {
		t.Fatal(err)
	}
	docA := "knowledge/workspaces/demo/a.md"
	docB := "knowledge/workspaces/demo/b.md"
	if err := WriteFile(s.Path(docA), "a-v1\n"); err != nil {
		t.Fatal(err)
	}
	hA1, err := s.putObject([]byte("a-v1\n"))
	if err != nil {
		t.Fatal(err)
	}
	legacyID := "1111111111111111111111111111111111111111"
	legacyJSON := `{"seq":1,"id":"` + legacyID + `","at":1700000000,"subject":"legacy init","paths":["` + docA + `"],"tree":{"` + docA + `":"` + hA1 + `"}}`
	if err := writeBytes(s.State(revsDir+"/000001-"+legacyID+".json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := writeBytes(s.State(headFile), []byte(legacyID+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if got, ok, err := s.Approved(docA); err != nil || !ok || got != "a-v1\n" {
		t.Fatalf("legacy Approved: ok=%v got=%q err=%v", ok, got, err)
	}

	if err := WriteFile(s.Path(docA), "a-v2\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("update a", docA); err != nil {
		t.Fatal(err)
	}
	rev2, err := s.HeadCommit()
	if err != nil {
		t.Fatal(err)
	}

	rev2Raw, err := os.ReadFile(s.State(revsDir + "/000002-" + rev2 + ".json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rev2Raw), `"tree"`) {
		t.Fatalf("delta revision must not store full tree: %s", string(rev2Raw))
	}
	if _, err := os.Stat(s.State(headTreeFile)); err != nil {
		t.Fatalf("expected head-tree.json: %v", err)
	}

	if err := WriteFile(s.Path(docB), "b-v1\n"); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("add b", docB); err != nil {
		t.Fatal(err)
	}
	rev3, err := s.HeadCommit()
	if err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(s.Path(docA)); err != nil {
		t.Fatal(err)
	}
	if err := s.Commit("delete a", docA); err != nil {
		t.Fatal(err)
	}
	rev4, err := s.HeadCommit()
	if err != nil {
		t.Fatal(err)
	}

	if v, ok, err := s.FileAt(legacyID, docA); err != nil || !ok || v != "a-v1\n" {
		t.Fatalf("FileAt legacy: ok=%v v=%q err=%v", ok, v, err)
	}
	if v, ok, err := s.FileAt(rev2, docA); err != nil || !ok || v != "a-v2\n" {
		t.Fatalf("FileAt rev2 docA: ok=%v v=%q err=%v", ok, v, err)
	}
	if v, ok, err := s.FileAt(rev2, docB); err != nil || ok || v != "" {
		t.Fatalf("FileAt rev2 docB: ok=%v v=%q err=%v", ok, v, err)
	}
	if v, ok, err := s.FileAt(rev3, docA); err != nil || !ok || v != "a-v2\n" {
		t.Fatalf("FileAt rev3 docA: ok=%v v=%q err=%v", ok, v, err)
	}
	if v, ok, err := s.FileAt(rev4, docA); err != nil || ok || v != "" {
		t.Fatalf("FileAt rev4 docA: ok=%v v=%q err=%v", ok, v, err)
	}

	_, _, rdiff, err := s.DocRangeDiff(docA, legacyID, rev2)
	if err != nil || !strings.Contains(rdiff, "-a-v1") || !strings.Contains(rdiff, "+a-v2") {
		t.Fatalf("DocRangeDiff legacy->delta: %q err=%v", rdiff, err)
	}

	if _, err := s.RevertCommit(rev4, false, nil); err != nil {
		t.Fatalf("revert delete a: %v", err)
	}
	if raw, err := os.ReadFile(s.Path(docA)); err != nil || string(raw) != "a-v2\n" {
		t.Fatalf("after revert delete a: %q err=%v", string(raw), err)
	}
	if _, err := s.RevertCommit(rev2, false, nil); err != nil {
		t.Fatalf("revert delta rev2: %v", err)
	}
	if raw, err := os.ReadFile(s.Path(docA)); err != nil || string(raw) != "a-v1\n" {
		t.Fatalf("after revert rev2: %q err=%v", string(raw), err)
	}
}
