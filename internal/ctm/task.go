package ctm

import (
	"os"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var (
	taskStatuses   = []string{"todo", "doing", "blocked", "review"}
	taskPriorities = []string{"high", "normal", "low"}
)

// Task sections. A task holds the current state, not a log: each update
// replaces a section so the next session reads only what is true now.
const (
	sectionGoal    = "목표"
	sectionDone    = "완료 조건"
	sectionCurrent = "현재 상황"
	sectionNext    = "다음 행동"
)

type Task struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Absolute string `json:"absolute_path"`
	Title    string `json:"title"`
	Status   string `json:"status"`
	Priority string `json:"priority"`
	Owner    string `json:"owner,omitempty"`
	Updated  string `json:"updated,omitempty"`
	Next     string `json:"next,omitempty"`
	Problem  string `json:"problem,omitempty"`
}

// TaskInput holds only the fields a command wants to change.
type TaskInput struct {
	Title, Status, Priority, Owner *string
	Goal, Current, Next            *string
	DoneWhen                       *[]string
}

func (in TaskInput) empty() bool {
	return in.Title == nil && in.Status == nil && in.Priority == nil && in.Owner == nil && in.Goal == nil && in.Current == nil && in.Next == nil && in.DoneWhen == nil
}

func validateTitle(title string) error {
	if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return errf("작업 제목은 줄바꿈 없이 1자부터 200자까지 작성하세요")
	}
	return nil
}

func (in TaskInput) validate() error {
	if in.Title != nil {
		*in.Title = strings.TrimSpace(*in.Title)
		if err := validateTitle(*in.Title); err != nil {
			return err
		}
	}
	if in.Status != nil && !contains(taskStatuses, *in.Status) {
		return errf("status는 %s 중 하나여야 합니다. 끝난 작업은 ctm task done으로 지웁니다", strings.Join(taskStatuses, ", "))
	}
	if in.Priority != nil && !contains(taskPriorities, *in.Priority) {
		return errf("priority는 %s 중 하나여야 합니다", strings.Join(taskPriorities, ", "))
	}
	if in.Owner != nil {
		*in.Owner = strings.TrimSpace(*in.Owner)
		if utf8.RuneCountInString(*in.Owner) > 60 || strings.IndexFunc(*in.Owner, unicode.IsControl) >= 0 {
			return errf("owner는 줄바꿈 없이 60자 이내로 작성하세요")
		}
	}
	if in.DoneWhen != nil {
		for _, item := range *in.DoneWhen {
			if strings.TrimSpace(item) == "" {
				return errf("완료 조건에 빈 항목을 넣을 수 없습니다")
			}
		}
	}
	return nil
}

// sectionRange finds the body of a level-2 section, skipping code blocks.
func sectionRange(body, heading string) (start, end int, found bool) {
	offset, fenced := 0, false
	for _, line := range strings.SplitAfter(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		}
		if !fenced && (strings.HasPrefix(line, "## ") || strings.HasPrefix(line, "# ")) {
			if found {
				return start, offset, true
			}
			if strings.HasPrefix(line, "## ") && strings.TrimSpace(line[3:]) == heading {
				start, found = offset+len(line), true
			}
		}
		offset += len(line)
	}
	return start, len(body), found
}

func section(body, heading string) string {
	start, end, found := sectionRange(body, heading)
	if !found {
		return ""
	}
	return strings.TrimSpace(body[start:end])
}

func setSection(body, heading, text string) string {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\r\n", "\n"))
	block := "\n"
	if text != "" {
		block = "\n" + text + "\n\n"
	}
	start, end, found := sectionRange(body, heading)
	if found {
		if end == len(body) {
			block = strings.TrimSuffix(block, "\n")
		}
		return body[:start] + block + body[end:]
	}
	if !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	return body + "\n## " + heading + "\n" + strings.TrimSuffix(block, "\n")
}

func listText(items []string) string {
	lines := make([]string, 0, len(items))
	for _, item := range items {
		lines = append(lines, "- "+strings.ReplaceAll(strings.TrimSpace(item), "\n", "\n  "))
	}
	return strings.Join(lines, "\n")
}

