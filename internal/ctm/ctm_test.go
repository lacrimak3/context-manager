package ctm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testHome(t *testing.T) Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	h := Home{Dir: filepath.Join(root, "home")}
	check(t, h.Open())
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fails(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("got error %v, want one containing %q", err, part)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func write(t *testing.T, h Home, rel, content string) {
	t.Helper()
	check(t, writeFile(h.path(rel), content))
}

func exists(h Home, rel string) bool {
	_, err := os.Lstat(h.path(rel))
	return err == nil
}

func TestScopesAndOKFPaths(t *testing.T) {
	scope, err := ParseScope("demo")
	check(t, err)
	if !scope.includes("demo") || !scope.includes("") || scope.includes("other") {
		t.Fatalf("a lone workspace should include shared knowledge only: %+v", scope)
	}
	scope, err = ParseScope("a,b")
	check(t, err)
	if scope.includes("") {
		t.Fatal("an explicit list should not add shared knowledge")
	}
	_, err = ParseScope("bad name")
	fails(t, err, "워크스페이스 이름")
	_, err = ParseSpace("all")
	fails(t, err, "하나")
	for rel, want := range map[string]bool{
		"knowledge/shared/a.md":                true,
		"knowledge/workspaces/demo/a.md":       true,
		"knowledge/workspaces/demo/sub/a.md":   true,
		"specs/demo/raw-ingest/spec.md":        true,
		"specs/demo/raw-ingest/design.md":      true,
		"tasks/demo/t1.md":                     true,
		"knowledge/index.md":                   false,
		"knowledge/log.md":                     false,
		"knowledge/shared/index.md":            false,
		"knowledge/workspaces/demo/index.md":   false,
		"knowledge/workspaces/demo/a.txt":      false,
		"knowledge/workspaces/demo/../x.md":    false,
		"knowledge/workspaces/demo/.hidden.md": false,
	} {
		equal(t, documentPath(rel), want)
	}
	equal(t, readablePath("knowledge/index.md"), true)
	equal(t, readablePath("knowledge/log.md"), true)
}

func TestOKFLifecycleTrustDemotionAndLinks(t *testing.T) {
	h := testHome(t)
	shared, err := h.WriteConcept("", "rules.md", ConceptInput{
		Type:        "policy",
		Title:       "공용 규칙",
		Description: "모든 저장소 공통 규칙",
		Tags:        []string{"ops", "git"},
		Sources:     []SourceRef{{Resource: "docs/policy.md"}},
		Body:        "main 브랜치에서만 배포한다.",
		By:          "agent:claude",
	})
	check(t, err)
	equal(t, shared.Path, "knowledge/shared/rules.md")
	equal(t, shared.Trust, TrustUnverified)
	equal(t, shared.Demoted, false)

	doc, err := h.WriteConcept("demo", "arch/deploy.md", ConceptInput{
		Type:        "runbook",
		Title:       "배포 절차",
		Description: "태그 기반 배포와 예외 상황",
		Tags:        []string{"deploy"},
		Sources:     []SourceRef{{Resource: "scripts/deploy.sh"}},
		Body:        "태그를 달면 배포된다. 참고: [공용 규칙](../../../shared/rules.md)",
		By:          "agent:claude",
	})
	check(t, err)
	equal(t, doc.Path, "knowledge/workspaces/demo/arch/deploy.md")
	equal(t, len(doc.Links), 1)
	equal(t, doc.Links[0], "knowledge/shared/rules.md")

	rootIdx, err := h.Read("knowledge/index.md", "")
	check(t, err)
	if !strings.Contains(rootIdx.Source, `okf_version: "0.3"`) || !strings.Contains(rootIdx.Source, "./workspaces/demo/index.md") {
		t.Fatalf("root index:\n%s", rootIdx.Source)
	}
	wsIdx, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
	if head, _ := splitFrontmatter(wsIdx.Source); head != "" {
		t.Fatalf("subdir index must not have frontmatter:\n%s", wsIdx.Source)
	}
	if !strings.Contains(wsIdx.Source, "[arch](./arch/index.md)") {
		t.Fatalf("workspace index:\n%s", wsIdx.Source)
	}

	_, err = h.VerifyDoc(doc.Path, "", "", "", "확인자 누락")
	fails(t, err, "--by")
	_, err = h.VerifyDoc(doc.Path, "", "invalid", "", "잘못된 확인자")
	fails(t, err, "--by")
	verified, err := h.VerifyDoc(doc.Path, "", "process:ci-check", "", "자동 확인")
	check(t, err)
	equal(t, verified.Trust, TrustMachineConfirmed)
	equal(t, verified.Demoted, false)

	humanVerified, err := h.VerifyDoc(doc.Path, "", "human:reviewer", "2027-01-01", "사람 검토 완료")
	check(t, err)
	equal(t, humanVerified.Trust, TrustHumanReviewed)
	equal(t, humanVerified.Demoted, false)

	write(t, h, doc.Path, strings.Replace(humanVerified.Source, "type: runbook", "type: runbook\nx-custom: keep-me", 1))
	time.Sleep(1100 * time.Millisecond)
	edited, err := h.WriteConcept("demo", "arch/deploy.md", ConceptInput{
		Body: "태그를 달면 배포된다. 수정됨. [공용 규칙](../../../shared/rules.md)",
		By:   "agent:codex",
	})
	check(t, err)
	equal(t, edited.Trust, TrustUnverified)
	equal(t, edited.Demoted, true)
	equal(t, metaText(edited.Meta, "x-custom"), "keep-me")

	neighbors, err := h.Neighbors(shared.Path, "")
	check(t, err)
	equal(t, len(neighbors.Backlinks), 1)
	equal(t, neighbors.Backlinks[0].Path, doc.Path)

	_, err = h.WriteConcept("demo", "arch/deploy-v2.md", ConceptInput{
		Type: "runbook", Title: "배포 절차 v2", Description: "새 배포 절차", Body: "v2 본문",
	})
	check(t, err)
	dep, err := h.DeprecateDoc(doc.Path, "", "arch/deploy-v2.md", "v2로 대체")
	check(t, err)
	equal(t, dep.Status, "deprecated")
	equal(t, dep.SupersededBy, "deploy-v2.md")

	logDoc, err := h.Read("knowledge/log.md", "")
	check(t, err)
	if !strings.Contains(logDoc.Source, "Verified `"+doc.Path+"` (human:reviewer)") || !strings.Contains(logDoc.Source, "Deprecated `"+doc.Path+"`") {
		t.Fatalf("log.md:\n%s", logDoc.Source)
	}
}

func TestBM25SearchAndFilters(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "staging.md", ConceptInput{
		Type:        "runbook",
		Title:       "Staging DB 초기화",
		Description: "staging DB는 매일 03:00에 초기화된다",
		Tags:        []string{"db", "staging"},
		Body:        "03:00 전후 통합 테스트는 초기화 때문에 실패할 수 있다.",
		By:          "human:reviewer",
		Verify:      true,
	})
	check(t, err)
	_, err = h.WriteConcept("", "deploy.md", ConceptInput{
		Type:        "decision",
		Title:       "배포 정책",
		Description: "main 브랜치 배포 결정",
		Tags:        []string{"deploy"},
		Body:        "모든 저장소는 main에서 배포한다.",
		By:          "agent:claude",
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "old.md", ConceptInput{
		Type:        "concept",
		Title:       "낡은 초기화 규칙",
		Description: "폐기된 규칙",
		Status:      "deprecated",
		Body:        "초기화 옛날 문서",
	})
	check(t, err)

	scope, _ := ParseScope("demo")
	hits, err := h.Search(SearchOptions{Query: "초기화 STAGING", Scope: scope})
	check(t, err)
	equal(t, len(hits), 1)
	equal(t, hits[0].Path, "knowledge/workspaces/demo/staging.md")
	equal(t, hits[0].Trust, TrustHumanReviewed)

	hits, err = h.Search(SearchOptions{Query: "초기화", Scope: scope, IncludeDeprecated: true})
	check(t, err)
	equal(t, len(hits), 2)

	hits, err = h.Search(SearchOptions{Query: "배포", Scope: scope, Types: []string{"decision"}})
	check(t, err)
	equal(t, len(hits), 1)
	equal(t, hits[0].Path, "knowledge/shared/deploy.md")

	hits, err = h.Search(SearchOptions{Query: "배포", Scope: scope, Trust: TrustHumanReviewed})
	check(t, err)
	equal(t, len(hits), 0)

	hits, err = h.Search(SearchOptions{Query: "초기화", Scope: scope, Tags: []string{"db"}})
	check(t, err)
	equal(t, len(hits), 1)

	_, err = h.Search(SearchOptions{Query: "   ", Scope: scope})
	fails(t, err, "검색어")
}

func TestValidateAndDrift(t *testing.T) {
	h := testHome(t)
	srcFile := filepath.Join(t.TempDir(), "upstream.go")
	check(t, os.WriteFile(srcFile, []byte("package main\n"), 0644))

	write(t, h, "knowledge/workspaces/demo/README.md", "# Just a readme without type\n")
	_, err := h.WriteConcept("demo", "stale.md", ConceptInput{
		Type:        "concept",
		Title:       "만료 테스트",
		Description: "만료와 깨진 링크 테스트",
		StaleAfter:  "2020-01-01",
		Sources:     []SourceRef{{Resource: srcFile, LastModified: "2020-01-01T00:00:00Z"}},
		Body:        "깨진 링크: [없음](./missing.md)",
	})
	check(t, err)
	issues, err := h.Validate(Scope{All: true}, true)
	check(t, err)
	codes := map[string]bool{}
	for _, issue := range issues {
		codes[issue.Code] = true
	}
	for _, want := range []string{"broken_link", "stale", "source_drift"} {
		if !codes[want] {
			t.Fatalf("missing validation code %q in %+v", want, issues)
		}
	}

	write(t, h, "knowledge/workspaces/demo/index.md", "---\ntitle: bad\n---\n# demo\n")
	issues, err = h.Validate(Scope{All: true}, false)
	check(t, err)
	foundSubdirErr := false
	for _, issue := range issues {
		if issue.Code == "subdir_index_frontmatter" && issue.Severity == "error" {
			foundSubdirErr = true
		}
	}
	if !foundSubdirErr {
		t.Fatalf("expected subdir_index_frontmatter error, got %+v", issues)
	}
}

func TestHistoryRevertAndMigrate(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "a.md", ConceptInput{Type: "concept", Title: "A", Description: "첫 내용", Body: "첫 본문"})
	check(t, err)
	_, err = h.WriteConcept("demo", "a.md", ConceptInput{Body: "두 번째 본문"})
	check(t, err)
	entries, err := h.History("", doc.Path, 10)
	check(t, err)
	if len(entries) < 2 {
		t.Fatalf("expected at least 2 commits, got %+v", entries)
	}
	_, diff, err := h.CommitDiff(entries[0].ID[:10])
	check(t, err)
	if !strings.Contains(diff, "+두 번째 본문") {
		t.Fatalf("commit diff:\n%s", diff)
	}
	_, err = h.RevertCommit(entries[0].ID)
	check(t, err)
	after, err := h.Read(doc.Path, "")
	check(t, err)
	if !strings.Contains(after.Body, "첫 본문") || strings.Contains(after.Body, "두 번째 본문") {
		t.Fatalf("reverted body:\n%s", after.Body)
	}

	legacy := testHome(t)
	write(t, legacy, "shared/notes/global.md", "---\ndescription: 전역 규칙\nsource: 회의\nverified: 2026-11-01\n---\n본문\n")
	write(t, legacy, "workspaces/app/notes/db.md", "---\ndescription: DB 규칙\nsource: README\nverified: 2026-11-02\n---\nDB 본문\n")
	write(t, legacy, "workspaces/app/memos/20261101-101010-aa11.md", "---\ncreated: 2026-11-01T10:10:10Z\nsource: 대화\n---\n임시 메모\n")
	write(t, legacy, "workspaces/app/tasks/t123456.md", "---\nid: t123456\ntitle: 작업\nstatus: todo\npriority: normal\n---\n# 작업\n")
	res, err := legacy.Migrate()
	check(t, err)
	equal(t, res.Concepts, 2)
	equal(t, res.Drafts, 1)
	equal(t, res.Tasks, 1)
	migrated, err := legacy.Read("knowledge/workspaces/app/db.md", "")
	check(t, err)
	equal(t, migrated.Type, "concept")
	equal(t, migrated.Demoted, false)
	equal(t, migrated.Trust, TrustMachineConfirmed)
	equal(t, len(migrated.Sources), 1)
	equal(t, migrated.Sources[0].Resource, "README")
	if !exists(legacy, "tasks/app/t123456.md") {
		t.Fatal("legacy task should migrate to tasks/<ws>/")
	}
	migratedTask, err := legacy.Read("tasks/app/t123456.md", "")
	check(t, err)
	equal(t, migratedTask.Type, "task")
	equal(t, metaText(migratedTask.Meta, "x-id"), "t123456")
}

