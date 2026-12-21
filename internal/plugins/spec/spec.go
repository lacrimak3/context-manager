package spec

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

//go:embed spec-guide.md
var guideText string

var (
	validStatuses        = []string{"draft", "active", "done", "deprecated"}
	checkItemPattern     = regexp.MustCompile(`^- \[([ xX])\] \*\*([A-Z]+[0-9]+)\*\*:\s*(.*)$`)
	plainItemPattern     = regexp.MustCompile(`^- \*\*([A-Z]+[0-9]+)\*\*:\s*(.*)$`)
	topCheckBulletRegexp = regexp.MustCompile(`^-\s+\[([ xX])\]\s+`)
)

type Item struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Checked *bool  `json:"checked,omitempty"`
}

type TaskSummary struct {
	ID         string   `json:"id"`
	Path       string   `json:"path"`
	Title      string   `json:"title"`
	Status     string   `json:"status"`
	Priority   string   `json:"priority,omitempty"`
	Owner      string   `json:"owner,omitempty"`
	Spec       string   `json:"spec,omitempty"`
	Covers     []string `json:"covers,omitempty"`
	CheckDone  int      `json:"check_done"`
	CheckTotal int      `json:"check_total"`
}

type InspectData struct {
	ID            string              `json:"id"`
	Status        string              `json:"status"`
	Items         []Item              `json:"items,omitempty"`
	OpenQuestions []Item              `json:"open_questions,omitempty"`
	Decisions     []Item              `json:"decisions,omitempty"`
	DuplicateIDs  []string            `json:"duplicate_ids,omitempty"`
	TasksTotal    int                 `json:"tasks_total"`
	TasksDone     int                 `json:"tasks_done"`
	TasksOpen     int                 `json:"tasks_open"`
	Tasks         []TaskSummary       `json:"tasks,omitempty"`
	Coverage      map[string][]string `json:"coverage,omitempty"`
	Uncovered     []string            `json:"uncovered,omitempty"`
}

type Plugin struct{}

func New() *Plugin { return &Plugin{} }

func (p *Plugin) Name() string { return "spec" }

func (p *Plugin) Match(doc *core.Doc) bool {
	return doc != nil && strings.EqualFold(doc.Type, "spec")
}

func (p *Plugin) Guide() core.GuideDoc {
	return core.GuideDoc{
		Name:        "spec",
		Title:       "스펙 작성 기준",
		Description: "스펙 문서의 요구사항·설계 결정·검증 기준 작성 밀도와 체크리스트",
		Content:     guideText,
	}
}

func IDOf(doc *core.Doc) string {
	if doc == nil {
		return ""
	}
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

func taskIDOf(doc *core.Doc) string {
	if id := firstNonEmpty(store.MetaText(doc.Meta, "x-id"), store.MetaText(doc.Meta, "id")); id != "" {
		return id
	}
	base := path.Base(doc.Path)
	return strings.TrimSuffix(base, path.Ext(base))
}

func taskSpecOf(doc *core.Doc) string {
	return firstNonEmpty(store.MetaText(doc.Meta, "x-spec"), store.MetaText(doc.Meta, "spec"))
}

func taskStatusOf(doc *core.Doc) string {
	st := strings.ToLower(strings.TrimSpace(doc.Status))
	if st == "" {
		return "todo"
	}
	if st == "blocked" {
		return "waiting"
	}
	return st
}

func taskCoversOf(doc *core.Doc) []string {
	if cov := store.MetaStrings(doc.Meta, "x-covers"); len(cov) > 0 {
		return cov
	}
	return store.MetaStrings(doc.Meta, "covers")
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

func appendUnique(items []string, target string) []string {
	if contains(items, target) {
		return items
	}
	return append(items, target)
}

func itemKind(id string) string {
	return strings.TrimRight(id, "0123456789")
}

func ParseItems(body string) ([]Item, []string) {
	items := []Item{}
	seen := map[string]bool{}
	dups := []string{}
	fenced := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if m := checkItemPattern.FindStringSubmatch(trimmed); m != nil {
			checked := m[1] == "x" || m[1] == "X"
			id := m[2]
			if seen[id] {
				dups = appendUnique(dups, id)
			}
			seen[id] = true
			items = append(items, Item{ID: id, Kind: itemKind(id), Text: strings.TrimSpace(m[3]), Checked: &checked})
			continue
		}
		if m := plainItemPattern.FindStringSubmatch(trimmed); m != nil {
			id := m[1]
			if seen[id] {
				dups = appendUnique(dups, id)
			}
			seen[id] = true
			items = append(items, Item{ID: id, Kind: itemKind(id), Text: strings.TrimSpace(m[2])})
		}
	}
	return items, dups
}

func countChecklist(body string) (done, total int) {
	inSection := false
	fenced := false
	for _, rawLine := range strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimSpace(rawLine)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if strings.HasPrefix(rawLine, "# ") || strings.HasPrefix(rawLine, "## ") {
			inSection = strings.HasPrefix(rawLine, "## ") && strings.TrimSpace(rawLine[3:]) == "완료 조건"
			continue
		}
		if !inSection {
			continue
		}
		if m := topCheckBulletRegexp.FindStringSubmatch(rawLine); m != nil {
			total++
			if m[1] == "x" || m[1] == "X" {
				done++
			}
		} else if strings.HasPrefix(rawLine, "- ") {
			total++
		}
	}
	return done, total
}

