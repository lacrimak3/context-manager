package ctm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Task struct {
	ID        string `json:"id"`
	Path      string `json:"path"`
	Title     string `json:"title"`
	Status    string `json:"status"`
	Priority  string `json:"priority"`
	Execution string `json:"execution"`
}

type TaskChoice struct {
	State      string   `json:"state"`
	Reason     string   `json:"reason"`
	Task       *Task    `json:"task"`
	Candidates []string `json:"candidates"`
}

type TaskBoard struct {
	Workspace   string       `json:"workspace"`
	Items       []Task       `json:"items"`
	Diagnostics []Diagnostic `json:"diagnostics"`
	Next        TaskChoice   `json:"next"`
}

var (
	taskStatuses   = []string{"todo", "doing", "blocked", "review", "done"}
	taskPriorities = []string{"high", "normal", "low"}
	taskExecutions = []string{"manual", "auto"}
)

func TaskWorkspace(scope Scope) (string, error) {
	if scope.All || scope.Shared || len(scope.Workspaces) != 1 {
		return "", errf("--scope에 워크스페이스 하나를 지정하세요")
	}
	id := scope.Workspaces[0]
	return id, ValidateWorkspace(id)
}

func taskPriority(value string) int {
	return map[string]int{"high": 0, "normal": 1, "low": 2}[value]
}

func taskIDValid(id string) bool {
	if id == "" {
		return false
	}
	for _, r := range id {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '-' && r != '_' {
			return false
		}
	}
	return true
}