func TestMCPServer(t *testing.T) {
	h := testHome(t)
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"auth.md","type":"decision","title":"인증 방식","description":"JWT 대신 세션 쿠키 사용","body":"세션 쿠키를 사용한다.","sources":["adr-01"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search","arguments":{"query":"쿠키","scope":"demo"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"verify","arguments":{"path":"knowledge/workspaces/demo/auth.md","by":"human"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"read","arguments":{"path":"auth.md","scope":"demo"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"ctm:///knowledge/index.md"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"spec_add","arguments":{"scope":"demo","id":"auth-v2","title":"인증 v2","requirements":["세션 미들웨어 동작"],"questions":["쿠키 만료 시간"]}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"spec_resolve","arguments":{"scope":"demo","id":"auth-v2","qid":"Q1","answer":"7일"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"task_add","arguments":{"scope":"demo","title":"세션 미들웨어 추가","spec":"auth-v2","covers":["R1"],"done_when":["미들웨어 테스트 통과"],"next":"핸들러 작성"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"auth-ref.md","type":"concept","title":"인증 스펙 참조","description":"auth-v2 스펙 링크","body":"상세는 [인증 v2](../../../specs/demo/auth-v2/spec.md) 참고."}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"read","arguments":{"path":"specs/demo/auth-v2/spec.md"}}}`,
	}
	var out bytes.Buffer
	err := ServeMCP(context.Background(), h, strings.NewReader(strings.Join(requests, "\n")+"\n"), &out)
	check(t, err)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	equal(t, len(lines), 13)
	if !strings.Contains(lines[0], `"protocolVersion"`) {
		t.Fatalf("initialize: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"search"`) || !strings.Contains(lines[1], `"spec_add"`) || !strings.Contains(lines[1], `"task_check"`) {
		t.Fatalf("tools/list: %s", lines[1])
	}
	if !strings.Contains(lines[3], `knowledge/workspaces/demo/auth.md`) {
		t.Fatalf("search: %s", lines[3])
	}
	if !strings.Contains(lines[5], `human-reviewed`) {
		t.Fatalf("read after verify: %s", lines[5])
	}
	if !strings.Contains(lines[6], `ctm:///knowledge/index.md`) {
		t.Fatalf("resources/list: %s", lines[6])
	}
	if !strings.Contains(lines[7], `okf_version`) {
		t.Fatalf("resources/read index.md: %s", lines[7])
	}
	if !strings.Contains(lines[8], `auth-v2`) {
		t.Fatalf("spec_add: %s", lines[8])
	}
	if !strings.Contains(lines[10], `세션 미들웨어 추가`) {
		t.Fatalf("task_add: %s", lines[10])
	}
	if !strings.Contains(lines[12], `knowledge/workspaces/demo/auth-ref.md`) {
		t.Fatalf("mcp read on spec should include backlinks: %s", lines[12])
	}
}

func TestTasks(t *testing.T) {
	h := testHome(t)
	_, err := h.TaskAdd("demo", " ", TaskInput{})
	fails(t, err, "제목")
	goal, next := "동점 순서가 일정해야 한다", "internal/ctm/search.go 정렬 함수 확인"
	conditions := []string{"테스트 통과", "문서 갱신"}
	task, err := h.TaskAdd("demo", "검색 정렬 수정", TaskInput{Goal: &goal, Next: &next, DoneWhen: &conditions})
	check(t, err)
	equal(t, task.ID, "검색-정렬-수정")
	equal(t, task.Path, "tasks/demo/검색-정렬-수정.md")
	equal(t, task.Status, "todo")
	equal(t, task.Frontier, true)
	equal(t, task.CheckTotal, 2)
	equal(t, task.CheckDone, 0)
	equal(t, task.Next, next)

	dupTitleTask, err := h.TaskAdd("demo", "검색 정렬 수정", TaskInput{})
	check(t, err)
	equal(t, dupTitleTask.ID, "검색-정렬-수정-2")
	_, err = h.TaskDone("demo", dupTitleTask.ID, "", "")
	check(t, err)

	explicitID := "custom-slug"
	explicitTask, err := h.TaskAdd("demo", "명시 슬러그 작업", TaskInput{ID: &explicitID})
	check(t, err)
	equal(t, explicitTask.ID, "custom-slug")
	_, err = h.TaskAdd("demo", "중복 슬러그", TaskInput{ID: &explicitID})
	fails(t, err, "이미 존재")
	badID := "bad/id"
	_, err = h.TaskAdd("demo", "잘못된 슬러그", TaskInput{ID: &badID})
	fails(t, err, "작업 ID")
	_, err = h.TaskDone("demo", explicitTask.ID, "", "")
	check(t, err)
	_, rawDoc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, rawDoc.Type, "task")
	equal(t, metaText(rawDoc.Meta, "x-id"), task.ID)

	status, owner, current := "doing", "claude", "본문에 제목처럼 보이는 줄이 있다\n```\n## 다음 행동\n```"
	task, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: &status, Owner: &owner, Current: &current})
	check(t, err)
	equal(t, task.Owner, "claude")
	_, doc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, section(doc.Body, sectionCurrent), current)
	equal(t, section(doc.Body, sectionDone), "- [ ] 테스트 통과\n- [ ] 문서 갱신")

	_, err = h.TaskDone("demo", task.ID, "", "")
	fails(t, err, "미완료 항목")

	task, err = h.TaskCheck("demo", task.ID, []int{1}, true, "")
	check(t, err)
	equal(t, task.CheckDone, 1)
	_, err = h.TaskDone("demo", task.ID, "", "")
	fails(t, err, "문서 갱신")

	task, err = h.TaskCheck("demo", task.ID, []int{2}, true, "")
	check(t, err)
	equal(t, task.CheckDone, 2)

	deps := []string{task.ID}
	second, err := h.TaskAdd("demo", "두 번째", TaskInput{DependsOn: &deps})
	check(t, err)
	equal(t, second.Blocked, true)
	equal(t, second.Frontier, false)

	choice, _, err := h.TaskNext("demo", "")
	check(t, err)
	equal(t, choice.State, "resume")
	equal(t, choice.Task.ID, task.ID)
	choice, _, err = h.TaskNext("demo", "codex")
	check(t, err)
	equal(t, choice.State, "blocked")

	doneRes, err := h.TaskDone("demo", task.ID, "정렬 수정 완료", "")
	check(t, err)
	equal(t, doneRes.Removed, false)
	if !exists(h, doneRes.Task.Path) {
		t.Fatal("a done task still referenced by an open dependent stays on disk")
	}

	choice, _, err = h.TaskNext("demo", "codex")
	check(t, err)
	equal(t, choice.State, "start")
	equal(t, choice.Task.ID, second.ID)

	secondDone, err := h.TaskDone("demo", second.ID, "", "")
	check(t, err)
	equal(t, secondDone.Task.Status, "done")
	equal(t, secondDone.Removed, false)
	if !exists(h, secondDone.Task.Path) || !exists(h, doneRes.Task.Path) {
		t.Fatal("done tasks stay on disk with status done")
	}
	openTasks, err := h.Tasks("demo")
	check(t, err)
	equal(t, len(openTasks), 0)
	allTasks, err := h.TasksFiltered("demo", "", true)
	check(t, err)
	if len(allTasks) < 2 {
		t.Fatalf("expected done tasks in includeDone query, got %+v", allTasks)
	}
	_, err = h.TaskAdd("", "공용 작업", TaskInput{})
	fails(t, err, "워크스페이스")
}