func applyTask(source string, in TaskInput) (string, error) {
	fields := map[string]string{"updated": time.Now().Format("2006-01-02")}
	for key, value := range map[string]*string{"title": in.Title, "status": in.Status, "priority": in.Priority, "owner": in.Owner} {
		if value != nil {
			fields[key] = *value
		}
	}
	source, err := setMeta(source, fields)
	if err != nil {
		return "", err
	}
	head, body := splitFrontmatter(source)
	if in.Title != nil {
		lines := strings.SplitAfter(body, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "# ") {
				lines[i] = "# " + *in.Title + "\n"
				break
			}
		}
		body = strings.Join(lines, "")
	}
	for _, edit := range []struct {
		heading string
		text    *string
	}{{sectionGoal, in.Goal}, {sectionCurrent, in.Current}, {sectionNext, in.Next}} {
		if edit.text != nil {
			body = setSection(body, edit.heading, *edit.text)
		}
	}
	if in.DoneWhen != nil {
		body = setSection(body, sectionDone, listText(*in.DoneWhen))
	}
	return "---\n" + head + "---\n" + body, nil
}

func taskOf(doc *Doc) Task {
	task := Task{
		ID: metaText(doc.Meta, "id"), Path: doc.Path, Absolute: doc.Absolute, Title: doc.Title,
		Status: metaText(doc.Meta, "status"), Priority: metaText(doc.Meta, "priority"),
		Owner: metaText(doc.Meta, "owner"), Updated: metaText(doc.Meta, "updated"),
		Next: shorten(section(doc.Body, sectionNext), 160),
	}
	if task.Priority == "" {
		task.Priority = "normal"
	}
	switch {
	case doc.MetaErr != "":
		task.Problem = doc.MetaErr
	case task.ID == "":
		task.Problem = "id가 없습니다"
	case !contains(taskStatuses, task.Status):
		task.Problem = "status는 " + strings.Join(taskStatuses, ", ") + " 중 하나여야 합니다"
	case !contains(taskPriorities, task.Priority):
		task.Problem = "priority는 " + strings.Join(taskPriorities, ", ") + " 중 하나여야 합니다"
	}
	return task
}

// Tasks lists a workspace's tasks, most urgent first.
func (h Home) Tasks(space string) ([]Task, error) {
	if err := ValidateWorkspace(space); err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	return tasksIn(view, space), nil
}

func tasksIn(view *View, space string) []Task {
	tasks := []Task{}
	for _, doc := range view.layer(space, LayerTasks) {
		tasks = append(tasks, taskOf(doc))
	}
	order := map[string]int{"doing": 0, "review": 1, "blocked": 2, "todo": 3}
	priority := map[string]int{"high": 0, "normal": 1, "low": 2}
	sort.SliceStable(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		if order[a.Status] != order[b.Status] {
			return order[a.Status] < order[b.Status]
		}
		if priority[a.Priority] != priority[b.Priority] {
			return priority[a.Priority] < priority[b.Priority]
		}
		return a.ID < b.ID
	})
	return tasks
}

func (h Home) findTask(space, target string) (Task, error) {
	tasks, err := h.Tasks(space)
	if err != nil {
		return Task{}, err
	}
	for _, task := range tasks {
		if task.ID == target || task.Path == target || strings.TrimSuffix(task.Path[strings.LastIndex(task.Path, "/")+1:], ".md") == target {
			return task, nil
		}
	}
	return Task{}, errf("작업을 찾을 수 없습니다: %s", target)
}

// TaskShow returns a task with its document.
func (h Home) TaskShow(space, target string) (Task, *Doc, error) {
	task, err := h.findTask(space, target)
	if err != nil {
		return task, nil, err
	}
	doc, err := h.Read(task.Path, space)
	return task, doc, err
}

