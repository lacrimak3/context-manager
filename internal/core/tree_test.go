package core

import (
	"strings"
	"testing"
)

func TestWorkspaceTreeSpecTasksAndRawSave(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "arch/backend/api.md", ConceptInput{
		Type:  Some("concept"),
		Title: Some("API 설계"),
		Body:  Some("# API 설계\n\n초안 본문\n"),
		By:    "human",
	})
	check(t, err)

	sp, err := h.SpecAdd("demo", "redesign", "웹 개편", SpecInput{
		Intent: Some("트리 탐색과 스펙 통합"),
		By:     "human",
	})
	check(t, err)

	tk, err := h.TaskAdd("demo", "사이드바 구현", TaskInput{
		Spec: Some(sp.ID),
		Goal: Some("좌측 트리 구현"),
		By:   "human",
	})
	check(t, err)
	if !strings.HasPrefix(tk.Path, "specs/demo/redesign/tasks/") {
		t.Fatalf("expected spec-bound task inside spec folder, got %s", tk.Path)
	}

	tree, err := h.WorkspaceTree("demo")
	check(t, err)
	equal(t, tree.ID, "demo")
	if len(tree.Knowledge) == 0 || tree.Knowledge[0].Kind != "folder" || tree.Knowledge[0].Name != "arch" {
		t.Fatalf("expected nested arch folder, got %+v", tree.Knowledge)
	}
	arch := tree.Knowledge[0]
	if len(arch.Children) == 0 || arch.Children[0].Name != "backend" {
		t.Fatalf("expected backend subfolder, got %+v", arch.Children)
	}
	if len(tree.Specs) != 1 || tree.Specs[0].Spec.ID != "redesign" || len(tree.Specs[0].Tasks) != 1 {
		t.Fatalf("expected 1 spec group with 1 task, got %+v", tree.Specs)
	}

	doc, err := h.Read("arch/backend/api.md", "demo")
	check(t, err)
	updatedSrc := strings.Replace(doc.Source, "초안 본문", "수정된 본문", 1)
	saved, err := h.SaveRawDoc(doc.Path, updatedSrc, doc.Base, "human", true)
	check(t, err)
	if !strings.Contains(saved.Body, "수정된 본문") {
		t.Fatalf("expected updated body, got %s", saved.Body)
	}
	equal(t, saved.Trust, TrustHumanReviewed)

	entries, err := h.History("", doc.Path, 10)
	check(t, err)
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 history commits, got %d", len(entries))
	}
	_, diff, err := h.DocCommitDiff(doc.Path, entries[0].ID)
	check(t, err)
	if !strings.Contains(diff, "+수정된 본문") {
		t.Fatalf("expected diff to contain updated line, got:\n%s", diff)
	}
	fromEntry, toEntry, rangeDiff, err := h.DocRangeDiff(doc.Path, entries[len(entries)-1].ID, entries[0].ID)
	check(t, err)
	equal(t, fromEntry.ID, entries[len(entries)-1].ID)
	equal(t, toEntry.ID, entries[0].ID)
	if !strings.Contains(rangeDiff, "-초안 본문") || !strings.Contains(rangeDiff, "+수정된 본문") {
		t.Fatalf("expected range diff to show old -> new, got:\n%s", rangeDiff)
	}
	_, _, sameDiff, err := h.DocRangeDiff(doc.Path, entries[0].ID, entries[0].ID)
	check(t, err)
	equal(t, sameDiff, "")

	folderPath, err := h.CreateFolder("demo", "notes/sub")
	check(t, err)
	equal(t, folderPath, "knowledge/workspaces/demo/notes/sub")
	if !exists(h, "knowledge/workspaces/demo/notes/sub/index.md") {
		t.Fatal("expected index.md inside newly created folder")
	}
}