func TestSpecsCoverageAndLifecycle(t *testing.T) {
	h := testHome(t)
	desc := "원본 보관 및 정리 스펙"
	intent := "외부 원문을 보관하고 근거 대조 후 지식으로 정리한다."
	reqs := []string{"원본 보관·조회·삭제", "미정리 원본 ingest", "범위 밖: 외부 크롤링"}
	decs := []string{"raw/는 .gitignore로 제외"}
	qs := []string{"업로드 크기 제한"}
	ver := "go test ./... 통과"
	spec, err := h.SpecAdd("demo", "raw-ingest", "raw 원본 보관", SpecInput{
		Description:  &desc,
		Intent:       &intent,
		Requirements: &reqs,
		Decisions:    &decs,
		Questions:    &qs,
		Verification: &ver,
	})
	check(t, err)
	equal(t, spec.Path, "specs/demo/raw-ingest/spec.md")
	equal(t, spec.Status, "draft")
	equal(t, len(spec.OpenQuestions), 1)
	equal(t, spec.OpenQuestions[0].ID, "Q1")
	equal(t, len(spec.Decisions), 1)
	equal(t, spec.Decisions[0].ID, "D1")

	verified, err := h.VerifyDoc("raw-ingest", "demo", "human:reviewer", "", "스펙 승인")
	check(t, err)
	equal(t, verified.Trust, TrustHumanReviewed)
	equal(t, verified.Demoted, false)

	time.Sleep(1100 * time.Millisecond)
	active := "active"
	spec, err = h.SpecUpdate("demo", "raw-ingest", SpecInput{Status: &active})
	check(t, err)
	equal(t, spec.Status, "active")
	equal(t, spec.Trust, TrustHumanReviewed)
	equal(t, spec.Demoted, false)
	updatedDesc := "원본 보관 및 정리 스펙 (수정)"
	spec, err = h.SpecUpdate("demo", "raw-ingest", SpecInput{Description: &updatedDesc})
	check(t, err)
	equal(t, spec.Demoted, true)
	_, err = h.VerifyDoc("raw-ingest", "demo", "human:reviewer", "", "재확인")
	check(t, err)

	specID := "raw-ingest"
	badCovers := []string{"R99"}
	_, err = h.TaskAdd("demo", "잘못된 커버", TaskInput{Spec: &specID, Covers: &badCovers})
	fails(t, err, "R99")

	cov1 := []string{"R1"}
	cond1 := []string{"CLI 테스트 통과"}
	t1, err := h.TaskAdd("demo", "원본 보관 CLI", TaskInput{Spec: &specID, Covers: &cov1, DoneWhen: &cond1})
	check(t, err)
	cov2 := []string{"R2"}
	deps := []string{t1.ID}
	t2, err := h.TaskAdd("demo", "ingest 구현", TaskInput{Spec: &specID, Covers: &cov2, DependsOn: &deps})
	check(t, err)

	badCycle := []string{t2.ID}
	_, err = h.TaskUpdate("demo", t1.ID, TaskInput{DependsOn: &badCycle})
	fails(t, err, "순환")

	shown, _, linked, err := h.SpecShow("demo", "raw-ingest")
	check(t, err)
	equal(t, shown.TasksTotal, 2)
	equal(t, shown.TasksDone, 0)
	equal(t, len(linked), 2)
	equal(t, len(shown.Uncovered), 0)
	equal(t, shown.Coverage["R1"][0], t1.ID)

	issues, err := h.Validate(Scope{All: true}, true)
	check(t, err)
	for _, issue := range issues {
		if issue.Severity == "error" {
			t.Fatalf("unexpected validation error: %+v", issue)
		}
	}

	_, err = h.SpecDone("demo", "raw-ingest")
	fails(t, err, "미정 사항")

	spec, err = h.SpecResolveQuestion("demo", "raw-ingest", "Q1", "8MB 유지", "human:reviewer")
	check(t, err)
	equal(t, len(spec.OpenQuestions), 0)

	_, err = h.SpecDone("demo", "raw-ingest")
	fails(t, err, "완료되지 않은 작업")

	_, err = h.TaskCheck("demo", t1.ID, []int{1}, true, "")
	check(t, err)
	r1, err := h.TaskDone("demo", t1.ID, "CLI 완료", "")
	check(t, err)
	equal(t, r1.Removed, false)
	equal(t, r1.SpecReady, false)

	r2, err := h.TaskDone("demo", t2.ID, "ingest 완료", "")
	check(t, err)
	equal(t, r2.Removed, false)
	equal(t, r2.SpecReady, true)

	doneSpec, err := h.SpecDone("demo", "raw-ingest")
	check(t, err)
	equal(t, doneSpec.Spec.Status, "done")
	equal(t, doneSpec.Spec.Trust, TrustHumanReviewed)
	equal(t, doneSpec.Spec.Demoted, false)
	equal(t, len(doneSpec.Decisions), 1)
	equal(t, len(doneSpec.CleanedTasks), 0)
	if !exists(h, "specs/demo/raw-ingest/spec.md") || !exists(h, t1.Path) || !exists(h, t2.Path) {
		t.Fatal("spec done should keep spec dir and done tasks on disk with status done")
	}
	openSpecs, err := h.Specs("demo", false)
	check(t, err)
	equal(t, len(openSpecs), 0)
	allSpecs, err := h.Specs("demo", true)
	check(t, err)
	equal(t, len(allSpecs), 1)
	equal(t, allSpecs[0].Status, "done")
	_, err = h.SpecDone("demo", "raw-ingest")
	fails(t, err, "이미 완료")
}

