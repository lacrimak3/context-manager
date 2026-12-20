package cli

import (
	"bytes"
	"context"
	"encoding/json"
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
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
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

func TestOKFAgentFlow(t *testing.T) {
	setup(t)
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: demo") || !strings.Contains(out, "ctm -h") || !strings.Contains(out, "ctm read index.md") {
		t.Fatalf("start:\n%s", out)
	}
	if out := ok(t, "write", "staging.md", "--type", "runbook", "--title", "Staging DB", "--description", "staging DB 초기화 시각", "--source", "사용자 발언", "--tag", "ops", "--body", "staging DB는 매일 03:00에 초기화된다."); !strings.Contains(out, "knowledge/workspaces/demo/staging.md") || !strings.Contains(out, "unverified") {
		t.Fatalf("write:\n%s", out)
	}
	if out := ok(t, "search", "초기화"); !strings.Contains(out, "staging.md") || !strings.Contains(out, "runbook") {
		t.Fatalf("search:\n%s", out)
	}
	if out := ok(t, "search", "--json", "#ops 초기화"); !strings.Contains(out, `"items"`) || !strings.Contains(out, `"total": 1`) || !strings.Contains(out, `"parsed"`) || !strings.Contains(out, `"ops"`) {
		t.Fatalf("search json:\n%s", out)
	}
	if out := ok(t, "search", "--scope", "demo"); !strings.Contains(out, "staging.md") {
		t.Fatalf("search filter-only:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "verify", "staging.md"); code != 2 || !strings.Contains(stderr, "--by") {
		t.Fatalf("verify without --by: %d %s", code, stderr)
	}
	if out := ok(t, "verify", "staging.md", "--by", "human:reviewer", "--reason", "운영팀 확인"); !strings.Contains(out, "human-reviewed") {
		t.Fatalf("verify:\n%s", out)
	}
	if out := ok(t, "read", "staging.md"); !strings.Contains(out, "03:00") || !strings.Contains(out, "human-reviewed") {
		t.Fatalf("read:\n%s", out)
	}
	if out := ok(t, "ls", "--type", "runbook", "--trust", "verified", "--tag", "OPS"); !strings.Contains(out, "staging.md") || !strings.Contains(out, "human-reviewed") || !strings.Contains(out, "staging DB 초기화 시각") {
		t.Fatalf("ls filtered:\n%s", out)
	}
	if out := ok(t, "ls", "--trust", "unverified"); !strings.Contains(out, "문서 없음") {
		t.Fatalf("ls unverified:\n%s", out)
	}
	if out := ok(t, "validate", "--drift"); !strings.Contains(out, "문제 없음") {
		t.Fatalf("validate:\n%s", out)
	}
	ok(t, "spec", "add", "sort-fix", "검색 정렬 개선", "--description", "동점 정렬 안정화", "--req", "동점 순서가 일정하다", "--decision", "경로 오름차순으로 동점 해소", "--question", "대소문자 구분 여부")
	ok(t, "spec", "resolve", "sort-fix", "Q1", "대소문자 무시")
	ok(t, "verify", "sort-fix", "--by", "human:reviewer")
	id := strings.Fields(ok(t, "task", "add", "정렬 수정", "--spec", "sort-fix", "--covers", "R1", "--done-when", "동점 테스트 통과", "--next", "internal/ctm/search.go 확인"))[0]
	ok(t, "task", "update", id, "--status", "doing", "--current", "절반 완료")
	if out := ok(t, "task", "next"); !strings.Contains(out, "진행 중인 작업을 이어갑니다") || !strings.Contains(out, "절반 완료") {
		t.Fatalf("task next:\n%s", out)
	}
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: demo") || strings.Contains(out, "sort-fix") || strings.Contains(out, "staging.md") {
		t.Fatalf("start:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "task", "done", id); code != 1 || !strings.Contains(stderr, "미완료 항목") {
		t.Fatalf("task done with unchecked items should fail: %d %s", code, stderr)
	}
	ok(t, "task", "check", id, "1")
	if out := ok(t, "task", "done", id); !strings.Contains(out, "ctm spec done") {
		t.Fatalf("task done:\n%s", out)
	}
	if out := ok(t, "spec", "done", "sort-fix"); !strings.Contains(out, "D1") {
		t.Fatalf("spec done:\n%s", out)
	}
	if out := ok(t, "task", "list"); !strings.Contains(out, "작업 없음") {
		t.Fatalf("task list:\n%s", out)
	}
}

func TestHistoryRevertAndSkills(t *testing.T) {
	root := setup(t)
	ok(t, "write", "a.md", "--type", "concept", "--title", "A", "--description", "첫 설명", "--body", "첫 본문")
	ok(t, "write", "a.md", "--body", "바뀐 본문")
	hist := ok(t, "history", "a.md")
	commitID := strings.Fields(hist)[0]
	if out := ok(t, "revert", commitID); !strings.Contains(out, "되돌렸습니다") {
		t.Fatalf("revert:\n%s", out)
	}
	if out := ok(t, "read", "a.md"); !strings.Contains(out, "첫 본문") {
		t.Fatalf("read after revert:\n%s", out)
	}
	ok(t, "skill", "new", "deploy", "--description", "배포 절차. 배포할 때 사용한다.")
	ok(t, "skill", "on", "own/deploy")
	if _, err := os.Stat(filepath.Join(root, "agents", "deploy", "SKILL.md")); err != nil {
		t.Fatal("an enabled skill is exposed to agents")
	}
	ok(t, "skill", "off", "deploy")
	if _, err := os.Lstat(filepath.Join(root, "agents", "deploy")); err == nil {
		t.Fatal("a disabled skill is hidden from agents")
	}
}

func TestUsageErrors(t *testing.T) {
	root := setup(t)
	for _, args := range [][]string{{}, {"spec"}, {"task"}, {"bind"}, {"setup"}, {"write"}, {"verify"}, {"migrate"}, {"nope"}} {
		if code, _, _ := ctmRun(t, args...); code != 2 {
			t.Fatalf("ctm %v: exit %d, want 2", args, code)
		}
	}
	t.Setenv("CTM_SCOPE", "")
	if code, _, stderr := ctmRun(t, "start"); code != 2 || !strings.Contains(stderr, "--scope") {
		t.Fatalf("start without a workspace: %d %s", code, stderr)
	}
	if out := ok(t, "setup", "global"); !strings.Contains(out, "SessionStart") || !strings.Contains(out, "ctm start --if-bound") {
		t.Fatalf("setup global:\n%s", out)
	}
	if out := ok(t, "setup", "workspace"); !strings.Contains(out, "ctm bind set") || !strings.Contains(out, "ctm start") {
		t.Fatalf("setup workspace:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(root, "home")); !os.IsNotExist(err) {
		t.Fatalf("setup subcommands must not initialize CTM_HOME: %v", err)
	}
	pages := HelpPages()
	if len(pages) < 20 {
		t.Fatalf("help pages: %d", len(pages))
	}
	for _, p := range pages {
		if p.Group == "" {
			t.Fatalf("help page missing group: %+v", p)
		}
	}
	rootHelp := ok(t, "-h")
	for _, group := range []string{"탐색 · 조회:", "지식 관리:", "작업 · 스킬:", "점검 · 이력:", "설정 · 운영:"} {
		if !strings.Contains(rootHelp, group) {
			t.Fatalf("root help missing group %q:\n%s", group, rootHelp)
		}
	}
	if !strings.Contains(rootHelp, "--home") || strings.Contains(rootHelp, ".ctm/home") || strings.Contains(rootHelp, "Additional Commands:") || strings.Contains(rootHelp, "\n  info ") {
		t.Fatalf("root help mismatch:\n%s", rootHelp)
	}
	if subHelp := ok(t, "spec", "-h"); strings.Contains(subHelp, "Global Flags:") || strings.Contains(subHelp, "--home") {
		t.Fatalf("subcommand help must not repeat --home:\n%s", subHelp)
	}
	for _, args := range [][]string{{"write", "-h"}, {"spec", "-h"}} {
		out := ok(t, args...)
		for _, want := range []string{"/workspaces/", "/shared/", "/specs/", "/knowledge/", "--source"} {
			if !strings.Contains(out, want) {
				t.Fatalf("ctm %v missing %q:\n%s", args, want, out)
			}
		}
	}
}

func TestStructuredEditVerifyAndCheckText(t *testing.T) {
	setup(t)
	if out := ok(t, "write", "k.md", "--type", "concept", "--title", "초기", "--description", "초기 요약", "--resource", "docs/k.md", "--body", "초기 본문", "--by", "human:reviewer", "--verify"); !strings.Contains(out, "human-reviewed") {
		t.Fatalf("write verify:\n%s", out)
	}
	ok(t, "write", "k.md", "--description", "", "--resource", "")
	readOut := ok(t, "read", "k.md")
	if strings.Contains(readOut, "description:") || strings.Contains(readOut, "resource:") {
		t.Fatalf("clearing fields via CLI flags should remove keys:\n%s", readOut)
	}

	ok(t, "spec", "add", "s1", "검증 스펙", "--verification", "go test ./...", "--by", "human:reviewer", "--verify")
	specOut := ok(t, "spec", "show", "s1")
	if !strings.Contains(specOut, "human-reviewed") || !strings.Contains(specOut, "go test ./...") {
		t.Fatalf("spec add --verification --verify:\n%s", specOut)
	}
	ok(t, "spec", "update", "s1", "--description", "갱신 설명")
	ok(t, "spec", "update", "s1", "--by", "human:reviewer", "--verify")
	if out := ok(t, "spec", "show", "s1"); !strings.Contains(out, "human-reviewed") || strings.Contains(out, "demoted") {
		t.Fatalf("expected human-reviewed after verify-only spec update:\n%s", out)
	}

	if code, _, stderr := ctmRun(t, "task", "add", "스펙 없음"); code != 1 || !strings.Contains(stderr, "--spec") {
		t.Fatalf("task add without --spec should fail: code=%d stderr=%s", code, stderr)
	}
	id := strings.Fields(ok(t, "task", "add", "체크 대조", "--spec", "s1", "--done-when", "항목 하나", "--done-when", "항목 둘"))[0]
	if code, _, stderr := ctmRun(t, "task", "check", id, "1", "2", "--text", "항목 하나"); code != 2 || !strings.Contains(stderr, "--text") {
		t.Fatalf("mismatched --text count should be usage error: code=%d stderr=%s", code, stderr)
	}
	if code, _, stderr := ctmRun(t, "task", "check", id, "1", "--text", "틀린 항목"); code != 1 || !strings.Contains(stderr, "완료 조건") {
		t.Fatalf("mismatched --text content should fail with conflict: code=%d stderr=%s", code, stderr)
	}
	if out := ok(t, "task", "check", id, "1", "2", "--text", "항목 하나", "--text", "항목 둘"); !strings.Contains(out, "2/2") {
		t.Fatalf("matching --text should check items:\n%s", out)
	}
	if out := ok(t, "task", "uncheck", id, "2", "--text", "항목 둘"); !strings.Contains(out, "1/2") {
		t.Fatalf("matching --text uncheck should succeed:\n%s", out)
	}
	for _, helpArgs := range [][]string{{"write", "-h"}, {"spec", "update", "-h"}, {"task", "update", "-h"}} {
		if out := ok(t, helpArgs...); !strings.Contains(out, "--base") {
			t.Fatalf("%v should document --base:\n%s", helpArgs, out)
		}
	}
	if out := ok(t, "start"); strings.Contains(out, "--base") {
		t.Fatalf("start output must not mention --base:\n%s", out)
	}
}

func TestAuthoringGuidesAndSpecStdin(t *testing.T) {
	setup(t)
	specGuide := ok(t, "spec", "guide")
	for _, want := range []string{"스펙 작성 기준", "범위 밖", "저장 전 체크리스트", "작성 예시"} {
		if !strings.Contains(specGuide, want) {
			t.Fatalf("spec guide missing %q:\n%s", want, specGuide)
		}
	}
	if strings.Contains(specGuide, "internal/") {
		t.Fatalf("spec guide must not expose internal paths:\n%s", specGuide)
	}
	taskGuide := ok(t, "task", "guide")
	for _, want := range []string{"작업 분할 및 작성 기준", "분할 전 점검", "저장 전 체크리스트", "작성 예시"} {
		if !strings.Contains(taskGuide, want) {
			t.Fatalf("task guide missing %q:\n%s", want, taskGuide)
		}
	}
	if strings.Contains(taskGuide, "internal/") {
		t.Fatalf("task guide must not expose internal paths:\n%s", taskGuide)
	}
	startOut := ok(t, "start")
	if !strings.Contains(startOut, "ctm -h") || strings.Contains(startOut, "ctm spec guide") || strings.Contains(startOut, "ctm task guide") || strings.Contains(startOut, "--base") {
		t.Fatalf("start guide pointers:\n%s", startOut)
	}
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"spec", "-h"}, "ctm spec guide"},
		{[]string{"spec", "add", "-h"}, "--file -"},
		{[]string{"task", "-h"}, "ctm task guide"},
		{[]string{"task", "add", "-h"}, "ctm task guide"},
	} {
		if out := ok(t, tc.args...); !strings.Contains(out, tc.want) {
			t.Fatalf("%v missing %q:\n%s", tc.args, tc.want, out)
		}
	}

	runWithStdin := func(input string, args ...string) (string, string, error) {
		var out, stderr bytes.Buffer
		cmd := NewCommand(&out, &stderr)
		cmd.SetIn(strings.NewReader(input))
		cmd.SetArgs(args)
		err := cmd.ExecuteContext(context.Background())
		return out.String(), stderr.String(), err
	}
	specBody := "# 스펙 본문\n\n## 의도\n표준 입력으로 작성한다.\n\n## 요구사항\n- **R1**: stdin 본문 반영\n"
	if out, _, err := runWithStdin(specBody, "spec", "add", "stdin-spec", "스펙 본문", "--file", "-"); err != nil || !strings.Contains(out, "stdin-spec") {
		t.Fatalf("spec add --file -: err=%v out=%s", err, out)
	}
	if out := ok(t, "spec", "show", "stdin-spec"); !strings.Contains(out, "표준 입력으로 작성한다.") || !strings.Contains(out, "stdin 본문 반영") {
		t.Fatalf("spec show after stdin add:\n%s", out)
	}
	updatedBody := "# 스펙 본문\n\n## 의도\n표준 입력으로 갱신한다.\n\n## 요구사항\n- **R1**: stdin 갱신 반영\n"
	if out, _, err := runWithStdin(updatedBody, "spec", "update", "stdin-spec", "--file", "-"); err != nil || !strings.Contains(out, "stdin-spec") {
		t.Fatalf("spec update --file -: err=%v out=%s", err, out)
	}
	if out := ok(t, "spec", "show", "stdin-spec"); !strings.Contains(out, "표준 입력으로 갱신한다.") {
		t.Fatalf("spec show after stdin update:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "spec", "add", "bad-combo", "중복", "--body", "본문", "--file", "-"); code != 2 || !strings.Contains(stderr, "--body") {
		t.Fatalf("spec add --body --file - should be usage error: code=%d stderr=%s", code, stderr)
	}
	if code, _, _ := ctmRun(t, "spec", "add", "missing-file", "없는파일", "--file", "/no/such/spec.md"); code != 1 {
		t.Fatalf("spec add missing file: code=%d, want 1", code)
	}
	if out, _, err := runWithStdin("# 지식 본문\n\n표준 입력 지식 내용\n", "write", "stdin-note.md", "--type", "concept", "--title", "표준 입력 지식", "--file", "-"); err != nil || !strings.Contains(out, "stdin-note.md") {
		t.Fatalf("write --file -: err=%v out=%s", err, out)
	}
	if out := ok(t, "read", "stdin-note.md"); !strings.Contains(out, "표준 입력 지식 내용") {
		t.Fatalf("read after write --file -:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "write", "bad-combo.md", "--body", "본문", "--file", "-"); code != 2 || !strings.Contains(stderr, "--body") {
		t.Fatalf("write --body --file - should be usage error: code=%d stderr=%s", code, stderr)
	}
}

func TestStartEntryAndLs(t *testing.T) {
	setup(t)
	ok(t, "write", "start.md", "--type", "concept", "--title", "진입 문서", "--body", "매 세션 시작 핵심 규칙")
	ok(t, "write", "arch/auth.md", "--type", "decision", "--title", "인증 설계", "--body", "세션 쿠키")
	ok(t, "write", "--scope", "shared", "rules.md", "--type", "policy", "--title", "공용 규칙", "--body", "공용 본문")

	startOut := ok(t, "start")
	if !strings.Contains(startOut, "워크스페이스: demo") || !strings.Contains(startOut, "매 세션 시작 핵심 규칙") || !strings.Contains(startOut, "ctm -h") || strings.Contains(startOut, "auth.md") {
		t.Fatalf("start output:\n%s", startOut)
	}
	startJSON := ok(t, "start", "--json")
	if !strings.Contains(startJSON, `"shared_index_path"`) || !strings.Contains(startJSON, `"entry"`) {
		t.Fatalf("start json:\n%s", startJSON)
	}

	lsDemo := ok(t, "ls", "--scope", "demo")
	if !strings.Contains(lsDemo, "knowledge/workspaces/demo/arch/") || !strings.Contains(lsDemo, "knowledge/workspaces/demo/index.md") || !strings.Contains(lsDemo, "knowledge/workspaces/demo/start.md") || strings.Contains(lsDemo, "auth.md") {
		t.Fatalf("ls demo:\n%s", lsDemo)
	}
	lsArch := ok(t, "ls", "--scope", "demo", "arch")
	if !strings.Contains(lsArch, "knowledge/workspaces/demo/arch/auth.md") || !strings.Contains(lsArch, "knowledge/workspaces/demo/arch/index.md") {
		t.Fatalf("ls demo arch:\n%s", lsArch)
	}
	lsRec := ok(t, "ls", "--scope", "demo", "-R")
	if !strings.Contains(lsRec, "auth.md") || !strings.Contains(lsRec, "start.md") || strings.Contains(lsRec, "[폴더") {
		t.Fatalf("ls demo -R:\n%s", lsRec)
	}
	lsRoot := ok(t, "ls", "--scope", "all")
	if !strings.Contains(lsRoot, "knowledge/shared/") || !strings.Contains(lsRoot, "knowledge/workspaces/") || !strings.Contains(lsRoot, "knowledge/index.md") {
		t.Fatalf("ls root:\n%s", lsRoot)
	}
	lsJSON := ok(t, "ls", "--scope", "demo", "--json")
	if !strings.Contains(lsJSON, `"folders"`) || !strings.Contains(lsJSON, `"docs"`) {
		t.Fatalf("ls json:\n%s", lsJSON)
	}
	if code, _, _ := ctmRun(t, "ls", "--scope", "demo", ".."); code != 1 {
		t.Fatalf("ls traversal should fail: code=%d", code)
	}
	if code, _, _ := ctmRun(t, "ls", "--scope", "demo", "missing"); code != 1 {
		t.Fatalf("ls missing dir should fail: code=%d", code)
	}
	if out := ok(t, "ls", "--scope", "demo,demo"); !strings.Contains(out, "knowledge/workspaces/demo/arch/") || strings.Contains(out, "shared") {
		t.Fatalf("ls duplicate scope should stay single workspace:\n%s", out)
	}
	if code, _, _ := ctmRun(t, "ls", "--scope", "demo", "--status", "typo"); code != 1 {
		t.Fatalf("ls invalid status should fail: code=%d", code)
	}
}

func TestBindCommands(t *testing.T) {
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	bindingsDir := filepath.Join(root, "local")
	bindingsFile := filepath.Join(bindingsDir, "bindings.json")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_BINDINGS", bindingsFile)

	if out := ok(t, "bind", "ls"); strings.TrimSpace(out) != "바인딩 없음" {
		t.Fatalf("empty bind ls:\n%s", out)
	}
	if out := ok(t, "bind", "ls", "--json"); strings.TrimSpace(out) != "[]" {
		t.Fatalf("empty bind ls --json:\n%s", out)
	}
	if _, err := os.Stat(bindingsDir); !os.IsNotExist(err) {
		t.Fatalf("bind ls must not create bindings dir: %v", err)
	}

	dirB := filepath.Join(root, "b-repo")
	dirA := filepath.Join(root, "a-repo")
	dirGone := filepath.Join(root, "z-gone")
	for _, d := range []string{dirB, dirA, dirGone} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	realA, _ := filepath.EvalSymlinks(dirA)
	realB, _ := filepath.EvalSymlinks(dirB)
	realGone, _ := filepath.EvalSymlinks(dirGone)

	if out := ok(t, "bind", "set", "ws-alpha", dirB); !strings.Contains(out, realB) || !strings.Contains(out, "ws-alpha") {
		t.Fatalf("bind set dirB:\n%s", out)
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dirA); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	ok(t, "bind", "set", "ws-alpha")
	ok(t, "bind", "set", "ws-beta", dirA)
	ok(t, "bind", "set", "ws-alpha", dirGone)
	if err := os.RemoveAll(dirGone); err != nil {
		t.Fatal(err)
	}

	lsOut := ok(t, "bind", "ls")
	idxA, idxB, idxGone := strings.Index(lsOut, realA), strings.Index(lsOut, realB), strings.Index(lsOut, realGone)
	if idxA < 0 || idxB < 0 || idxGone < 0 || !(idxA < idxB && idxB < idxGone) || !strings.Contains(lsOut, realGone+" -> ws-alpha (경로 없음)") {
		t.Fatalf("bind ls:\n%s", lsOut)
	}

	var parsed []struct {
		Path      string `json:"path"`
		Workspace string `json:"workspace"`
		Exists    bool   `json:"exists"`
	}
	lsJSON := ok(t, "bind", "ls", "--json")
	if err := json.Unmarshal([]byte(lsJSON), &parsed); err != nil || len(parsed) != 3 || parsed[0].Workspace != "ws-beta" || parsed[2].Exists {
		t.Fatalf("bind ls --json: err=%v parsed=%+v\n%s", err, parsed, lsJSON)
	}

	beforePrune, _ := os.ReadFile(bindingsFile)
	if out := ok(t, "bind", "prune", "--dry-run"); !strings.Contains(out, realGone) {
		t.Fatalf("bind prune --dry-run:\n%s", out)
	}
	if afterDry, _ := os.ReadFile(bindingsFile); string(afterDry) != string(beforePrune) {
		t.Fatalf("bind prune --dry-run modified bindings file")
	}
	if out := ok(t, "bind", "prune"); !strings.Contains(out, realGone) {
		t.Fatalf("bind prune:\n%s", out)
	}
	if out := ok(t, "bind", "rm"); !strings.Contains(out, realA) {
		t.Fatalf("bind rm cwd:\n%s", out)
	}
	if out := ok(t, "bind", "ls"); strings.Contains(out, realA) || strings.Contains(out, realGone) || !strings.Contains(out, realB) {
		t.Fatalf("bind ls after prune/rm:\n%s", out)
	}

	if code, _, stderr := ctmRun(t, "bind", "rm", dirA); code == 0 || !strings.Contains(stderr, "등록된 바인딩이 없습니다") {
		t.Fatalf("bind rm missing: code=%d stderr=%s", code, stderr)
	}

	corrupt := "{broken-json"
	if err := os.WriteFile(bindingsFile, []byte(corrupt), 0644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := ctmRun(t, "bind", "set", "demo", dirA); code == 0 || stderr == "" {
		t.Fatalf("bind set on corrupt json: code=%d stderr=%s", code, stderr)
	}
	if _, err := os.Stat(homeDir); !os.IsNotExist(err) {
		t.Fatalf("bind commands must not open or create CTM_HOME: %v", err)
	}
}

func TestStartAutoBind(t *testing.T) {
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	bindingsFile := filepath.Join(root, "bindings.json")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_BINDINGS", bindingsFile)
	t.Setenv("CTM_SCOPE", "")

	appDir := filepath.Join(root, "app")
	webDir := filepath.Join(appDir, "web")
	webSrc := filepath.Join(webDir, "src")
	appV2 := filepath.Join(root, "app-v2")
	for _, d := range []string{webSrc, appV2} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(origWD) })

	ok(t, "bind", "set", "ws-app", appDir)
	ok(t, "bind", "set", "ws-web", webDir)

	if err := os.Chdir(appV2); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := ctmRun(t, "start", "--if-bound"); code != 0 || out != "" || stderr != "" {
		t.Fatalf("app-v2 must not match /app binding: code=%d out=%q stderr=%q", code, out, stderr)
	}
	if _, err := os.Stat(homeDir); !os.IsNotExist(err) {
		t.Fatalf("unbound start --if-bound must not initialize CTM_HOME: %v", err)
	}
	if code, _, _ := ctmRun(t, "start"); code != 2 {
		t.Fatalf("unbound start should exit 2, got %d", code)
	}

	if err := os.Chdir(webSrc); err != nil {
		t.Fatal(err)
	}
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: ws-web") {
		t.Fatalf("nested longest-prefix start:\n%s", out)
	}
	if out := ok(t, "start", "--if-bound"); !strings.Contains(out, "워크스페이스: ws-web") {
		t.Fatalf("bound start --if-bound:\n%s", out)
	}
	if out := ok(t, "start", "--json"); !strings.Contains(out, `"workspace": "ws-web"`) {
		t.Fatalf("bound start --json:\n%s", out)
	}

	if code, _, _ := ctmRun(t, "start", "--scope", "ws-flag", "--if-bound"); code != 2 {
		t.Fatalf("start --scope --if-bound should exit 2, got %d", code)
	}
	if out := ok(t, "task", "list"); !strings.Contains(out, "작업 없음") {
		t.Fatalf("task list should auto-bind from bindings.json:\n%s", out)
	}
	if out := ok(t, "write", "web-note.md", "--title", "웹 메모", "--body", "바인딩 자동 스코프 테스트"); !strings.Contains(out, "knowledge/workspaces/ws-web/web-note.md") {
		t.Fatalf("write should auto-bind to ws-web:\n%s", out)
	}
	ok(t, "write", "--scope", "ws-app", "app-note.md", "--title", "앱 메모", "--body", "바인딩 자동 스코프 테스트")
	if out := ok(t, "search", "자동"); !strings.Contains(out, "ws-web/web-note.md") || strings.Contains(out, "ws-app/app-note.md") {
		t.Fatalf("search inside bound folder should default to ws-web:\n%s", out)
	}
	if out := ok(t, "search", "--scope", "all", "자동"); !strings.Contains(out, "ws-web/web-note.md") || !strings.Contains(out, "ws-app/app-note.md") {
		t.Fatalf("search --scope all should search all workspaces:\n%s", out)
	}
	if out := ok(t, "ls"); !strings.Contains(out, "ws-web/web-note.md") || strings.Contains(out, "knowledge/shared/") {
		t.Fatalf("ls inside bound folder should default to ws-web:\n%s", out)
	}
	if out := ok(t, "ls", "--scope", "all"); !strings.Contains(out, "knowledge/shared/") || !strings.Contains(out, "knowledge/workspaces/") {
		t.Fatalf("ls --scope all should list root:\n%s", out)
	}

	if err := os.WriteFile(bindingsFile, []byte("{corrupt"), 0644); err != nil {
		t.Fatal(err)
	}
	if out := ok(t, "start", "--scope", "ws-flag"); !strings.Contains(out, "워크스페이스: ws-flag") {
		t.Fatalf("explicit --scope should ignore corrupt bindings.json:\n%s", out)
	}
	t.Setenv("CTM_SCOPE", "ws-env")
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: ws-env") {
		t.Fatalf("CTM_SCOPE should ignore corrupt bindings.json:\n%s", out)
	}
	if out := ok(t, "start", "--scope", "ws-flag"); !strings.Contains(out, "워크스페이스: ws-flag") {
		t.Fatalf("--scope should override CTM_SCOPE:\n%s", out)
	}

	t.Setenv("CTM_SCOPE", "")
	for _, args := range [][]string{{"start"}, {"start", "--if-bound"}} {
		if code, _, stderr := ctmRun(t, args...); code != 1 || stderr == "" {
			t.Fatalf("ctm %v on corrupt json: code=%d stderr=%s", args, code, stderr)
		}
	}
}
