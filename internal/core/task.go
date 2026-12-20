package core

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

var (
	taskStatuses      = []string{"todo", "doing", "waiting", "review", "done", "deprecated"}
	taskPriorities    = []string{"high", "normal", "low"}
	checkItemPattern  = regexp.MustCompile(`^-\s+\[([ xX])\]\s+(.*)$`)
	plainBulletRegexp = regexp.MustCompile(`^-\s+(.*)$`)
)

func isTaskClosed(status string) bool {
	return strings.EqualFold(status, "done") || strings.EqualFold(status, "deprecated")
}

const (
	sectionGoal    = "목표"
	sectionDone    = "완료 조건"
	sectionCurrent = "현재 상황"
	sectionNext    = "다음 행동"
	sectionResult  = "결과"
)

func randomHex(bytes int) string {
	raw := make([]byte, bytes)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

func ValidateTaskID(name string) error {
	valid := name != "" && name != "." && name != ".." && utf8.RuneCountInString(name) <= 80
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return errf("작업 ID에는 문자, 숫자, '-'와 '_'만 80자 이내로 사용하세요: %s", name)
	}
	return nil
}

func slugifyTaskID(title string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(title) {
		switch {
		case unicode.IsLetter(r) || unicode.IsNumber(r):
			b.WriteRune(unicode.ToLower(r))
			prevDash = false
		case r == '-' || r == '_' || unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r):
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	runes := []rune(slug)
	if len(runes) > 48 {
		cut := string(runes[:48])
		if idx := strings.LastIndex(cut, "-"); idx >= 24 {
			cut = cut[:idx]
		}
		slug = strings.Trim(cut, "-")
	}
	if slug == "" || slug == "." || slug == ".." {
		return "task-" + randomHex(3)
	}
	return slug
}

type CheckItem struct {
	Index   int    `json:"index"`
	Checked bool   `json:"checked"`
	Text    string `json:"text"`
}

type Task struct {
	ID          string      `json:"id"`
	Path        string      `json:"path"`
	Title       string      `json:"title"`
	Description string      `json:"description,omitempty"`
	Status      string      `json:"status"`
	Priority    string      `json:"priority"`
	Owner       string      `json:"owner,omitempty"`
	Updated     string      `json:"updated,omitempty"`
	Spec        string      `json:"spec,omitempty"`
	Covers      []string    `json:"covers,omitempty"`
	DependsOn   []string    `json:"depends_on,omitempty"`
	OpenDeps    []string    `json:"open_deps,omitempty"`
	Blocked     bool        `json:"blocked,omitempty"`
	Frontier    bool        `json:"frontier,omitempty"`
	CheckDone   int         `json:"check_done"`
	CheckTotal  int         `json:"check_total"`
	Checks      []CheckItem `json:"checks,omitempty"`
	Next        string      `json:"next,omitempty"`
	Problem     string      `json:"problem,omitempty"`
}

type TaskInput struct {
	ID          Optional[string]   `json:"id"`
	Title       Optional[string]   `json:"title"`
	Description Optional[string]   `json:"description"`
	Status      Optional[string]   `json:"status"`
	Priority    Optional[string]   `json:"priority"`
	Owner       Optional[string]   `json:"owner"`
	Spec        Optional[string]   `json:"spec"`
	Covers      Optional[[]string] `json:"covers"`
	DependsOn   Optional[[]string] `json:"depends_on"`
	Goal        Optional[string]   `json:"goal"`
	Current     Optional[string]   `json:"current"`
	Next        Optional[string]   `json:"next"`
	DoneWhen    Optional[[]string] `json:"done_when"`
	By          string             `json:"by"`
	Base        string             `json:"base"`
}

type TaskDoneResult struct {
	Task      Task     `json:"task"`
	Removed   bool     `json:"removed"`
	Cleaned   []string `json:"cleaned,omitempty"`
	SpecReady bool     `json:"spec_ready,omitempty"`
}

func (in TaskInput) empty() bool {
	return !in.Title.Set && !in.Description.Set && !in.Status.Set && !in.Priority.Set &&
		!in.Owner.Set && !in.Spec.Set && !in.Covers.Set && !in.DependsOn.Set &&
		!in.Goal.Set && !in.Current.Set && !in.Next.Set && !in.DoneWhen.Set
}

func validateTitle(title string) error {
	if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return errf("작업 제목은 줄바꿈 없이 1자부터 200자까지 작성하세요")
	}
	return nil
}