func TestSpecTaskReviewFixes(t *testing.T) {
	h := testHome(t)
	reqs := []string{"첫 번째 요구", "두 번째 요구"}
	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{Requirements: &reqs})
	check(t, err)
	write(t, h, "specs/demo/alpha/design.md", "---\ntype: design\ntitle: 보조 설계\n---\n설계 본문\n")
	auxDoc, err := h.Read("alpha/design.md", "demo")
	check(t, err)
	equal(t, auxDoc.Path, "specs/demo/alpha/design.md")
	_, err = h.VerifyDoc("alpha/design.md", "demo", "human:reviewer", "", "확인")
	check(t, err)

	specID := "alpha"
	cov1 := []string{"R1"}
	t1, err := h.TaskAdd("demo", "알파 작업", TaskInput{Spec: &specID, Covers: &cov1})
	check(t, err)
	taskByName, err := h.Read(t1.ID+".md", "demo")
	check(t, err)
	equal(t, taskByName.Path, t1.Path)

	badReqs := []string{"R2: 두 번째만 남김"}
	_, err = h.SpecUpdate("demo", "alpha", SpecInput{Requirements: &badReqs})
	fails(t, err, "R1")

	keepAndAdd := []string{"R1: 첫 번째 유지", "세 번째 신규"}
	updatedSpec, err := h.SpecUpdate("demo", "alpha", SpecInput{Requirements: &keepAndAdd})
	check(t, err)
	foundR3 := false
	for _, item := range updatedSpec.Items {
		if item.ID == "R3" {
			foundR3 = true
		}
	}
	if !foundR3 {
		t.Fatalf("expected new unnumbered item to get R3 without reusing R2, got %+v", updatedSpec.Items)
	}

	_, err = h.SpecResolveQuestion("demo", "alpha", "R1", "잘못된 대상", "human:reviewer")
	fails(t, err, "Q1")

	write(t, h, spec.Path, strings.Replace(h.mustRead(t, spec.Path), "## 미정 사항\n", "## 미정 사항\n\n- **Q1**: 체크박스 없는 질문\n", 1))
	_, err = h.SpecResolveQuestion("demo", "alpha", "Q1", "첫 줄\n둘째 줄", "human:reviewer")
	check(t, err)
	if !strings.Contains(h.mustRead(t, spec.Path), "- [x] **Q1**: 체크박스 없는 질문 → 첫 줄\n  둘째 줄") {
		t.Fatalf("multiline resolve:\n%s", h.mustRead(t, spec.Path))
	}
	_, err = h.SpecResolveQuestion("demo", "alpha", "Q1", "중복", "human:reviewer")
	fails(t, err, "이미 해소")

	extDeps := []string{t1.ID}
	extTask, err := h.TaskAdd("demo", "외부 후속 작업", TaskInput{DependsOn: &extDeps})
	check(t, err)

	_, err = h.DeleteDoc(spec.Path, "", "삭제 시도")
	fails(t, err, "열린 작업")
	_, err = h.DeleteDoc(t1.Path, "", "삭제 시도")
	fails(t, err, "선행 작업")

	_, err = h.TaskDone("demo", t1.ID, "t1 끝", "")
	check(t, err)
	_, err = h.SpecDone("demo", "alpha")
	check(t, err)
	if !exists(h, "specs/demo/alpha/spec.md") || !exists(h, "specs/demo/alpha/design.md") || !exists(h, t1.Path) {
		t.Fatal("spec done should keep spec, aux docs, and done tasks on disk")
	}
	_, err = h.SpecRemove("demo", "alpha", "명시적 삭제")
	check(t, err)
	if exists(h, "specs/demo/alpha/design.md") {
		t.Fatal("spec rm should remove entire spec dir including aux docs")
	}
	if !exists(h, t1.Path) {
		t.Fatal("done task stays on disk after spec rm")
	}
	issues, err := h.Validate(Scope{All: true}, true)
	check(t, err)
	for _, issue := range issues {
		if issue.Severity == "error" {
			t.Fatalf("detached done task should not cause validation error: %+v", issue)
		}
	}

	emptyDeps := []string{}
	_, err = h.TaskUpdate("demo", extTask.ID, TaskInput{DependsOn: &emptyDeps})
	check(t, err)
	if !exists(h, t1.Path) {
		t.Fatal("clearing depends-on should not delete done task")
	}

	doneExt, err := h.TaskDone("demo", extTask.ID, "단독 완료 요약 문구", "")
	check(t, err)
	equal(t, doneExt.Removed, false)
	equal(t, doneExt.Task.Status, "done")
	if !exists(h, extTask.Path) {
		t.Fatal("done standalone task stays on disk")
	}
	hist, err := h.History("", "", 5)
	check(t, err)
	if len(hist) == 0 || !strings.Contains(hist[0].Body, "단독 완료 요약 문구") {
		t.Fatalf("standalone done summary should remain in commit body: %+v", hist)
	}

	write(t, h, "tasks/demo/tlegacy1.md", "---\ntype: task\nid: tlegacy1\ntitle: 부분 구버전\npriority: high\nowner: claude\nstatus: todo\n---\n\n# 부분 구버전\n\n## 완료 조건\n\n- 일반 불릿 조건\n")
	migRes, err := h.Migrate()
	check(t, err)
	if migRes.Tasks == 0 {
		t.Fatal("migrate should upgrade partially legacy task")
	}
	migDoc, err := h.Read("tasks/demo/tlegacy1.md", "")
	check(t, err)
	equal(t, metaText(migDoc.Meta, "x-priority"), "high")
	equal(t, metaText(migDoc.Meta, "x-owner"), "claude")
	if !strings.Contains(migDoc.Body, "- [ ] 일반 불릿 조건") {
		t.Fatalf("migrated checklist:\n%s", migDoc.Body)
	}

	hits, err := h.Search(SearchOptions{Query: "구버전", Scope: Scope{Spaces: []string{"demo"}}, IncludeTasks: true, Trust: TrustHumanReviewed})
	check(t, err)
	equal(t, len(hits), 0)

	_, err = h.SpecAdd("demo", "beta", "베타 스펙", SpecInput{})
	check(t, err)
	betaID := "beta"
	bt1, err := h.TaskAdd("demo", "베타1", TaskInput{Spec: &betaID})
	check(t, err)
	bDeps := []string{bt1.ID}
	bt2, err := h.TaskAdd("demo", "베타2", TaskInput{Spec: &betaID, DependsOn: &bDeps})
	check(t, err)
	_, err = h.TaskDone("demo", bt1.ID, "", "")
	check(t, err)
	_, err = h.TaskDone("demo", bt2.ID, "", "")
	check(t, err)
	_, err = h.DeleteDoc(bt1.Path, "", "삭제 시도")
	fails(t, err, "선행 작업")
}

