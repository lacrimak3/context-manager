package core

import (
	"encoding/json"
	"errors"
	"fmt"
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
		Type:        Some("policy"),
		Title:       Some("공용 규칙"),
		Description: Some("모든 저장소 공통 규칙"),
		Tags:        Some([]string{"ops", "git"}),
		Sources:     Some([]SourceRef{{Resource: "docs/policy.md"}}),
		Body:        Some("main 브랜치에서만 배포한다."),
		By:          "agent:claude",
	})
	check(t, err)
	equal(t, shared.Path, "knowledge/shared/rules.md")
	equal(t, shared.Trust, TrustUnverified)
	equal(t, shared.Demoted, false)

	doc, err := h.WriteConcept("demo", "arch/deploy.md", ConceptInput{
		Type:        Some("runbook"),
		Title:       Some("배포 절차"),
		Description: Some("태그 기반 배포와 예외 상황"),
		Tags:        Some([]string{"deploy"}),
		Sources:     Some([]SourceRef{{Resource: "scripts/deploy.sh"}}),
		Body:        Some("태그를 달면 배포된다. 참고: [공용 규칙](../../../shared/rules.md)"),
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
	fails(t, err, "확인자(by)")
	_, err = h.VerifyDoc(doc.Path, "", "invalid", "", "잘못된 확인자")
	fails(t, err, "확인자(by)")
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
		Body: Some("태그를 달면 배포된다. 수정됨. [공용 규칙](../../../shared/rules.md)"),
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
		Type: Some("runbook"), Title: Some("배포 절차 v2"), Description: Some("새 배포 절차"), Body: Some("v2 본문"),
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
		Type:        Some("runbook"),
		Title:       Some("Staging DB 초기화"),
		Description: Some("staging DB는 매일 03:00에 초기화된다"),
		Tags:        Some([]string{"db", "staging"}),
		Body:        Some("03:00 전후 통합 테스트는 초기화 때문에 실패할 수 있다."),
		By:          "human:reviewer",
		Verify:      true,
	})
	check(t, err)
	_, err = h.WriteConcept("", "deploy.md", ConceptInput{
		Type:        Some("decision"),
		Title:       Some("배포 정책"),
		Description: Some("main 브랜치 배포 결정"),
		Tags:        Some([]string{"deploy"}),
		Body:        Some("모든 저장소는 main에서 배포한다."),
		By:          "agent:claude",
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "old.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("낡은 초기화 규칙"),
		Description: Some("폐기된 규칙"),
		Status:      Some("deprecated"),
		Body:        Some("초기화 옛날 문서"),
	})
	check(t, err)

	scope, _ := ParseScope("demo")
	res, err := h.Search(SearchOptions{Query: "초기화 STAGING", Scope: scope})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Total, 1)
	equal(t, res.Items[0].Path, "knowledge/workspaces/demo/staging.md")
	equal(t, res.Items[0].Trust, TrustHumanReviewed)

	res, err = h.Search(SearchOptions{Query: "초기화", Scope: scope, IncludeDeprecated: true})
	check(t, err)
	equal(t, len(res.Items), 2)
	equal(t, res.Total, 2)

	res, err = h.Search(SearchOptions{Query: "배포", Scope: scope, Types: []string{"decision"}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Path, "knowledge/shared/deploy.md")

	res, err = h.Search(SearchOptions{Query: "배포", Scope: scope, Trust: TrustHumanReviewed})
	check(t, err)
	equal(t, len(res.Items), 0)

	res, err = h.Search(SearchOptions{Query: "초기화", Scope: scope, Tags: []string{"db"}})
	check(t, err)
	equal(t, len(res.Items), 1)

	res, err = h.Search(SearchOptions{Query: "   ", Scope: scope})
	check(t, err)
	equal(t, len(res.Items), 2)
	equal(t, res.Parsed.Scope, "demo")

	_, err = h.Search(SearchOptions{Query: "   ", Scope: Scope{All: true}})
	fails(t, err, "검색어")
}

