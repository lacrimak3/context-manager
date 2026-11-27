package ctm

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

var (
	taskStatuses      = []string{"todo", "doing", "waiting", "review", "done"}
	taskPriorities    = []string{"high", "normal", "low"}
	checkItemPattern  = regexp.MustCompile(`^-\s+\[([ xX])\]\s+(.*)$`)
	plainBulletRegexp = regexp.MustCompile(`^-\s+(.*)$`)
)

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
	Absolute    string      `json:"absolute_path"`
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
	ID          *string
	Title       *string
	Description *string
	Status      *string
	Priority    *string
	Owner       *string
	Spec        *string
	By          *string
	Covers      *[]string
	DependsOn   *[]string
	Goal        *string
	Current     *string
	Next        *string
	DoneWhen    *[]string
}

type TaskDoneResult struct {
	Task      Task     `json:"task"`
	Removed   bool     `json:"removed"`
	Cleaned   []string `json:"cleaned,omitempty"`
	SpecReady bool     `json:"spec_ready,omitempty"`
}

func (in TaskInput) empty() bool {
	return in.Title == nil && in.Description == nil && in.Status == nil && in.Priority == nil &&
		in.Owner == nil && in.Spec == nil && in.Covers == nil && in.DependsOn == nil &&
		in.Goal == nil && in.Current == nil && in.Next == nil && in.DoneWhen == nil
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
	if in.Status != nil {
		if *in.Status == "done" {
			return errf("끝난 작업은 ctm task done으로 완료하세요")
		}
		if !contains(taskStatuses, *in.Status) {
			return errf("status는 todo, doing, waiting, review 중 하나여야 합니다. 끝난 작업은 ctm task done으로 완료합니다")
		}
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
	if in.Spec != nil {
		*in.Spec = strings.TrimSpace(*in.Spec)
		if *in.Spec != "" {
			if err := ValidateSpecID(*in.Spec); err != nil {
				return err
			}
		}
	}
	if in.By != nil && strings.TrimSpace(*in.By) != "" && !validActor(*in.By) {
		return errf("--by는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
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

func checklistText(items []string) string {
	lines := make([]string, 0, len(items))
	for _, raw := range items {
		item := strings.TrimSpace(raw)
		item = strings.TrimPrefix(item, "- ")
		item = strings.TrimSpace(item)
		prefix := "- [ ] "
		switch {
		case strings.HasPrefix(item, "[x] ") || strings.HasPrefix(item, "[X] "):
			prefix = "- [x] "
			item = strings.TrimSpace(item[4:])
		case strings.HasPrefix(item, "[ ] "):
			item = strings.TrimSpace(item[4:])
		}
		lines = append(lines, prefix+strings.ReplaceAll(item, "\n", "\n  "))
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

func toggleChecklist(body string, indices []int, checked bool) (string, error) {
	start, end, found := sectionRange(body, sectionDone)
	if !found {
		return "", errf("완료 조건 절이 없습니다")
	}
	want := map[int]bool{}
	for _, idx := range indices {
		if idx < 1 {
			return "", errf("항목 번호는 1 이상이어야 합니다: %d", idx)
		}
		want[idx] = true
	}
	sec := strings.ReplaceAll(body[start:end], "\r\n", "\n")
	lines := strings.Split(sec, "\n")
	count := 0
	fenced := false
	mark := "[ ]"
	if checked {
		mark = "[x]"
	}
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
			count++
			if want[count] {
				lines[i] = "- " + mark + " " + strings.TrimSpace(m[2])
			}
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(trimmed); m != nil {
			count++
			if want[count] {
				lines[i] = "- " + mark + " " + strings.TrimSpace(m[1])
			}
		}
	}
	for idx := range want {
		if idx > count {
			return "", errf("완료 조건 %d번 항목이 없습니다 (전체 %d개)", idx, count)
		}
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
	by := "agent:ctm"
	if in.By != nil && strings.TrimSpace(*in.By) != "" {
		by = strings.TrimSpace(*in.By)
	}
	updated, err := updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "type", stringNode("task"))
		if in.Title != nil {
			setMappingNode(mapping, "title", stringNode(*in.Title))
		}
		if in.Description != nil {
			if desc := strings.TrimSpace(*in.Description); desc != "" {
				setMappingNode(mapping, "description", stringNode(desc))
			} else {
				removeMappingKey(mapping, "description")
			}
		}
		if in.Status != nil {
			setMappingNode(mapping, "status", stringNode(*in.Status))
		}
		if in.Priority != nil {
			setMappingNode(mapping, "x-priority", stringNode(*in.Priority))
			removeMappingKey(mapping, "priority")
		}
		if in.Owner != nil {
			if *in.Owner != "" {
				setMappingNode(mapping, "x-owner", stringNode(*in.Owner))
			} else {
				removeMappingKey(mapping, "x-owner")
			}
			removeMappingKey(mapping, "owner")
		}
		if in.Spec != nil {
			if *in.Spec != "" {
				setMappingNode(mapping, "x-spec", stringNode(*in.Spec))
			} else {
				removeMappingKey(mapping, "x-spec")
			}
			removeMappingKey(mapping, "spec")
		}
		if in.Covers != nil {
			cleaned := cleanIDs(*in.Covers)
			if len(cleaned) > 0 {
				setMappingNode(mapping, "x-covers", stringsNode(cleaned))
			} else {
				removeMappingKey(mapping, "x-covers")
			}
		}
		if in.DependsOn != nil {
			cleaned := cleanIDs(*in.DependsOn)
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
		body = setSection(body, sectionDone, checklistText(*in.DoneWhen))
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
	priority := firstNonEmpty(metaText(doc.Meta, "x-priority"), metaText(doc.Meta, "priority"), "normal")
	owner := firstNonEmpty(metaText(doc.Meta, "x-owner"), metaText(doc.Meta, "owner"))
	spec := firstNonEmpty(metaText(doc.Meta, "x-spec"), metaText(doc.Meta, "spec"))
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
		Absolute:    doc.Absolute,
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
		if !includeDone && task.Status == "done" {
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
		default:
			return 5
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
	return Task{}, errf("작업을 찾을 수 없습니다: %s", target)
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

func (h Home) validateTaskRelations(space, selfID, specID string, covers, dependsOn []string) error {
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return err
	}
	if len(covers) > 0 && specID == "" {
		return errf("--covers는 --spec과 함께 지정하세요")
	}
	if specID != "" {
		var matched *Spec
		for _, spec := range specsIn(view, space, true) {
			if spec.ID == specID {
				copySpec := spec
				matched = &copySpec
				break
			}
		}
		if matched == nil {
			return errf("스펙을 찾을 수 없습니다: %s", specID)
		}
		known := map[string]bool{}
		for _, item := range matched.Items {
			known[item.ID] = true
		}
		for _, cov := range covers {
			if !known[cov] {
				return errf("스펙 '%s'에 없는 항목 ID입니다: %s", specID, cov)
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
				return errf("작업이 자기 자신을 선행 작업으로 지정할 수 없습니다: %s", dep)
			}
			if !existing[dep] {
				return errf("선행 작업을 찾을 수 없습니다: %s", dep)
			}
		}
		graph[selfID] = dependsOn
		if hasDependencyCycle(graph, selfID) {
			return errf("선행 작업에 순환 의존이 발생합니다")
		}
	}
	return nil
}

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
	if space == "" {
		return Task{}, errf("작업은 워크스페이스에 만듭니다. --scope에 워크스페이스를 지정하세요")
	}
	if err := h.ensureSpace(space); err != nil {
		return Task{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Task{}, err
	}
	defer unlock()
	id := ""
	if in.ID != nil && strings.TrimSpace(*in.ID) != "" {
		id = strings.TrimSpace(*in.ID)
		if err := ValidateTaskID(id); err != nil {
			return Task{}, err
		}
		if _, err := os.Stat(h.path(taskSpaceRoot(space) + "/" + id + ".md")); err == nil {
			return Task{}, errf("이미 존재하는 작업 ID입니다: %s", id)
		}
	} else {
		base := slugifyTaskID(title)
		id = base
		for n := 2; ; n++ {
			if _, err := os.Stat(h.path(taskSpaceRoot(space) + "/" + id + ".md")); os.IsNotExist(err) {
				break
			}
			id = fmt.Sprintf("%s-%d", base, n)
		}
	}
	specID := ""
	if in.Spec != nil {
		specID = *in.Spec
	}
	var covers, deps []string
	if in.Covers != nil {
		covers = cleanIDs(*in.Covers)
	}
	if in.DependsOn != nil {
		deps = cleanIDs(*in.DependsOn)
	}
	if err := h.validateTaskRelations(space, id, specID, covers, deps); err != nil {
		return Task{}, err
	}
	rel := taskSpaceRoot(space) + "/" + id + ".md"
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
	specID := task.Spec
	if in.Spec != nil {
		specID = *in.Spec
	}
	covers := task.Covers
	if in.Covers != nil {
		covers = cleanIDs(*in.Covers)
	}
	deps := task.DependsOn
	if in.DependsOn != nil {
		deps = cleanIDs(*in.DependsOn)
	}
	if err := h.validateTaskRelations(space, task.ID, specID, covers, deps); err != nil {
		return Task{}, err
	}
	raw, err := os.ReadFile(h.path(task.Path))
	if err != nil {
		return task, err
	}
	source, err := applyTask(string(raw), in, time.Now().UTC())
	if err != nil {
		return task, err
	}
	if err := writeFile(h.path(task.Path), source); err != nil {
		return task, err
	}
	commitPaths := []string{task.Path}
	removedSelf := false
	if in.DependsOn != nil || in.Spec != nil {
		cleaned, err := h.gcDoneTasksUnlocked(space)
		if err != nil {
			return task, err
		}
		removedSelf = contains(cleaned, task.Path)
		for _, p := range cleaned {
			commitPaths = appendUnique(commitPaths, p)
		}
	}
	if err := h.commit("작업 갱신: "+task.Title, commitPaths...); err != nil {
		return task, err
	}
	if removedSelf {
		task.Status = "done"
		return task, nil
	}
	return h.findTask(space, task.ID)
}

func (h Home) TaskCheck(space, target string, indices []int, checked bool, by string) (Task, error) {
	if len(indices) == 0 {
		return Task{}, errf("체크할 항목 번호를 하나 이상 지정하세요")
	}
	if strings.TrimSpace(by) != "" && !validActor(by) {
		return Task{}, errf("--by는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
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
	head, body := splitFrontmatter(string(raw))
	nextBody, err := toggleChecklist(body, indices, checked)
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
	return h.findTask(space, task.ID)
}

func (h Home) gcDoneTasksUnlocked(space string) ([]string, error) {
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	activeSpecs := map[string]bool{}
	for _, spec := range specsIn(view, space, false) {
		activeSpecs[spec.ID] = true
	}
	all := tasksIn(view, space, "", true)
	openDepRefs := map[string]bool{}
	for _, task := range all {
		if task.Status != "done" {
			for _, dep := range task.DependsOn {
				openDepRefs[dep] = true
			}
		}
	}
	removed := []string{}
	for _, task := range all {
		if task.Status != "done" {
			continue
		}
		keepBySpec := task.Spec != "" && activeSpecs[task.Spec]
		keepByDep := openDepRefs[task.ID]
		if !keepBySpec && !keepByDep {
			if err := os.Remove(h.path(task.Path)); err != nil && !os.IsNotExist(err) {
				return removed, err
			}
			removed = append(removed, task.Path)
		}
	}
	sort.Strings(removed)
	return removed, nil
}

func (h Home) TaskDone(space, target, summary, by string) (TaskDoneResult, error) {
	if strings.TrimSpace(by) != "" && !validActor(by) {
		return TaskDoneResult{}, errf("--by는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return TaskDoneResult{}, err
	}
	defer unlock()
	task, err := h.findTask(space, target)
	if err != nil {
		return TaskDoneResult{}, err
	}
	if task.Status == "done" {
		return TaskDoneResult{}, errf("이미 완료된 작업입니다: %s", task.ID)
	}
	unchecked := []string{}
	for _, item := range task.Checks {
		if !item.Checked {
			unchecked = append(unchecked, "- [ ] "+item.Text)
		}
	}
	if len(unchecked) > 0 {
		return TaskDoneResult{}, errf("완료 조건에 미완료 항목이 남아 있어 완료할 수 없습니다. 확인 후 ctm task check로 체크하세요:\n%s", strings.Join(unchecked, "\n"))
	}
	raw, err := os.ReadFile(h.path(task.Path))
	if err != nil {
		return TaskDoneResult{}, err
	}
	actor := strings.TrimSpace(by)
	if actor == "" {
		actor = "agent:ctm"
	}
	source, err := updateFrontmatter(string(raw), func(mapping *yaml.Node) error {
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
	cleaned, err := h.gcDoneTasksUnlocked(space)
	if err != nil {
		return TaskDoneResult{}, err
	}
	commitPaths := appendUnique(append([]string{}, cleaned...), task.Path)
	msg := "작업 완료: " + task.Title
	if s := strings.TrimSpace(summary); s != "" {
		msg += "\n\n" + s
	}
	if err := h.commit(msg, commitPaths...); err != nil {
		return TaskDoneResult{}, err
	}
	removedSelf := contains(cleaned, task.Path)
	specReady := false
	if task.Spec != "" {
		if view, err := h.Load(Scope{Spaces: []string{space}}); err == nil {
			specTasks := tasksIn(view, space, task.Spec, true)
			if len(specTasks) > 0 {
				allDone := true
				for _, t := range specTasks {
					if t.Status != "done" {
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
		Removed:   removedSelf,
		Cleaned:   cleaned,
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
		if task.Status == "done" || task.Problem != "" {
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
