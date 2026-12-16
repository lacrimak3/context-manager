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
	doc, err := h.WriteConcept("demo", "base.md", ConceptInput{
		Type:  Some("concept"),
		Title: Some("기준값 문서"),
		Body:  Some("초기 본문"),
	})
	check(t, err)
	spec, err := h.SpecAdd("demo", "base-spec", "기준값 스펙", SpecInput{})
	check(t, err)
	task, err := h.TaskAdd("demo", "기준값 작업", TaskInput{Spec: Some(spec.ID)})
	check(t, err)

	head, err := h.headCommit()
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

	_, sDoc, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	equal(t, sDoc.Base, head)

	_, tDoc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, tDoc.Base, head)

	_, nextDoc, err := h.TaskNext("demo", "")
	check(t, err)
	if nextDoc == nil {
		t.Fatal("expected next task doc")
	}
	equal(t, nextDoc.Base, head)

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

func TestBaseMergeConcept(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "other.md", ConceptInput{
		Type:  Some("concept"),
		Title: Some("다른 문서"),
		Body:  Some("내용"),
	})
	check(t, err)
	beforeDocHead, err := h.headCommit()
	check(t, err)

	doc, err := h.WriteConcept("demo", "doc.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("초기 제목"),
		Description: Some("초기 설명"),
		Tags:        Some([]string{"ops"}),
		Resource:    Some("docs/a.md"),
		Sources:     Some([]SourceRef{{ID: "s1", Resource: "src/a.go"}}),
		Body:        Some("첫 문단\n\n둘째 문단\n\n셋째 문단"),
	})
	check(t, err)

	read1, err := h.Read(doc.Path, "")
	check(t, err)
	base1 := read1.Base

	_, err = h.WriteConcept("demo", "unrelated.md", ConceptInput{
		Type:  Some("concept"),
		Title: Some("무관 문서"),
		Body:  Some("별도 커밋"),
	})
	check(t, err)
	updatedFast, err := h.UpdateConcept(doc.Path, ConceptInput{
		Description: Some("같은 원문 바로 쓰기"),
		Base:        base1,
	})
	check(t, err)
	equal(t, updatedFast.Description, "같은 원문 바로 쓰기")

	read2, err := h.Read(doc.Path, "")
	check(t, err)
	base2 := read2.Base

	_, err = h.UpdateConcept(doc.Path, ConceptInput{
		Description: Some("세션B 설명"),
		Body:        Some("첫 문단(세션B)\n\n둘째 문단\n\n셋째 문단"),
	})
	check(t, err)

	merged, err := h.UpdateConcept(doc.Path, ConceptInput{
		Type:        Some("concept"),
		Title:       Some("세션A 제목"),
		Description: Some("같은 원문 바로 쓰기"),
		Tags:        Some([]string{"ops", "merged"}),
		Resource:    Some("docs/a.md"),
		Status:      Some("active"),
		Sources:     Some([]SourceRef{{ID: "s1", Resource: "src/a.go"}}),
		Body:        Some("첫 문단\n\n둘째 문단\n\n셋째 문단(세션A)"),
		Base:        base2,
	})
	check(t, err)
	equal(t, merged.Title, "세션A 제목")
	equal(t, merged.Description, "세션B 설명")
	if !slices.Equal(merged.Tags, []string{"ops", "merged"}) {
		t.Fatalf("unexpected tags: %v", merged.Tags)
	}
	if !strings.Contains(merged.Body, "첫 문단(세션B)") || !strings.Contains(merged.Body, "셋째 문단(세션A)") {
		t.Fatalf("expected 3-way merged body:\n%s", merged.Body)
	}

	read3, err := h.Read(doc.Path, "")
	check(t, err)
	base3 := read3.Base
	_, err = h.UpdateConcept(doc.Path, ConceptInput{
		Title: Some("충돌 제목 B"),
		Body:  Some("첫 문단(충돌B)\n\n둘째 문단\n\n셋째 문단(세션A)"),
	})
	check(t, err)
	beforeConflict := h.mustRead(t, doc.Path)
	_, err = h.UpdateConcept(doc.Path, ConceptInput{
		Title: Some("충돌 제목 A"),
		Body:  Some("첫 문단(충돌A)\n\n둘째 문단\n\n셋째 문단(세션A)"),
		Base:  base3,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || !slices.Contains(ce.Conflicts, "제목") || !slices.Contains(ce.Conflicts, "본문") {
		t.Fatalf("expected title and body conflicts, got %#v", err)
	}
	equal(t, h.mustRead(t, doc.Path), beforeConflict)

	_, err = h.UpdateConcept(doc.Path, ConceptInput{
		Title: Some("충돌 제목 A"),
		Base:  base3,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("re-save with same stale base should still conflict, got %v", err)
	}

	read4, err := h.Read(doc.Path, "")
	check(t, err)
	base4 := read4.Base
	_, err = h.UpdateConcept(doc.Path, ConceptInput{Description: Some("보지 못한 변경")})
	check(t, err)
	_, err = h.UpdateConcept(doc.Path, ConceptInput{
		Title:  Some("확인 승격 시도"),
		By:     "human",
		Verify: true,
		Base:   base4,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict when Verify=true after content change, got %v", err)
	}
	ce = nil
	if !errors.As(err, &ce) || !slices.Contains(ce.Conflicts, "확인") {
		t.Fatalf("expected verify conflict, got %#v", err)
	}

	read5, err := h.Read(doc.Path, "")
	check(t, err)
	base5 := read5.Base
	_, err = h.VerifyDoc(doc.Path, "", "agent:ci", "", "자동 확인")
	check(t, err)
	verifiedAfterOnlyVerify, err := h.UpdateConcept(doc.Path, ConceptInput{
		Title:  Some("확인 기록 외 변경 없음"),
		By:     "human",
		Verify: true,
		Base:   base5,
	})
	check(t, err)
	equal(t, verifiedAfterOnlyVerify.Title, "확인 기록 외 변경 없음")
	equal(t, verifiedAfterOnlyVerify.Trust, TrustHumanReviewed)
	if len(verifiedAfterOnlyVerify.Verified) != 1 || verifiedAfterOnlyVerify.Verified[0].By != "human" {
		t.Fatalf("expected latest single verified entry, got %+v", verifiedAfterOnlyVerify.Verified)
	}

	_, err = h.UpdateConcept(doc.Path, ConceptInput{Title: Some("없는 커밋"), Base: "deadbeefdeadbeefdeadbeefdeadbeefdeadbeef"})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("missing base commit should conflict, got %v", err)
	}
	_, err = h.UpdateConcept(doc.Path, ConceptInput{Title: Some("당시 없음"), Base: beforeDocHead})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("doc missing at base commit should conflict, got %v", err)
	}
	_, err = h.WriteConcept("demo", "brand-new.md", ConceptInput{Title: Some("신규"), Base: base5})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("new doc with base should conflict, got %v", err)
	}

	read6, err := h.Read(doc.Path, "")
	check(t, err)
	uncommitted := strings.Replace(read6.Source, "보지 못한 변경", "커밋 안 된 수정", 1)
	write(t, h, doc.Path, uncommitted)
	mergedUncommitted, err := h.UpdateConcept(doc.Path, ConceptInput{
		Resource: Some("docs/uncommitted-safe.md"),
		Base:     read6.Base,
	})
	check(t, err)
	equal(t, mergedUncommitted.Description, "커밋 안 된 수정")
	equal(t, mergedUncommitted.Resource, "docs/uncommitted-safe.md")

	write(t, h, "knowledge/workspaces/demo/notitle.md", "---\ntype: concept\ndescription: 원래 설명\n---\n\n# 본문 제목\n\n내용\n")
	check(t, h.commit("제목 없는 문서", "knowledge/workspaces/demo/notitle.md"))
	noTitleRead, err := h.Read("knowledge/workspaces/demo/notitle.md", "")
	check(t, err)
	_, err = h.UpdateConcept("knowledge/workspaces/demo/notitle.md", ConceptInput{Description: Some("바뀐 설명")})
	check(t, err)
	mergedNoTitle, err := h.UpdateConcept("knowledge/workspaces/demo/notitle.md", ConceptInput{
		Title:       Some("본문 제목"),
		Description: Some("원래 설명"),
		Tags:        Some([]string{"safe"}),
		Base:        noTitleRead.Base,
	})
	check(t, err)
	equal(t, mergedNoTitle.Description, "바뀐 설명")
	if !slices.Equal(mergedNoTitle.Tags, []string{"safe"}) {
		t.Fatalf("expected tags applied without false title conflict, got %v", mergedNoTitle.Tags)
	}

	noBaseUpdated, err := h.WriteConcept("demo", "doc.md", ConceptInput{Description: Some("기준값 없는 부분 수정")})
	check(t, err)
	equal(t, noBaseUpdated.Description, "기준값 없는 부분 수정")
	equal(t, noBaseUpdated.Resource, "docs/uncommitted-safe.md")
}

