package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func ctmRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := Run(context.Background(), args, &out, &stderr)
	return code, out.String(), stderr.String()
}

func setup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_HOME", filepath.Join(root, "home"))
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	return root
}

func ok(t *testing.T, args ...string) string {
	t.Helper()
	code, out, stderr := ctmRun(t, args...)
	if code != 0 {
		t.Fatalf("ctm %s: exit %d\n%s%s", strings.Join(args, " "), code, out, stderr)
	}
	return out
}

func TestAgentFlow(t *testing.T) {
	root := setup(t)
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: demo") || !strings.Contains(out, "노트 없음") || !strings.Contains(out, "기억 사용법") || !strings.Contains(out, "ctm memo --scope demo") {
		t.Fatalf("start:\n%s", out)
	}
	memo := strings.TrimSpace(ok(t, "memo", "--source", "사용자 발언", "staging DB는 03:00에 초기화된다."))
	if out := ok(t, "search", "초기화"); !strings.Contains(out, memo) || !strings.Contains(out, "메모·미확인") {
		t.Fatalf("search:\n%s", out)
	}
	if out := ok(t, "read", memo); !strings.Contains(out, "03:00") {
		t.Fatalf("read:\n%s", out)
	}
	id := strings.Fields(ok(t, "task", "add", "정렬 수정", "--next", "함수 확인"))[0]
	ok(t, "task", "update", id, "--status", "doing", "--current", "절반 완료")
	if out := ok(t, "task", "next"); !strings.Contains(out, "진행 중인 작업을 이어갑니다") || !strings.Contains(out, "절반 완료") {
		t.Fatalf("task next:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "[doing·normal] 정렬 수정") || !strings.Contains(out, "메모 1개") {
		t.Fatalf("start:\n%s", out)
	}

	if out := ok(t, "tidy", "start"); !strings.Contains(out, "정리 방법") || !strings.Contains(out, "ctm tidy finish --scope demo") {
		t.Fatalf("tidy start carries its own instructions:\n%s", out)
	}
	note := filepath.Join(root, "home", "workspaces", "demo", "notes", "staging.md")
	content := "---\ndescription: staging 초기화 시각\nsource: 사용자 발언\nverified: 2026-11-15\n---\nstaging DB는 03:00에 초기화된다.\n"
	if err := os.WriteFile(note, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
	ok(t, "tidy", "resolve", memo, "--as", "promoted", "--note", "notes/staging.md")
	if out := ok(t, "tidy", "finish"); !strings.Contains(out, "올림 1") || !strings.Contains(out, "검토를 기다립니다") {
		t.Fatalf("tidy finish:\n%s", out)
	}
	if out := ok(t, "review"); !strings.Contains(out, "노트로 올림") || !strings.Contains(out, "추가  workspaces/demo/notes/staging.md") {
		t.Fatalf("review:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "노트 없음") || !strings.Contains(out, "검토 대기 2건") {
		t.Fatalf("unapproved notes stay out of the index:\n%s", out)
	}
	if out := ok(t, "review", "start"); !strings.Contains(out, "검토할 변경 2건") || !strings.Contains(out, "+staging DB는 03:00에 초기화된다.") || !strings.Contains(out, "검토 방법") {
		t.Fatalf("review start shows the changes and how to judge them:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "review", "approve", "--all"); code != 2 || !strings.Contains(stderr, "--reason") {
		t.Fatalf("a decision needs a reason: %d %s", code, stderr)
	}
	if out := ok(t, "review", "approve", "--all", "--scope", "other", "--reason", "확인"); !strings.Contains(out, "변경 없음") {
		t.Fatalf("--all stays inside the scope:\n%s", out)
	}
	if out := ok(t, "review", "approve", "--all", "--reason", "메모와 대조함"); !strings.Contains(out, "승인 2건") {
		t.Fatalf("review approve:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "notes/staging.md — staging 초기화 시각") || strings.Contains(out, "검토 대기") {
		t.Fatalf("approved notes appear in the index:\n%s", out)
	}
	if out := ok(t, "review", "log"); !strings.Contains(out, "  승인  ") || !strings.Contains(out, "이유: 메모와 대조함") {
		t.Fatalf("review log:\n%s", out)
	}
	ok(t, "task", "done", id)
	if out := ok(t, "task", "list"); !strings.Contains(out, "작업 없음") {
		t.Fatalf("task list:\n%s", out)
	}
}

func TestReviewAndSkills(t *testing.T) {
	root := setup(t)
	ok(t, "start")
	note := filepath.Join(root, "home", "workspaces", "demo", "notes", "a.md")
	if err := os.WriteFile(note, []byte("---\ndescription: 설명 한 줄\nsource: 근거\nverified: 2026-11-15\n---\n본문\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if out := ok(t, "review", "approve", "--all", "--reason", "직접 확인"); !strings.Contains(out, "승인 1건") {
		t.Fatalf("approve:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "workspaces/demo/notes/a.md — 설명 한 줄") {
		t.Fatalf("approved notes appear in the index:\n%s", out)
	}
	ok(t, "skill", "new", "deploy", "--description", "배포 절차. 배포할 때 사용한다.")
	ok(t, "skill", "on", "own/deploy")
	if _, err := os.Stat(filepath.Join(root, "agents", "deploy", "SKILL.md")); err != nil {
		t.Fatal("an enabled skill is exposed to agents")
	}
	if out := ok(t, "skill", "ls"); !strings.Contains(out, "[켜짐] own/deploy") {
		t.Fatalf("skill ls:\n%s", out)
	}
	ok(t, "skill", "off", "deploy")
	id := strings.Fields(ok(t, "review", "log"))[0]
	if out := ok(t, "review", "undo", id); !strings.Contains(out, "번복했습니다: 승인") {
		t.Fatalf("review undo:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "노트 없음") {
		t.Fatalf("an undone approval leaves the index:\n%s", out)
	}
	if _, err := os.Lstat(filepath.Join(root, "agents", "deploy")); err == nil {
		t.Fatal("a disabled skill is hidden from agents")
	}
}

func TestUsageErrors(t *testing.T) {
	setup(t)
	for _, args := range [][]string{{}, {"task"}, {"memo"}, {"review", "approve"}, {"nope"}} {
		if code, _, _ := ctmRun(t, args...); code != 2 {
			t.Fatalf("ctm %v: exit %d, want 2", args, code)
		}
	}
	t.Setenv("CTM_SCOPE", "")
	if code, _, stderr := ctmRun(t, "start"); code != 2 || !strings.Contains(stderr, "--scope") {
		t.Fatalf("start without a workspace: %d %s", code, stderr)
	}
	if out := ok(t, "setup"); !strings.Contains(out, "ctm start --scope <WORKSPACE_ID>") {
		t.Fatalf("setup:\n%s", out)
	}
	if pages := HelpPages(); len(pages) < 20 {
		t.Fatalf("help pages: %d", len(pages))
	}
}
