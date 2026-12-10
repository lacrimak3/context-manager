package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/core"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	h := core.Home{Dir: filepath.Join(root, "home")}
	check(t, h.Open())
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func writeFile(t *testing.T, h core.Home, rel, content string) {
	t.Helper()
	full := filepath.Join(h.Dir, filepath.FromSlash(rel))
	check(t, os.MkdirAll(filepath.Dir(full), 0o755))
	check(t, os.WriteFile(full, []byte(content), 0o644))
}

func exists(h core.Home, rel string) bool {
	_, err := os.Stat(filepath.Join(h.Dir, filepath.FromSlash(rel)))
	return err == nil
}

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		check(t, os.MkdirAll(filepath.Dir(full), 0o755))
		check(t, os.WriteFile(full, []byte(content), 0o644))
	}
	runGit := func(args ...string) {
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, string(out))
		}
	}
	runGit("init", "-q", "-b", "main")
	runGit("add", "-A")
	runGit("commit", "-q", "-m", "init")
	return dir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n본문\n"
}

func apiCaller(t *testing.T, server *httptest.Server) func(string, string, string, bool) (int, map[string]any) {
	t.Helper()
	return func(method, reqPath, body string, header bool) (int, map[string]any) {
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
}

func TestWeb(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "a.md", core.ConceptInput{
		Type: core.Some("concept"), Title: core.Some("웹 지식"), Description: core.Some("웹에서 볼 지식"), Body: core.Some("# 제목\n\n본문"),
	})
	check(t, err)
	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, overview := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, overview["attention"].(float64), 1)

	status, _ = call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, false)
	equal(t, status, 403)
	status, verified := call("POST", "/api/doc-verify", `{"path":"`+doc.Path+`"}`, true)
	equal(t, status, 200)
	equal(t, verified["trust"].(string), core.TrustHumanReviewed)
	status, overviewAfter := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, overviewAfter["attention"].(float64), 0)

	status, loaded := call("GET", "/api/doc?path="+doc.Path, "", false)
	equal(t, status, 200)
	if !strings.Contains(loaded["html"].(string), "<h1>제목</h1>") {
		t.Fatalf("rendered html: %v", loaded["html"])
	}
	rawEditBody, _ := json.Marshal(map[string]string{
		"path":    doc.Path,
		"content": loaded["source"].(string),
		"base":    loaded["base"].(string),
	})
	status, _ = call("POST", "/api/doc", string(rawEditBody), true)
	equal(t, status, 404)

	editBody, _ := json.Marshal(map[string]any{
		"path": doc.Path,
		"body": "# 제목\n\n고친 본문",
		"base": loaded["base"].(string),
	})
	status, _ = call("POST", "/api/concept-update", string(editBody), true)
	equal(t, status, 200)
	conflictBody, _ := json.Marshal(map[string]any{
		"path": doc.Path,
		"body": "# 제목\n\n충돌 본문",
		"base": loaded["base"].(string),
	})
	status, conflictRes := call("POST", "/api/concept-update", string(conflictBody), true)
	equal(t, status, 409)
	equal(t, conflictRes["code"].(string), "conflict")

	status, search := call("GET", "/api/search?q=고친", "", false)
	equal(t, status, 200)
	equal(t, len(search["items"].([]any)), 1)
	equal(t, int(search["total"].(float64)), 1)
	parsed := search["parsed"].(map[string]any)
	equal(t, parsed["text"].(string), "고친")

	status, _ = call("GET", "/api/search?q=", "", false)
	equal(t, status, 400)

	status, filterOnly := call("GET", "/api/search?scope=demo", "", false)
	equal(t, status, 200)
	equal(t, len(filterOnly["items"].([]any)), 1)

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

	status, helpRes := call("GET", "/api/help", "", false)
	equal(t, status, 200)
	equal(t, helpRes["spec_guide"].(string), core.Guide("spec-guide", ""))
	equal(t, helpRes["task_guide"].(string), core.Guide("task-guide", ""))
}