func parseDoneWhenItem(raw string) (text string, checked bool, explicit bool) {
	item := strings.TrimSpace(raw)
	item = strings.TrimPrefix(item, "- ")
	item = strings.TrimSpace(item)
	switch {
	case strings.HasPrefix(item, "[x] ") || strings.HasPrefix(item, "[X] "):
		return strings.TrimSpace(item[4:]), true, true
	case strings.HasPrefix(item, "[ ] "):
		return strings.TrimSpace(item[4:]), false, true
	}
	return item, false, false
}

func (in *TaskInput) validate() error {
	if in.Title.Set {
		in.Title.Value = strings.TrimSpace(in.Title.Value)
		if err := validateTitle(in.Title.Value); err != nil {
			return err
		}
	}
	if in.Status.Set {
		in.Status.Value = strings.TrimSpace(in.Status.Value)
		if in.Status.Value == "done" {
			return errf("작업 완료는 완료 경로를 통해 처리하세요")
		}
		if !contains(taskStatuses, in.Status.Value) {
			return errf("status는 todo, doing, waiting, review, deprecated 중 하나여야 합니다")
		}
	}
	if in.Priority.Set {
		in.Priority.Value = strings.TrimSpace(in.Priority.Value)
		if !contains(taskPriorities, in.Priority.Value) {
			return errf("priority는 %s 중 하나여야 합니다", strings.Join(taskPriorities, ", "))
		}
	}
	if in.Owner.Set {
		in.Owner.Value = strings.TrimSpace(in.Owner.Value)
		if utf8.RuneCountInString(in.Owner.Value) > 60 || strings.IndexFunc(in.Owner.Value, unicode.IsControl) >= 0 {
			return errf("owner는 줄바꿈 없이 60자 이내로 작성하세요")
		}
	}
	if in.Spec.Set {
		in.Spec.Value = strings.TrimSpace(in.Spec.Value)
		if in.Spec.Value != "" {
			if err := ValidateSpecID(in.Spec.Value); err != nil {
				return err
			}
		}
	}
	if by := strings.TrimSpace(in.By); by != "" && !validActor(by) {
		return errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	if in.DoneWhen.Set {
		for _, item := range in.DoneWhen.Value {
			text, _, _ := parseDoneWhenItem(item)
			if text == "" {
				return errf("완료 조건에 빈 항목을 넣을 수 없습니다")
			}
		}
	}
	return nil
}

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

func checklistText(items []string, existing []CheckItem) string {
	existingChecked := map[string]int{}
	for _, item := range existing {
		if item.Checked {
			existingChecked[item.Text]++
		}
	}
	lines := make([]string, 0, len(items))
	for _, raw := range items {
		text, checked, explicit := parseDoneWhenItem(raw)
		if !explicit && existingChecked[text] > 0 {
			checked = true
			existingChecked[text]--
		}
		prefix := "- [ ] "
		if checked {
			prefix = "- [x] "
		}
		lines = append(lines, prefix+strings.ReplaceAll(text, "\n", "\n  "))
	}
	return strings.Join(lines, "\n")
}

func parseChecklist(body string) []CheckItem {
	sec := section(body, sectionDone)
	if sec == "" {
		return nil
	}
	items := []CheckItem{}
	fenced := false
	for _, line := range strings.Split(strings.ReplaceAll(sec, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := checkItemPattern.FindStringSubmatch(trimmed); m != nil {
			items = append(items, CheckItem{
				Index:   len(items) + 1,
				Checked: m[1] == "x" || m[1] == "X",
				Text:    strings.TrimSpace(m[2]),
			})
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(trimmed); m != nil {
			items = append(items, CheckItem{
				Index:   len(items) + 1,
				Checked: false,
				Text:    strings.TrimSpace(m[1]),
			})
		}
	}
	return items
}

func toggleChecklist(body string, items []CheckItem, checked bool) (string, error) {
	for _, item := range items {
		if item.Index < 1 {
			return "", errf("항목 번호는 1 이상이어야 합니다: %d", item.Index)
		}
	}
	start, end, found := sectionRange(body, sectionDone)
	if !found {
		conflicts := []string{}
		for _, item := range items {
			if strings.TrimSpace(item.Text) != "" {
				conflicts = appendUnique(conflicts, fmt.Sprintf("완료 조건 #%d", item.Index))
			}
		}
		if len(conflicts) > 0 {
			return "", &ConflictError{Conflicts: conflicts}
		}
		return "", errf("완료 조건 절이 없습니다")
	}
	sec := strings.ReplaceAll(body[start:end], "\r\n", "\n")
	lines := strings.Split(sec, "\n")
	type entry struct {
		lineIdx int
		text    string
	}
	entries := []entry{}
	fenced := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := checkItemPattern.FindStringSubmatch(trimmed); m != nil {
			entries = append(entries, entry{lineIdx: i, text: strings.TrimSpace(m[2])})
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(trimmed); m != nil {
			entries = append(entries, entry{lineIdx: i, text: strings.TrimSpace(m[1])})
		}
	}
	conflicts := []string{}
	for _, item := range items {
		wantText := strings.TrimSpace(item.Text)
		if item.Index > len(entries) {
			if wantText != "" {
				conflicts = appendUnique(conflicts, fmt.Sprintf("완료 조건 #%d", item.Index))
				continue
			}
			return "", errf("완료 조건 %d번 항목이 없습니다 (전체 %d개)", item.Index, len(entries))
		}
		if wantText != "" && entries[item.Index-1].text != wantText {
			conflicts = appendUnique(conflicts, fmt.Sprintf("완료 조건 #%d", item.Index))
		}
	}
	if len(conflicts) > 0 {
		return "", &ConflictError{Conflicts: conflicts}
	}
	mark := "[ ]"
	if checked {
		mark = "[x]"
	}
	for _, item := range items {
		e := entries[item.Index-1]
		lines[e.lineIdx] = "- " + mark + " " + e.text
	}
	return body[:start] + strings.Join(lines, "\n") + body[end:], nil
}

func cleanIDs(items []string) []string {
	out := []string{}
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = appendUnique(out, trimmed)
		}
	}
	return out
}

func applyTask(source string, in TaskInput, now time.Time) (string, error) {
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "agent:ctm"
	}
	updated, err := updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "type", stringNode("task"))
		if in.Title.Set {
			setMappingNode(mapping, "title", stringNode(in.Title.Value))
		}
		if in.Description.Set {
			if desc := strings.TrimSpace(in.Description.Value); desc != "" {
				setMappingNode(mapping, "description", stringNode(desc))
			} else {
				removeMappingKey(mapping, "description")
			}
		}
		if in.Status.Set {
			setMappingNode(mapping, "status", stringNode(in.Status.Value))
		}
		if in.Priority.Set {
			setMappingNode(mapping, "x-priority", stringNode(in.Priority.Value))
			removeMappingKey(mapping, "priority")
		}
		if in.Owner.Set {
			if in.Owner.Value != "" {
				setMappingNode(mapping, "x-owner", stringNode(in.Owner.Value))
			} else {
				removeMappingKey(mapping, "x-owner")
			}
			removeMappingKey(mapping, "owner")
		}
		if in.Spec.Set {
			if in.Spec.Value != "" {
				setMappingNode(mapping, "x-spec", stringNode(in.Spec.Value))
			} else {
				removeMappingKey(mapping, "x-spec")
			}
			removeMappingKey(mapping, "spec")
		}
		if in.Covers.Set {
			cleaned := cleanIDs(in.Covers.Value)
			if len(cleaned) > 0 {
				setMappingNode(mapping, "x-covers", stringsNode(cleaned))
			} else {
				removeMappingKey(mapping, "x-covers")
			}
		}
		if in.DependsOn.Set {
			cleaned := cleanIDs(in.DependsOn.Value)
			if len(cleaned) > 0 {
				setMappingNode(mapping, "x-depends-on", stringsNode(cleaned))
			} else {
				removeMappingKey(mapping, "x-depends-on")
			}
		}
		removeMappingKey(mapping, "updated")
		setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: by, At: now.UTC().Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		return "", err
	}
	head, body := splitFrontmatter(updated)
	if in.Title.Set {
		lines := strings.SplitAfter(body, "\n")
		for i, line := range lines {
			if strings.HasPrefix(line, "# ") {
				lines[i] = "# " + in.Title.Value + "\n"
				break
			}
		}
		body = strings.Join(lines, "")
	}
	for _, edit := range []struct {
		heading string
		text    Optional[string]
	}{{sectionGoal, in.Goal}, {sectionCurrent, in.Current}, {sectionNext, in.Next}} {
		if edit.text.Set {
			body = setSection(body, edit.heading, edit.text.Value)
		}
	}
	if in.DoneWhen.Set {
		body = setSection(body, sectionDone, checklistText(in.DoneWhen.Value, parseChecklist(body)))
	}
	return "---\n" + head + "---\n" + body, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func taskOf(doc *Doc) Task {
	id := firstNonEmpty(metaText(doc.Meta, "x-id"), metaText(doc.Meta, "id"))
	if id == "" && taskSpecSlugFromPath(doc.Path) != "" {
		id = strings.TrimSuffix(path.Base(doc.Path), path.Ext(doc.Path))
	}
	priority := firstNonEmpty(metaText(doc.Meta, "x-priority"), metaText(doc.Meta, "priority"), "normal")
	owner := firstNonEmpty(metaText(doc.Meta, "x-owner"), metaText(doc.Meta, "owner"))
	spec := firstNonEmpty(metaText(doc.Meta, "x-spec"), metaText(doc.Meta, "spec"))
	if spec == "" {
		if _, explicitEmpty := doc.Meta["x-spec"]; !explicitEmpty {
			spec = taskSpecSlugFromPath(doc.Path)
		}
	}
	covers := metaStrings(doc.Meta, "x-covers")
	deps := metaStrings(doc.Meta, "x-depends-on")
	updated := metaText(doc.Meta, "updated")
	if doc.Generated != nil && doc.Generated.At != "" {
		updated = doc.Generated.At
	}
	status := doc.Status
	if status == "blocked" {
		status = "waiting"
	}
	checks := parseChecklist(doc.Body)
	doneCount := 0
	for _, item := range checks {
		if item.Checked {
			doneCount++
		}
	}
	task := Task{
		ID:          id,
		Path:        doc.Path,
		Title:       doc.Title,
		Description: doc.Description,
		Status:      status,
		Priority:    priority,
		Owner:       owner,
		Updated:     updated,
		Spec:        spec,
		Covers:      covers,
		DependsOn:   deps,
		CheckDone:   doneCount,
		CheckTotal:  len(checks),
		Checks:      checks,
		Next:        shorten(section(doc.Body, sectionNext), 160),
	}
	switch {
	case doc.MetaErr != "":
		task.Problem = doc.MetaErr
	case doc.Type != "task":
		task.Problem = "작업 문서의 type은 task여야 합니다"
	case task.ID == "":
		task.Problem = "x-id가 없습니다"
	case !contains(taskStatuses, task.Status):
		task.Problem = "status는 " + strings.Join(taskStatuses, ", ") + " 중 하나여야 합니다"
	case !contains(taskPriorities, task.Priority):
		task.Problem = "priority는 " + strings.Join(taskPriorities, ", ") + " 중 하나여야 합니다"
	}
	return task
}