func buildTaskBoard(workspace string, tasks []Task, diagnostics []Diagnostic) TaskBoard {
	board := TaskBoard{Workspace: workspace, Items: []Task{}, Diagnostics: []Diagnostic{}}
	invalid := map[string]bool{}
	for _, diagnostic := range diagnostics {
		if diagnostic.Kind == "invalid_frontmatter" && strings.HasPrefix(diagnostic.Path, "workspaces/"+workspace+"/tasks/") {
			board.Diagnostics = append(board.Diagnostics, Diagnostic{"invalid_task", diagnostic.Path, diagnostic.Line, "작업 문서의 속성을 읽을 수 없습니다", []string{}})
			invalid[diagnostic.Path] = true
		}
	}
	for _, task := range tasks {
		if invalid[task.Path] {
			continue
		}
		problems := []string{}
		if !taskIDValid(task.ID) {
			problems = append(problems, "id에는 문자, 숫자, '-'와 '_'를 사용하세요")
		}
		if strings.TrimSpace(task.Title) == "" {
			problems = append(problems, "작업 제목을 작성하세요")
		}
		if !contains(taskStatuses, task.Status) {
			problems = append(problems, "status는 todo, doing, blocked, review, done 중 하나여야 합니다")
		}
		if !contains(taskPriorities, task.Priority) {
			problems = append(problems, "priority는 high, normal, low 중 하나여야 합니다")
		}
		if !contains(taskExecutions, task.Execution) {
			problems = append(problems, "execution은 manual 또는 auto여야 합니다")
		}
		for _, problem := range problems {
			board.Diagnostics = append(board.Diagnostics, Diagnostic{"invalid_task", task.Path, 1, problem, []string{}})
		}
		if len(problems) == 0 {
			board.Items = append(board.Items, task)
		}
	}
	ids := map[string][]string{}
	for _, task := range board.Items {
		ids[task.ID] = append(ids[task.ID], task.Path)
	}
	for _, task := range board.Items {
		if paths := ids[task.ID]; len(paths) > 1 {
			board.Diagnostics = append(board.Diagnostics, Diagnostic{"duplicate_task_id", task.Path, 1, "같은 id의 작업이 여러 개입니다: " + task.ID, paths})
		}
	}
	sort.Slice(board.Items, func(i, j int) bool {
		a, b := board.Items[i], board.Items[j]
		if a.Priority != b.Priority {
			return taskPriority(a.Priority) < taskPriority(b.Priority)
		}
		if a.ID != b.ID {
			return a.ID < b.ID
		}
		return a.Path < b.Path
	})
	sort.SliceStable(board.Diagnostics, func(i, j int) bool {
		a, b := board.Diagnostics[i], board.Diagnostics[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		return a.Message < b.Message
	})
	board.Next = chooseTask(board)
	return board
}

func chooseTask(board TaskBoard) TaskChoice {
	choice := TaskChoice{State: "none", Reason: "자동으로 이어갈 작업이 없습니다", Candidates: []string{}}
	if len(board.Diagnostics) > 0 {
		choice.State, choice.Reason = "needs_attention", "작업 문서의 속성을 확인하세요"
		return choice
	}
	doing := []Task{}
	for _, task := range board.Items {
		if task.Execution == "auto" && task.Status == "doing" {
			doing = append(doing, task)
		}
	}
	if len(doing) > 1 {
		choice.State, choice.Reason = "needs_attention", "자동으로 이어갈 진행 작업이 여러 개입니다"
		for _, task := range doing {
			choice.Candidates = append(choice.Candidates, task.Path)
		}
		return choice
	}
	if len(doing) == 1 {
		choice.State, choice.Reason, choice.Task = "resume", "진행 중인 작업을 이어갑니다", &doing[0]
		return choice
	}
	for _, task := range board.Items {
		if task.Execution == "auto" && task.Status == "todo" {
			choice.State, choice.Reason, choice.Task = "start", "자동 이어가기 작업 중 우선순위가 가장 높습니다", &task
			return choice
		}
	}
	return choice
}

func (s *Snapshot) taskBoard(workspace string) (TaskBoard, error) {
	// Project only task fields. Non-string values remain invalid; defaults apply
	// only when a key is absent, so an explicit null does not become a default.
	rows, err := s.Engine.conn.QueryContext(context.Background(), `
        SELECT d.path, d.title,
            CASE WHEN variant_type(d.attributes.id) = 'VARCHAR' THEN d.attributes.id::VARCHAR ELSE '' END,
            CASE WHEN variant_type(d.attributes.status) = 'VARCHAR' THEN d.attributes.status::VARCHAR ELSE '' END,
            CASE WHEN NOT variant_exists(d.attributes, 'priority') THEN 'normal'
                WHEN variant_type(d.attributes.priority) = 'VARCHAR' THEN d.attributes.priority::VARCHAR ELSE '' END,
            CASE WHEN NOT variant_exists(d.attributes, 'execution') THEN 'manual'
                WHEN variant_type(d.attributes.execution) = 'VARCHAR' THEN d.attributes.execution::VARCHAR ELSE '' END
        FROM documents d WHERE d.workspace = ?
            AND variant_type(d.attributes.kind) = 'VARCHAR' AND d.attributes.kind::VARCHAR = 'task'
        ORDER BY d.path`, workspace)
	if err != nil {
		return TaskBoard{}, err
	}
	tasks := []Task{}
	for rows.Next() {
		var task Task
		if err := rows.Scan(&task.Path, &task.Title, &task.ID, &task.Status, &task.Priority, &task.Execution); err != nil {
			rows.Close()
			return TaskBoard{}, err
		}
		tasks = append(tasks, task)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return TaskBoard{}, err
	}
	diagnostics, err := s.diagnostics("x.kind = 'invalid_frontmatter' AND starts_with(d.path, ?)", "workspaces/"+workspace+"/tasks/")
	if err != nil {
		return TaskBoard{}, err
	}
	return buildTaskBoard(workspace, tasks, diagnostics), nil
}

func (s *Snapshot) taskQuery(l Layout, q Query, scope Scope) (any, error) {
	workspace, err := TaskWorkspace(scope)
	if err != nil {
		return nil, err
	}
	board, err := s.taskBoard(workspace)
	if err != nil {
		return nil, err
	}
	if q.Kind == "TaskList" {
		return board, nil
	}
	var selected *Task
	if q.Kind == "TaskNext" {
		selected = board.Next.Task
	} else {
		selected, err = findTask(board.Items, q.Target)
		if err != nil {
			return nil, err
		}
	}
	result := Object{"workspace": workspace, "task": selected, "document": nil}
	if q.Kind == "TaskNext" {
		result["state"], result["reason"] = board.Next.State, board.Next.Reason
		result["candidates"], result["diagnostics"] = board.Next.Candidates, board.Diagnostics
		if selected == nil {
			waiting := []Task{}
			for _, task := range board.Items {
				if task.Status != "done" {
					waiting = append(waiting, task)
				}
			}
			result["items"] = waiting
		}
	}
	if selected != nil {
		document, err := s.Execute(l, Query{Kind: "Read", Target: selected.Path}, scope, nil)
		if err != nil {
			return nil, err
		}
		result["document"] = document
	}
	return result, nil
}

func findTask(tasks []Task, target string) (*Task, error) {
	var selected *Task
	for i := range tasks {
		if tasks[i].ID == target || tasks[i].Path == target {
			if selected != nil {
				return nil, errf("작업 id가 중복됩니다: %s", target)
			}
			selected = &tasks[i]
		}
	}
	if selected == nil {
		return nil, errf("작업을 찾을 수 없습니다: %s", target)
	}
	return selected, nil
}

func (m *MemoryService) CreateTask(workspace, title string, raw json.RawMessage) (any, error) {
	if err := ValidateWorkspace(workspace); err != nil {
		return nil, err
	}
	title = strings.TrimSpace(title)
	if err := validateTaskTitle(title); err != nil {
		return nil, err
	}
	var input taskInput
	if len(raw) > 0 {
		var err error
		input, err = decodeTaskInput(raw)
		if err != nil {
			return nil, err
		}
		if _, ok := input.metadata["title"]; ok {
			return nil, errf("새 작업의 제목은 TITLE 인자로 지정하세요")
		}
	}
	if _, err := m.files.List("workspaces/" + workspace); err != nil {
		return nil, err
	}
	random := make([]byte, 6)
	if _, err := rand.Read(random); err != nil {
		return nil, err
	}
	id := "task-" + hex.EncodeToString(random)
	quoted, err := json.Marshal(title)
	if err != nil {
		return nil, err
	}
	content := fmt.Sprintf("---\nkind: task\nid: %s\ntitle: %s\nstatus: todo\npriority: normal\nexecution: manual\n---\n\n# %s\n\n## 목표\n\n## 완료 조건\n\n## 관련 기억\n\n## 진행과 다음 행동\n\n## 결과\n", id, quoted, title)
	if len(raw) > 0 {
		parsed := ParseMarkdown(content)
		content, err = editTaskSource(&Document{Source: content, Headings: parsed.Headings, appendSafe: parsed.appendSafe}, input)
		if err != nil {
			return nil, err
		}
	}
	return m.WriteDocument("workspaces/"+workspace+"/tasks/"+id+".md", content, nil, true)
}

func validateTaskTitle(title string) error {
	if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, func(r rune) bool {
		return unicode.IsControl(r) || r == '\u2028' || r == '\u2029'
	}) >= 0 {
		return errf("작업 제목은 줄바꿈 없이 1자부터 200자까지 작성하세요")
	}
	return nil
}
