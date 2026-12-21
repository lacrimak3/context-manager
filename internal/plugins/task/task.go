package task

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"ctm/internal/core"
	"ctm/internal/store"
)

//go:embed task-guide.md
var guideText string

var (
	validStatuses     = []string{"todo", "doing", "waiting", "review", "done", "deprecated"}
	validPriorities   = []string{"high", "normal", "low"}
	checkItemPattern  = regexp.MustCompile(`^-\s+\[([ xX])\]\s+(.*)$`)
	plainBulletRegexp = regexp.MustCompile(`^-\s+(.*)$`)
	specItemPattern   = regexp.MustCompile(`^- (?:\[[ xX]\] )?\*\*([A-Z]+[0-9]+)\*\*:`)
)

type CheckItem struct {
	Index   int    `json:"index"`
	Checked bool   `json:"checked"`
	Text    string `json:"text"`
}

type DepRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
}

type Sections struct {
	Goal    string `json:"goal,omitempty"`
	Current string `json:"current,omitempty"`
	Next    string `json:"next,omitempty"`
}

type InspectData struct {
	ID         string      `json:"id"`
	Path       string      `json:"path"`
	Title      string      `json:"title"`
	Status     string      `json:"status"`
	Priority   string      `json:"priority"`
	Owner      string      `json:"owner,omitempty"`
	Spec       string      `json:"spec,omitempty"`
	SpecPath   string      `json:"spec_path,omitempty"`
	Covers     []string    `json:"covers,omitempty"`
	DependsOn  []string    `json:"depends_on,omitempty"`
	OpenDeps   []string    `json:"open_deps,omitempty"`
	DepTasks   []DepRef    `json:"dep_tasks,omitempty"`
	Blocked    bool        `json:"blocked,omitempty"`
	Frontier   bool        `json:"frontier,omitempty"`
	CheckDone  int         `json:"check_done"`
	CheckTotal int         `json:"check_total"`
	Checks     []CheckItem `json:"checks,omitempty"`
	Sections   Sections    `json:"sections,omitempty"`
}

type NextChoice struct {
	Reason     string        `json:"reason"`
	Task       *InspectData  `json:"task,omitempty"`
	Candidates []InspectData `json:"candidates,omitempty"`
}

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "task" }

func (p *Plugin) Match(doc *core.Doc) bool {
	return doc != nil && strings.EqualFold(doc.Type, "task")
}

