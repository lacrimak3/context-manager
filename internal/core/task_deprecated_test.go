package core

import (
	"strings"
	"testing"
)

func TestTaskDeprecatedLifecycleAndLocks(t *testing.T) {
	h := testHome(t)
	task, err := h.TaskAdd("demo", "취소될 작업", TaskInput{
		ID:       Some("cancel-me"),
		Goal:     Some("초기 목표"),
		DoneWhen: Some([]string{"조건 1", "조건 2"}),
		Next:     Some("다음 단계"),
	})
	check(t, err)

	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: Some("invalid")})
	fails(t, err, "deprecated")

	dep, err := h.TaskUpdate("demo", task.ID, TaskInput{Status: Some("deprecated")})
	check(t, err)
	equal(t, dep.Status, "deprecated")
	equal(t, dep.Frontier, false)

	_, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 1}}, true, "human")
	fails(t, err, "폐기된 작업")
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{DoneWhen: Some([]string{"조건 1", "조건 3"})})
	fails(t, err, "폐기된 작업")
	_, err = h.TaskDone("demo", task.ID, "", "human")
	fails(t, err, "다시 열어")

	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Current: Some("방향 전환으로 취소")})
	check(t, err)

	reopened, err := h.TaskUpdate("demo", task.ID, TaskInput{Status: Some("doing")})
	check(t, err)
	equal(t, reopened.Status, "doing")
	equal(t, reopened.CheckTotal, 2)
	equal(t, reopened.CheckDone, 0)
	_, doc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	if !strings.Contains(doc.Body, "방향 전환으로 취소") || !strings.Contains(doc.Body, "초기 목표") {
		t.Fatalf("reopened deprecated task must preserve body:\n%s", doc.Body)
	}
}

func TestTaskDeprecatedVisibilityOrderingAndSearch(t *testing.T) {
	h := testHome(t)
	openTask, err := h.TaskAdd("demo", "열린 작업", TaskInput{
		ID:       Some("t-open"),
		Goal:     Some("열린 목표 depkey"),
		DoneWhen: Some([]string{"완료 1"}),
		Next:     Some("진행"),
	})
	check(t, err)
	doneTask, err := h.TaskAdd("demo", "완료 작업", TaskInput{
		ID:       Some("t-done"),
		Goal:     Some("완료 목표 depkey"),
		DoneWhen: Some([]string{"완료 1"}),
		Next:     Some("끝"),
	})
	check(t, err)
	_, err = h.TaskCheck("demo", doneTask.ID, []CheckItem{{Index: 1}}, true, "human")
	check(t, err)
	_, err = h.TaskDone("demo", doneTask.ID, "완료", "human")
	check(t, err)

	depTask, err := h.TaskAdd("demo", "폐기 작업", TaskInput{
		ID:        Some("t-dep"),
		DependsOn: Some([]string{openTask.ID}),
		Goal:      Some("폐기 목표 depkey"),
	})
	check(t, err)
	_, err = h.TaskUpdate("demo", depTask.ID, TaskInput{Status: Some("deprecated")})
	check(t, err)

	openList, err := h.Tasks("demo")
	check(t, err)
	equal(t, len(openList), 1)
	equal(t, openList[0].ID, openTask.ID)

	allList, err := h.TasksFiltered("demo", "", true)
	check(t, err)
	equal(t, len(allList), 3)
	equal(t, allList[0].ID, openTask.ID)
	equal(t, allList[1].ID, doneTask.ID)
	equal(t, allList[2].ID, depTask.ID)

	choice, _, err := h.TaskNext("demo", "")
	check(t, err)
	equal(t, choice.State, "start")
	equal(t, choice.Task.ID, openTask.ID)

	stats, err := h.Stats()
	check(t, err)
	equal(t, stats["demo"].Tasks, 1)

	overview, err := h.Overview()
	check(t, err)
	for _, sp := range overview.Spaces {
		if sp.ID == "demo" {
			equal(t, sp.Tasks, 1)
		}
	}

	driftIssues, err := h.Validate(Scope{Spaces: []string{"demo"}}, true)
	check(t, err)
	for _, iss := range driftIssues {
		if iss.Path == depTask.Path && iss.Code == "empty_task_section" {
			t.Fatalf("deprecated task must not trigger empty_task_section: %+v", iss)
		}
	}

	resDefault, err := h.Search(SearchOptions{Query: "include:tasks depkey", Scope: Scope{Spaces: []string{"demo"}}})
	check(t, err)
	for _, item := range resDefault.Items {
		if item.Path == depTask.Path {
			t.Fatalf("deprecated task must be excluded from default include:tasks search: %+v", resDefault.Items)
		}
	}

	resIncDep, err := h.Search(SearchOptions{Query: "include:tasks include:deprecated depkey", Scope: Scope{Spaces: []string{"demo"}}})
	check(t, err)
	foundDep := false
	for _, item := range resIncDep.Items {
		if item.Path == depTask.Path {
			foundDep = true
		}
	}
	if !foundDep {
		t.Fatalf("include:tasks include:deprecated must include deprecated task: %+v", resIncDep.Items)
	}

	resStatusDep, err := h.Search(SearchOptions{Query: "include:tasks status:deprecated depkey", Scope: Scope{Spaces: []string{"demo"}}})
	check(t, err)
	equal(t, len(resStatusDep.Items), 1)
	equal(t, resStatusDep.Items[0].Path, depTask.Path)

	resBlocked, err := h.Search(SearchOptions{Query: "include:tasks include:deprecated status:blocked depkey", Scope: Scope{Spaces: []string{"demo"}}})
	check(t, err)
	equal(t, len(resBlocked.Items), 0)
}