func TestWebStatusControlsAndSpaceAPI(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "guide.md", core.ConceptInput{
		Type: core.Some("concept"), Title: core.Some("운영 가이드"), Description: core.Some("운영 규칙"), Body: core.Some("초기 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "guide-v2.md", core.ConceptInput{
		Type: core.Some("concept"), Title: core.Some("운영 가이드 v2"), Description: core.Some("새 운영 규칙"), Body: core.Some("새 본문"), Verify: true, By: "human:reviewer",
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "stale.md", core.ConceptInput{
		Type: core.Some("concept"), Title: core.Some("만료 문서"), Description: core.Some("만료됨"), StaleAfter: core.Some("2020-01-01"), Body: core.Some("옛날"), Verify: true, By: "human:reviewer",
	})
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", core.SpecInput{})
	check(t, err)
	_, err = h.SpecAdd("demo", "active-spec", "진행 스펙", core.SpecInput{Status: core.Some("active")})
	check(t, err)
	doneSpec, err := h.SpecAdd("demo", "finished", "완료 스펙", core.SpecInput{})
	check(t, err)
	_, err = h.SpecDone("demo", doneSpec.ID)
	check(t, err)
	depSpec, err := h.SpecAdd("demo", "old-spec", "폐기 스펙", core.SpecInput{})
	check(t, err)
	_, err = h.SpecUpdate("demo", depSpec.ID, core.SpecInput{Status: core.Some("deprecated")})
	check(t, err)

	t1, err := h.TaskAdd("demo", "선행 작업", core.TaskInput{Spec: core.Some(spec.ID)})
	check(t, err)
	t2, err := h.TaskAdd("demo", "후속 작업", core.TaskInput{Spec: core.Some(spec.ID), DependsOn: core.Some([]string{t1.ID})})
	check(t, err)
	t3, err := h.TaskAdd("demo", "차단된 선행의 후속", core.TaskInput{Spec: core.Some(spec.ID), DependsOn: core.Some([]string{t2.ID})})
	check(t, err)
	_, err = h.TaskDone("demo", t1.ID, "완료", "")
	check(t, err)
	t4, err := h.TaskAdd("demo", "열린 선행 대기", core.TaskInput{Spec: core.Some(spec.ID), DependsOn: core.Some([]string{t3.ID})})
	check(t, err)

	verifiedSpec, err := h.VerifyDoc(spec.Path, "", "human:reviewer", "", "승인")
	check(t, err)
	origGenAt := verifiedSpec.Generated.At
	time.Sleep(1100 * time.Millisecond)

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	for _, nextStatus := range []string{"active", "deprecated", "draft"} {
		status, res := call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":%q}`, spec.Path, nextStatus), true)
		equal(t, status, 200)
		equal(t, res["status"].(string), nextStatus)
		equal(t, res["trust"].(string), core.TrustHumanReviewed)
		equal(t, res["demoted"].(bool), false)
	}
	specAfter, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specAfter.Generated.At, origGenAt)

	status, _ := call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"done"}`, spec.Path), true)
	equal(t, status, 400)
	status, reopenedSpec := call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"active"}`, doneSpec.Path), true)
	equal(t, status, 200)
	equal(t, reopenedSpec["status"].(string), "active")
	status, redoneSpec := call("POST", "/api/spec-done", fmt.Sprintf(`{"path":%q}`, doneSpec.Path), true)
	equal(t, status, 200)
	equal(t, redoneSpec["status"].(string), "done")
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
	equal(t, unvSpec["trust"].(string), core.TrustUnverified)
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

