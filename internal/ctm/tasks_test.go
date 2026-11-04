package ctm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func taskSource(id, status, priority, execution string) string {
	return fmt.Sprintf("---\nkind: task\nid: %s\ntitle: 작업 %s\nstatus: %s\npriority: %s\nexecution: %s\n---\n\n# 작업 %s\n\n## 완료 조건\n문맥을 이어갈 수 있다.\n\n## 관련 기억\n[결정](../decision.md)\n\n## 진행과 다음 행동\n다음은 한글 문맥 검증이다.\n", id, id, status, priority, execution, id)
}

func TestTasksResumeSelectionAndSourceContext(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/decision.md", "# 결정\n앞서 정한 제약.\n")
	writeTest(t, l, "workspaces/alpha/notes.md", "# 메모\n- [ ] 일반 체크박스는 작업이 아니다.\n")
	writeTest(t, l, "workspaces/alpha/tasks/manual.md", taskSource("manual", "doing", "high", "manual"))
	writeTest(t, l, "workspaces/alpha/tasks/resume.md", taskSource("resume", "doing", "low", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/a.md", taskSource("a", "todo", "high", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/b.md", taskSource("b", "todo", "high", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/blocked.md", taskSource("blocked", "blocked", "high", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/review.md", taskSource("review", "review", "high", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/done.md", taskSource("done", "done", "high", "auto"))
	writeTest(t, l, "workspaces/beta/tasks/a.md", taskSource("a", "doing", "high", "auto"))
	writeTest(t, l, "shared/task.md", taskSource("shared", "doing", "high", "auto"))
	m := openTest(t, l)
	next := func() Object { return execute(t, m, Query{Kind: "TaskNext"}, "alpha").(Object) }
	result := next()
	equal(t, result["state"], "resume")
	equal(t, result["task"].(*Task).ID, "resume")
	doc := result["document"].(Object)
	if !strings.Contains(doc["content"].(string), "다음은 한글 문맥") {
		t.Fatal("next omitted the resume context")
	}
	equal(t, len(doc["links"].([]Edge)), 1)
	equal(t, execute(t, m, Query{Kind: "TaskList"}, "alpha").(TaskBoard).Diagnostics, []Diagnostic{})
	before, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/tasks/resume.md"))
	check(t, err)
	_ = next()
	after, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/tasks/resume.md"))
	check(t, err)
	equal(t, string(after), string(before))

	writeTest(t, l, "workspaces/alpha/tasks/resume.md", taskSource("resume", "done", "low", "auto"))
	_, err = m.Refresh()
	check(t, err)
	equal(t, next()["task"].(*Task).ID, "a")
	writeTest(t, l, "workspaces/alpha/tasks/b.md", taskSource("b", "doing", "high", "auto"))
	writeTest(t, l, "workspaces/alpha/tasks/resume.md", taskSource("resume", "doing", "low", "auto"))
	_, err = m.Refresh()
	check(t, err)
	equal(t, next()["state"], "needs_attention")
	if next()["document"] != nil || len(next()["candidates"].([]string)) != 2 {
		t.Fatal("multiple in-progress tasks must not select one")
	}
	for _, scopeText := range []string{"all", "shared", "alpha,beta", "alpha,shared"} {
		scope, err := ParseScope(scopeText)
		check(t, err)
		if _, err := m.Execute(Query{Kind: "TaskNext"}, scope); err == nil {
			t.Fatalf("accepted automatic task scope %s", scopeText)
		}
	}
	if _, err := m.Execute(Query{Kind: "TaskShow", Target: "workspaces/beta/tasks/a.md"}, Scope{Workspaces: []string{"alpha"}}); err == nil {
		t.Fatal("show crossed workspace boundary")
	}
}

func TestTaskDefaultsAndDiagnostics(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/tasks/default.md", "---\nkind: task\nid: default\nstatus: todo\n---\n# 기본 작업\n")
	m := openTest(t, l)
	board := func() TaskBoard { return execute(t, m, Query{Kind: "TaskList"}, "alpha").(TaskBoard) }
	equal(t, board().Items[0].Execution, "manual")
	equal(t, board().Items[0].Priority, "normal")
	equal(t, board().Next.State, "none")
	cases := []struct{ name, source string }{
		{"invalid-status", taskSource("bad", "finished", "normal", "auto")},
		{"invalid-execution", taskSource("bad", "todo", "normal", "true")},
		{"invalid-priority", taskSource("bad", "todo", "urgent", "auto")},
		{"invalid-yaml", "---\nkind: task\nid: [\n---\n# 오류\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := "workspaces/alpha/tasks/error.md"
			writeTest(t, l, path, tc.source)
			_, err := m.Refresh()
			check(t, err)
			current := board()
			if len(current.Diagnostics) == 0 || current.Next.Task != nil || current.Next.State != "needs_attention" {
				t.Fatalf("invalid task silently accepted: %+v", current)
			}
			report := execute(t, m, Query{Kind: "Check"}, "alpha").(Object)
			equal(t, report["ok"], false)
			check(t, os.Remove(filepath.Join(l.Home, path)))
		})
	}
	writeTest(t, l, "workspaces/alpha/tasks/duplicate.md", "---\nkind: task\nid: default\nstatus: todo\n---\n# 다른 문서\n")
	_, err := m.Refresh()
	check(t, err)
	equal(t, len(board().Diagnostics), 2)
	equal(t, board().Next.State, "needs_attention")
	if _, err := m.Execute(Query{Kind: "TaskShow", Target: "default"}, Scope{Workspaces: []string{"alpha"}}); err == nil {
		t.Fatal("duplicate task id selected silently")
	}
}

func TestTaskCreationAndSharedHTTPContract(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
	m := openTest(t, l)
	app := &WebApplication{Memory: m, Layout: l, Instance: "task-test"}
	server := httptest.NewServer(app)
	defer server.Close()
	post := func(path string, value any, status int) Object {
		t.Helper()
		body, err := json.Marshal(value)
		check(t, err)
		response, err := http.Post(server.URL+path, "application/json", bytes.NewReader(body))
		check(t, err)
		defer response.Body.Close()
		equal(t, response.StatusCode, status)
		var result Object
		check(t, json.NewDecoder(response.Body).Decode(&result))
		return result
	}
	title := "한글: \"인용\" # 제목"
	result := post("/api/viewer/task-create", Object{"workspace": "alpha", "title": title}, 200)
	if !strings.HasPrefix(result["path"].(string), "workspaces/alpha/tasks/task-") {
		t.Fatalf("unexpected task path: %v", result["path"])
	}
	content := result["content"].(string)
	if !strings.Contains(content, "## 완료 조건") || !strings.Contains(content, "execution: manual") {
		t.Fatal("new task omitted its context or defaulted to automatic execution")
	}
	board := execute(t, m, Query{Kind: "TaskList"}, "alpha").(TaskBoard)
	equal(t, board.Items[0].Title, title)
	equal(t, board.Next.State, "none")
	show := execute(t, m, Query{Kind: "TaskShow", Target: board.Items[0].ID}, "alpha").(Object)
	equal(t, show["document"].(Object)["content"], content)
	check(t, os.Remove(filepath.Join(l.Home, result["path"].(string))))
	_, err := m.Refresh()
	check(t, err)
	scope := Scope{Workspaces: []string{"alpha"}}
	wire := Object{"instance": app.Instance, "request": requestWire(AppRequest{Kind: "TaskCreate", Workspace: "alpha", Title: "명령 API 작업"})}
	command := post("/api/command", wire, 200)
	if command["error"] != nil {
		t.Fatal(command["error"])
	}
	for _, kind := range []string{"TaskList", "TaskNext", "TaskShow"} {
		query := Query{Kind: kind}
		if kind == "TaskShow" {
			query.Target = execute(t, m, Query{Kind: "TaskList"}, "alpha").(TaskBoard).Items[0].ID
		}
		request := AppRequest{Kind: "Query", Query: query, Scope: scope}
		encoded, err := json.Marshal(requestWire(request))
		check(t, err)
		decoded, err := decodeRequest(encoded)
		check(t, err)
		equal(t, decoded.Query.Kind, query.Kind)
		equal(t, decoded.Query.Target, query.Target)
		response := post("/api/command", Object{"instance": app.Instance, "request": requestWire(request)}, 200)
		if response["error"] != nil {
			t.Fatal(response["error"])
		}
	}
	response, err := http.Get(server.URL + "/api/viewer/tasks?workspace=alpha")
	check(t, err)
	defer response.Body.Close()
	var viewer Object
	check(t, json.NewDecoder(response.Body).Decode(&viewer))
	command = post("/api/command", Object{"instance": app.Instance, "request": requestWire(AppRequest{Kind: "Query", Query: Query{Kind: "TaskList"}, Scope: scope})}, 200)
	equal(t, viewer, command["result"])
	post("/api/viewer/task-create", Object{"workspace": "shared", "title": "금지"}, 400)
	for _, title := range []string{"", "줄\n바꿈", strings.Repeat("가", 201)} {
		if _, err := m.CreateTask("alpha", title); err == nil {
			t.Fatalf("accepted invalid title %q", title)
		}
	}
	context, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/context.md"))
	check(t, err)
	equal(t, string(context), contextTemplate)
}