func tasksIn(view *View, space, specFilter string, includeDone bool) []Task {
	all := []Task{}
	statusByID := map[string]string{}
	for _, doc := range view.layer(space, LayerTasks) {
		task := taskOf(doc)
		all = append(all, task)
		if task.ID != "" {
			statusByID[task.ID] = task.Status
		}
	}
	tasks := []Task{}
	for _, task := range all {
		openDeps := []string{}
		for _, dep := range task.DependsOn {
			if statusByID[dep] != "done" {
				openDeps = append(openDeps, dep)
			}
		}
		task.OpenDeps = openDeps
		task.Blocked = len(openDeps) > 0
		task.Frontier = task.Status == "todo" && !task.Blocked && task.Owner == "" && task.Problem == ""
		if !includeDone && isTaskClosed(task.Status) {
			continue
		}
		if specFilter != "" && task.Spec != specFilter {
			continue
		}
		tasks = append(tasks, task)
	}
	order := func(t Task) int {
		switch t.Status {
		case "doing":
			return 0
		case "review":
			return 1
		case "todo":
			if t.Blocked {
				return 3
			}
			return 2
		case "waiting":
			return 4
		case "done":
			return 5
		case "deprecated":
			return 6
		default:
			return 7
		}
	}
	priority := map[string]int{"high": 0, "normal": 1, "low": 2}
	sort.SliceStable(tasks, func(i, j int) bool {
		a, b := tasks[i], tasks[j]
		if order(a) != order(b) {
			return order(a) < order(b)
		}
		if priority[a.Priority] != priority[b.Priority] {
			return priority[a.Priority] < priority[b.Priority]
		}
		return a.ID < b.ID
	})
	return tasks
}