func TestWebSkillAPIs(t *testing.T) {
	h := testHome(t)
	origin := gitRepo(t, map[string]string{
		"skills/tdd/SKILL.md":  skillFile("tdd", "테스트 우선"),
		"skills/tdd/notes.txt": "plain text",
		"skills/tdd/bin.md":    "bad\x00md",
	})
	_, err := h.SkillAdd(origin, "pack")
	check(t, err)

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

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

func TestWebStructuredEditAPIs(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "api.md", core.ConceptInput{
		Type:        core.Some("decision"),
		Title:       core.Some("API 계약"),
		Description: core.Some("초기 설명"),
		Resource:    core.Some("docs/api.md"),
		Tags:        core.Some([]string{"api"}),
		Sources:     core.Some([]core.SourceRef{{ID: "s1", Title: "설계", Resource: "docs/design.md", Author: "reviewer"}}),
		Body:        core.Some("본문 내용"),
	})
	check(t, err)
	spec, err := h.SpecAdd("demo", "contract", "계약 스펙", core.SpecInput{
		Description: core.Some("스펙 설명"),
		Sources:     core.Some([]core.SourceRef{{Resource: doc.Path}}),
	})
	check(t, err)
	task, err := h.TaskAdd("demo", "계약 구현", core.TaskInput{
		Spec:     core.Some(spec.ID),
		Goal:     core.Some("목표 텍스트"),
		Current:  core.Some("현재 텍스트"),
		Next:     core.Some("다음 텍스트"),
		DoneWhen: core.Some([]string{"조건 1", "조건 2"}),
	})
	check(t, err)
	writeFile(t, h, "knowledge/workspaces/demo/broken.md", "---\ntype: [bad\n---\n본문\n")
	writeFile(t, h, "knowledge/workspaces/demo/notype.md", "---\ntitle: 타입 없음\n---\n본문\n")
	writeFile(t, h, "specs/demo/contract/aux.md", "---\ntype: design\ntitle: 보조\n---\n본문\n")
	writeFile(t, h, "tasks/demo/noid.md", "---\ntype: task\ntitle: ID 없음\nstatus: todo\n---\n본문\n")

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, docRes := call("GET", "/api/doc?path="+doc.Path, "", false)
	equal(t, status, 200)
	equal(t, docRes["body"].(string), "본문 내용")
	equal(t, docRes["resource"].(string), "docs/api.md")
	equal(t, docRes["editable"].(bool), true)
	equal(t, docRes["edit_reason"].(string), "")
	sources := docRes["sources"].([]any)
	equal(t, len(sources), 1)
	equal(t, sources[0].(map[string]any)["id"].(string), "s1")

	status, taskDocRes := call("GET", "/api/doc?path="+task.Path, "", false)
	equal(t, status, 200)
	equal(t, taskDocRes["editable"].(bool), true)
	sections := taskDocRes["task_sections"].(map[string]any)
	equal(t, sections["goal"].(string), "목표 텍스트")
	equal(t, sections["current"].(string), "현재 텍스트")
	equal(t, sections["next"].(string), "다음 텍스트")

	for _, uneditable := range []string{
		"knowledge/index.md",
		"knowledge/workspaces/demo/broken.md",
		"knowledge/workspaces/demo/notype.md",
		"specs/demo/contract/aux.md",
		"tasks/demo/noid.md",
	} {
		st, res := call("GET", "/api/doc?path="+uneditable, "", false)
		equal(t, st, 200)
		equal(t, res["editable"].(bool), false)
		if res["edit_reason"].(string) == "" {
			t.Fatalf("%s expected non-empty edit_reason", uneditable)
		}
	}

	status, cu := call("POST", "/api/concept-update", fmt.Sprintf(`{"path":%q,"title":"수정 API","description":"","resource":"","body":"새 본문","verify":true}`, doc.Path), true)
	equal(t, status, 200)
	equal(t, cu["path"].(string), doc.Path)
	equal(t, cu["status"].(string), "active")
	equal(t, cu["trust"].(string), core.TrustHumanReviewed)
	equal(t, cu["demoted"].(bool), false)
	status, _ = call("POST", "/api/concept-update", `{"path":"knowledge/workspaces/demo/missing.md","title":"없음"}`, true)
	equal(t, status, 404)
	for _, bad := range []string{"knowledge/index.md", "knowledge/workspaces/demo/broken.md", "knowledge/workspaces/demo/notype.md", spec.Path} {
		st, _ := call("POST", "/api/concept-update", fmt.Sprintf(`{"path":%q,"title":"불가"}`, bad), true)
		equal(t, st, 400)
	}

	status, su := call("POST", "/api/spec-update", fmt.Sprintf(`{"path":%q,"description":"","status":"active","verify":true}`, spec.Path), true)
	equal(t, status, 200)
	equal(t, su["id"].(string), "contract")
	equal(t, su["status"].(string), "active")
	equal(t, su["trust"].(string), core.TrustHumanReviewed)
	equal(t, su["demoted"].(bool), false)
	status, _ = call("POST", "/api/spec-update", `{"path":"specs/demo/missing/spec.md","title":"없음"}`, true)
	equal(t, status, 404)
	status, _ = call("POST", "/api/spec-update", `{"path":"specs/demo/contract/aux.md","title":"불가"}`, true)
	equal(t, status, 400)

	status, tc := call("POST", "/api/task-check", fmt.Sprintf(`{"path":%q,"items":[{"index":1,"text":"조건 1"}]}`, task.Path), true)
	equal(t, status, 200)
	equal(t, tc["id"].(string), task.ID)
	equal(t, int(tc["check_done"].(float64)), 1)
	equal(t, int(tc["check_total"].(float64)), 2)
	equal(t, len(tc["checks"].([]any)), 2)

	status, conflict := call("POST", "/api/task-check", fmt.Sprintf(`{"path":%q,"items":[{"index":2,"text":"옛 조건"}]}`, task.Path), true)
	equal(t, status, 409)
	equal(t, conflict["code"].(string), "conflict")
	if conflict["error"].(string) == "" {
		t.Fatal("expected conflict error message")
	}
	conflicts := conflict["conflicts"].([]any)
	equal(t, len(conflicts), 1)
	if !strings.Contains(conflicts[0].(string), "완료 조건") {
		t.Fatalf("unexpected conflicts: %+v", conflicts)
	}
	status, _ = call("POST", "/api/task-check", `{"path":"tasks/demo/missing.md","items":[{"index":1}]}`, true)
	equal(t, status, 404)
	status, _ = call("POST", "/api/task-check", `{"path":"tasks/demo/noid.md","items":[{"index":1}]}`, true)
	equal(t, status, 400)

	status, tu := call("POST", "/api/task-update", fmt.Sprintf(`{"path":%q,"status":"doing","done_when":["조건 1","조건 2","조건 3"]}`, task.Path), true)
	equal(t, status, 200)
	equal(t, tu["id"].(string), task.ID)
	equal(t, tu["status"].(string), "doing")
	equal(t, int(tu["check_done"].(float64)), 1)
	equal(t, int(tu["check_total"].(float64)), 3)
	status, _ = call("POST", "/api/task-update", `{"path":"tasks/demo/missing.md","status":"doing"}`, true)
	equal(t, status, 404)
	status, _ = call("POST", "/api/task-update", `{"path":"tasks/demo/noid.md","status":"doing"}`, true)
	equal(t, status, 400)
}

