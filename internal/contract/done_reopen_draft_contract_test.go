package contract

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"ctm/internal/core"
)

type doneReopenFixture struct {
	home     core.Home
	draftDoc string
	specID   string
	specPath string
	taskID   string
	taskPath string
	otherID  string
	otherPth string
}

func seedDoneReopenHome(t *testing.T) doneReopenFixture {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	draft, err := h.WriteConcept("demo", "draft-policy.md", core.ConceptInput{
		Type:        core.Some("policy"),
		Title:       core.Some("초안 정책"),
		Description: core.Some("드래프트 노출 검증"),
		Status:      core.Some("draft"),
		Body:        core.Some("초안 정책 본문 내용"),
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := h.SpecAdd("demo", "ship", "배포 스펙", core.SpecInput{
		Status:       core.Some("active"),
		Requirements: core.Some([]string{"배포 자동화"}),
		Decisions:    core.Some([]string{"단일 바이너리"}),
		Questions:    core.Some([]string{"롤백 기준"}),
		By:           "human",
		Verify:       true,
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := h.TaskAdd("demo", "배포 작업", core.TaskInput{
		Spec:     core.Some(spec.ID),
		Covers:   core.Some([]string{"R1"}),
		DoneWhen: core.Some([]string{"체크 하나", "체크 둘"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	other, err := h.TaskAdd("demo", "별도 작업", core.TaskInput{
		DoneWhen: core.Some([]string{"독립 조건"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return doneReopenFixture{
		home:     h,
		draftDoc: draft.Path,
		specID:   spec.ID,
		specPath: spec.Path,
		taskID:   task.ID,
		taskPath: task.Path,
		otherID:  other.ID,
		otherPth: other.Path,
	}
}

func TestDoneBlockedAndDirectDoneRejectionAcrossInterfaces(t *testing.T) {
	f := seedDoneReopenHome(t)

	if code, _, stderr := runCLI(t, f.home.Dir, "spec", "update", "--scope", "demo", f.specID, "--status", "done"); code == 0 || stderr == "" {
		t.Fatalf("cli direct spec done should fail: code=%d stderr=%q", code, stderr)
	}
	if ok, _, errText := runMCPTool(t, f.home, "spec_update", map[string]any{"scope": "demo", "id": f.specID, "status": "done"}); ok || errText == "" {
		t.Fatalf("mcp direct spec done should fail: ok=%v err=%q", ok, errText)
	}
	if st, _ := runWebReq(t, f.home, http.MethodPost, "/api/spec-update", map[string]any{"path": f.specPath, "status": "done"}); st != http.StatusBadRequest {
		t.Fatalf("web direct spec done expected 400, got %d", st)
	}

	if code, _, stderr := runCLI(t, f.home.Dir, "task", "done", "--scope", "demo", f.taskID); code == 0 || !strings.Contains(stderr, "체크 하나") || !strings.Contains(stderr, "체크 둘") || strings.Contains(stderr, "ctm task check") {
		t.Fatalf("cli task done blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	if ok, _, errText := runMCPTool(t, f.home, "task_done", map[string]any{"scope": "demo", "id": f.taskID}); ok || !strings.Contains(errText, "체크 하나") || !strings.Contains(errText, "체크 둘") || strings.Contains(errText, "ctm task check") {
		t.Fatalf("mcp task done blocked mismatch: ok=%v err=%q", ok, errText)
	}
	st, res := runWebReq(t, f.home, http.MethodPost, "/api/task-done", map[string]any{"path": f.taskPath})
	if st != http.StatusConflict || res["code"] != "done_blocked" || len(res["items"].([]any)) != 2 {
		t.Fatalf("web task done blocked mismatch: st=%d res=%+v", st, res)
	}

	if code, _, stderr := runCLI(t, f.home.Dir, "spec", "done", "--scope", "demo", f.specID); code == 0 || !strings.Contains(stderr, "Q1") || !strings.Contains(stderr, f.taskID) {
		t.Fatalf("cli spec done blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	if ok, _, errText := runMCPTool(t, f.home, "spec_done", map[string]any{"scope": "demo", "id": f.specID}); ok || !strings.Contains(errText, "Q1") || !strings.Contains(errText, f.taskID) {
		t.Fatalf("mcp spec done blocked mismatch: ok=%v err=%q", ok, errText)
	}
	st, res = runWebReq(t, f.home, http.MethodPost, "/api/spec-done", map[string]any{"path": f.specPath})
	if st != http.StatusConflict || res["code"] != "done_blocked" || len(res["items"].([]any)) != 2 {
		t.Fatalf("web spec done blocked mismatch: st=%d res=%+v", st, res)
	}
}

func TestReopenAndDoneRestrictionsAcrossInterfaces(t *testing.T) {
	finishAll := func(t *testing.T, f doneReopenFixture) {
		t.Helper()
		if _, err := f.home.TaskCheck("demo", f.taskID, []core.CheckItem{{Index: 1}, {Index: 2}}, true, "human"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.home.TaskDone("demo", f.taskID, "배포 검증 완료", "human"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.home.SpecResolveQuestion("demo", f.specID, "Q1", "자동 롤백", "human"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.home.VerifyDoc(f.specPath, "", "human", "", "승인"); err != nil {
			t.Fatal(err)
		}
		if _, err := f.home.SpecDone("demo", f.specID); err != nil {
			t.Fatal(err)
		}
	}

	verifyAutoReopen := func(t *testing.T, f doneReopenFixture) {
		t.Helper()
		spec, err := f.home.Read(f.specPath, "")
		if err != nil {
			t.Fatal(err)
		}
		if spec.Status != "active" || spec.Trust != core.TrustHumanReviewed || spec.Demoted {
			t.Fatalf("parent spec should auto-reopen preserving trust: %+v", spec)
		}
		task, taskDoc, err := f.home.TaskShow("demo", f.taskID)
		if err != nil {
			t.Fatal(err)
		}
		if task.Status != "doing" || task.CheckDone != 2 || task.CheckTotal != 2 || !strings.Contains(taskDoc.Body, "배포 검증 완료") {
			t.Fatalf("reopened task should keep checklist and result: %+v\n%s", task, taskDoc.Body)
		}
		hist, err := f.home.History("", "", 1)
		if err != nil || len(hist) == 0 {
			t.Fatalf("expected commit in history: %v", err)
		}
		paths := strings.Join(hist[0].Paths, ",")
		if !strings.Contains(paths, f.taskPath) || !strings.Contains(paths, f.specPath) {
			t.Fatalf("expected single commit with task and spec, got %v", hist[0].Paths)
		}
	}

	t.Run("cli", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		finishAll(t, f)
		if code, _, _ := runCLI(t, f.home.Dir, "task", "uncheck", "--scope", "demo", f.taskID, "1"); code == 0 {
			t.Fatal("cli done task uncheck should fail")
		}
		if code, _, _ := runCLI(t, f.home.Dir, "task", "update", "--scope", "demo", f.otherID, "--spec", f.specID); code == 0 {
			t.Fatal("cli linking open task to done spec should fail")
		}
		if code, _, stderr := runCLI(t, f.home.Dir, "task", "update", "--scope", "demo", f.taskID, "--current", "완료 후 메모"); code != 0 {
			t.Fatalf("cli done task body edit failed: %s", stderr)
		}
		if spec, _ := f.home.Read(f.specPath, ""); spec.Status != "done" {
			t.Fatalf("body-only edit must not reopen parent spec: %s", spec.Status)
		}
		if code, _, stderr := runCLI(t, f.home.Dir, "task", "update", "--scope", "demo", f.taskID, "--status", "doing"); code != 0 {
			t.Fatalf("cli task reopen failed: %s", stderr)
		}
		verifyAutoReopen(t, f)
	})

	t.Run("mcp", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		finishAll(t, f)
		if ok, _, _ := runMCPTool(t, f.home, "task_check", map[string]any{"scope": "demo", "id": f.taskID, "indices": []int{1}, "checked": false}); ok {
			t.Fatal("mcp done task uncheck should fail")
		}
		if ok, _, _ := runMCPTool(t, f.home, "task_update", map[string]any{"scope": "demo", "id": f.otherID, "spec": f.specID}); ok {
			t.Fatal("mcp linking open task to done spec should fail")
		}
		if ok, _, errText := runMCPTool(t, f.home, "task_update", map[string]any{"scope": "demo", "id": f.taskID, "current": "완료 후 메모"}); !ok {
			t.Fatalf("mcp done task body edit failed: %s", errText)
		}
		if spec, _ := f.home.Read(f.specPath, ""); spec.Status != "done" {
			t.Fatalf("body-only edit must not reopen parent spec: %s", spec.Status)
		}
		if ok, _, errText := runMCPTool(t, f.home, "task_update", map[string]any{"scope": "demo", "id": f.taskID, "status": "doing"}); !ok {
			t.Fatalf("mcp task reopen failed: %s", errText)
		}
		verifyAutoReopen(t, f)
	})

	t.Run("web", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		finishAll(t, f)
		if st, _ := runWebReq(t, f.home, http.MethodPost, "/api/task-check", map[string]any{"path": f.taskPath, "items": []map[string]any{{"index": 1}}, "checked": false}); st != http.StatusBadRequest {
			t.Fatalf("web done task uncheck expected 400, got %d", st)
		}
		if st, _ := runWebReq(t, f.home, http.MethodPost, "/api/task-update", map[string]any{"path": f.otherPth, "spec": f.specID}); st != http.StatusBadRequest {
			t.Fatalf("web linking open task to done spec expected 400, got %d", st)
		}
		if st, res := runWebReq(t, f.home, http.MethodPost, "/api/task-update", map[string]any{"path": f.taskPath, "current": "완료 후 메모"}); st != http.StatusOK {
			t.Fatalf("web done task body edit failed: %d %+v", st, res)
		}
		if spec, _ := f.home.Read(f.specPath, ""); spec.Status != "done" {
			t.Fatalf("body-only edit must not reopen parent spec: %s", spec.Status)
		}
		if st, res := runWebReq(t, f.home, http.MethodPost, "/api/task-update", map[string]any{"path": f.taskPath, "status": "doing"}); st != http.StatusOK {
			t.Fatalf("web task reopen failed: %d %+v", st, res)
		}
		verifyAutoReopen(t, f)
	})
}

func TestDraftKnowledgeVisibilityAcrossInterfaces(t *testing.T) {
	f := seedDoneReopenHome(t)
	_, err := f.home.WriteConcept("demo", "start.md", core.ConceptInput{
		Type:        core.Some("concept"),
		Title:       core.Some("진입 초안"),
		Description: core.Some("초안 진입 문서"),
		Status:      core.Some("draft"),
		Body:        core.Some("진입 초안 본문"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if code, out, stderr := runCLI(t, f.home.Dir, "start", "--scope", "demo"); code != 0 || !strings.Contains(out, "진입 초안 본문") || strings.Contains(out, f.draftDoc) {
		t.Fatalf("cli start should include draft start.md only: code=%d out=%s stderr=%s", code, out, stderr)
	}
	if len(runCLIJSON(t, f.home.Dir, "search", "--json", "초안")["items"].([]any)) != 2 {
		t.Fatal("cli default search should include draft doc")
	}

	if ok, res, errText := runMCPTool(t, f.home, "start", map[string]any{"scope": "demo"}); !ok || res["entry"] == nil {
		t.Fatalf("mcp start should include draft start.md: ok=%v res=%+v err=%s", ok, res, errText)
	}
	if ok, res, errText := runMCPTool(t, f.home, "search", map[string]any{"query": "초안"}); !ok || len(res["items"].([]any)) != 2 {
		t.Fatalf("mcp default search should include draft doc: ok=%v res=%+v err=%s", ok, res, errText)
	}

	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/start-preview?scope=demo", nil); st != http.StatusOK || !strings.Contains(res["content"].(string), "진입 초안 본문") || strings.Contains(res["content"].(string), f.draftDoc) {
		t.Fatalf("web start-preview should include draft start.md only: st=%d res=%+v", st, res)
	}
	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/search?q=%EC%B4%88%EC%95%88", nil); st != http.StatusOK || len(res["items"].([]any)) != 2 {
		t.Fatalf("web default search should include draft doc: st=%d res=%+v", st, res)
	}
	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/attention-count", nil); st != http.StatusOK || int(res["count"].(float64)) != 0 {
		t.Fatalf("web attention-count should exclude draft doc: st=%d res=%+v", st, res)
	}
}

func TestTaskDeprecatedContractAcrossInterfaces(t *testing.T) {
	t.Run("cli", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		if code, _, stderr := runCLI(t, f.home.Dir, "task", "update", "--scope", "demo", f.taskID, "--status", "deprecated"); code != 0 {
			t.Fatalf("cli deprecate task failed: %s", stderr)
		}
		if code, _, _ := runCLI(t, f.home.Dir, "task", "check", "--scope", "demo", f.taskID, "1"); code == 0 {
			t.Fatal("cli check on deprecated task should fail")
		}
		if code, _, _ := runCLI(t, f.home.Dir, "task", "done", "--scope", "demo", f.taskID); code == 0 {
			t.Fatal("cli done on deprecated task should fail")
		}
		if len(runCLIJSON(t, f.home.Dir, "search", "--json", "include:tasks 배포")["items"].([]any)) != 0 {
			t.Fatal("cli include:tasks search should exclude deprecated task by default")
		}
		if len(runCLIJSON(t, f.home.Dir, "search", "--json", "include:tasks status:deprecated 배포")["items"].([]any)) != 1 {
			t.Fatal("cli include:tasks status:deprecated should find deprecated task")
		}
		if code, _, stderr := runCLI(t, f.home.Dir, "task", "update", "--scope", "demo", f.taskID, "--status", "doing"); code != 0 {
			t.Fatalf("cli reopen deprecated task failed: %s", stderr)
		}
	})

	t.Run("mcp", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		if ok, _, errText := runMCPTool(t, f.home, "task_update", map[string]any{"scope": "demo", "id": f.taskID, "status": "deprecated"}); !ok {
			t.Fatalf("mcp deprecate task failed: %s", errText)
		}
		if ok, _, _ := runMCPTool(t, f.home, "task_check", map[string]any{"scope": "demo", "id": f.taskID, "indices": []int{1}, "checked": true}); ok {
			t.Fatal("mcp check on deprecated task should fail")
		}
		if ok, _, _ := runMCPTool(t, f.home, "task_done", map[string]any{"scope": "demo", "id": f.taskID}); ok {
			t.Fatal("mcp done on deprecated task should fail")
		}
		if ok, res, errText := runMCPTool(t, f.home, "search", map[string]any{"query": "include:tasks status:deprecated 배포"}); !ok || len(res["items"].([]any)) != 1 {
			t.Fatalf("mcp search deprecated task failed: ok=%v res=%+v err=%s", ok, res, errText)
		}
		if ok, _, errText := runMCPTool(t, f.home, "task_update", map[string]any{"scope": "demo", "id": f.taskID, "status": "doing"}); !ok {
			t.Fatalf("mcp reopen deprecated task failed: %s", errText)
		}
	})

	t.Run("web", func(t *testing.T) {
		f := seedDoneReopenHome(t)
		if st, res := runWebReq(t, f.home, http.MethodPost, "/api/task-update", map[string]any{"path": f.taskPath, "status": "deprecated"}); st != http.StatusOK {
			t.Fatalf("web deprecate task failed: %d %+v", st, res)
		}
		if st, _ := runWebReq(t, f.home, http.MethodPost, "/api/task-check", map[string]any{"path": f.taskPath, "items": []map[string]any{{"index": 1}}, "checked": true}); st != http.StatusBadRequest {
			t.Fatalf("web check on deprecated task expected 400, got %d", st)
		}
		if st, _ := runWebReq(t, f.home, http.MethodPost, "/api/task-done", map[string]any{"path": f.taskPath}); st != http.StatusBadRequest {
			t.Fatalf("web done on deprecated task expected 400, got %d", st)
		}
		if st, res := runWebReq(t, f.home, http.MethodPost, "/api/task-update", map[string]any{"path": f.taskPath, "status": "doing"}); st != http.StatusOK {
			t.Fatalf("web reopen deprecated task failed: %d %+v", st, res)
		}
	})
}