func (h Home) mustRead(t *testing.T, rel string) string {
	t.Helper()
	raw, err := os.ReadFile(h.path(rel))
	check(t, err)
	return string(raw)
}

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		check(t, writeFile(filepath.Join(dir, filepath.FromSlash(name)), content))
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "first"}} {
		if _, _, err := runGit(dir, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n본문\n"
}

func linked(target, name string) bool {
	info, err := os.Lstat(filepath.Join(target, name))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	_, err = os.Stat(filepath.Join(target, name, "SKILL.md"))
	return err == nil
}

func TestSkills(t *testing.T) {
	h := testHome(t)
	targets, _ := skillTargets()
	agents, claude, gemini := targets[0], targets[1], targets[2]
	_, err := h.SkillNew("deploy", "배포 절차. 배포할 때 사용한다.")
	check(t, err)
	_, err = h.SkillSet([]string{"deploy"}, true, false)
	check(t, err)
	if !linked(claude, "deploy") || !linked(gemini, "deploy") {
		t.Fatal("an enabled own skill is linked")
	}

	origin := gitRepo(t, map[string]string{
		"skills/engineering/tdd/SKILL.md": skillFile("tdd", "테스트 먼저 작성한다."),
		"README.md":                       "readme\n",
	})
	source, err := h.SkillAdd(origin, "pack")
	check(t, err)
	equal(t, len(source.Skills), 1)
	_, err = h.SkillSet([]string{"pack/tdd"}, true, false)
	check(t, err)
	if !linked(agents, "tdd") {
		t.Fatal("enabled vendor skill is linked")
	}
	forked, err := h.SkillFork("pack/tdd")
	check(t, err)
	equal(t, forked.Path, "skills/own/tdd")
	equal(t, forked.Absolute, h.path("skills/own/tdd"))
	check(t, h.SkillRemove("pack"))
	if exists(h, "skills/vendor/pack") || !linked(agents, "tdd") {
		t.Fatal("removing a source keeps forked own skills")
	}
}

func TestWeb(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "a.md", ConceptInput{
		Type: "concept", Title: "웹 지식", Description: "웹에서 볼 지식", Body: "# 제목\n\n본문",
	})
	check(t, err)
	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := func(method, reqPath, body string, header bool) (int, map[string]any) {
		request, _ := http.NewRequest(method, server.URL+reqPath, strings.NewReader(body))
		if header {
			request.Header.Set("X-CTM", "1")
		}
		response, err := http.DefaultClient.Do(request)
		check(t, err)
		defer response.Body.Close()
		value := map[string]any{}
		_ = json.NewDecoder(response.Body).Decode(&value)
		return response.StatusCode, value
	}
	status, overview := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, overview["attention"].(float64), 1)

	status, _ = call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, false)
	equal(t, status, 403)
	status, verified := call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, true)
	equal(t, status, 200)
	equal(t, verified["trust"].(string), TrustHumanReviewed)
	status, overviewAfter := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, overviewAfter["attention"].(float64), 0)

	status, loaded := call("GET", "/api/doc?path="+doc.Path, "", false)
	equal(t, status, 200)
	if !strings.Contains(loaded["html"].(string), "<h1>제목</h1>") {
		t.Fatalf("rendered html: %v", loaded["html"])
	}
	editBody, _ := json.Marshal(map[string]string{
		"path":    doc.Path,
		"content": strings.Replace(loaded["source"].(string), "본문", "고친 본문", 1),
		"base":    loaded["source"].(string),
	})
	status, _ = call("POST", "/api/doc", string(editBody), true)
	equal(t, status, 200)
	status, _ = call("POST", "/api/doc", string(editBody), true)
	equal(t, status, 409)

	status, search := call("GET", "/api/search?q=고친", "", false)
	equal(t, status, 200)
	equal(t, len(search["items"].([]any)), 1)

	status, attention := call("GET", "/api/attention", "", false)
	equal(t, status, 200)
	history := attention["history"].([]any)
	if len(history) == 0 {
		t.Fatal("expected git history in attention view")
	}
	commitID := history[0].(map[string]any)["id"].(string)
	status, _ = call("POST", "/api/history-revert", fmt.Sprintf(`{"id":%q}`, commitID), true)
	equal(t, status, 200)

	status, _ = call("POST", "/api/doc-delete", fmt.Sprintf(`{"path":%q}`, doc.Path), true)
	equal(t, status, 200)
	if exists(h, doc.Path) {
		t.Fatal("delete removes document")
	}
	status, _ = call("GET", "/", "", false)
	equal(t, status, 200)
}