func (h Home) Tasks(space string) ([]Task, error) {
	return h.TasksFiltered(space, "", false)
}

func (h Home) TasksFiltered(space, specFilter string, includeDone bool) ([]Task, error) {
	if err := ValidateWorkspace(space); err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	return tasksIn(view, space, specFilter, includeDone), nil
}

func (h Home) findTask(space, target string) (Task, error) {
	tasks, err := h.TasksFiltered(space, "", true)
	if err != nil {
		return Task{}, err
	}
	for _, task := range tasks {
		if task.ID == target || task.Path == target || strings.TrimSuffix(task.Path[strings.LastIndex(task.Path, "/")+1:], ".md") == target {
			return task, nil
		}
	}
	return Task{}, errf("%w: 작업 %s", ErrNotFound, target)
}

func (h Home) resolveTaskForEdit(space, target string) (string, Task, string, error) {
	if space == "" {
		rel := strings.TrimSpace(filepath.ToSlash(target))
		docSpace, layer, _, ok := locate(rel)
		if !ok || layer != LayerTasks || !documentPath(rel) {
			return "", Task{}, "", errf("편집할 수 있는 작업 문서가 아닙니다: %s", target)
		}
		raw, err := os.ReadFile(h.path(rel))
		if os.IsNotExist(err) {
			if found, findErr := h.findTask(docSpace, strings.TrimSuffix(path.Base(rel), path.Ext(rel))); findErr == nil {
				if raw2, readErr := os.ReadFile(h.path(found.Path)); readErr == nil {
					return docSpace, found, string(raw2), nil
				}
			}
			return "", Task{}, "", errf("%w: 작업 %s", ErrNotFound, rel)
		}
		if err != nil {
			return "", Task{}, "", err
		}
		source := string(raw)
		if !utf8.ValidString(source) {
			return "", Task{}, "", errf("UTF-8 문서가 아닙니다: %s", rel)
		}
		doc := h.parseDoc(rel, source)
		if doc.MetaErr != "" {
			return "", Task{}, "", errf("문서 속성이 손상되어 편집할 수 없습니다: %s", doc.MetaErr)
		}
		task := taskOf(doc)
		if task.ID == "" || task.Problem != "" {
			return "", Task{}, "", errf("작업 문서에 문제가 있어 편집할 수 없습니다: %s", task.Problem)
		}
		return docSpace, task, source, nil
	}
	task, err := h.findTask(space, target)
	if err != nil {
		return "", task, "", err
	}
	raw, err := os.ReadFile(h.path(task.Path))
	if err != nil {
		return "", task, "", err
	}
	return space, task, string(raw), nil
}