// TaskAdd creates a task document.
func (h Home) TaskAdd(space, title string, in TaskInput) (Task, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return Task{}, err
	}
	if in.Title != nil {
		return Task{}, errf("새 작업의 제목은 TITLE 인자로 지정하세요")
	}
	if err := in.validate(); err != nil {
		return Task{}, err
	}
	if err := h.ensureSpace(space); err != nil {
		return Task{}, err
	}
	if space == "" {
		return Task{}, errf("작업은 워크스페이스에 만듭니다. --scope에 워크스페이스를 지정하세요")
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	id := "t" + randomHex(3)
	path := spaceRoot(space) + "/" + LayerTasks + "/" + id + ".md"
	source := header([2]string{"id", id}, [2]string{"title", title}, [2]string{"status", "todo"}, [2]string{"priority", "normal"}) +
		"\n# " + title + "\n\n## " + sectionGoal + "\n\n## " + sectionDone + "\n\n## " + sectionCurrent + "\n\n## " + sectionNext + "\n"
	source, err = applyTask(source, in)
	if err != nil {
		return Task{}, err
	}
	if err := writeFile(h.path(path), source); err != nil {
		return Task{}, err
	}
	if err := h.commitTasks("작업 추가: " + title); err != nil {
		return Task{}, err
	}
	return taskOf(h.parseDoc(path, source)), nil
}

// TaskUpdate rewrites the selected fields of a task.
func (h Home) TaskUpdate(space, target string, in TaskInput) (Task, error) {
	if in.empty() {
		return Task{}, errf("바꿀 항목을 하나 이상 지정하세요. 사용법은 ctm task update -h에서 확인합니다")
	}
	if err := in.validate(); err != nil {
		return Task{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	task, err := h.findTask(space, target)
	if err != nil {
		return task, err
	}
	raw, err := os.ReadFile(h.path(task.Path))
	if err != nil {
		return task, err
	}
	source, err := applyTask(string(raw), in)
	if err != nil {
		return task, err
	}
	if err := writeFile(h.path(task.Path), source); err != nil {
		return task, err
	}
	if err := h.commitTasks("작업 갱신: " + task.Title); err != nil {
		return task, err
	}
	return taskOf(h.parseDoc(task.Path, source)), nil
}

// TaskDone removes a finished task. Its last state stays in Git history.
func (h Home) TaskDone(space, target string) (Task, error) {
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	task, err := h.findTask(space, target)
	if err != nil {
		return task, err
	}
	if err := h.commitTasks("작업 기록"); err != nil {
		return task, err
	}
	if err := os.Remove(h.path(task.Path)); err != nil {
		return task, err
	}
	return task, h.commit("작업 완료: "+task.Title, task.Path)
}

// TaskChoice is the task an agent should pick up next.
type TaskChoice struct {
	State      string `json:"state"` // resume, start, choose, none
	Reason     string `json:"reason"`
	Task       *Task  `json:"task"`
	Candidates []Task `json:"candidates"`
}

func chooseTask(tasks []Task, owner string) TaskChoice {
	choice := TaskChoice{State: "none", Reason: "이어갈 작업이 없습니다", Candidates: []Task{}}
	mine := []Task{}
	for _, task := range tasks {
		if task.Problem == "" && (owner == "" || task.Owner == "" || task.Owner == owner) {
			mine = append(mine, task)
		}
	}
	doing := []Task{}
	for _, task := range mine {
		if task.Status == "doing" {
			doing = append(doing, task)
		}
	}
	switch {
	case len(doing) == 1:
		choice.State, choice.Reason, choice.Task = "resume", "진행 중인 작업을 이어갑니다", &doing[0]
	case len(doing) > 1:
		choice.State, choice.Reason, choice.Candidates = "choose", "진행 중인 작업이 여러 개입니다. 이어갈 작업을 사용자에게 확인하세요", doing
	default:
		for _, task := range mine {
			if task.Status == "todo" {
				choice.State, choice.Reason, choice.Task = "start", "할 일 중 우선순위가 가장 높습니다", &task
				break
			}
		}
	}
	return choice
}

// TaskNext picks the task to continue.
func (h Home) TaskNext(space, owner string) (TaskChoice, *Doc, error) {
	tasks, err := h.Tasks(space)
	if err != nil {
		return TaskChoice{}, nil, err
	}
	choice := chooseTask(tasks, owner)
	if choice.Task == nil {
		return choice, nil, nil
	}
	doc, err := h.Read(choice.Task.Path, space)
	return choice, doc, err
}