func TestWebDoneReopenAndDraftAPIs(t *testing.T) {
	h := testHome(t)
	draftDoc, err := h.WriteConcept("demo", "draft-note.md", core.ConceptInput{
		Type:        core.Some("concept"),
		Title:       core.Some("초안 지식"),
		Description: core.Some("초안 검색 대상"),
		Status:      core.Some("draft"),
		Body:        core.Some("초안 본문 키워드"),
	})
	check(t, err)
	spec, err := h.SpecAdd("demo", "release", "릴리스 스펙", core.SpecInput{
		Status:       core.Some("active"),
		Requirements: core.Some([]string{"배포 절차 확정"}),
		Decisions:    core.Some([]string{"단일 바이너리 배포"}),
		Questions:    core.Some([]string{"롤백 기준"}),
		By:           "human",
		Verify:       true,
	})
	check(t, err)
	task, err := h.TaskAdd("demo", "릴리스 작업", core.TaskInput{
		Spec:     core.Some(spec.ID),
		Covers:   core.Some([]string{"R1"}),
		DoneWhen: core.Some([]string{"테스트 통과", "문서 확인"}),
	})
	check(t, err)

	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, attnCount := call("GET", "/api/attention-count", "", false)
	equal(t, status, 200)
	equal(t, int(attnCount["count"].(float64)), 0)
	status, overview := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, int(overview["attention"].(float64)), 0)
	status, search := call("GET", "/api/search?q=초안", "", false)
	equal(t, status, 200)
	equal(t, len(search["items"].([]any)), 1)
	equal(t, search["items"].([]any)[0].(map[string]any)["path"].(string), draftDoc.Path)
	status, preview := call("GET", "/api/start-preview?scope=demo", "", false)
	equal(t, status, 200)
	if strings.Contains(preview["content"].(string), draftDoc.Path) || !strings.Contains(preview["content"].(string), "ctm -h") {
		t.Fatalf("start preview should not dump regular docs:\n%s", preview["content"])
	}

	status, specBlocked := call("POST", "/api/spec-done", fmt.Sprintf(`{"path":%q}`, spec.Path), true)
	equal(t, status, 409)
	equal(t, specBlocked["code"].(string), "done_blocked")
	equal(t, specBlocked["target"].(string), "spec")
	equal(t, len(specBlocked["items"].([]any)), 2)

	status, taskBlocked := call("POST", "/api/task-done", fmt.Sprintf(`{"path":%q}`, task.Path), true)
	equal(t, status, 409)
	equal(t, taskBlocked["code"].(string), "done_blocked")
	equal(t, taskBlocked["target"].(string), "task")
	equal(t, len(taskBlocked["items"].([]any)), 2)

	status, _ = call("POST", "/api/task-check", fmt.Sprintf(`{"path":%q,"items":[{"index":1,"text":"테스트 통과"},{"index":2,"text":"문서 확인"}]}`, task.Path), true)
	equal(t, status, 200)
	status, taskDone := call("POST", "/api/task-done", fmt.Sprintf(`{"path":%q,"summary":"검증 완료"}`, task.Path), true)
	equal(t, status, 200)
	equal(t, taskDone["status"].(string), "done")
	equal(t, taskDone["spec_ready"].(bool), true)

	status, _ = call("POST", "/api/task-check", fmt.Sprintf(`{"path":%q,"items":[{"index":1}],"checked":false}`, task.Path), true)
	equal(t, status, 400)

	_, err = h.SpecResolveQuestion("demo", spec.ID, "Q1", "자동 롤백", "human")
	check(t, err)
	_, err = h.VerifyDoc(spec.Path, "", "human", "", "승인")
	check(t, err)
	status, specDone := call("POST", "/api/spec-done", fmt.Sprintf(`{"path":%q}`, spec.Path), true)
	equal(t, status, 200)
	equal(t, specDone["status"].(string), "done")
	equal(t, len(specDone["decisions"].([]any)), 1)

	status, reopenedTask := call("POST", "/api/task-update", fmt.Sprintf(`{"path":%q,"status":"doing"}`, task.Path), true)
	equal(t, status, 200)
	equal(t, reopenedTask["status"].(string), "doing")
	specDoc, err := h.Read(spec.Path, "")
	check(t, err)
	equal(t, specDoc.Status, "active")
	equal(t, specDoc.Trust, core.TrustHumanReviewed)
	equal(t, specDoc.Demoted, false)
}