func analyze(doc *core.Doc, all []*core.Doc) InspectData {
	id := IDOf(doc)
	status := strings.ToLower(strings.TrimSpace(doc.Status))
	if status == "" {
		status = "draft"
	}
	items, dups := ParseItems(doc.Body)
	openQ := []Item{}
	decisions := []Item{}
	for _, item := range items {
		if item.Kind == "Q" && (item.Checked == nil || !*item.Checked) {
			openQ = append(openQ, item)
		}
		if item.Kind == "D" {
			decisions = append(decisions, item)
		}
	}
	data := InspectData{
		ID:            id,
		Status:        status,
		Items:         items,
		OpenQuestions: openQ,
		Decisions:     decisions,
		DuplicateIDs:  dups,
		Coverage:      map[string][]string{},
	}
	tasks := []TaskSummary{}
	for _, other := range all {
		if other.Space != doc.Space || !strings.EqualFold(other.Type, "task") {
			continue
		}
		if taskSpecOf(other) != id {
			continue
		}
		done, total := countChecklist(other.Body)
		ts := TaskSummary{
			ID:         taskIDOf(other),
			Path:       other.Path,
			Title:      other.Title,
			Status:     taskStatusOf(other),
			Priority:   firstNonEmpty(store.MetaText(other.Meta, "x-priority"), store.MetaText(other.Meta, "priority"), "normal"),
			Owner:      firstNonEmpty(store.MetaText(other.Meta, "x-owner"), store.MetaText(other.Meta, "owner")),
			Spec:       id,
			Covers:     taskCoversOf(other),
			CheckDone:  done,
			CheckTotal: total,
		}
		if ts.Status == "" {
			ts.Status = "todo"
		}
		tasks = append(tasks, ts)
		if ts.Status == "deprecated" {
			continue
		}
		data.TasksTotal++
		if ts.Status == "done" {
			data.TasksDone++
		} else {
			data.TasksOpen++
		}
		for _, cov := range ts.Covers {
			data.Coverage[cov] = appendUnique(data.Coverage[cov], ts.ID)
		}
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	data.Tasks = tasks
	for _, item := range items {
		if (item.Kind == "R" || item.Kind == "US") && len(data.Coverage[item.ID]) == 0 {
			data.Uncovered = append(data.Uncovered, item.ID)
		}
	}
	return data
}

func formatSummary(data InspectData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "spec:%s · %s", data.ID, data.Status)
	if data.TasksTotal > 0 {
		fmt.Fprintf(&b, " · 작업 %d/%d", data.TasksDone, data.TasksTotal)
	}
	if len(data.OpenQuestions) > 0 {
		fmt.Fprintf(&b, " · 미정 %d", len(data.OpenQuestions))
	}
	reqs := []Item{}
	for _, item := range data.Items {
		if item.Kind == "R" || item.Kind == "US" {
			reqs = append(reqs, item)
		}
	}
	if len(reqs) > 0 {
		b.WriteString("\n요구사항 커버리지:")
		for _, item := range reqs {
			covered := data.Coverage[item.ID]
			if len(covered) == 0 {
				fmt.Fprintf(&b, "\n- %s: 미배정", item.ID)
			} else {
				fmt.Fprintf(&b, "\n- %s: %s", item.ID, strings.Join(covered, ", "))
			}
		}
	}
	if len(data.Tasks) > 0 {
		fmt.Fprintf(&b, "\n연결된 작업 (%d/%d 완료):", data.TasksDone, data.TasksTotal)
		for _, t := range data.Tasks {
			fmt.Fprintf(&b, "\n- %s [%s] %s", t.ID, t.Status, t.Title)
		}
	}
	return b.String()
}

