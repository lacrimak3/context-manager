package contract

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"ctm/internal/core"
	"ctm/internal/plugins/defaults"
)

type doneReopenFixture struct {
	home     core.Home
	draftDoc string
	specPath string
	taskPath string
}

func seedDoneReopenHome(t *testing.T) doneReopenFixture {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}.WithPlugins(defaults.Registry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	draft, err := h.WriteDoc("demo", "draft-policy.md", core.DocInput{
		Type:        core.Some("policy"),
		Title:       core.Some("초안 정책"),
		Description: core.Some("드래프트 노출 검증"),
		Status:      core.Some("draft"),
		Body:        core.Some("초안 정책 본문 내용"),
		By:          "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := h.WriteDoc("demo", "specs/ship/spec.md", core.DocInput{
		Type:   core.Some("spec"),
		Title:  core.Some("배포 스펙"),
		Status: core.Some("active"),
		Meta:   map[string]any{"x-id": "ship"},
		Body:   core.Some("# 배포 스펙\n\n## 요구사항\n- **R1**: 배포 자동화\n\n## 미정 사항\n- [ ] **Q1**: 롤백 기준\n"),
		By:     "human",
		Verify: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := h.WriteDoc("demo", "tasks/ship-task.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("배포 작업"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "ship-task", "x-spec": "ship", "x-covers": []string{"R1"}},
		Body:   core.Some("# 배포 작업\n\n## 완료 조건\n- [ ] 체크 하나\n- [ ] 체크 둘\n"),
		By:     "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return doneReopenFixture{
		home:     h,
		draftDoc: draft.Path,
		specPath: spec.Path,
		taskPath: task.Path,
	}
}

func TestWriteBlockedAndPluginActionsAcrossInterfaces(t *testing.T) {
	f := seedDoneReopenHome(t)

	if code, _, stderr := runCLI(t, f.home.Dir, "write", "--scope", "demo", "--by", "agent:test", "tasks/ship-task.md", "--status", "done"); code == 0 || !strings.Contains(stderr, "체크 하나") || !strings.Contains(stderr, "체크 둘") {
		t.Fatalf("cli task done blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	st, res := runWebReq(t, f.home, http.MethodPost, "/api/doc/update", map[string]any{"path": f.taskPath, "status": "done", "by": "human"})
	if st != http.StatusConflict || res["code"] != "write_blocked" || len(res["issues"].([]any)) != 2 {
		t.Fatalf("web task done blocked mismatch: st=%d res=%+v", st, res)
	}

	if code, _, stderr := runCLI(t, f.home.Dir, "write", "--scope", "demo", "--by", "agent:test", "specs/ship/spec.md", "--status", "done"); code == 0 || !strings.Contains(stderr, "Q1") || !strings.Contains(stderr, "ship-task") {
		t.Fatalf("cli spec done blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	st, res = runWebReq(t, f.home, http.MethodPost, "/api/doc/update", map[string]any{"path": f.specPath, "status": "done", "by": "human"})
	if st != http.StatusConflict || res["code"] != "write_blocked" || len(res["issues"].([]any)) != 2 {
		t.Fatalf("web spec done blocked mismatch: st=%d res=%+v", st, res)
	}

	st, res = runWebReq(t, f.home, http.MethodPost, "/api/plugins/task/check", map[string]any{
		"path":    f.taskPath,
		"items":   []map[string]any{{"index": 1}, {"index": 2}},
		"checked": true,
	})
	if st != http.StatusOK || int(res["check_done"].(float64)) != 2 {
		t.Fatalf("web task check failed: st=%d res=%+v", st, res)
	}
	if st, res = runWebReq(t, f.home, http.MethodPost, "/api/doc/update", map[string]any{"path": f.taskPath, "status": "done", "by": "human"}); st != http.StatusOK {
		t.Fatalf("web task done failed: st=%d res=%+v", st, res)
	}
	st, res = runWebReq(t, f.home, http.MethodPost, "/api/plugins/spec/resolve", map[string]any{
		"path":   f.specPath,
		"qid":    "Q1",
		"answer": "자동 롤백",
	})
	if st != http.StatusOK {
		t.Fatalf("web spec resolve failed: st=%d res=%+v", st, res)
	}
	if st, res = runWebReq(t, f.home, http.MethodPost, "/api/doc/update", map[string]any{"path": f.specPath, "status": "done", "by": "human"}); st != http.StatusOK {
		t.Fatalf("web spec done failed: st=%d res=%+v", st, res)
	}
	if st, res = runWebReq(t, f.home, http.MethodPost, "/api/doc/update", map[string]any{"path": f.specPath, "status": "active", "by": "human"}); st != http.StatusOK {
		t.Fatalf("web spec reopen failed: st=%d res=%+v", st, res)
	}
}

func TestDraftVisibilityAcrossInterfaces(t *testing.T) {
	f := seedDoneReopenHome(t)
	_, err := f.home.WriteDoc("demo", "start.md", core.DocInput{
		Type:        core.Some("concept"),
		Title:       core.Some("진입 초안"),
		Description: core.Some("초안 진입 문서"),
		Status:      core.Some("draft"),
		Body:        core.Some("진입 초안 본문"),
		By:          "agent:test",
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
	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/start?workspace=demo&preview=1", nil); st != http.StatusOK || !strings.Contains(res["content"].(string), "진입 초안 본문") {
		t.Fatalf("web start preview mismatch: st=%d res=%+v", st, res)
	}
	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/search?q=%EC%B4%88%EC%95%88", nil); st != http.StatusOK || len(res["items"].([]any)) != 2 {
		t.Fatalf("web default search should include draft doc: st=%d res=%+v", st, res)
	}
	if st, res := runWebReq(t, f.home, http.MethodGet, "/api/attention/count", nil); st != http.StatusOK || int(res["count"].(float64)) != 0 {
		t.Fatalf("web attention-count should exclude draft doc: st=%d res=%+v", st, res)
	}
}