func TestSearchInlineParserAndContract(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "staging.md", ConceptInput{
		Type:        Some("runbook"),
		Title:       Some("Staging DB 초기화"),
		Description: Some("매일 03:00에 초기화된다"),
		Tags:        Some([]string{"ops", "db"}),
		Body:        Some("03:00 및 https://example.com/a:b 참고. foo:bar 텍스트."),
		By:          "human:reviewer",
		Verify:      true,
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "old.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("구버전 초기화"),
		Description: Some("폐기된 문서"),
		Tags:        Some([]string{"ops"}),
		Status:      Some("deprecated"),
		Body:        Some("옛날 초기화"),
	})
	check(t, err)
	_, err = h.WriteConcept("", "shared-rule.md", ConceptInput{
		Type:        Some("policy"),
		Title:       Some("공용 배포 규칙"),
		Description: Some("공용 규칙"),
		Tags:        Some([]string{"ops"}),
		Body:        Some("scope:demo 텍스트가 본문에 있음"),
	})
	check(t, err)
	_, err = h.WriteConcept("other", "other-note.md", ConceptInput{
		Type:        Some("decision"),
		Title:       Some("다른 워크스페이스 결정"),
		Description: Some("other 전용"),
		Tags:        Some([]string{"arch"}),
		Body:        Some("초기화 관련 다른 문서"),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "search-spec", "검색 스펙", SpecInput{
		Description: Some("스펙 검색 테스트"),
	})
	check(t, err)
	t1, err := h.TaskAdd("demo", "선행 작업", TaskInput{})
	check(t, err)
	t2, err := h.TaskAdd("demo", "차단된 작업", TaskInput{DependsOn: Some([]string{t1.ID})})
	check(t, err)

	res, err := h.Search(SearchOptions{Query: "검색", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 0)

	res, err = h.Search(SearchOptions{Query: "include:specs 검색", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Layer, LayerSpecs)
	equal(t, res.Parsed.IncludeSpecs, true)
	equal(t, res.Parsed.Text, "검색")

	res, err = h.Search(SearchOptions{Query: "type:spec", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Parsed.IncludeSpecs, true)
	equal(t, res.Parsed.Types[0], "spec")

	res, err = h.Search(SearchOptions{Query: "type:task status:blocked", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Path, t2.Path)
	equal(t, res.Items[0].Status, "blocked")
	equal(t, res.Parsed.IncludeTasks, true)
	equal(t, res.Parsed.Status, "blocked")

	res, err = h.Search(SearchOptions{Query: "include:tasks status:todo", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Path, t1.Path)

	res, err = h.Search(SearchOptions{Query: `03:00 https://example.com/a:b foo:bar`, Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Parsed.Text, `03:00 https://example.com/a:b foo:bar`)

	res, err = h.Search(SearchOptions{Query: `match:all "scope:demo"`, Scope: Scope{All: true}})
	check(t, err)
	equal(t, res.Parsed.Scope, "")
	equal(t, res.Parsed.AllTerms, true)
	equal(t, res.Parsed.Text, `"scope:demo"`)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Path, "knowledge/shared/shared-rule.md")

	otherScope, _ := ParseScope("other")
	res, err = h.Search(SearchOptions{
		Query:        "scope:demo trust:human-reviewed status:active type:decision #db include:specs match:all 초기화",
		Scope:        otherScope,
		Types:        []string{"runbook"},
		Trust:        TrustUnverified,
		Tags:         []string{"ops"},
		Status:       "draft",
		IncludeTasks: true,
	})
	check(t, err)
	equal(t, res.Parsed.Scope, "demo")
	equal(t, res.Parsed.Trust, TrustHumanReviewed)
	equal(t, res.Parsed.Status, "active")
	equal(t, len(res.Parsed.Types), 2)
	equal(t, len(res.Parsed.Tags), 2)
	equal(t, res.Parsed.IncludeSpecs, true)
	equal(t, res.Parsed.IncludeTasks, true)
	equal(t, res.Parsed.AllTerms, true)
	equal(t, res.Parsed.Text, "초기화")
	equal(t, len(res.Items), 1)

	res, err = h.Search(SearchOptions{Query: "include:deprecated #ops", Scope: Scope{All: true}})
	check(t, err)
	equal(t, res.Parsed.IncludeDeprecated, true)
	equal(t, len(res.Items), 3)

	res, err = h.Search(SearchOptions{Query: "tag:ops status:deprecated", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), 1)
	equal(t, res.Items[0].Path, "knowledge/workspaces/demo/old.md")

	res, err = h.Search(SearchOptions{Query: "scope:demo include:specs,tasks", Scope: Scope{All: true}})
	check(t, err)
	equal(t, res.Parsed.IncludeSpecs, true)
	equal(t, res.Parsed.IncludeTasks, true)
	if len(res.Items) < 4 {
		t.Fatalf("expected knowledge+spec+tasks hits, got %d", len(res.Items))
	}
	specIdx, taskIdx := -1, -1
	for i, hit := range res.Items {
		if hit.Layer == LayerSpecs && specIdx < 0 {
			specIdx = i
		}
		if hit.Layer == LayerTasks && taskIdx < 0 {
			taskIdx = i
		}
	}
	if specIdx < 0 || taskIdx < 0 || specIdx > taskIdx {
		t.Fatalf("expected specs before tasks on equal score: specIdx=%d taskIdx=%d", specIdx, taskIdx)
	}

	for i := 0; i < 25; i++ {
		_, err = h.WriteConcept("bulk", fmt.Sprintf("doc-%02d.md", i), ConceptInput{
			Type:  Some("concept"),
			Title: Some(fmt.Sprintf("벌크문서 %02d", i)),
			Body:  Some("bulksentinel 내용"),
		})
		check(t, err)
	}
	res, err = h.Search(SearchOptions{Query: "bulksentinel", Scope: Scope{All: true}})
	check(t, err)
	equal(t, len(res.Items), DefaultSearchLimit)
	equal(t, res.Total, 25)
}

func TestValidateAndDrift(t *testing.T) {
	h := testHome(t)
	srcFile := filepath.Join(t.TempDir(), "upstream.go")
	check(t, os.WriteFile(srcFile, []byte("package main\n"), 0644))

	write(t, h, "knowledge/workspaces/demo/README.md", "# Just a readme without type\n")
	_, err := h.WriteConcept("demo", "stale.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("만료 테스트"),
		Description: Some("만료와 깨진 링크 테스트"),
		StaleAfter:  Some("2020-01-01"),
		Sources:     Some([]SourceRef{{Resource: srcFile, LastModified: "2020-01-01T00:00:00Z"}}),
		Body:        Some("깨진 링크: [없음](./missing.md)"),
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
	doc, err := h.WriteConcept("demo", "a.md", ConceptInput{Type: Some("concept"), Title: Some("A"), Description: Some("첫 내용"), Body: Some("첫 본문")})
	check(t, err)
	_, err = h.WriteConcept("demo", "a.md", ConceptInput{Body: Some("두 번째 본문")})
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

func TestTasks(t *testing.T) {
	h := testHome(t)
	_, err := h.TaskAdd("demo", " ", TaskInput{})
	fails(t, err, "제목")
	goal, next := "동점 순서가 일정해야 한다", "internal/ctm/search.go 정렬 함수 확인"
	conditions := []string{"테스트 통과", "문서 갱신"}
	task, err := h.TaskAdd("demo", "검색 정렬 수정", TaskInput{Goal: Some(goal), Next: Some(next), DoneWhen: Some(conditions)})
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

	explicitTask, err := h.TaskAdd("demo", "명시 슬러그 작업", TaskInput{ID: Some("custom-slug")})
	check(t, err)
	equal(t, explicitTask.ID, "custom-slug")
	_, err = h.TaskAdd("demo", "중복 슬러그", TaskInput{ID: Some("custom-slug")})
	fails(t, err, "이미 존재")
	_, err = h.TaskAdd("demo", "잘못된 슬러그", TaskInput{ID: Some("bad/id")})
	fails(t, err, "작업 ID")
	_, err = h.TaskDone("demo", explicitTask.ID, "", "")
	check(t, err)
	_, rawDoc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, rawDoc.Type, "task")
	equal(t, metaText(rawDoc.Meta, "x-id"), task.ID)

	current := "본문에 제목처럼 보이는 줄이 있다\n```\n## 다음 행동\n```"
	task, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: Some("doing"), Owner: Some("claude"), Current: Some(current)})
	check(t, err)
	equal(t, task.Owner, "claude")
	_, doc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, section(doc.Body, sectionCurrent), current)
	equal(t, section(doc.Body, sectionDone), "- [ ] 테스트 통과\n- [ ] 문서 갱신")

	_, err = h.TaskDone("demo", task.ID, "", "")
	fails(t, err, "미완료 항목")

	task, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 1}}, true, "")
	check(t, err)
	equal(t, task.CheckDone, 1)
	_, err = h.TaskDone("demo", task.ID, "", "")
	fails(t, err, "문서 갱신")

	task, err = h.TaskCheck("demo", task.ID, []CheckItem{{Index: 2}}, true, "")
	check(t, err)
	equal(t, task.CheckDone, 2)

	second, err := h.TaskAdd("demo", "두 번째", TaskInput{DependsOn: Some([]string{task.ID})})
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
	spec, err := h.SpecAdd("demo", "raw-ingest", "raw 원본 보관", SpecInput{
		Description:  Some("원본 보관 및 정리 스펙"),
		Intent:       Some("외부 원문을 보관하고 근거 대조 후 지식으로 정리한다."),
		Requirements: Some([]string{"원본 보관·조회·삭제", "미정리 원본 ingest", "범위 밖: 외부 크롤링"}),
		Decisions:    Some([]string{"raw/는 .gitignore로 제외"}),
		Questions:    Some([]string{"업로드 크기 제한"}),
		Verification: Some("go test ./... 통과"),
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
	spec, err = h.SpecUpdate("demo", "raw-ingest", SpecInput{Status: Some("active")})
	check(t, err)
	equal(t, spec.Status, "active")
	equal(t, spec.Trust, TrustHumanReviewed)
	equal(t, spec.Demoted, false)
	spec, err = h.SpecUpdate("demo", "raw-ingest", SpecInput{Description: Some("원본 보관 및 정리 스펙 (수정)")})
	check(t, err)
	equal(t, spec.Demoted, true)
	_, err = h.VerifyDoc("raw-ingest", "demo", "human:reviewer", "", "재확인")
	check(t, err)

	_, err = h.TaskAdd("demo", "잘못된 커버", TaskInput{Spec: Some("raw-ingest"), Covers: Some([]string{"R99"})})
	fails(t, err, "R99")

	t1, err := h.TaskAdd("demo", "원본 보관 CLI", TaskInput{Spec: Some("raw-ingest"), Covers: Some([]string{"R1"}), DoneWhen: Some([]string{"CLI 테스트 통과"})})
	check(t, err)
	t2, err := h.TaskAdd("demo", "ingest 구현", TaskInput{Spec: Some("raw-ingest"), Covers: Some([]string{"R2"}), DependsOn: Some([]string{t1.ID})})
	check(t, err)

	_, err = h.TaskUpdate("demo", t1.ID, TaskInput{DependsOn: Some([]string{t2.ID})})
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

	_, err = h.TaskCheck("demo", t1.ID, []CheckItem{{Index: 1}}, true, "")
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
	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{Requirements: Some([]string{"첫 번째 요구", "두 번째 요구"})})
	check(t, err)
	write(t, h, "specs/demo/alpha/design.md", "---\ntype: design\ntitle: 보조 설계\n---\n설계 본문\n")
	auxDoc, err := h.Read("alpha/design.md", "demo")
	check(t, err)
	equal(t, auxDoc.Path, "specs/demo/alpha/design.md")
	_, err = h.VerifyDoc("alpha/design.md", "demo", "human:reviewer", "", "확인")
	check(t, err)

	t1, err := h.TaskAdd("demo", "알파 작업", TaskInput{Spec: Some("alpha"), Covers: Some([]string{"R1"})})
	check(t, err)
	taskByName, err := h.Read(t1.ID+".md", "demo")
	check(t, err)
	equal(t, taskByName.Path, t1.Path)

	_, err = h.SpecUpdate("demo", "alpha", SpecInput{Requirements: Some([]string{"R2: 두 번째만 남김"})})
	fails(t, err, "R1")

	updatedSpec, err := h.SpecUpdate("demo", "alpha", SpecInput{Requirements: Some([]string{"R1: 첫 번째 유지", "세 번째 신규"})})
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

	extTask, err := h.TaskAdd("demo", "외부 후속 작업", TaskInput{DependsOn: Some([]string{t1.ID})})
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

	_, err = h.TaskUpdate("demo", extTask.ID, TaskInput{DependsOn: Some([]string{})})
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

	res, err := h.Search(SearchOptions{Query: "구버전", Scope: Scope{Spaces: []string{"demo"}}, IncludeTasks: true, Trust: TrustHumanReviewed})
	check(t, err)
	equal(t, len(res.Items), 0)

	_, err = h.SpecAdd("demo", "beta", "베타 스펙", SpecInput{})
	check(t, err)
	bt1, err := h.TaskAdd("demo", "베타1", TaskInput{Spec: Some("beta")})
	check(t, err)
	bt2, err := h.TaskAdd("demo", "베타2", TaskInput{Spec: Some("beta"), DependsOn: Some([]string{bt1.ID})})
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

func TestStatusControlsAndAttention(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "guide.md", ConceptInput{
		Type: Some("concept"), Title: Some("운영 가이드"), Description: Some("운영 규칙"), Body: Some("초기 본문"),
	})
	check(t, err)
	repDoc, err := h.WriteConcept("demo", "guide-v2.md", ConceptInput{
		Type: Some("concept"), Title: Some("운영 가이드 v2"), Description: Some("새 운영 규칙"), Body: Some("새 본문"), Verify: true, By: "human:reviewer",
	})
	check(t, err)
	staleDoc, err := h.WriteConcept("demo", "stale.md", ConceptInput{
		Type: Some("concept"), Title: Some("만료 문서"), Description: Some("만료됨"), StaleAfter: Some("2020-01-01"), Body: Some("옛날"), Verify: true, By: "human:reviewer",
	})
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{})
	check(t, err)
	doneSpec, err := h.SpecAdd("demo", "finished", "완료 스펙", SpecInput{})
	check(t, err)
	_, err = h.SpecDone("demo", doneSpec.ID)
	check(t, err)
	depSpec, err := h.SpecAdd("demo", "old-spec", "폐기 스펙", SpecInput{})
	check(t, err)
	_, err = h.SpecUpdate("demo", depSpec.ID, SpecInput{Status: Some("deprecated")})
	check(t, err)
	write(t, h, "specs/demo/old-spec/notes.md", "---\ntype: design\ntitle: 보조 설계\n---\n본문\n")

	t1, err := h.TaskAdd("demo", "선행 작업", TaskInput{Spec: Some(spec.ID)})
	check(t, err)
	t2, err := h.TaskAdd("demo", "후속 작업", TaskInput{Spec: Some(spec.ID), DependsOn: Some([]string{t1.ID})})
	check(t, err)
	t3, err := h.TaskAdd("demo", "차단된 선행의 후속", TaskInput{Spec: Some(spec.ID), DependsOn: Some([]string{t2.ID})})
	check(t, err)
	_, err = h.TaskDone("demo", t1.ID, "완료", "")
	check(t, err)
	_, err = h.TaskAdd("demo", "열린 선행 대기", TaskInput{Spec: Some(spec.ID), DependsOn: Some([]string{t3.ID})})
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
}