func (p *Plugin) Inspect(doc *core.Doc, all []*core.Doc) *core.InspectResult {
	data := analyze(doc, all)
	return &core.InspectResult{
		Plugin:  p.Name(),
		Summary: formatSummary(data),
		Data:    data,
	}
}

func checkRules(doc *core.Doc, all []*core.Doc) []core.ValidationIssue {
	data := analyze(doc, all)
	issues := []core.ValidationIssue{}
	add := func(code, severity, msg string) {
		issues = append(issues, core.ValidationIssue{Path: doc.Path, Code: code, Severity: severity, Message: msg})
	}
	if !contains(validStatuses, data.Status) {
		add("spec_invalid_status", "error", "스펙 status는 "+strings.Join(validStatuses, ", ")+" 중 하나여야 합니다: "+data.Status)
	}
	if len(data.DuplicateIDs) > 0 {
		add("spec_duplicate_id", "error", "중복된 스펙 항목 ID가 있습니다: "+strings.Join(data.DuplicateIDs, ", "))
	}
	for _, other := range all {
		if other.Path != doc.Path && other.Space == doc.Space && strings.EqualFold(other.Type, "spec") && IDOf(other) == data.ID {
			add("spec_duplicate_doc_id", "error", "같은 워크스페이스에 중복된 스펙 ID가 있습니다: "+data.ID+" ("+other.Path+")")
			break
		}
	}
	if data.Status == "done" {
		for _, q := range data.OpenQuestions {
			add("spec_open_question", "error", fmt.Sprintf("미해결 미정 사항이 남아 있습니다 (%s): %s", q.ID, q.Text))
		}
		for _, t := range data.Tasks {
			if t.Status != "done" && t.Status != "deprecated" {
				add("spec_open_task", "error", fmt.Sprintf("미완료 연결 작업이 남아 있습니다 (%s [%s]): %s", t.ID, t.Status, t.Title))
			}
		}
	}
	return issues
}

func (p *Plugin) Validate(doc *core.Doc, all []*core.Doc) []core.ValidationIssue {
	return checkRules(doc, all)
}

func (p *Plugin) CheckWrite(_, next *core.Doc, all []*core.Doc) []core.ValidationIssue {
	if next == nil || !p.Match(next) {
		return nil
	}
	return checkRules(next, all)
}