func (p *Plugin) Guide() core.GuideDoc {
	return core.GuideDoc{
		Name:        "task",
		Title:       "작업 분할 및 작성 기준",
		Description: "수직 슬라이스 분할 점검, 목표·완료 조건·다음 행동 작성 밀도와 체크리스트",
		Content:     guideText,
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func contains(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}

func IDOf(doc *core.Doc) string {
	if id := firstNonEmpty(store.MetaText(doc.Meta, "x-id"), store.MetaText(doc.Meta, "id")); id != "" {
		return id
	}
	base := path.Base(doc.Path)
	return strings.TrimSuffix(base, path.Ext(base))
}

func specIDOf(doc *core.Doc) string {
	if id := firstNonEmpty(store.MetaText(doc.Meta, "x-id"), store.MetaText(doc.Meta, "id")); id != "" {
		return id
	}
	base := path.Base(doc.Path)
	if strings.EqualFold(base, "spec.md") {
		dir := path.Base(path.Dir(doc.Path))
		if dir != "" && dir != "." && dir != "/" {
			return dir
		}
	}
	return strings.TrimSuffix(base, path.Ext(base))
}

func specRefOf(doc *core.Doc) string {
	return firstNonEmpty(store.MetaText(doc.Meta, "x-spec"), store.MetaText(doc.Meta, "spec"))
}

func coversOf(doc *core.Doc) []string {
	if cov := store.MetaStrings(doc.Meta, "x-covers"); len(cov) > 0 {
		return cov
	}
	return store.MetaStrings(doc.Meta, "covers")
}

func dependsOf(doc *core.Doc) []string {
	if deps := store.MetaStrings(doc.Meta, "x-depends-on"); len(deps) > 0 {
		return deps
	}
	return store.MetaStrings(doc.Meta, "depends_on")
}

func statusOf(doc *core.Doc) string {
	st := strings.ToLower(strings.TrimSpace(doc.Status))
	if st == "" {
		return "todo"
	}
	if st == "blocked" {
		return "waiting"
	}
	return st
}

func isClosed(status string) bool {
	return status == "done" || status == "deprecated"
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

func ParseChecklist(body string) []CheckItem {
	sec := section(body, "완료 조건")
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
		if m := checkItemPattern.FindStringSubmatch(line); m != nil {
			items = append(items, CheckItem{
				Index:   len(items) + 1,
				Checked: m[1] == "x" || m[1] == "X",
				Text:    strings.TrimSpace(m[2]),
			})
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(line); m != nil {
			items = append(items, CheckItem{
				Index:   len(items) + 1,
				Checked: false,
				Text:    strings.TrimSpace(m[1]),
			})
		}
	}
	return items
}

func parseSpecItemIDs(body string) map[string]bool {
	ids := map[string]bool{}
	fenced := false
	for _, line := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := specItemPattern.FindStringSubmatch(trimmed); m != nil {
			ids[m[1]] = true
		}
	}
	return ids
}

func hasCycle(graph map[string][]string, start string) bool {
	state := map[string]int{}
	var dfs func(string) bool
	dfs = func(node string) bool {
		state[node] = 1
		for _, next := range graph[node] {
			if next == start {
				return true
			}
			if state[next] == 1 {
				continue
			}
			if state[next] == 0 && dfs(next) {
				return true
			}
		}
		state[node] = 2
		return false
	}
	return dfs(start)
}

func spacePeers(doc *core.Doc, all []*core.Doc) (tasksByID map[string]*core.Doc, graph map[string][]string, specsByID map[string]*core.Doc) {
	tasksByID = map[string]*core.Doc{}
	graph = map[string][]string{}
	specsByID = map[string]*core.Doc{}
	for _, other := range all {
		if other.Space != doc.Space {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(other.Type)) {
		case "task":
			tid := IDOf(other)
			tasksByID[tid] = other
			graph[tid] = dependsOf(other)
		case "spec":
			specsByID[specIDOf(other)] = other
		}
	}
	return tasksByID, graph, specsByID
}

func analyze(doc *core.Doc, all []*core.Doc) InspectData {
	tasksByID, _, specsByID := spacePeers(doc, all)
	checks := ParseChecklist(doc.Body)
	doneCount := 0
	for _, c := range checks {
		if c.Checked {
			doneCount++
		}
	}
	specRef := specRefOf(doc)
	specPath := ""
	if specRef != "" {
		if sp := specsByID[specRef]; sp != nil {
			specPath = sp.Path
		}
	}
	deps := dependsOf(doc)
	openDeps := []string{}
	depRefs := []DepRef{}
	for _, depID := range deps {
		if depDoc := tasksByID[depID]; depDoc != nil {
			depStatus := statusOf(depDoc)
			if depStatus != "done" {
				openDeps = append(openDeps, depID)
			}
			depRefs = append(depRefs, DepRef{ID: depID, Title: depDoc.Title, Status: depStatus, Path: depDoc.Path})
		} else {
			openDeps = append(openDeps, depID)
			depRefs = append(depRefs, DepRef{ID: depID, Title: depID, Status: "missing"})
		}
	}
	st := statusOf(doc)
	owner := firstNonEmpty(store.MetaText(doc.Meta, "x-owner"), store.MetaText(doc.Meta, "owner"))
	priority := firstNonEmpty(store.MetaText(doc.Meta, "x-priority"), store.MetaText(doc.Meta, "priority"), "normal")
	blocked := len(openDeps) > 0
	frontier := st == "todo" && !blocked && owner == ""
	return InspectData{
		ID:         IDOf(doc),
		Path:       doc.Path,
		Title:      doc.Title,
		Status:     st,
		Priority:   priority,
		Owner:      owner,
		Spec:       specRef,
		SpecPath:   specPath,
		Covers:     coversOf(doc),
		DependsOn:  deps,
		OpenDeps:   openDeps,
		DepTasks:   depRefs,
		Blocked:    blocked,
		Frontier:   frontier,
		CheckDone:  doneCount,
		CheckTotal: len(checks),
		Checks:     checks,
		Sections: Sections{
			Goal:    section(doc.Body, "목표"),
			Current: section(doc.Body, "현재 상황"),
			Next:    section(doc.Body, "다음 행동"),
		},
	}
}

func formatSummary(data InspectData) string {
	state := data.Status
	if data.Frontier {
		state = "ready"
	} else if data.Blocked && data.Status == "todo" {
		state = "blocked:" + strings.Join(data.OpenDeps, ",")
	}
	parts := []string{"task:" + data.ID, state + "·" + data.Priority}
	if data.CheckTotal > 0 {
		parts = append(parts, fmt.Sprintf("체크 %d/%d", data.CheckDone, data.CheckTotal))
	}
	if data.Spec != "" {
		tag := "spec:" + data.Spec
		if len(data.Covers) > 0 {
			tag += "(" + strings.Join(data.Covers, ",") + ")"
		}
		parts = append(parts, tag)
	}
	if data.Owner != "" {
		parts = append(parts, "@"+data.Owner)
	}
	return strings.Join(parts, " · ")
}

func (p *Plugin) Inspect(doc *core.Doc, all []*core.Doc) *core.InspectResult {
	data := analyze(doc, all)
	return &core.InspectResult{
		Plugin:  p.Name(),
		Summary: formatSummary(data),
		Data:    data,
	}
}

func checkRules(doc *core.Doc, all []*core.Doc, isWrite bool) []core.ValidationIssue {
	data := analyze(doc, all)
	tasksByID, graph, specsByID := spacePeers(doc, all)
	issues := []core.ValidationIssue{}
	add := func(code, severity, msg string) {
		issues = append(issues, core.ValidationIssue{Path: doc.Path, Code: code, Severity: severity, Message: msg})
	}
	refSeverity := "error"
	if isWrite {
		refSeverity = "warning"
	}
	if !contains(validStatuses, data.Status) {
		add("task_invalid_status", "error", "작업 status는 "+strings.Join(validStatuses, ", ")+" 중 하나여야 합니다: "+data.Status)
	}
	for _, other := range all {
		if other.Path != doc.Path && other.Space == doc.Space && strings.EqualFold(other.Type, "task") && IDOf(other) == data.ID {
			add("task_duplicate_doc_id", "error", "같은 워크스페이스에 중복된 작업 ID가 있습니다: "+data.ID+" ("+other.Path+")")
			break
		}
	}
	if !contains(validPriorities, data.Priority) {
		add("task_invalid_priority", "error", "작업 priority는 "+strings.Join(validPriorities, ", ")+" 중 하나여야 합니다: "+data.Priority)
	}
	if data.Status == "done" {
		for _, c := range data.Checks {
			if !c.Checked {
				add("task_unchecked_item", "error", fmt.Sprintf("미체크 완료 조건이 남아 있습니다 (#%d): %s", c.Index, c.Text))
			}
		}
	}
	if len(data.Covers) > 0 && data.Spec == "" {
		add("broken_cover_ref", refSeverity, "x-covers가 지정되었지만 x-spec이 없습니다")
	}
	if data.Spec != "" {
		sp := specsByID[data.Spec]
		if sp == nil {
			add("broken_spec_ref", "error", "존재하지 않는 스펙을 가리킵니다: "+data.Spec)
		} else {
			knownItems := parseSpecItemIDs(sp.Body)
			for _, cov := range data.Covers {
				if !knownItems[cov] {
					add("broken_cover_ref", refSeverity, "스펙 '"+data.Spec+"'에 없는 항목 ID입니다: "+cov)
				}
			}
		}
	}
	for _, dep := range data.DependsOn {
		if dep == data.ID {
			add("broken_dependency", "error", "작업이 자기 자신을 선행 작업으로 가리킵니다: "+dep)
			continue
		}
		depDoc := tasksByID[dep]
		if depDoc == nil {
			add("broken_dependency", refSeverity, "존재하지 않는 선행 작업을 가리킵니다: "+dep)
			continue
		}
		if !isClosed(data.Status) && statusOf(depDoc) == "deprecated" {
			add("deprecated_dependency", "warning", "폐기(deprecated)된 선행 작업을 참조합니다: "+dep)
		}
	}
	if len(data.DependsOn) > 0 && hasCycle(graph, data.ID) {
		add("dependency_cycle", "error", "선행 작업에 순환 의존이 있습니다")
	}
	return issues
}

func (p *Plugin) Validate(doc *core.Doc, all []*core.Doc) []core.ValidationIssue {
	return checkRules(doc, all, false)
}

func (p *Plugin) CheckWrite(prev, next *core.Doc, all []*core.Doc) []core.ValidationIssue {
	if next == nil || !p.Match(next) {
		return nil
	}
	issues := checkRules(next, all, true)
	prevWasTask := prev != nil && p.Match(prev)
	nextSpec := specRefOf(next)
	if !prevWasTask && nextSpec == "" {
		issues = append(issues, core.ValidationIssue{
			Path:     next.Path,
			Code:     "task_missing_spec",
			Severity: "error",
			Message:  "작업은 스펙에 속해야 합니다. x-spec에 스펙 ID를 지정하세요",
		})
	} else if prevWasTask && specRefOf(prev) != "" && nextSpec == "" {
		issues = append(issues, core.ValidationIssue{
			Path:     next.Path,
			Code:     "task_detach_spec",
			Severity: "error",
			Message:  "작업에서 스펙 연결을 해제할 수 없습니다",
		})
	}
	return issues
}

func priorityRank(p string) int {
	switch p {
	case "high":
		return 0
	case "normal":
		return 1
	case "low":
		return 2
	default:
		return 3
	}
}

func Next(all []*core.Doc, space, owner string) NextChoice {
	owner = strings.TrimSpace(owner)
	tasks := []InspectData{}
	for _, doc := range all {
		if doc.Space != space || !strings.EqualFold(doc.Type, "task") {
			continue
		}
		tasks = append(tasks, analyze(doc, all))
	}
	sort.SliceStable(tasks, func(i, j int) bool {
		if priorityRank(tasks[i].Priority) != priorityRank(tasks[j].Priority) {
			return priorityRank(tasks[i].Priority) < priorityRank(tasks[j].Priority)
		}
		return tasks[i].ID < tasks[j].ID
	})
	doing := []InspectData{}
	frontier := []InspectData{}
	blocked := []InspectData{}
	waiting := []InspectData{}
	for _, t := range tasks {
		if isClosed(t.Status) {
			continue
		}
		if owner != "" && t.Owner != "" && t.Owner != owner {
			continue
		}
		switch {
		case t.Status == "doing" || t.Status == "review":
			doing = append(doing, t)
		case t.Frontier || (owner != "" && t.Status == "todo" && !t.Blocked && t.Owner == owner):
			frontier = append(frontier, t)
		case t.Status == "todo" && t.Blocked:
			blocked = append(blocked, t)
		case t.Status == "waiting":
			waiting = append(waiting, t)
		}
	}
	if len(doing) == 1 {
		picked := doing[0]
		return NextChoice{Reason: "진행 중인 작업", Task: &picked}
	}
	if len(doing) > 1 {
		return NextChoice{Reason: fmt.Sprintf("진행 중인 작업이 %d개 있습니다. 이어갈 작업을 선택하세요", len(doing)), Candidates: doing}
	}
	if len(frontier) > 0 {
		picked := frontier[0]
		return NextChoice{Reason: "착수 가능한 프론티어 작업", Task: &picked, Candidates: frontier}
	}
	if len(blocked) > 0 {
		return NextChoice{Reason: "선행 작업 완료 대기 중", Candidates: blocked}
	}
	if len(waiting) > 0 {
		return NextChoice{Reason: "대기 중인 작업", Candidates: waiting}
	}
	return NextChoice{Reason: "진행 가능한 작업 없음"}
}

func toggleChecklist(source string, items []CheckItem, checked bool) (string, error) {
	head, body := store.SplitFrontmatter(source)
	for _, item := range items {
		if item.Index < 1 {
			return "", fmt.Errorf("항목 번호는 1 이상이어야 합니다: %d", item.Index)
		}
	}
	start, end, found := sectionRange(body, "완료 조건")
	if !found {
		return "", fmt.Errorf("완료 조건 절이 없습니다")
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
		if m := checkItemPattern.FindStringSubmatch(line); m != nil {
			entries = append(entries, entry{lineIdx: i, text: strings.TrimSpace(m[2])})
			continue
		}
		if m := plainBulletRegexp.FindStringSubmatch(line); m != nil {
			entries = append(entries, entry{lineIdx: i, text: strings.TrimSpace(m[1])})
		}
	}
	conflicts := []string{}
	for _, item := range items {
		wantText := strings.TrimSpace(item.Text)
		if item.Index > len(entries) {
			if wantText != "" {
				conflicts = append(conflicts, fmt.Sprintf("완료 조건 #%d", item.Index))
				continue
			}
			return "", fmt.Errorf("완료 조건 %d번 항목이 없습니다 (전체 %d개)", item.Index, len(entries))
		}
		if wantText != "" && entries[item.Index-1].text != wantText {
			conflicts = append(conflicts, fmt.Sprintf("완료 조건 #%d", item.Index))
		}
	}
	if len(conflicts) > 0 {
		return "", &store.ConflictError{Conflicts: conflicts}
	}
	mark := "[ ]"
	if checked {
		mark = "[x]"
	}
	for _, item := range items {
		e := entries[item.Index-1]
		lines[e.lineIdx] = "- " + mark + " " + e.text
	}
	nextBody := body[:start] + strings.Join(lines, "\n") + body[end:]
	if strings.TrimSpace(head) == "" {
		return nextBody, nil
	}
	return "---\n" + head + "---\n" + nextBody, nil
}

func (p *Plugin) HandleWeb(h core.Home, req core.WebRequest) (any, error) {
	switch {
	case req.Action == "next" && req.Method == "GET":
		spaceRaw := strings.TrimSpace(req.Query("space"))
		if spaceRaw == "" {
			return nil, fmt.Errorf("space 파라미터를 지정하세요")
		}
		space, err := core.ParseSpace(spaceRaw)
		if err != nil {
			return nil, err
		}
		all, err := h.Load(core.Scope{Spaces: []string{space}})
		if err != nil {
			return nil, err
		}
		choice := Next(all, space, req.Query("owner"))
		resp := map[string]any{"choice": choice}
		if choice.Task != nil {
			if doc, err := h.Read(choice.Task.Path, space); err == nil {
				resp["base"] = doc.Base
				resp["content"] = doc.Source
			}
		}
		return resp, nil

	case req.Action == "check" && req.Method == "POST":
		var body struct {
			Path    string      `json:"path"`
			Items   []CheckItem `json:"items"`
			Checked *bool       `json:"checked"`
			By      string      `json:"by"`
			Base    string      `json:"base"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil {
			return nil, fmt.Errorf("요청 형식을 확인하세요")
		}
		if len(body.Items) == 0 {
			return nil, fmt.Errorf("체크할 항목을 지정하세요")
		}
		checked := true
		if body.Checked != nil {
			checked = *body.Checked
		}
		by := strings.TrimSpace(body.By)
		if by == "" {
			by = "human"
		}
		saved, err := h.TransformRawDoc(body.Path, body.Base, by, func(doc *core.Doc) (string, error) {
			if !p.Match(doc) {
				return "", fmt.Errorf("작업 문서가 아닙니다: %s", doc.Path)
			}
			return toggleChecklist(doc.Source, body.Items, checked)
		})
		if err != nil {
			return nil, err
		}
		checks := ParseChecklist(saved.Body)
		doneCount := 0
		for _, c := range checks {
			if c.Checked {
				doneCount++
			}
		}
		return map[string]any{
			"path":        saved.Path,
			"base":        saved.Base,
			"check_done":  doneCount,
			"check_total": len(checks),
			"checks":      checks,
			"warnings":    saved.Warnings,
		}, nil
	}
	return nil, core.ErrNotFound
}
