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
		Type: "concept", Title: "웹 지식", Description: "웹에서 볼 지식", Body: "# 제목\n\n본문",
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
}

func TestWebStatusControlsAndSpaceAPI(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteConcept("demo", "guide.md", core.ConceptInput{
		Type: "concept", Title: "운영 가이드", Description: "운영 규칙", Body: "초기 본문",
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "guide-v2.md", core.ConceptInput{
		Type: "concept", Title: "운영 가이드 v2", Description: "새 운영 규칙", Body: "새 본문", Verify: true, By: "human:reviewer",
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "stale.md", core.ConceptInput{
		Type: "concept", Title: "만료 문서", Description: "만료됨", StaleAfter: "2020-01-01", Body: "옛날", Verify: true, By: "human:reviewer",
	})
	check(t, err)

	spec, err := h.SpecAdd("demo", "alpha", "알파 스펙", core.SpecInput{})
	check(t, err)
	doneSpec, err := h.SpecAdd("demo", "finished", "완료 스펙", core.SpecInput{})
	check(t, err)
	doneStatus := "done"
	_, err = h.SpecUpdate("demo", doneSpec.ID, core.SpecInput{Status: &doneStatus})
	check(t, err)
	depSpec, err := h.SpecAdd("demo", "old-spec", "폐기 스펙", core.SpecInput{})
	check(t, err)
	depStatus := "deprecated"
	_, err = h.SpecUpdate("demo", depSpec.ID, core.SpecInput{Status: &depStatus})
	check(t, err)
	writeFile(t, h, "specs/demo/legacy-gen/spec.md", "---\ntype: spec\ntitle: 생성시각 없는 스펙\nstatus: draft\ncreated: 2025-01-01\nverified:\n  - by: human:reviewer\n    at: \"2026-01-01T00:00:00Z\"\n---\n\n# 생성시각 없는 스펙\n")

	specRef := spec.ID
	t1, err := h.TaskAdd("demo", "선행 작업", core.TaskInput{Spec: &specRef})
	check(t, err)
	t2, err := h.TaskAdd("demo", "후속 작업", core.TaskInput{Spec: &specRef, DependsOn: &[]string{t1.ID}})
	check(t, err)
	t3, err := h.TaskAdd("demo", "차단된 선행의 후속", core.TaskInput{Spec: &specRef, DependsOn: &[]string{t2.ID}})
	check(t, err)
	_, err = h.TaskDone("demo", t1.ID, "완료", "")
	check(t, err)
	t4, err := h.TaskAdd("demo", "열린 선행 대기", core.TaskInput{Spec: &specRef, DependsOn: &[]string{t3.ID}})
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
	status, _ = call("POST", "/api/spec-status", fmt.Sprintf(`{"path":%q,"status":"active"}`, doneSpec.Path), true)
	equal(t, status, 400)
	status, legacyRes := call("POST", "/api/spec-status", `{"path":"specs/demo/legacy-gen/spec.md","status":"active"}`, true)
	equal(t, status, 200)
	equal(t, legacyRes["trust"].(string), core.TrustHumanReviewed)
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