func (p *Plugin) HandleWeb(h core.Home, req core.WebRequest) (any, error) {
	switch {
	case req.Action == "board" && req.Method == "GET":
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
		specGroups := []map[string]any{}
		specIDs := map[string]bool{}
		for _, doc := range all {
			if doc.Space != space || !p.Match(doc) {
				continue
			}
			data := analyze(doc, all)
			specIDs[data.ID] = true
			specGroups = append(specGroups, map[string]any{
				"id":          data.ID,
				"path":        doc.Path,
				"title":       doc.Title,
				"description": doc.Description,
				"status":      data.Status,
				"trust":       doc.Trust,
				"demoted":     doc.Demoted,
				"stale":       doc.Stale,
				"inspect":     data,
				"tasks":       data.Tasks,
			})
		}
		order := map[string]int{"active": 0, "draft": 1, "done": 2, "deprecated": 3}
		sort.SliceStable(specGroups, func(i, j int) bool {
			si, sj := specGroups[i]["status"].(string), specGroups[j]["status"].(string)
			if order[si] != order[sj] {
				return order[si] < order[sj]
			}
			return specGroups[i]["id"].(string) < specGroups[j]["id"].(string)
		})
		orphans := []TaskSummary{}
		for _, doc := range all {
			if doc.Space != space || !strings.EqualFold(doc.Type, "task") {
				continue
			}
			sp := taskSpecOf(doc)
			if sp != "" && specIDs[sp] {
				continue
			}
			done, total := countChecklist(doc.Body)
			orphans = append(orphans, TaskSummary{
				ID:         taskIDOf(doc),
				Path:       doc.Path,
				Title:      doc.Title,
				Status:     taskStatusOf(doc),
				Priority:   firstNonEmpty(store.MetaText(doc.Meta, "x-priority"), store.MetaText(doc.Meta, "priority"), "normal"),
				Owner:      firstNonEmpty(store.MetaText(doc.Meta, "x-owner"), store.MetaText(doc.Meta, "owner")),
				Spec:       sp,
				Covers:     taskCoversOf(doc),
				CheckDone:  done,
				CheckTotal: total,
			})
		}
		sort.Slice(orphans, func(i, j int) bool { return orphans[i].ID < orphans[j].ID })
		return map[string]any{
			"id":           core.SpaceName(space),
			"specs":        specGroups,
			"orphan_tasks": orphans,
		}, nil

	case req.Action == "resolve" && req.Method == "POST":
		var body struct {
			Path   string `json:"path"`
			QID    string `json:"qid"`
			Answer string `json:"answer"`
			By     string `json:"by"`
			Base   string `json:"base"`
		}
		if err := json.Unmarshal(req.Body, &body); err != nil {
			return nil, fmt.Errorf("요청 형식을 확인하세요")
		}
		qid := strings.TrimSpace(body.QID)
		if qid == "" || itemKind(strings.ToUpper(qid)) != "Q" {
			return nil, fmt.Errorf("해결할 미정 사항 ID를 지정하세요 (예: Q1): %s", qid)
		}
		by := strings.TrimSpace(body.By)
		if by == "" {
			by = "human"
		}
		saved, err := h.TransformRawDoc(body.Path, body.Base, by, func(doc *core.Doc) (string, error) {
			if !p.Match(doc) {
				return "", fmt.Errorf("스펙 문서가 아닙니다: %s", doc.Path)
			}
			return resolveQuestion(doc.Source, qid, body.Answer)
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{"path": saved.Path, "base": saved.Base, "warnings": saved.Warnings}, nil
	}
	return nil, core.ErrNotFound
}

func resolveQuestion(source, qid, answer string) (string, error) {
	head, body := store.SplitFrontmatter(source)
	lines := strings.Split(strings.ReplaceAll(body, "\r\n", "\n"), "\n")
	found := false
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
		if m := checkItemPattern.FindStringSubmatch(trimmed); m != nil && strings.EqualFold(m[2], qid) {
			if m[1] == "x" || m[1] == "X" {
				return "", fmt.Errorf("이미 해소된 미정 사항입니다: %s", m[2])
			}
			text := strings.TrimSpace(m[3])
			if ans := strings.TrimSpace(strings.ReplaceAll(answer, "\r\n", "\n")); ans != "" {
				text += " → " + strings.ReplaceAll(ans, "\n", "\n  ")
			}
			lines[i] = "- [x] **" + m[2] + "**: " + text
			found = true
			break
		}
		if m := plainItemPattern.FindStringSubmatch(trimmed); m != nil && strings.EqualFold(m[1], qid) {
			text := strings.TrimSpace(m[2])
			if ans := strings.TrimSpace(strings.ReplaceAll(answer, "\r\n", "\n")); ans != "" {
				text += " → " + strings.ReplaceAll(ans, "\n", "\n  ")
			}
			lines[i] = "- [x] **" + m[1] + "**: " + text
			found = true
			break
		}
	}
	if !found {
		return "", fmt.Errorf("미정 사항을 찾을 수 없습니다: %s", qid)
	}
	if strings.TrimSpace(head) == "" {
		return strings.Join(lines, "\n"), nil
	}
	return "---\n" + head + "---\n" + strings.Join(lines, "\n"), nil
}