func TestBaseMergeSpec(t *testing.T) {
	h := testHome(t)
	spec, err := h.SpecAdd("demo", "merge-spec", "병합 스펙", SpecInput{
		Description:  Some("초기 설명"),
		Intent:       Some("초기 의도"),
		Requirements: Some([]string{"R1: 첫 요구사항"}),
		Decisions:    Some([]string{"D1: 첫 결정"}),
		Questions:    Some([]string{"Q1: 열린 질문"}),
		Verification: Some("초기 검증"),
	})
	check(t, err)

	_, sDoc1, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	base1 := sDoc1.Base

	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{Intent: Some("세션B 의도")})
	check(t, err)

	merged, err := h.SpecUpdate("demo", spec.ID, SpecInput{
		Verification: Some("세션A 검증"),
		Decisions:    Some([]string{"D1: 첫 결정", "둘째 결정"}),
		Base:         base1,
	})
	check(t, err)
	_, sDocAfter, _, err := h.SpecShow("demo", merged.ID)
	check(t, err)
	if !strings.Contains(sDocAfter.Body, "세션B 의도") || !strings.Contains(sDocAfter.Body, "세션A 검증") || !strings.Contains(sDocAfter.Body, "**D2**: 둘째 결정") {
		t.Fatalf("expected merged spec sections:\n%s", sDocAfter.Body)
	}

	base2 := sDocAfter.Base
	_, err = h.SpecResolveQuestion("demo", spec.ID, "Q1", "확정", "human")
	check(t, err)
	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{
		Questions: Some([]string{"Q1: 다른 질문 수정"}),
		Base:      base2,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict on overlapping question update, got %v", err)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || !slices.Contains(ce.Conflicts, "미정 사항") {
		t.Fatalf("expected question conflict, got %#v", err)
	}

	_, sDoc3, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	base3 := sDoc3.Base
	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{Description: Some("세션B 설명")})
	check(t, err)
	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{
		Title:  Some("확인 승격 차단"),
		By:     "human",
		Verify: true,
		Base:   base3,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected verify conflict on spec, got %v", err)
	}

	_, sDoc4, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	base4 := sDoc4.Base
	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{Intent: Some("본문 병합 의도 B")})
	check(t, err)
	bodyWithA := strings.Replace(sDoc4.Body, "세션A 검증", "본문 병합 검증 A", 1)
	_, err = h.SpecUpdate("", spec.Path, SpecInput{
		Body: Some(bodyWithA),
		Base: base4,
	})
	check(t, err)
	_, sDoc5, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	if !strings.Contains(sDoc5.Body, "본문 병합 의도 B") || !strings.Contains(sDoc5.Body, "본문 병합 검증 A") {
		t.Fatalf("expected 3-way merged spec body:\n%s", sDoc5.Body)
	}
}