func TestCoreAdapterQueryAPIs(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("", "shared-rule.md", ConceptInput{
		Type: Some("policy"), Title: Some("공용 정책"), Description: Some("공용 설명"), Tags: Some([]string{"Ops"}), Body: Some("공용 본문"), By: "human:reviewer", Verify: true,
	})
	check(t, err)
	docA, err := h.WriteConcept("demo", "a.md", ConceptInput{
		Type: Some("runbook"), Title: Some("문서 A"), Description: Some("A 설명"), Tags: Some([]string{"db", "ops"}), Body: Some("참고: [공용 정책](../../../shared/shared-rule.md)"), By: "agent:ci", Verify: true,
	})
	check(t, err)
	docB, err := h.WriteConcept("demo", "b.md", ConceptInput{
		Type: Some("concept"), Title: Some("문서 B"), Description: Some("B 설명"), Tags: Some([]string{"ui"}), StaleAfter: Some("2020-01-01"), Body: Some("링크: [문서 A](./a.md) 및 [스펙](../../../specs/demo/alpha/spec.md)"),
	})
	check(t, err)
	_, err = h.DeprecateDoc(docB.Path, "", "a.md", "대체")
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", SpecInput{})
	check(t, err)
	t1, err := h.TaskAdd("demo", "작업 1", TaskInput{Spec: Some(spec.ID)})
	check(t, err)
	t2, err := h.TaskAdd("demo", "작업 2", TaskInput{Spec: Some(spec.ID), DependsOn: Some([]string{t1.ID})})
	check(t, err)
	t3, err := h.TaskAdd("demo", "작업 3", TaskInput{Spec: Some(spec.ID), DependsOn: Some([]string{t2.ID})})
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
	equal(t, len(sv.Specs), 1)
	equal(t, len(sv.Tasks), 3)

	sharedView, err := h.SpaceView("")
	check(t, err)
	equal(t, sharedView.ID, "shared")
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
	verifiedDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "verified", Recursive: true})
	check(t, err)
	equal(t, len(verifiedDocs.Docs), 2)
	tagDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Tags: []string{"OPS"}, Recursive: true})
	check(t, err)
	equal(t, len(tagDocs.Docs), 2)
	staleDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "stale", Recursive: true})
	check(t, err)
	equal(t, len(staleDocs.Docs), 1)
	equal(t, staleDocs.Docs[0].Path, docB.Path)
	typeDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Types: []string{"DECISION"}, Recursive: true})
	check(t, err)
	equal(t, len(typeDocs.Docs), 1)
	equal(t, typeDocs.Docs[0].Path, "knowledge/workspaces/demo/demoted.md")
	statusDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Status: "deprecated", Recursive: true})
	check(t, err)
	equal(t, len(statusDocs.Docs), 1)
	equal(t, statusDocs.Docs[0].Path, docB.Path)
	demotedDocs, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Trust: "demoted", Recursive: true})
	check(t, err)
	equal(t, len(demotedDocs.Docs), 1)
	equal(t, demotedDocs.Docs[0].Path, "knowledge/workspaces/demo/demoted.md")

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
}

