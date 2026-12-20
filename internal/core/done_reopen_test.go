package core

import (
	"errors"
	"strings"
	"testing"
)

func TestDraftKnowledgeAttentionAndVisibility(t *testing.T) {
	h := testHome(t)
	draftDoc, err := h.WriteConcept("demo", "draft-guide.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("초안 문서"),
		Description: Some("초안 노출 테스트"),
		Status:      Some("draft"),
		Body:        Some("초안 키워드 본문"),
	})
	check(t, err)

	summary, err := h.Start("demo")
	check(t, err)
	if summary.Entry != nil {
		t.Fatalf("expected nil entry when start.md does not exist, got %+v", summary.Entry)
	}

	draftStart, err := h.WriteConcept("demo", "start.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("진입 초안"),
		Description: Some("초안 진입 문서"),
		Status:      Some("draft"),
		Body:        Some("세션 진입 초안 본문"),
	})
	check(t, err)
	summary, err = h.Start("demo")
	check(t, err)
	if summary.Entry == nil || summary.Entry.Path != draftStart.Path || !strings.Contains(summary.Entry.Body, "세션 진입 초안 본문") {
		t.Fatalf("expected draft start.md in Start summary, got %+v", summary.Entry)
	}

	searchRes, err := h.Search(SearchOptions{Query: "초안", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(searchRes.Items), 2)
	_ = draftDoc

	attn, err := h.Attention(Scope{All: true})
	check(t, err)
	equal(t, attn.Count(), 0)
	overview, err := h.Overview()
	check(t, err)
	equal(t, overview.Attention, 0)
	stats, err := h.Stats()
	check(t, err)
	equal(t, stats["demo"].Attention, 0)
	equal(t, stats["demo"].Unverified, 0)
}

func TestDoneGuardsAndStructuredErrors(t *testing.T) {
	h := testHome(t)
	_, err := h.SpecAdd("demo", "bad-done", "바로 완료 불가", SpecInput{Status: Some("done")})
	fails(t, err, "완료 경로")

	spec, err := h.SpecAdd("demo", "contract-spec", "계약 스펙", SpecInput{
		Status:       Some("active"),
		Requirements: Some([]string{"요구 하나"}),
		Questions:    Some([]string{"미정 하나"}),
		By:           "human",
		Verify:       true,
	})
	check(t, err)
	_, err = h.SpecUpdate("demo", spec.ID, SpecInput{Status: Some("done")})
	fails(t, err, "완료 경로")
	_, err = h.SpecSetStatus(spec.Path, "done")
	fails(t, err, "완료 경로")

	task, err := h.TaskAdd("demo", "계약 작업", TaskInput{
		Spec:     Some(spec.ID),
		Covers:   Some([]string{"R1"}),
		DoneWhen: Some([]string{"항목 A", "항목 B"}),
	})
	check(t, err)

	_, err = h.TaskDone("demo", task.ID, "", "")
	if !errors.Is(err, ErrDoneBlocked) {
		t.Fatalf("expected ErrDoneBlocked for task, got %v", err)
	}
	var taskBlocked *DoneBlockedError
	if !errors.As(err, &taskBlocked) || taskBlocked.Target != "task" || len(taskBlocked.Items) != 2 {
		t.Fatalf("unexpected task DoneBlockedError: %+v", taskBlocked)
	}
	if strings.Contains(err.Error(), "ctm task check") {
		t.Fatalf("core error must not contain CLI command wording: %s", err.Error())
	}

	_, err = h.SpecDone("demo", spec.ID)
	if !errors.Is(err, ErrDoneBlocked) {
		t.Fatalf("expected ErrDoneBlocked for spec, got %v", err)
	}
	var specBlocked *DoneBlockedError
	if !errors.As(err, &specBlocked) || specBlocked.Target != "spec" || len(specBlocked.Items) != 2 {
		t.Fatalf("unexpected spec DoneBlockedError: %+v", specBlocked)
	}
	equal(t, specBlocked.Items[0].Kind, "open_question")
	equal(t, specBlocked.Items[0].ID, "Q1")
	equal(t, specBlocked.Items[1].Kind, "open_task")
	equal(t, specBlocked.Items[1].ID, task.ID)
}

func TestReopenSpecAndTaskLinkage(t *testing.T) {
	h := testHome(t)
	spec, err := h.SpecAdd("demo", "contract-spec", "계약 스펙", SpecInput{
		Status:       Some("active"),
		Requirements: Some([]string{"요구 하나"}),
		By:           "human",
		Verify:       true,
	})
	check(t, err)
	task, err := h.TaskAdd("demo", "계약 작업", TaskInput{
		Spec:     Some(spec.ID),
		Covers:   Some([]string{"R1"}),
		DoneWhen: Some([]string{"항목 A", "항목 B"}),
	})
	check(t, err)
	_, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 1}, {Index: 2}}, true, "human")
	check(t, err)
	_, err = h.TaskDone("demo", task.ID, "작업 완료 요약", "human")
	check(t, err)

	_, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 1}}, false, "human")
	fails(t, err, "완료된 작업")
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{DoneWhen: Some([]string{"항목 A", "항목 C"})})
	fails(t, err, "완료된 작업")

	_, err = h.SpecDone("demo", spec.ID)
	check(t, err)
	_, err = h.TaskAdd("demo", "done 스펙 신규 작업", TaskInput{Spec: Some(spec.ID)})
	fails(t, err, "완료된 스펙")
	otherSpec, err := h.SpecAdd("demo", "other-spec", "별도 스펙", SpecInput{})
	check(t, err)
	otherTask, err := h.TaskAdd("demo", "별도 작업", TaskInput{Spec: Some(otherSpec.ID)})
	check(t, err)
	_, err = h.TaskUpdate("demo", otherTask.ID, TaskInput{Spec: Some(spec.ID)})
	fails(t, err, "완료된 스펙")

	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Current: Some("완료 후 메모"), DoneWhen: Some([]string{"항목 A", "항목 B"})})
	check(t, err)
	specStillDone, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specStillDone.Status, "done")

	reopenedTask, err := h.TaskUpdate("demo", task.ID, TaskInput{Status: Some("doing")})
	check(t, err)
	equal(t, reopenedTask.Status, "doing")
	equal(t, reopenedTask.CheckDone, 2)
	equal(t, reopenedTask.CheckTotal, 2)
	_, taskDoc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	if !strings.Contains(taskDoc.Body, "작업 완료 요약") {
		t.Fatalf("reopened task should preserve result section:\n%s", taskDoc.Body)
	}
	specAutoReopened, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specAutoReopened.Status, "active")
	equal(t, specAutoReopened.Trust, TrustHumanReviewed)
	equal(t, specAutoReopened.Demoted, false)
	hist, err := h.History("", "", 1)
	check(t, err)
	joined := strings.Join(hist[0].Paths, ",")
	if !strings.Contains(joined, task.Path) || !strings.Contains(joined, spec.Path) {
		t.Fatalf("expected single commit with both task and spec, got %v", hist[0].Paths)
	}

	_, err = h.TaskDone("demo", task.ID, "", "human")
	check(t, err)
	_, err = h.SpecDone("demo", spec.ID)
	check(t, err)
	reopenedSpec, err := h.SpecSetStatus(spec.Path, "draft")
	check(t, err)
	equal(t, reopenedSpec.Status, "draft")
	equal(t, reopenedSpec.Trust, TrustHumanReviewed)
	equal(t, reopenedSpec.Demoted, false)
}