func TestWebSpaceFolderAndStartPreview(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "start.md", core.ConceptInput{
		Type: core.Some("concept"), Title: core.Some("진입 문서"), Body: core.Some("웹 진입 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "arch/auth.md", core.ConceptInput{
		Type: core.Some("decision"), Title: core.Some("인증 설계"), Body: core.Some("세션 쿠키"),
	})
	check(t, err)
	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := apiCaller(t, server)

	status, rootSpace := call("GET", "/api/space?id=demo&status=open", "", false)
	equal(t, status, 200)
	folders := rootSpace["folders"].([]any)
	equal(t, len(folders), 1)
	equal(t, folders[0].(map[string]any)["name"].(string), "arch")
	equal(t, int(folders[0].(map[string]any)["docs"].(float64)), 1)
	docs := rootSpace["docs"].([]any)
	equal(t, len(docs), 2)
	equal(t, docs[0].(map[string]any)["path"].(string), "knowledge/workspaces/demo/index.md")
	equal(t, docs[0].(map[string]any)["layer"].(string), "okf")

	status, subSpace := call("GET", "/api/space?id=demo&dir=arch&status=open", "", false)
	equal(t, status, 200)
	equal(t, subSpace["path"].(string), "knowledge/workspaces/demo/arch")
	equal(t, len(subSpace["docs"].([]any)), 2)

	status, notFound := call("GET", "/api/space?id=demo&dir=nonexistent", "", false)
	equal(t, status, 404)
	equal(t, notFound["code"].(string), "not_found")

	status, badDir := call("GET", "/api/space?id=demo&dir=../specs", "", false)
	equal(t, status, 400)
	equal(t, badDir["code"].(string), "failed")

	status, slashDir := call("GET", "/api/space?id=demo&dir=/", "", false)
	equal(t, status, 400)
	equal(t, slashDir["code"].(string), "failed")

	status, trailingDir := call("GET", "/api/space?id=demo&dir=arch/&status=open", "", false)
	equal(t, status, 200)
	equal(t, trailingDir["dir"].(string), "arch")
	equal(t, len(trailingDir["docs"].([]any)), 2)

	_, err = h.TaskAdd("taskonly", "작업만 있는 워크스페이스", core.TaskInput{DoneWhen: core.Some([]string{"확인"})})
	check(t, err)
	check(t, os.RemoveAll(filepath.Join(h.Dir, "knowledge", "workspaces", "taskonly")))
	status, taskOnlySpace := call("GET", "/api/space?id=taskonly&status=open", "", false)
	equal(t, status, 200)
	equal(t, len(taskOnlySpace["folders"].([]any)), 0)
	equal(t, len(taskOnlySpace["docs"].([]any)), 0)
	equal(t, len(taskOnlySpace["tasks"].([]any)), 1)

	status, preview := call("GET", "/api/start-preview?scope=demo", "", false)
	equal(t, status, 200)
	content := preview["content"].(string)
	if !strings.Contains(content, "웹 진입 본문") || !strings.Contains(content, "ctm -h") || strings.Contains(content, "auth.md") {
		t.Fatalf("unexpected start-preview:\n%s", content)
	}

	status, _ = call("POST", "/api/folder-delete", `{"path":"knowledge/workspaces/demo"}`, true)
	equal(t, status, 400)
	status, _ = call("POST", "/api/folder-delete", `{"path":"knowledge/shared"}`, true)
	equal(t, status, 400)
	status, delRes := call("POST", "/api/folder-delete", `{"path":"knowledge/workspaces/demo/arch"}`, true)
	equal(t, status, 200)
	equal(t, delRes["path"].(string), "knowledge/workspaces/demo/arch")
	status, _ = call("POST", "/api/folder-delete", `{"path":"knowledge/workspaces/demo/arch"}`, true)
	equal(t, status, 404)
}