func (h Home) TaskShow(space, target string) (Task, *Doc, error) {
	task, err := h.findTask(space, target)
	if err != nil {
		return task, nil, err
	}
	doc, err := h.Read(task.Path, space)
	return task, doc, err
}

func hasDependencyCycle(deps map[string][]string, start string) bool {
	state := map[string]int{}
	var dfs func(string) bool
	dfs = func(node string) bool {
		state[node] = 1
		for _, next := range deps[node] {
			if state[next] == 1 {
				return true
			}
			if state[next] == 0 && dfs(next) {
				return true
			}
		}
		state[node] = 2
		return false
	}
	if start != "" {
		return dfs(start)
	}
	for node := range deps {
		if state[node] == 0 && dfs(node) {
			return true
		}
	}
	return false
}

func (h Home) validateTaskRelations(space, selfID, specID string, covers, dependsOn []string, rejectDoneSpec bool) (*Spec, error) {
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	if len(covers) > 0 && specID == "" {
		return nil, errf("covers는 spec과 함께 지정하세요")
	}
	var matched *Spec
	if specID != "" {
		for _, spec := range specsIn(view, space, true) {
			if spec.ID == specID {
				copySpec := spec
				matched = &copySpec
				break
			}
		}
		if matched == nil {
			return nil, errf("스펙을 찾을 수 없습니다: %s", specID)
		}
		if rejectDoneSpec && matched.Status == "done" {
			return nil, errf("완료된 스펙 '%s'에는 새 작업을 연결할 수 없습니다. 먼저 스펙을 다시 열어주세요", specID)
		}
		known := map[string]bool{}
		for _, item := range matched.Items {
			known[item.ID] = true
		}
		for _, cov := range covers {
			if !known[cov] {
				return nil, errf("스펙 '%s'에 없는 항목 ID입니다: %s", specID, cov)
			}
		}
	}
	if len(dependsOn) > 0 {
		allTasks := tasksIn(view, space, "", true)
		existing := map[string]bool{}
		graph := map[string][]string{}
		for _, t := range allTasks {
			existing[t.ID] = true
			graph[t.ID] = t.DependsOn
		}
		for _, dep := range dependsOn {
			if dep == selfID {
				return nil, errf("작업이 자기 자신을 선행 작업으로 지정할 수 없습니다: %s", dep)
			}
			if !existing[dep] {
				return nil, errf("선행 작업을 찾을 수 없습니다: %s", dep)
			}
		}
		graph[selfID] = dependsOn
		if hasDependencyCycle(graph, selfID) {
			return nil, errf("선행 작업에 순환 의존이 발생합니다")
		}
	}
	return matched, nil
}

