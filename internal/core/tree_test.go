package core

import (
	"strings"
	"testing"
)

func TestWorkspaceTreeAndRawSave(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "arch/backend/api.md", DocInput{
		Type:  Some("concept"),
		Title: Some("API 설계"),
		Body:  Some("# API 설계\n\n초안 본문\n"),
		By:    "human",
	})
	check(t, err)
	_, err = h.WriteDoc("demo", "specs/redesign/spec.md", DocInput{
		Type:   Some("spec"),
		Title:  Some("웹 개편"),
		Status: Some("draft"),
		Body:   Some("# 웹 개편\n"),
		By:     "human",
	})
	check(t, err)

	tree, err := h.WorkspaceTree("demo")
	check(t, err)
	equal(t, tree.ID, "demo")
	if len(tree.Nodes) == 0 || tree.Nodes[0].Kind != "folder" || tree.Nodes[0].Name != "arch" {
		t.Fatalf("expected nested arch folder, got %+v", tree.Nodes)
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