func TestWebBasePath(t *testing.T) {
	for _, invalid := range []string{"/ctm?x=1", "/ctm/../x", "/ctm/."} {
		if _, err := NormalizeBasePath(invalid); err == nil {
			t.Fatalf("NormalizeBasePath(%q) expected error", invalid)
		}
	}

	h := testHome(t)
	rootHandler := &Web{Home: h}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	rootHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
	rootBody := rec.Body.String()
	for _, want := range []string{`<meta name="ctm-base" content="">`, `src="/theme.js"`, `src="/app.js"`, `href="/app.css"`} {
		if !strings.Contains(rootBody, want) {
			t.Fatalf("root index missing %s:\n%s", want, rootBody)
		}
	}

	subHandler := &Web{Home: h, BasePath: "/ctm/"}

	req = httptest.NewRequest(http.MethodGet, "/ctm?ws=shared", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, http.StatusPermanentRedirect)
	equal(t, rec.Header().Get("Location"), "/ctm/?ws=shared")

	for _, badPath := range []string{"/", "/api/overview", "/ctm2/"} {
		req = httptest.NewRequest(http.MethodGet, badPath, nil)
		rec = httptest.NewRecorder()
		subHandler.ServeHTTP(rec, req)
		equal(t, rec.Code, http.StatusNotFound)
	}

	req = httptest.NewRequest(http.MethodGet, "/ctm/", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
	subBody := rec.Body.String()
	for _, want := range []string{`<meta name="ctm-base" content="/ctm">`, `src="/ctm/theme.js"`, `src="/ctm/app.js"`, `href="/ctm/app.css"`} {
		if !strings.Contains(subBody, want) {
			t.Fatalf("subpath index missing %s:\n%s", want, subBody)
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/ctm/app.js", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)

	req = httptest.NewRequest(http.MethodGet, "/ctm/api/overview", nil)
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)

	req = httptest.NewRequest(http.MethodPost, "/ctm/api/folder-create", strings.NewReader(`{"space":"shared","path":"subtest"}`))
	req.Header.Set("X-CTM", "1")
	rec = httptest.NewRecorder()
	subHandler.ServeHTTP(rec, req)
	equal(t, rec.Code, 200)
}