func TestBaseMergeTask(t *testing.T) {
	h := testHome(t)
	s1, err := h.SpecAdd("demo", "sp-a", "스펙 A", SpecInput{Requirements: Some([]string{"R1: 요구 1"})})
	check(t, err)
	s2, err := h.SpecAdd("demo", "sp-b", "스펙 B", SpecInput{Requirements: Some([]string{"R1: 요구 1"})})
	check(t, err)
	task, err := h.TaskAdd("demo", "병합 작업", TaskInput{
		Spec:     Some(s1.ID),
		Covers:   Some([]string{"R1"}),
		Goal:     Some("초기 목표"),
		Current:  Some("초기 현재"),
		Next:     Some("초기 다음"),
		DoneWhen: Some([]string{"조건 1", "조건 2"}),
	})
	check(t, err)

	_, tDoc1, err := h.TaskShow("demo", task.ID)
	check(t, err)
	base1 := tDoc1.Base

	_, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 1, Text: "조건 1"}}, true, "human")
	check(t, err)

	mergedKeepCheck, err := h.TaskUpdate("", task.Path, TaskInput{
		Title:    Some("병합 작업"),
		Status:   Some("doing"),
		Priority: Some("normal"),
		Spec:     Some(s1.ID),
		Covers:   Some([]string{"R1"}),
		Goal:     Some("초기 목표"),
		Current:  Some("세션A 현재"),
		Next:     Some("초기 다음"),
		DoneWhen: Some([]string{"[ ] 조건 1", "[ ] 조건 2"}),
		Base:     base1,
	})
	check(t, err)
	equal(t, mergedKeepCheck.Status, "doing")
	equal(t, mergedKeepCheck.CheckDone, 1)

	_, err = h.TaskUpdate("", task.Path, TaskInput{
		DoneWhen: Some([]string{"[ ] 조건 1", "[ ] 조건 2", "[ ] 조건 3"}),
		Base:     base1,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("done_when edit overlapping check toggle should conflict, got %v", err)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || !slices.Contains(ce.Conflicts, "완료 조건") {
		t.Fatalf("expected 완료 조건 conflict, got %#v", err)
	}

	_, tDoc2, err := h.TaskShow("demo", task.ID)
	check(t, err)
	base2 := tDoc2.Base
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Spec: Some(s2.ID), Covers: Some([]string{"R1"})})
	check(t, err)
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{
		Spec:   Some("nonexistent-spec"),
		Covers: Some([]string{"R1"}),
		Base:   base2,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("spec conflict should return ErrConflict (409) instead of 400 validation error, got %v", err)
	}

	_, tDoc3, err := h.TaskShow("demo", task.ID)
	check(t, err)
	base3 := tDoc3.Base
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Spec: Some(""), Covers: Some([]string{})})
	check(t, err)
	_, err = h.SpecRemove("demo", s2.ID, "정리")
	check(t, err)
	mergedAfterDetach, err := h.TaskUpdate("", task.Path, TaskInput{
		Spec:   Some(s2.ID),
		Covers: Some([]string{"R1"}),
		Goal:   Some("분리 후 목표 수정"),
		Base:   base3,
	})
	check(t, err)
	equal(t, mergedAfterDetach.Spec, "")
	equal(t, len(mergedAfterDetach.Covers), 0)

	_, tDoc4, err := h.TaskShow("demo", task.ID)
	check(t, err)
	base4 := tDoc4.Base
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Next: Some("다른 변경")})
	check(t, err)
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{
		Spec: Some("still-missing-spec"),
		Base: base4,
	})
	if err == nil || errors.Is(err, ErrConflict) {
		t.Fatalf("post-merge invalid relation should fail with validation error, got %v", err)
	}

	noBaseTask, err := h.TaskUpdate("demo", task.ID, TaskInput{Priority: Some("high")})
	check(t, err)
	equal(t, noBaseTask.Priority, "high")
}