func TestOptionalJSON(t *testing.T) {
	type payload struct {
		A Optional[string]   `json:"a"`
		B Optional[string]   `json:"b"`
		C Optional[string]   `json:"c"`
		D Optional[[]string] `json:"d"`
		E Optional[[]string] `json:"e"`
	}
	var got payload
	check(t, json.Unmarshal([]byte(`{"b":null,"c":"","d":[],"e":["x"]}`), &got))
	equal(t, got.A.Set, false)
	equal(t, got.B.Set, false)
	v, ok := got.C.Get()
	equal(t, ok, true)
	equal(t, v, "")
	d, ok := got.D.Get()
	equal(t, ok, true)
	equal(t, len(d), 0)
	e, ok := got.E.Get()
	equal(t, ok, true)
	equal(t, len(e), 1)
	equal(t, e[0], "x")

	preset := Some("before")
	check(t, json.Unmarshal([]byte(`null`), &preset))
	equal(t, preset.Set, false)
	equal(t, preset.Value, "")
}

func TestStructuredConceptWriteAndUpdateContract(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "bad.md", ConceptInput{Type: Some("  ")})
	fails(t, err, "type")
	_, err = h.WriteConcept("demo", "bad.md", ConceptInput{Title: Some(" ")})
	fails(t, err, "title")
	_, err = h.WriteConcept("demo", "bad.md", ConceptInput{Status: Some("")})
	fails(t, err, "status")
	_, err = h.WriteConcept("demo", "bad.md", ConceptInput{Status: Some("unknown")})
	fails(t, err, "status")
	_, err = h.WriteConcept("demo", "bad.md", ConceptInput{Title: Some("ok"), By: "badactor"})
	fails(t, err, "by")

	richSrc := []SourceRef{{
		ID:           "src-1",
		Title:        "원본 문서",
		Resource:     "docs/origin.md",
		LastModified: "2026-01-01T00:00:00Z",
		Author:       "alice",
	}}
	doc, err := h.WriteConcept("demo", "doc.md", ConceptInput{
		Type:        Some("decision"),
		Title:       Some("초기 제목"),
		Description: Some("초기 설명"),
		Tags:        Some([]string{"ops", "api"}),
		Resource:    Some("https://example.com/api"),
		StaleAfter:  Some("2028-01-01"),
		Sources:     Some(richSrc),
		Body:        Some("초기 본문"),
		By:          "human:reviewer",
		Verify:      true,
	})
	check(t, err)
	equal(t, doc.Trust, TrustHumanReviewed)
	equal(t, doc.Resource, "https://example.com/api")
	equal(t, len(doc.Sources), 1)
	equal(t, doc.Sources[0], richSrc[0])

	_, err = h.WriteConcept("demo", "doc.md", ConceptInput{By: "human:reviewer"})
	fails(t, err, "바꿀 항목")
	_, err = h.UpdateConcept(doc.Path, ConceptInput{By: "human:reviewer"})
	fails(t, err, "바꿀 항목")

	origGen := doc.Generated.At
	time.Sleep(1100 * time.Millisecond)

	draftDoc, err := h.UpdateConcept(doc.Path, ConceptInput{Status: Some("draft"), By: "human"})
	check(t, err)
	equal(t, draftDoc.Status, "draft")
	equal(t, draftDoc.Generated.At, origGen)
	equal(t, draftDoc.Trust, TrustHumanReviewed)
	equal(t, draftDoc.Demoted, false)

	_, err = h.DeprecateDoc(doc.Path, "", "doc.md", "임시 폐기")
	check(t, err)
	wsIdxDep, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
	if !strings.Contains(wsIdxDep.Source, "## Deprecated") {
		t.Fatalf("expected Deprecated section:\n%s", wsIdxDep.Source)
	}
	restored, err := h.UpdateConcept(doc.Path, ConceptInput{Status: Some("active"), By: "human"})
	check(t, err)
	equal(t, restored.Status, "active")
	equal(t, restored.SupersededBy, "")
	equal(t, restored.Generated.At, origGen)
	equal(t, restored.Trust, TrustHumanReviewed)
	wsIdxAfter, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
	if strings.Contains(wsIdxAfter.Source, "## Deprecated") {
		t.Fatalf("expected doc moved out of Deprecated:\n%s", wsIdxAfter.Source)
	}

	write(t, h, doc.Path, strings.Replace(restored.Source, "type: decision", "type: decision\nsource: legacy-ref", 1))
	cleared, err := h.UpdateConcept(doc.Path, ConceptInput{
		Description: Some(""),
		Tags:        Some([]string{}),
		Resource:    Some(""),
		StaleAfter:  Some(""),
		Sources:     Some([]SourceRef{}),
		Body:        Some(""),
		By:          "agent:tester",
	})
	check(t, err)
	equal(t, cleared.Description, "")
	equal(t, len(cleared.Tags), 0)
	equal(t, cleared.Resource, "")
	equal(t, cleared.StaleAfter, "")
	equal(t, len(cleared.Sources), 0)
	equal(t, metaText(cleared.Meta, "source"), "")
	equal(t, strings.TrimSpace(cleared.Body), "")
	equal(t, cleared.Demoted, true)

	genBeforeVerifyOnly := cleared.Generated.At
	time.Sleep(1100 * time.Millisecond)
	reverified, err := h.UpdateConcept(doc.Path, ConceptInput{By: "human", Verify: true})
	check(t, err)
	equal(t, reverified.Generated.At, genBeforeVerifyOnly)
	equal(t, reverified.Trust, TrustHumanReviewed)
	equal(t, reverified.Demoted, false)

	_, err = h.UpdateConcept("knowledge/workspaces/demo/missing.md", ConceptInput{Title: Some("없음")})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
	for _, badPath := range []string{"knowledge/index.md", "knowledge/log.md", "specs/demo/a/spec.md", "tasks/demo/t1.md"} {
		_, err = h.UpdateConcept(badPath, ConceptInput{Title: Some("불가")})
		if err == nil || errors.Is(err, ErrNotFound) {
			t.Fatalf("path %s should fail with non-NotFound error, got %v", badPath, err)
		}
	}
	write(t, h, "knowledge/workspaces/demo/broken.md", "---\ntype: [broken\n---\n본문\n")
	_, err = h.UpdateConcept("knowledge/workspaces/demo/broken.md", ConceptInput{Title: Some("수정")})
	fails(t, err, "손상")
	write(t, h, "knowledge/workspaces/demo/notype.md", "---\ntitle: 타입 없음\n---\n본문\n")
	_, err = h.UpdateConcept("knowledge/workspaces/demo/notype.md", ConceptInput{Title: Some("수정")})
	fails(t, err, "type")
}