func TestTaskDeprecatedSpecAndDependencyIntegration(t *testing.T) {
	h := testHome(t)
	spec, err := h.SpecAdd("demo", "dep-spec", "폐기 연동 스펙", SpecInput{
		Status:       Some("active"),
		Intent:       Some("의도"),
		Requirements: Some([]string{"요구 1", "요구 2"}),
		Decisions:    Some([]string{"결정 1"}),
		Verification: Some("검증"),
		By:           "human",
		Verify:       true,
	})
	check(t, err)

	taskA, err := h.TaskAdd("demo", "구현 작업", TaskInput{
		ID:       Some("task-a"),
		Spec:     Some(spec.ID),
		Covers:   Some([]string{"R1"}),
		Goal:     Some("R1 구현"),
		DoneWhen: Some([]string{"테스트 통과"}),
		Next:     Some("실행"),
	})
	check(t, err)
	taskB, err := h.TaskAdd("demo", "취소 작업", TaskInput{
		ID:       Some("task-b"),
		Spec:     Some(spec.ID),
		Covers:   Some([]string{"R2"}),
		Goal:     Some("R2 구현"),
		DoneWhen: Some([]string{"미체크"}),
		Next:     Some("실행"),
	})
	check(t, err)
	_, err = h.TaskUpdate("demo", taskB.ID, TaskInput{Status: Some("deprecated")})
	check(t, err)

	taskC, err := h.TaskAdd("demo", "후속 작업", TaskInput{
		ID:        Some("task-c"),
		DependsOn: Some([]string{taskB.ID}),
		Goal:      Some("후속"),
		DoneWhen:  Some([]string{"조건"}),
		Next:      Some("실행"),
	})
	check(t, err)

	shownC, _, err := h.TaskShow("demo", taskC.ID)
	check(t, err)
	equal(t, shownC.Blocked, true)
	equal(t, len(shownC.OpenDeps), 1)
	equal(t, shownC.OpenDeps[0], taskB.ID)

	driftIssues, err := h.Validate(Scope{Spaces: []string{"demo"}}, true)
	check(t, err)
	foundUncovered, foundDepWarn := false, false
	for _, iss := range driftIssues {
		if iss.Path == spec.Path && iss.Code == "uncovered_requirement" && strings.Contains(iss.Message, "R2") {
			foundUncovered = true
		}
		if iss.Path == taskC.Path && iss.Code == "deprecated_dependency" && strings.Contains(iss.Message, taskB.ID) {
			foundDepWarn = true
		}
	}
	if !foundUncovered {
		t.Fatalf("expected uncovered_requirement for R2 when task-b is deprecated: %+v", driftIssues)
	}
	if !foundDepWarn {
		t.Fatalf("expected deprecated_dependency warning on task-c: %+v", driftIssues)
	}

	_, err = h.DeleteDoc(taskB.Path, "", "")
	fails(t, err, "선행 작업으로 참조")

	_, err = h.TaskCheck("demo", taskA.ID, []CheckItem{{Index: 1}}, true, "human")
	check(t, err)
	doneRes, err := h.TaskDone("demo", taskA.ID, "완료", "human")
	check(t, err)
	equal(t, doneRes.SpecReady, true)

	shownSpec, _, _, err := h.SpecShow("demo", spec.ID)
	check(t, err)
	equal(t, shownSpec.TasksTotal, 1)
	equal(t, shownSpec.TasksDone, 1)
	equal(t, shownSpec.TasksOpen, 0)
	equal(t, len(shownSpec.Coverage["R2"]), 0)
	equal(t, len(shownSpec.Uncovered), 1)
	equal(t, shownSpec.Uncovered[0], "R2")

	_, err = h.SpecDone("demo", spec.ID)
	check(t, err)

	_, err = h.TaskUpdate("demo", taskB.ID, TaskInput{Current: Some("사유 메모")})
	check(t, err)
	specDoc, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specDoc.Status, "done")

	_, err = h.TaskUpdate("demo", taskB.ID, TaskInput{Status: Some("todo")})
	check(t, err)
	specDoc, err = h.Read(spec.Path, "")
	check(t, err)
	equal(t, specDoc.Status, "active")

	rmSpec, err := h.SpecAdd("demo", "rm-spec", "삭제 스펙", SpecInput{Status: Some("active")})
	check(t, err)
	rmTask, err := h.TaskAdd("demo", "삭제 스펙 폐기 작업", TaskInput{Spec: Some(rmSpec.ID)})
	check(t, err)
	_, err = h.TaskUpdate("demo", rmTask.ID, TaskInput{Status: Some("deprecated")})
	check(t, err)
	_, err = h.SpecRemove("demo", rmSpec.ID, "정리")
	check(t, err)
}