func TestStatusControlsAndAttentionAPI(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "guide.md", ConceptInput{
		Type: "concept", Title: "운영 가이드", Description: "운영 규칙", Body: "초기 본문",
	})
	check(t, err)
	repDoc, err := h.WriteConcept("demo", "guide-v2.md", ConceptInput{
		Type: "concept", Title: "운영 가이드 v2", Description: "새 운영 규칙", Body: "새 본문", Verify: true, By: "human:reviewer",
	})
	check(t, err)
	staleDoc, err := h.WriteConcept("demo", "stale.md", ConceptInput{
		Type: "concept", Title: "만료 문서", Description: "만료됨", StaleAfter: "2020-01-01", Body: "옛날", Verify: true, By: "human:reviewer",
	})
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{})
	check(t, err)
	doneSpec, err := h.SpecAdd("demo", "finished", "완료 스펙", SpecInput{})
	check(t, err)
	doneStatus := "done"
	_, err = h.SpecUpdate("demo", doneSpec.ID, SpecInput{Status: &doneStatus})
	check(t, err)
	depSpec, err := h.SpecAdd("demo", "old-spec", "폐기 스펙", SpecInput{})
	check(t, err)
	depStatus := "deprecated"
	_, err = h.SpecUpdate("demo", depSpec.ID, SpecInput{Status: &depStatus})
	check(t, err)
	write(t, h, "specs/demo/old-spec/notes.md", "---\ntype: design\ntitle: 보조 설계\n---\n본문\n")
	write(t, h, "specs/demo/legacy-gen/spec.md", "---\ntype: spec\ntitle: 생성시각 없는 스펙\nstatus: draft\ncreated: 2025-01-01\nverified:\n  - by: human:reviewer\n    at: \"2026-01-01T00:00:00Z\"\n---\n\n# 생성시각 없는 스펙\n")

	specRef := spec.ID
	t1, err := h.TaskAdd("demo", "선행 작업", TaskInput{Spec: &specRef})
	check(t, err)
	t2, err := h.TaskAdd("demo", "후속 작업", TaskInput{Spec: &specRef, DependsOn: &[]string{t1.ID}})
	check(t, err)
	t3, err := h.TaskAdd("demo", "차단된 선행의 후속", TaskInput{Spec: &specRef, DependsOn: &[]string{t2.ID}})
	check(t, err)
	_, err = h.TaskDone("demo", t1.ID, "완료", "")
	check(t, err)
	t4, err := h.TaskAdd("demo", "열린 선행 대기", TaskInput{Spec: &specRef, DependsOn: &[]string{t3.ID}})
	check(t, err)

	report, err := h.Attention(Scope{All: true})
	check(t, err)
	attnPaths := map[string]bool{}
	for _, item := range report.Items {
		attnPaths[item.Path] = true
	}
	equal(t, attnPaths[doc.Path], true)
	equal(t, attnPaths[staleDoc.Path], true)
	equal(t, attnPaths[spec.Path], true)
	equal(t, attnPaths["specs/demo/old-spec/notes.md"], false)
	equal(t, attnPaths["specs/demo/legacy-gen/spec.md"], false)
	equal(t, attnPaths[repDoc.Path], false)
	equal(t, attnPaths[doneSpec.Path], false)
	equal(t, attnPaths[depSpec.Path], false)
	equal(t, attnPaths[t2.Path], false)

	_, err = h.UnverifyDoc(doc.Path, "", "")
	fails(t, err, "확인 기록")
	_, err = h.UnverifyDoc(t2.Path, "", "")
	fails(t, err, "지식 또는 스펙")
	_, err = h.UnverifyDoc("knowledge/workspaces/demo/missing.md", "", "")
	fails(t, err, "찾을 수 없습니다")

	_, err = h.VerifyDoc(doc.Path, "", "human:reviewer", "", "확인")
	check(t, err)
	unverified, err := h.UnverifyDoc(doc.Path, "", "재검토 필요")
	check(t, err)
	equal(t, unverified.Trust, TrustUnverified)
	equal(t, unverified.Demoted, false)
	equal(t, len(unverified.Verified), 0)
	logDoc, err := h.Read("knowledge/log.md", "")
	check(t, err)
	if !strings.Contains(logDoc.Source, "Unverified `"+doc.Path+"`: 재검토 필요") {
		t.Fatalf("expected unverify entry in log.md:\n%s", logDoc.Source)
	}
	hist, err := h.History("", doc.Path, 1)
	check(t, err)
	if len(hist) == 0 || !strings.Contains(hist[0].Subject, "지식 확인 해제") {
		t.Fatalf("expected unverify commit in history: %+v", hist)
	}

	_, err = h.RestoreDoc(doc.Path, "", "")
	fails(t, err, "폐기된")
	_, err = h.RestoreDoc(spec.Path, "", "")
	fails(t, err, "지식 문서만")
	_, err = h.DeprecateDoc(doc.Path, "", repDoc.Path, "대체됨")
	check(t, err)
	attnAfterDep, err := h.Attention(Scope{All: true})
	check(t, err)
	for _, item := range attnAfterDep.Items {
		if item.Path == doc.Path {
			t.Fatal("deprecated knowledge doc must not be in attention")
		}
	}
	restored, err := h.RestoreDoc(doc.Path, "", "다시 사용")
	check(t, err)
	equal(t, restored.Status, "active")
	equal(t, restored.SupersededBy, "")
	wsIdx, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
	if strings.Contains(wsIdx.Source, "## Deprecated") || !strings.Contains(wsIdx.Source, "guide.md") {
		t.Fatalf("restored doc should move back to Concepts in index.md:\n%s", wsIdx.Source)
	}
	logDoc, err = h.Read("knowledge/log.md", "")
	check(t, err)
	if !strings.Contains(logDoc.Source, "Restored `"+doc.Path+"`: 다시 사용") {
		t.Fatalf("expected restore entry in log.md:\n%s", logDoc.Source)
	}

	verifiedSpec, err := h.VerifyDoc(spec.Path, "", "human:reviewer", "", "승인")
	check(t, err)
	origGenAt := verifiedSpec.Generated.At
	time.Sleep(1100 * time.Millisecond)

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := func(method, reqPath, body string, header bool) (int, map[string]any) {
		request, _ := http.NewRequest(method, server.URL+reqPath, strings.NewReader(body))
		if header {
			request.Header.Set("X-CTM", "1")
		}
		response, err := http.DefaultClient.Do(request)
		check(t, err)
		defer response.Body.Close()
		value := map[string]any{}
		_ = json.NewDecoder(response.Body).Decode(&value)
		return response.StatusCode, value
	}

	for _, nextStatus := range []string{"active", "deprecated", "draft"} {
		status, res := call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":%q}`, spec.Path, nextStatus), true)
		equal(t, status, 200)
		equal(t, res["status"].(string), nextStatus)
		equal(t, res["trust"].(string), TrustHumanReviewed)
		equal(t, res["demoted"].(bool), false)
	}
	specAfter, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specAfter.Generated.At, origGenAt)

	status, _ := call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"done"}`, spec.Path), true)
	equal(t, status, 400)
	status, _ = call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"active"}`, doneSpec.Path), true)
	equal(t, status, 400)
	status, legacyRes := call("POST", "/api/spec-status", `{"path":"specs/demo/legacy-gen/spec.md","status":"active"}`, true)
	equal(t, status, 200)
	equal(t, legacyRes["trust"].(string), TrustHumanReviewed)
	equal(t, legacyRes["demoted"].(bool), false)
	status, _ = call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"invalid"}`, spec.Path), true)
	equal(t, status, 400)
	status, _ = call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"active"}`, doc.Path), true)
	equal(t, status, 400)
	status, _ = call("POST", "/api/spec-status", `{"path":"specs/demo/missing-spec/spec.md","status":"active"}`, true)
	equal(t, status, 404)

	status, t4Doc := call("GET", "/api/doc?path="+t4.Path, "", false)
	equal(t, status, 200)
	depTasks := t4Doc["dep_tasks"].([]any)
	equal(t, len(depTasks), 1)
	equal(t, depTasks[0].(map[string]any)["status"].(string), "blocked")

	status, unvSpec := call("POST", "/api/doc-unverify", fmt.Sprintf(`{"path":%q}`, spec.Path), true)
	equal(t, status, 200)
	equal(t, unvSpec["trust"].(string), TrustUnverified)
	status, _ = call("POST", "/api/doc-unverify", fmt.Sprintf(`{"path":%q}`, spec.Path), true)
	equal(t, status, 400)

	status, _ = call("POST", "/api/doc-deprecate", fmt.Sprintf(`{"path":%q}`, doc.Path), true)
	equal(t, status, 200)
	statsAfterDep, err := h.Stats()
	check(t, err)
	equal(t, statsAfterDep["demo"].Concepts, 2)
	status, restRes := call("POST", "/api/doc-restore", fmt.Sprintf(`{"path":%q}`, doc.Path), true)
	equal(t, status, 200)
	equal(t, restRes["status"].(string), "active")
	status, _ = call("POST", "/api/doc-restore", fmt.Sprintf(`{"path":%q}`, doc.Path), true)
	equal(t, status, 400)

	status, space := call("GET", "/api/space?id=demo", "", false)
	equal(t, status, 200)
	specsRaw := space["specs"].([]any)
	equal(t, len(specsRaw), 4)
	specStatusesSeen := map[string]bool{}
	for _, raw := range specsRaw {
		specStatusesSeen[raw.(map[string]any)["status"].(string)] = true
	}
	equal(t, specStatusesSeen["draft"], true)
	equal(t, specStatusesSeen["active"], true)
	equal(t, specStatusesSeen["done"], true)
	equal(t, specStatusesSeen["deprecated"], true)

	tasksRaw := space["tasks"].([]any)
	equal(t, len(tasksRaw), 4)
	taskStatusesSeen := map[string]bool{}
	for _, raw := range tasksRaw {
		taskStatusesSeen[raw.(map[string]any)["status"].(string)] = true
	}
	equal(t, taskStatusesSeen["done"], true)
	equal(t, taskStatusesSeen["todo"], true)
}