func (h Home) TaskAdd(space, title string, in TaskInput) (Task, error) {
	title = strings.TrimSpace(title)
	if err := validateTitle(title); err != nil {
		return Task{}, err
	}
	if in.Title.Set {
		return Task{}, errf("새 작업의 제목은 TITLE 인자로 지정하세요")
	}
	if err := in.validate(); err != nil {
		return Task{}, err
	}
	if space == "" {
		return Task{}, errf("작업은 워크스페이스에 만듭니다. 워크스페이스를 지정하세요")
	}
	if err := h.ensureSpace(space); err != nil {
		return Task{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	existingIDs := map[string]bool{}
	if existingTasks, err := h.TasksFiltered(space, "", true); err == nil {
		for _, t := range existingTasks {
			if t.ID != "" {
				existingIDs[t.ID] = true
			}
		}
	}
	specID := ""
	if in.Spec.Set {
		specID = strings.TrimSpace(in.Spec.Value)
	}
	if specID == "" {
		return Task{}, errf("작업은 스펙에 속해야 합니다. --spec에 스펙 ID를 지정하세요")
	}
	id := ""
	if in.ID.Set && strings.TrimSpace(in.ID.Value) != "" {
		id = strings.TrimSpace(in.ID.Value)
		if err := ValidateTaskID(id); err != nil {
			return Task{}, err
		}
		if existingIDs[id] {
			return Task{}, errf("이미 존재하는 작업 ID입니다: %s", id)
		}
	} else {
		base := slugifyTaskID(title)
		id = base
		for n := 2; ; n++ {
			if !existingIDs[id] {
				break
			}
			id = fmt.Sprintf("%s-%d", base, n)
		}
	}
	var covers, deps []string
	if in.Covers.Set {
		covers = cleanIDs(in.Covers.Value)
	}
	if in.DependsOn.Set {
		deps = cleanIDs(in.DependsOn.Value)
	}
	if _, err := h.validateTaskRelations(space, id, specID, covers, deps, true); err != nil {
		return Task{}, err
	}
	rel := specTasksDir(space, specID) + "/" + id + ".md"
	base := header([2]string{"type", "task"}, [2]string{"title", title}, [2]string{"status", "todo"}, [2]string{"x-id", id}, [2]string{"x-priority", "normal"}) +
		"\n# " + title + "\n\n## " + sectionGoal + "\n\n## " + sectionDone + "\n\n## " + sectionCurrent + "\n\n## " + sectionNext + "\n"
	source, err := applyTask(base, in, time.Now().UTC())
	if err != nil {
		return Task{}, err
	}
	if err := writeFile(h.path(rel), source); err != nil {
		return Task{}, err
	}
	if err := h.commit("작업 추가: "+title, rel); err != nil {
		return Task{}, err
	}
	return h.findTask(space, id)
}

func (h Home) TaskUpdate(space, target string, in TaskInput) (Task, error) {
	if in.empty() {
		return Task{}, errf("바꿀 항목을 하나 이상 지정하세요")
	}
	if err := in.validate(); err != nil {
		return Task{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	docSpace, task, raw, err := h.resolveTaskForEdit(space, target)
	if err != nil {
		return task, err
	}
	merged, noop, err := h.mergeTaskInput(task.Path, raw, in)
	if err != nil {
		return Task{}, err
	}
	if noop {
		return h.findTask(docSpace, task.ID)
	}
	in = merged
	reopening := isTaskClosed(task.Status) && in.Status.Set && !isTaskClosed(in.Status.Value)
	if isTaskClosed(task.Status) && !reopening && in.DoneWhen.Set {
		_, curBody := splitFrontmatter(raw)
		inRendered := normalizeChecklistSection(checklistText(in.DoneWhen.Value, parseChecklist(curBody)))
		curRendered := normalizeChecklistSection(section(curBody, sectionDone))
		if inRendered != curRendered {
			if strings.EqualFold(task.Status, "deprecated") {
				return Task{}, errf("폐기된 작업의 완료 조건은 변경할 수 없습니다. 먼저 작업을 다시 열어주세요: %s", task.ID)
			}
			return Task{}, errf("완료된 작업의 완료 조건은 변경할 수 없습니다. 먼저 작업을 다시 열어주세요: %s", task.ID)
		}
	}
	specID := task.Spec
	if in.Spec.Set {
		specID = strings.TrimSpace(in.Spec.Value)
		if specID == "" {
			return Task{}, errf("작업에서 스펙 연결을 해제할 수 없습니다")
		}
	}
	covers := task.Covers
	if in.Covers.Set {
		covers = cleanIDs(in.Covers.Value)
	}
	deps := task.DependsOn
	if in.DependsOn.Set {
		deps = cleanIDs(in.DependsOn.Value)
	}
	isNewSpecLink := specID != "" && specID != task.Spec
	matchedSpec, err := h.validateTaskRelations(docSpace, task.ID, specID, covers, deps, isNewSpecLink)
	if err != nil {
		return Task{}, err
	}
	now := time.Now().UTC()
	source, err := applyTask(raw, in, now)
	if err != nil {
		return task, err
	}
	commitPaths := []string{task.Path}
	var specSource string
	reopenParentSpec := reopening && matchedSpec != nil && specID == task.Spec && matchedSpec.Status == "done"
	if reopenParentSpec {
		specRaw, readErr := os.ReadFile(h.path(matchedSpec.Path))
		if readErr != nil {
			return Task{}, readErr
		}
		specSource, err = applySpec(string(specRaw), SpecInput{Status: Some("active")}, now)
		if err != nil {
			return Task{}, err
		}
		commitPaths = append(commitPaths, matchedSpec.Path)
	}
	if err := writeFile(h.path(task.Path), source); err != nil {
		return task, err
	}
	if in.Spec.Set && specID == "" && taskSpecSlugFromPath(task.Path) != "" {
		if detached, updErr := updateFrontmatter(source, func(mapping *yaml.Node) error {
			setMappingNode(mapping, "x-spec", stringNode(""))
			return nil
		}); updErr == nil {
			source = detached
			if err := writeFile(h.path(task.Path), source); err != nil {
				return task, err
			}
		}
	}
	if reopenParentSpec {
		if err := writeFile(h.path(matchedSpec.Path), specSource); err != nil {
			return task, err
		}
	}
	if err := h.commit("작업 갱신: "+task.Title, commitPaths...); err != nil {
		return task, err
	}
	return h.findTask(docSpace, task.ID)
}

func (h Home) TaskCheck(space, target string, items []CheckItem, checked bool, by string) (Task, error) {
	if len(items) == 0 {
		return Task{}, errf("체크할 항목 번호를 하나 이상 지정하세요")
	}
	if strings.TrimSpace(by) != "" && !validActor(by) {
		return Task{}, errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	docSpace, task, raw, err := h.resolveTaskForEdit(space, target)
	if err != nil {
		return task, err
	}
	if isTaskClosed(task.Status) {
		if strings.EqualFold(task.Status, "deprecated") {
			return Task{}, errf("폐기된 작업의 완료 조건은 변경할 수 없습니다. 먼저 작업을 다시 열어주세요: %s", task.ID)
		}
		return Task{}, errf("완료된 작업의 완료 조건은 변경할 수 없습니다. 먼저 작업을 다시 열어주세요: %s", task.ID)
	}
	head, body := splitFrontmatter(raw)
	nextBody, err := toggleChecklist(body, items, checked)
	if err != nil {
		return Task{}, err
	}
	actor := strings.TrimSpace(by)
	if actor == "" {
		actor = "agent:ctm"
	}
	source := "---\n" + head + "---\n" + nextBody
	source, err = updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: actor, At: time.Now().UTC().Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		return Task{}, err
	}
	if err := writeFile(h.path(task.Path), source); err != nil {
		return Task{}, err
	}
	action := "작업 체크: "
	if !checked {
		action = "작업 체크 해제: "
	}
	if err := h.commit(action+task.Title, task.Path); err != nil {
		return Task{}, err
	}
	return h.findTask(docSpace, task.ID)
}

func (h Home) TaskDone(space, target, summary, by string) (TaskDoneResult, error) {
	if strings.TrimSpace(by) != "" && !validActor(by) {
		return TaskDoneResult{}, errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return TaskDoneResult{}, err
	}
	defer unlock()
	docSpace, task, raw, err := h.resolveTaskForEdit(space, target)
	if err != nil {
		return TaskDoneResult{}, err
	}
	if task.Status == "done" {
		return TaskDoneResult{}, errf("이미 완료된 작업입니다: %s", task.ID)
	}
	if strings.EqualFold(task.Status, "deprecated") {
		return TaskDoneResult{}, errf("폐기된 작업은 바로 완료할 수 없습니다. 먼저 작업을 다시 열어주세요: %s", task.ID)
	}
	blocking := []BlockingItem{}
	for _, item := range task.Checks {
		if !item.Checked {
			blocking = append(blocking, BlockingItem{
				Kind: "checklist",
				ID:   fmt.Sprintf("%d", item.Index),
				Text: item.Text,
			})
		}
	}
	if len(blocking) > 0 {
		return TaskDoneResult{}, &DoneBlockedError{
			Target:  "task",
			Message: "완료 조건에 미완료 항목이 남아 있어 완료할 수 없습니다",
			Items:   blocking,
		}
	}
	actor := strings.TrimSpace(by)
	if actor == "" {
		actor = "agent:ctm"
	}
	source, err := updateFrontmatter(raw, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "type", stringNode("task"))
		setMappingNode(mapping, "status", stringNode("done"))
		setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: actor, At: time.Now().UTC().Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		return TaskDoneResult{}, err
	}
	if s := strings.TrimSpace(summary); s != "" {
		head, body := splitFrontmatter(source)
		body = setSection(body, sectionResult, s)
		source = "---\n" + head + "---\n" + body
	}
	if err := writeFile(h.path(task.Path), source); err != nil {
		return TaskDoneResult{}, err
	}
	msg := "작업 완료: " + task.Title
	if s := strings.TrimSpace(summary); s != "" {
		msg += "\n\n" + s
	}
	if err := h.commit(msg, task.Path); err != nil {
		return TaskDoneResult{}, err
	}
	specReady := false
	if task.Spec != "" {
		if view, err := h.Load(Scope{Spaces: []string{docSpace}}); err == nil {
			specTasks := tasksIn(view, docSpace, task.Spec, true)
			if len(specTasks) > 0 {
				allDone := true
				for _, t := range specTasks {
					if !isTaskClosed(t.Status) {
						allDone = false
						break
					}
				}
				specReady = allDone
			}
		}
	}
	task.Status = "done"
	return TaskDoneResult{
		Task:      task,
		SpecReady: specReady,
	}, nil
}

type TaskChoice struct {
	State      string `json:"state"`
	Reason     string `json:"reason"`
	Task       *Task  `json:"task"`
	Candidates []Task `json:"candidates"`
}

func chooseTask(tasks []Task, owner string) TaskChoice {
	choice := TaskChoice{State: "none", Reason: "이어갈 작업이 없습니다", Candidates: []Task{}}
	mine := []Task{}
	for _, task := range tasks {
		if isTaskClosed(task.Status) || task.Problem != "" {
			continue
		}
		if owner == "" || task.Owner == "" || task.Owner == owner {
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
		blockedCount := 0
		for i := range mine {
			task := mine[i]
			if task.Status != "todo" {
				continue
			}
			if task.Blocked {
				blockedCount++
				continue
			}
			choice.State, choice.Reason, choice.Task = "start", "착수 가능한(프론티어) 작업 중 우선순위가 가장 높습니다", &task
			return choice
		}
		if blockedCount > 0 {
			choice.State = "blocked"
			choice.Reason = "선행 작업이 끝나야 시작할 수 있는 작업만 남아 있습니다"
		}
	}
	return choice
}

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