func TestStructuredSpecTaskCheckAndDocDetailContract(t *testing.T) {
	h := testHome(t)
	richSrc := []SourceRef{{ID: "s1", Title: "참고", Resource: "knowledge/shared/a.md", Author: "reviewer"}}
	spec, err := h.SpecAdd("demo", "edit-spec", "편집 스펙", SpecInput{
		Description: Some("지워질 설명"),
		Sources:     Some(richSrc),
		By:          "human:reviewer",
		Verify:      true,
	})
	check(t, err)
	equal(t, spec.Trust, TrustHumanReviewed)
	equal(t, len(spec.Sources), 1)
	equal(t, spec.Sources[0], richSrc[0])

	specAfterClear, err := h.SpecUpdate("", spec.Path, SpecInput{
		Description: Some(""),
		Sources:     Some([]SourceRef{}),
		By:          "agent:ctm",
	})
	check(t, err)
	equal(t, specAfterClear.Description, "")
	equal(t, len(specAfterClear.Sources), 0)
	specRaw := h.mustRead(t, spec.Path)
	if strings.Contains(specRaw, "description:") || strings.Contains(specRaw, "sources:") {
		t.Fatalf("empty description/sources should remove keys:\n%s", specRaw)
	}

	specGenBefore := specAfterClear.Generated.At
	time.Sleep(1100 * time.Millisecond)
	specVerifyOnly, err := h.SpecUpdate("", spec.Path, SpecInput{By: "human", Verify: true})
	check(t, err)
	equal(t, specVerifyOnly.Generated.At, specGenBefore)
	equal(t, specVerifyOnly.Trust, TrustHumanReviewed)
	equal(t, specVerifyOnly.Demoted, false)

	_, _, _, err = h.SpecShow("demo", "missing-spec")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("SpecShow missing should wrap ErrNotFound, got %v", err)
	}
	_, err = h.SpecUpdate("", "specs/demo/missing-spec/spec.md", SpecInput{Title: Some("없음")})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("SpecUpdate missing path should wrap ErrNotFound, got %v", err)
	}
	write(t, h, "specs/demo/edit-spec/notes.md", "---\ntype: design\ntitle: 보조\n---\n내용\n")
	_, err = h.SpecUpdate("", "specs/demo/edit-spec/notes.md", SpecInput{Title: Some("수정")})
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("aux spec should fail with non-NotFound error, got %v", err)
	}
	write(t, h, "specs/demo/broken-spec/spec.md", "---\ntype: [bad\n---\n본문\n")
	_, err = h.SpecUpdate("", "specs/demo/broken-spec/spec.md", SpecInput{Title: Some("수정")})
	fails(t, err, "손상")

	task, err := h.TaskAdd("demo", "체크 테스트", TaskInput{
		Goal:     Some("목표 내용"),
		Current:  Some("현재 내용"),
		Next:     Some("다음 내용"),
		DoneWhen: Some([]string{"첫 항목", "둘째 항목", "셋째 항목"}),
	})
	check(t, err)
	task, err = h.TaskCheck("", task.Path, []CheckItem{{Index: 1, Text: "첫 항목"}, {Index: 2, Text: "둘째 항목"}}, true, "human")
	check(t, err)
	equal(t, task.CheckDone, 2)

	updatedTask, err := h.TaskUpdate("", task.Path, TaskInput{
		DoneWhen: Some([]string{"첫 항목", "[ ] 둘째 항목", "[x] 셋째 항목", "넷째 신규"}),
		By:       "human",
	})
	check(t, err)
	equal(t, len(updatedTask.Checks), 4)
	equal(t, updatedTask.Checks[0].Checked, true)
	equal(t, updatedTask.Checks[1].Checked, false)
	equal(t, updatedTask.Checks[2].Checked, true)
	equal(t, updatedTask.Checks[3].Checked, false)

	beforeConflict := h.mustRead(t, task.Path)
	_, err = h.TaskCheck("", task.Path, []CheckItem{{Index: 1, Text: "첫 항목"}, {Index: 2, Text: "다른 텍스트"}}, true, "human")
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}
	var ce *ConflictError
	if !errors.As(err, &ce) || len(ce.Conflicts) != 1 || !strings.Contains(ce.Conflicts[0], "완료 조건") {
		t.Fatalf("expected ConflictError with conflicts, got %#v", err)
	}
	equal(t, h.mustRead(t, task.Path), beforeConflict)

	_, _, err = h.TaskShow("demo", "no-such-task")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("TaskShow missing should wrap ErrNotFound, got %v", err)
	}
	_, err = h.TaskUpdate("", "tasks/demo/no-such-task.md", TaskInput{Title: Some("없음")})
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("TaskUpdate missing should wrap ErrNotFound, got %v", err)
	}
	_, err = h.TaskCheck("", "tasks/demo/no-such-task.md", []CheckItem{{Index: 1}}, true, "human")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("TaskCheck missing should wrap ErrNotFound, got %v", err)
	}
	write(t, h, "tasks/demo/noid.md", "---\ntype: task\ntitle: ID 없음\nstatus: todo\n---\n# ID 없음\n")
	_, err = h.TaskUpdate("", "tasks/demo/noid.md", TaskInput{Title: Some("수정")})
	if err == nil || errors.Is(err, ErrNotFound) {
		t.Fatalf("task without x-id should fail with non-NotFound error, got %v", err)
	}

	taskDetail, err := h.ReadDetail(task.Path, "")
	check(t, err)
	equal(t, taskDetail.Editable, true)
	equal(t, taskDetail.EditReason, "")
	if taskDetail.TaskSections == nil || taskDetail.TaskSections.Goal != "목표 내용" || taskDetail.TaskSections.Current != "현재 내용" || taskDetail.TaskSections.Next != "다음 내용" {
		t.Fatalf("unexpected task sections: %+v", taskDetail.TaskSections)
	}

	write(t, h, "knowledge/workspaces/demo/notype2.md", "---\ntitle: 타입 없음\n---\n본문\n")
	write(t, h, "specs/demo/dup-spec/spec.md", "---\ntype: spec\ntitle: 중복\nstatus: draft\n---\n\n- **R1**: 하나\n- **R1**: 둘\n")
	for _, uneditable := range []string{
		"knowledge/index.md",
		"knowledge/workspaces/demo/notype2.md",
		"specs/demo/edit-spec/notes.md",
		"specs/demo/broken-spec/spec.md",
		"specs/demo/dup-spec/spec.md",
		"tasks/demo/noid.md",
	} {
		d, err := h.ReadDetail(uneditable, "")
		check(t, err)
		if d.Editable || d.EditReason == "" {
			t.Fatalf("%s: expected Editable=false with EditReason, got Editable=%v EditReason=%q", uneditable, d.Editable, d.EditReason)
		}
	}
}

