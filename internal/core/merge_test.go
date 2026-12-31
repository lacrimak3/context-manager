package core

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func snapshotDir(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			snap[rel+"/"] = "dir"
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		snap[rel] = string(raw)
		return nil
	})
	check(t, err)
	return snap
}

func TestReadReturnsHeadBaseWithoutWritingFiles(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteDoc("demo", "base.md", DocInput{
		Type:  Some("concept"),
		Title: Some("기준값 문서"),
		Body:  Some("초기 본문"),
		By:    "agent:test",
	})
	check(t, err)
	head, err := h.Store().HeadCommit()
	check(t, err)
	if len(head) != 40 {
		t.Fatalf("expected 40-char HEAD commit, got %q", head)
	}
	before := snapshotDir(t, h.Dir)

	rDoc, err := h.Read(doc.Path, "")
	check(t, err)
	equal(t, rDoc.Base, head)

	detail, err := h.ReadDetail(doc.Path, "")
	check(t, err)
	equal(t, detail.Doc.Base, head)

	after := snapshotDir(t, h.Dir)
	if len(before) != len(after) {
		t.Fatalf("read operations changed file count: before=%d after=%d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("read operations modified %s", k)
		}
	}
}

func TestBaseMergeDocAndMetaValidation(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "bad.md", DocInput{
		Type: Some("concept"),
		Meta: map[string]any{"verified": []any{map[string]any{"by": "human", "at": "2026-01-01"}}},
		By:   "agent:test",
	})
	if err == nil || !strings.Contains(err.Error(), "예약된 OKF") {
		t.Fatalf("expected reserved key rejection, got %v", err)
	}

	doc, err := h.WriteDoc("demo", "doc.md", DocInput{
		Type:        Some("concept"),
		Title:       Some("초기 제목"),
		Description: Some("초기 설명"),
		Tags:        Some([]string{"ops"}),
		Resource:    Some("docs/a.md"),
		Status:      Some("active"),
		Sources:     Some([]SourceRef{{ID: "s1", Resource: "src/a.go"}}),
		Meta:        map[string]any{"x-owner": "alice", "x-keep": "yes"},
		Body:        Some("첫 문단\n\n둘째 문단\n\n셋째 문단"),
		By:          "agent:test",
	})
	check(t, err)
	base1 := doc.Base

	_, err = h.UpdateDoc(doc.Path, DocInput{
		Description: Some("세션B 설명"),
		Meta:        map[string]any{"x-extra": "from-b"},
		Body:        Some("첫 문단(세션B)\n\n둘째 문단\n\n셋째 문단"),
		By:          "agent:test",
	})
	check(t, err)

	merged, err := h.UpdateDoc(doc.Path, DocInput{
		Title: Some("세션A 제목"),
		Tags:  Some([]string{"ops", "merged"}),
		Meta:  map[string]any{"x-owner": "bob"},
		Body:  Some("첫 문단\n\n둘째 문단\n\n셋째 문단(세션A)"),
		Base:  base1,
		By:    "agent:test",
	})
	check(t, err)
	equal(t, merged.Title, "세션A 제목")
	equal(t, merged.Description, "세션B 설명")
	equal(t, metaText(merged.Meta, "x-owner"), "bob")
	equal(t, metaText(merged.Meta, "x-extra"), "from-b")
	equal(t, metaText(merged.Meta, "x-keep"), "yes")
	if !slices.Equal(merged.Tags, []string{"ops", "merged"}) {
		t.Fatalf("unexpected tags: %v", merged.Tags)
	}
	if !strings.Contains(merged.Body, "첫 문단(세션B)") || !strings.Contains(merged.Body, "셋째 문단(세션A)") {
		t.Fatalf("expected 3-way merged body:\n%s", merged.Body)
	}

	read2, err := h.Read(doc.Path, "")
	check(t, err)
	_, err = h.UpdateDoc(doc.Path, DocInput{Title: Some("충돌 제목 B"), By: "agent:test"})
	check(t, err)
	_, err = h.UpdateDoc(doc.Path, DocInput{Title: Some("충돌 제목 A"), Base: read2.Base, By: "agent:test"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	read3, err := h.Read(doc.Path, "")
	check(t, err)
	_, err = h.UpdateDoc(doc.Path, DocInput{Description: Some("보지 못한 변경"), By: "agent:test"})
	check(t, err)
	_, err = h.UpdateDoc(doc.Path, DocInput{Title: Some("확인 시도"), By: "human", Verify: true, Base: read3.Base})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected verify conflict, got %v", err)
	}

	read4, err := h.Read(doc.Path, "")
	check(t, err)
	diskEdit := strings.Replace(read4.Source, "보지 못한 변경", "디스크 수정", 1)
	write(t, h, doc.Path, diskEdit)
	_, err = h.SaveRawDoc(doc.Path, strings.Replace(read4.Source, "보지 못한 변경", "웹 저장 충돌", 1), read4.Base, "human", false)
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("SaveRawDoc must detect disk modification even when HEAD == base, got %v", err)
	}

	_, err = h.SaveRawDoc(doc.Path, "---\ntitle: [broken\n---\nbody\n", "", "human", false)
	if err == nil {
		t.Fatal("SaveRawDoc must reject corrupt YAML frontmatter")
	}

	write(t, h, "knowledge/workspaces/demo/notitle.md", "---\ntype: concept\ndescription: 원래\n---\n\n# 본문 제목\n\n내용\n")
	check(t, h.commit("제목 없는 문서", "knowledge/workspaces/demo/notitle.md"))
	noTitle, err := h.Read("knowledge/workspaces/demo/notitle.md", "")
	check(t, err)
	pinned, err := h.UpdateDoc("knowledge/workspaces/demo/notitle.md", DocInput{Title: Some("본문 제목"), Base: noTitle.Base, By: "agent:test"})
	check(t, err)
	equal(t, metaText(pinned.Meta, "title"), "본문 제목")
}
