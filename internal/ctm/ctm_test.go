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
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"task_add","arguments":{"scope":"demo","title":"세션 미들웨어 추가","next":"핸들러 작성"}}}`,
	}
	var out bytes.Buffer
	err := ServeMCP(context.Background(), h, strings.NewReader(strings.Join(requests, "\n")+"\n"), &out)
	check(t, err)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	equal(t, len(lines), 9)
	if !strings.Contains(lines[0], `"protocolVersion"`) {
		t.Fatalf("initialize: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"search"`) || !strings.Contains(lines[1], `"task_add"`) {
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
	if !strings.Contains(lines[8], `세션 미들웨어 추가`) {
		t.Fatalf("task_add: %s", lines[8])
	}
}

func TestTasks(t *testing.T) {
	h := testHome(t)
	_, err := h.TaskAdd("demo", " ", TaskInput{})
	fails(t, err, "제목")
	goal, next := "동점 순서가 일정해야 한다", "정렬 함수 확인"
	conditions := []string{"테스트 통과", "문서 갱신"}
	task, err := h.TaskAdd("demo", "검색 정렬 수정", TaskInput{Goal: &goal, Next: &next, DoneWhen: &conditions})
	check(t, err)
	equal(t, task.Status, "todo")
	equal(t, task.Next, next)
	if !strings.HasPrefix(task.Path, "tasks/demo/") {
		t.Fatalf("tasks live separately from knowledge: %s", task.Path)
	}

	status, owner, current := "doing", "claude", "본문에 제목처럼 보이는 줄이 있다\n```\n## 다음 행동\n```"
	task, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: &status, Owner: &owner, Current: &current})
	check(t, err)
	equal(t, task.Owner, "claude")
	_, doc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, section(doc.Body, sectionCurrent), current)
	equal(t, section(doc.Body, sectionDone), "- 테스트 통과\n- 문서 갱신")

	second, err := h.TaskAdd("demo", "두 번째", TaskInput{})
	check(t, err)
	choice, _, err := h.TaskNext("demo", "")
	check(t, err)
	equal(t, choice.State, "resume")
	equal(t, choice.Task.ID, task.ID)
	choice, _, _ = h.TaskNext("demo", "codex")
	equal(t, choice.State, "start")
	equal(t, choice.Task.ID, second.ID)

	done, err := h.TaskDone("demo", task.ID)
	check(t, err)
	if exists(h, done.Path) {
		t.Fatal("a finished task is removed")
	}
	_, err = h.TaskAdd("", "공용 작업", TaskInput{})
	fails(t, err, "워크스페이스")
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
	dir, err := h.SkillFork("pack/tdd")
	check(t, err)
	equal(t, dir, h.path("skills/own/tdd"))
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
	equal(t, overview["attention"].(float64), 0)

	status, _ = call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, false)
	equal(t, status, 403)
	status, verified := call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, true)
	equal(t, status, 200)
	equal(t, verified["trust"].(string), TrustHumanReviewed)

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