func TestValidateDriftEmptySpecTaskWarnings(t *testing.T) {
	h := testHome(t)
	_, err := h.SpecAdd("demo", "active-empty", "빈 활성 스펙", SpecInput{
		Status: Some("active"),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "active-uncovered", "미배정 활성 스펙", SpecInput{
		Status:       Some("active"),
		Intent:       Some("의도 설명"),
		Requirements: Some([]string{"R1: 첫 요구", "US1: 사용자 스토리"}),
		Verification: Some("go test ./..."),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "active-complete", "완전한 활성 스펙", SpecInput{
		Status:       Some("active"),
		Intent:       Some("의도 설명"),
		Requirements: Some([]string{"R1: 완료 요구"}),
		Verification: Some("go test ./..."),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "draft-empty", "초안 스펙", SpecInput{
		Status:       Some("draft"),
		Requirements: Some([]string{"R1: 초안 요구"}),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "dep-empty", "폐기 스펙", SpecInput{
		Status:       Some("deprecated"),
		Requirements: Some([]string{"R1: 폐기 요구"}),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "done-empty", "완료 스펙", SpecInput{
		Requirements: Some([]string{"R1: 완료된 요구"}),
	})
	check(t, err)
	_, err = h.SpecDone("demo", "done-empty")
	check(t, err)
	write(t, h, "specs/demo/active-complete/aux.md", "---\ntype: design\ntitle: 보조 문서\nstatus: active\n---\n\n# 보조 문서\n")

	_, err = h.TaskAdd("demo", "빈 열린 작업", TaskInput{
		ID: Some("open-empty"),
	})
	check(t, err)
	_, err = h.TaskAdd("demo", "완전한 작업", TaskInput{
		ID:       Some("open-complete"),
		Spec:     Some("active-complete"),
		Covers:   Some([]string{"R1"}),
		Goal:     Some("목표 달성"),
		DoneWhen: Some([]string{"테스트 통과"}),
		Next:     Some("src/app.go 확인"),
	})
	check(t, err)
	_, err = h.TaskAdd("demo", "부분 커버 작업", TaskInput{
		ID:       Some("partial-cover"),
		Spec:     Some("active-uncovered"),
		Covers:   Some([]string{"R1"}),
		Goal:     Some("R1 구현"),
		DoneWhen: Some([]string{"R1 통과"}),
		Next:     Some("src/r1.go 확인"),
	})
	check(t, err)
	_, err = h.TaskAdd("demo", "완료된 빈 작업", TaskInput{
		ID: Some("done-empty-task"),
	})
	check(t, err)
	_, err = h.TaskDone("demo", "done-empty-task", "", "")
	check(t, err)

	driftIssues, err := h.Validate(Scope{All: true}, true)
	check(t, err)
	findIssue := func(issues []ValidationIssue, path, code string) *ValidationIssue {
		for i := range issues {
			if issues[i].Path == path && issues[i].Code == code {
				return &issues[i]
			}
		}
		return nil
	}
	for _, issue := range driftIssues {
		if issue.Code == "empty_spec_section" || issue.Code == "uncovered_requirement" || issue.Code == "empty_task_section" {
			equal(t, issue.Severity, "warning")
		}
	}
	if iss := findIssue(driftIssues, "specs/demo/active-empty/spec.md", "empty_spec_section"); iss == nil || !strings.Contains(iss.Message, "의도") || !strings.Contains(iss.Message, "요구사항") || !strings.Contains(iss.Message, "검증 기준") {
		t.Fatalf("expected empty_spec_section for active-empty, got %+v", driftIssues)
	}
	if iss := findIssue(driftIssues, "specs/demo/active-uncovered/spec.md", "uncovered_requirement"); iss == nil || !strings.Contains(iss.Message, "US1") || strings.Contains(iss.Message, "R1") {
		t.Fatalf("expected uncovered_requirement for US1 only, got %+v", iss)
	}
	if iss := findIssue(driftIssues, "tasks/demo/open-empty.md", "empty_task_section"); iss == nil || !strings.Contains(iss.Message, "목표") || !strings.Contains(iss.Message, "완료 조건") || !strings.Contains(iss.Message, "다음 행동") {
		t.Fatalf("expected empty_task_section for open-empty, got %+v", driftIssues)
	}
	for _, unexpected := range []struct{ path, code string }{
		{"specs/demo/active-complete/spec.md", "empty_spec_section"},
		{"specs/demo/active-complete/spec.md", "uncovered_requirement"},
		{"specs/demo/active-complete/aux.md", "empty_spec_section"},
		{"specs/demo/draft-empty/spec.md", "empty_spec_section"},
		{"specs/demo/draft-empty/spec.md", "uncovered_requirement"},
		{"specs/demo/dep-empty/spec.md", "empty_spec_section"},
		{"specs/demo/dep-empty/spec.md", "uncovered_requirement"},
		{"specs/demo/done-empty/spec.md", "empty_spec_section"},
		{"specs/demo/done-empty/spec.md", "uncovered_requirement"},
		{"tasks/demo/open-complete.md", "empty_task_section"},
		{"tasks/demo/done-empty-task.md", "empty_task_section"},
	} {
		if iss := findIssue(driftIssues, unexpected.path, unexpected.code); iss != nil {
			t.Fatalf("unexpected issue %+v", iss)
		}
	}

	noDriftIssues, err := h.Validate(Scope{All: true}, false)
	check(t, err)
	for _, iss := range noDriftIssues {
		if iss.Code == "empty_spec_section" || iss.Code == "uncovered_requirement" || iss.Code == "empty_task_section" {
			t.Fatalf("checkDrift=false must not emit quality warnings: %+v", iss)
		}
	}
}

func TestAbsoluteAndRelativeMarkdownLinks(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "a.md", ConceptInput{
		Type: Some("concept"), Title: Some("문서 A"), Description: Some("대상 A"), Body: Some("# 문서 A\n\n## 섹션\n본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "b.md", ConceptInput{
		Type: Some("concept"), Title: Some("문서 B"), Description: Some("대상 B"), Body: Some("# 문서 B\n본문"),
	})
	check(t, err)
	shared, err := h.WriteConcept("", "rules.md", ConceptInput{
		Type: Some("policy"), Title: Some("공용 규칙"), Description: Some("공용"), Body: Some("# 공용 규칙\n본문"),
	})
	check(t, err)
	spec, err := h.SpecAdd("demo", "s1", "스펙 1", SpecInput{
		Description:  Some("스펙 설명"),
		Requirements: Some([]string{"요구 1"}),
	})
	check(t, err)

	body := strings.Join([]string{
		"- [워크스페이스](/workspaces/demo/a.md#섹션)",
		"- [공용](/shared/rules.md?v=1)",
		"- [전체](/knowledge/workspaces/demo/a.md)",
		"- [스펙](/specs/demo/s1/spec.md#요구사항)",
		"- [상대](./b.md)",
		"- [공용상대](../../shared/rules.md)",
		"- [외부](https://example.com/doc.md)",
		"- [메일](mailto:test@example.com)",
		"- [앵커](#local)",
		"- ![이미지](/workspaces/demo/missing.png)",
		"- `[인라인](/workspaces/demo/ignored.md)`",
		"- [탈출](/../specs/demo/s1/spec.md)",
		"- [숨김](/.hidden/doc.md)",
		"- [밖](../../../../etc/passwd)",
		"```md",
		"[펜스](/workspaces/demo/fenced.md)",
		"```",
	}, "\n")
	hub, err := h.WriteConcept("demo", "hub.md", ConceptInput{
		Type: Some("concept"), Title: Some("링크 허브"), Description: Some("링크 해석 테스트"), Body: Some(body),
	})
	check(t, err)

	wantLinks := []string{
		"knowledge/shared/rules.md",
		"knowledge/workspaces/demo/a.md",
		"knowledge/workspaces/demo/b.md",
		"specs/demo/s1/spec.md",
	}
	equal(t, strings.Join(hub.Links, ","), strings.Join(wantLinks, ","))

	for _, target := range []string{shared.Path, "knowledge/workspaces/demo/a.md", "knowledge/workspaces/demo/b.md", spec.Path} {
		n, err := h.Neighbors(target, "")
		check(t, err)
		found := false
		for _, bl := range n.Backlinks {
			if bl.Path == hub.Path {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected backlink from %s on %s, got %+v", hub.Path, target, n.Backlinks)
		}
	}

	issues, err := h.Validate(Scope{All: true}, false)
	check(t, err)
	for _, iss := range issues {
		if iss.Path == hub.Path && iss.Code == "broken_link" {
			t.Fatalf("unexpected broken_link on hub: %+v", iss)
		}
	}

	bad, err := h.WriteConcept("demo", "bad-link.md", ConceptInput{
		Type: Some("concept"), Title: Some("잘못된 링크"), Description: Some("앞 슬래시 누락"),
		Body: Some("누락: [잘못됨](knowledge/workspaces/demo/a.md)"),
	})
	check(t, err)
	issues, err = h.Validate(Scope{All: true}, false)
	check(t, err)
	foundBroken := false
	for _, iss := range issues {
		if iss.Path == bad.Path && iss.Code == "broken_link" {
			foundBroken = true
			break
		}
	}
	if !foundBroken {
		t.Fatalf("expected broken_link for missing leading slash, got %+v", issues)
	}
}