func TestCoreAdapterQueryAPIs(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("", "shared-rule.md", ConceptInput{
		Type: "policy", Title: "공용 정책", Description: "공용 설명", Tags: []string{"Ops"}, Body: "공용 본문", By: "human:reviewer", Verify: true,
	})
	check(t, err)
	docA, err := h.WriteConcept("demo", "a.md", ConceptInput{
		Type: "runbook", Title: "문서 A", Description: "A 설명", Tags: []string{"db", "ops"}, Body: "참고: [공용 정책](../../../shared/shared-rule.md)", By: "agent:ci", Verify: true,
	})
	check(t, err)
	docB, err := h.WriteConcept("demo", "b.md", ConceptInput{
		Type: "concept", Title: "문서 B", Description: "B 설명", Tags: []string{"ui"}, StaleAfter: "2020-01-01", Body: "링크: [문서 A](./a.md) 및 [스펙](../../../specs/demo/alpha/spec.md)",
	})
	check(t, err)
	_, err = h.DeprecateDoc(docB.Path, "", "a.md", "대체")
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{})
	check(t, err)
	specID := spec.ID
	t1, err := h.TaskAdd("demo", "작업 1", TaskInput{Spec: &specID})
	check(t, err)
	t2, err := h.TaskAdd("demo", "작업 2", TaskInput{Spec: &specID, DependsOn: &[]string{t1.ID}})
	check(t, err)
	t3, err := h.TaskAdd("demo", "작업 3", TaskInput{Spec: &specID, DependsOn: &[]string{t2.ID}})
	check(t, err)

	ov, err := h.Overview()
	check(t, err)
	equal(t, ov.Home, h.Dir)
	equal(t, len(ov.Spaces), 2)
	equal(t, ov.Spaces[0].ID, "shared")
	equal(t, ov.Spaces[1].ID, "demo")
	equal(t, ov.Spaces[1].Concepts, 1)
	equal(t, ov.Spaces[1].Specs, 1)
	equal(t, ov.Spaces[1].Tasks, 3)

	sv, err := h.SpaceView("demo")
	check(t, err)
	equal(t, sv.ID, "demo")
	equal(t, len(sv.Concepts), 2)
	equal(t, len(sv.Specs), 1)
	equal(t, len(sv.Tasks), 3)

	sharedView, err := h.SpaceView("")
	check(t, err)
	equal(t, sharedView.ID, "shared")
	equal(t, len(sharedView.Concepts), 1)
	equal(t, len(sharedView.Specs), 0)
	equal(t, len(sharedView.Tasks), 0)
	_, err = h.SpaceView("bad space")
	fails(t, err, "워크스페이스 이름")

	indexDetail, err := h.ReadDetail("knowledge/index.md", "")
	check(t, err)
	equal(t, indexDetail.Doc.Layer, "okf")
	equal(t, len(indexDetail.Outgoing), 0)
	equal(t, len(indexDetail.Backlinks), 0)

	detailB, err := h.ReadDetail(docB.Path, "")
	check(t, err)
	equal(t, detailB.Space, "demo")
	equal(t, detailB.SupersededTarget, docA.Path)
	equal(t, len(detailB.Outgoing), 2)

	detailSpec, err := h.ReadDetail(spec.Path, "")
	check(t, err)
	if detailSpec.Spec == nil || detailSpec.Spec.ID != "alpha" {
		t.Fatalf("expected spec detail, got %+v", detailSpec.Spec)
	}
	equal(t, len(detailSpec.SpecTasks), 3)
	equal(t, len(detailSpec.BacklinkPaths()), 1)
	equal(t, detailSpec.BacklinkPaths()[0], docB.Path)

	detailT3, err := h.ReadDetail(t3.Path, "")
	check(t, err)
	equal(t, detailT3.SpecPath, spec.Path)
	equal(t, len(detailT3.DepTasks), 1)
	equal(t, detailT3.DepTasks[0].ID, t2.ID)
	equal(t, detailT3.DepTasks[0].Status, "blocked")

	write(t, h, "tasks/demo/missing-dep.md", "---\ntype: task\ntitle: 누락 선행\nstatus: todo\nx-id: missing-dep\nx-priority: normal\nx-depends-on:\n  - ghost-dep\n---\n\n# 누락 선행\n")
	detailMissingDep, err := h.ReadDetail("tasks/demo/missing-dep.md", "")
	check(t, err)
	equal(t, len(detailMissingDep.DepTasks), 1)
	equal(t, detailMissingDep.DepTasks[0].ID, "ghost-dep")
	equal(t, detailMissingDep.DepTasks[0].Status, "missing")

	resList, err := h.Resources()
	check(t, err)
	resPaths := map[string]bool{}
	for _, r := range resList {
		resPaths[r.Path] = true
	}
	equal(t, resPaths["knowledge/index.md"], true)
	equal(t, resPaths["knowledge/log.md"], true)
	equal(t, resPaths[docA.Path], true)
	equal(t, resPaths[spec.Path], true)
	equal(t, resPaths[t1.Path], false)

	write(t, h, "knowledge/workspaces/demo/demoted.md", "---\ntype: decision\ntitle: 강등 문서\nstatus: active\ngenerated:\n  by: agent:ctm\n  at: \"2026-02-01T00:00:00Z\"\nverified:\n  - by: human:reviewer\n    at: \"2026-01-01T00:00:00Z\"\n---\n\n본문\n")
	verifiedDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "verified"})
	check(t, err)
	equal(t, len(verifiedDocs), 2)
	tagDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Tags: []string{"OPS"}})
	check(t, err)
	equal(t, len(tagDocs), 2)
	staleDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "stale"})
	check(t, err)
	equal(t, len(staleDocs), 1)
	equal(t, staleDocs[0].Path, docB.Path)
	typeDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Types: []string{"DECISION"}})
	check(t, err)
	equal(t, len(typeDocs), 1)
	equal(t, typeDocs[0].Path, "knowledge/workspaces/demo/demoted.md")
	statusDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Status: "deprecated"})
	check(t, err)
	equal(t, len(statusDocs), 1)
	equal(t, statusDocs[0].Path, docB.Path)
	demotedDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "demoted"})
	check(t, err)
	equal(t, len(demotedDocs), 1)
	equal(t, demotedDocs[0].Path, "knowledge/workspaces/demo/demoted.md")

	origin := gitRepo(t, map[string]string{
		"skills/tdd/SKILL.md":  skillFile("tdd", "테스트 우선"),
		"skills/tdd/notes.txt": "plain text",
		"skills/tdd/bin.md":    "bad\x00md",
	})
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)
	rootBrowse, err := h.SkillBrowse("")
	check(t, err)
	equal(t, rootBrowse.Path, "skills")

	mdFile, err := h.ReadSkillFile("skills/vendor/pack/skills/tdd/SKILL.md")
	check(t, err)
	equal(t, mdFile.Markdown, true)
	equal(t, metaText(mdFile.Meta, "name"), "tdd")
	txtFile, err := h.ReadSkillFile("skills/vendor/pack/skills/tdd/notes.txt")
	check(t, err)
	equal(t, txtFile.Markdown, false)
	binMdFile, err := h.ReadSkillFile("skills/vendor/pack/skills/tdd/bin.md")
	check(t, err)
	equal(t, binMdFile.Binary, true)
	equal(t, binMdFile.Markdown, false)

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := func(method, reqPath, body string, header bool) (int, map[string]any) {
		request, _ := http.NewRequest(method, server.URL+reqPath, strings.NewReader(body))
		if header {
			request.Header.Set("X-CTM", "1")
		}
		response, err := http.DefaultClient.Do(request)
		check(t, err)
		defer response.Body.Close()
		value := map[string]any{}
		_ = json.NewDecoder(response.Body).Decode(&value)
		return response.StatusCode, value
	}
	status, browsed := call("GET", "/api/skill-browse", "", false)
	equal(t, status, 200)
	equal(t, browsed["path"].(string), "skills")

	status, skillFileRes := call("GET", "/api/skill-file?path=skills/vendor/pack/skills/tdd/SKILL.md", "", false)
	equal(t, status, 200)
	if !strings.Contains(skillFileRes["html"].(string), "<p>본문</p>") {
		t.Fatalf("expected skill markdown html: %+v", skillFileRes)
	}
	if len(skillFileRes["meta"].([]any)) < 2 {
		t.Fatalf("expected skill meta fields: %+v", skillFileRes)
	}

	status, forkRes := call("POST", "/api/skill-fork", `{"id":"pack/tdd"}`, true)
	equal(t, status, 200)
	equal(t, forkRes["path"].(string), "skills/own/tdd")
}
