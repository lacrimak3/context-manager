package core

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

var (
	specStatuses         = []string{"draft", "active", "done", "deprecated"}
	specCheckItemPattern = regexp.MustCompile(`^- \[([ xX])\] \*\*([A-Z]+[0-9]+)\*\*:\s*(.*)$`)
	specPlainItemPattern = regexp.MustCompile(`^- \*\*([A-Z]+[0-9]+)\*\*:\s*(.*)$`)
	specRawIDPattern     = regexp.MustCompile(`^([A-Z]+[0-9]+):\s*(.*)$`)
)

const (
	sectionIntent       = "의도"
	sectionRequirements = "요구사항"
	sectionDecisions    = "설계 결정"
	sectionQuestions    = "미정 사항"
	sectionVerification = "검증 기준"
)

type SpecItem struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Checked *bool  `json:"checked,omitempty"`
}

type Spec struct {
	ID            string              `json:"id"`
	Path          string              `json:"path"`
	Title         string              `json:"title"`
	Description   string              `json:"description,omitempty"`
	Status        string              `json:"status"`
	Trust         string              `json:"trust,omitempty"`
	Demoted       bool                `json:"demoted,omitempty"`
	Stale         bool                `json:"stale,omitempty"`
	Sources       []SourceRef         `json:"sources,omitempty"`
	Generated     *ActorTime          `json:"generated,omitempty"`
	Verified      []ActorTime         `json:"verified,omitempty"`
	Items         []SpecItem          `json:"items,omitempty"`
	OpenQuestions []SpecItem          `json:"open_questions,omitempty"`
	Decisions     []SpecItem          `json:"decisions,omitempty"`
	TasksTotal    int                 `json:"tasks_total"`
	TasksDone     int                 `json:"tasks_done"`
	TasksOpen     int                 `json:"tasks_open"`
	Coverage      map[string][]string `json:"coverage,omitempty"`
	Uncovered     []string            `json:"uncovered,omitempty"`
	Files         []string            `json:"files,omitempty"`
	Problem       string              `json:"problem,omitempty"`
}

type SpecInput struct {
	Title        Optional[string]      `json:"title"`
	Description  Optional[string]      `json:"description"`
	Status       Optional[string]      `json:"status"`
	Intent       Optional[string]      `json:"intent"`
	Verification Optional[string]      `json:"verification"`
	Requirements Optional[[]string]    `json:"requirements"`
	Decisions    Optional[[]string]    `json:"decisions"`
	Questions    Optional[[]string]    `json:"questions"`
	Sources      Optional[[]SourceRef] `json:"sources"`
	Body         Optional[string]      `json:"body"`
	By           string                `json:"by"`
	Verify       bool                  `json:"verify"`
	Base         string                `json:"base"`
}

type SpecDoneResult struct {
	Spec         Spec       `json:"spec"`
	Decisions    []SpecItem `json:"decisions"`
	CleanedTasks []string   `json:"cleaned_tasks"`
}

func (in SpecInput) hasContent() bool {
	return in.Title.Set || in.Description.Set || in.Intent.Set ||
		in.Verification.Set || in.Requirements.Set || in.Decisions.Set ||
		in.Questions.Set || in.Sources.Set || in.Body.Set
}

func (in SpecInput) empty() bool {
	return !in.Status.Set && !in.hasContent() && !in.Verify
}

func (in *SpecInput) validate() error {
	if in.Title.Set {
		in.Title.Value = strings.TrimSpace(in.Title.Value)
		if err := validateSpecTitle(in.Title.Value); err != nil {
			return err
		}
	}
	if in.Status.Set {
		in.Status.Value = strings.TrimSpace(in.Status.Value)
		if in.Status.Value == "done" {
			return errf("스펙 완료는 완료 경로를 통해 처리하세요")
		}
		if !contains(specStatuses, in.Status.Value) {
			return errf("status는 draft, active, deprecated 중 하나여야 합니다")
		}
	}
	if by := strings.TrimSpace(in.By); by != "" && !validActor(by) {
		return errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	for _, list := range []Optional[[]string]{in.Requirements, in.Decisions, in.Questions} {
		if list.Set {
			for _, item := range list.Value {
				if strings.TrimSpace(item) == "" {
					return errf("빈 항목을 넣을 수 없습니다")
				}
			}
		}
	}
	return nil
}

func validateSpecTitle(title string) error {
	if strings.TrimSpace(title) == "" || utf8.RuneCountInString(title) > 200 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return errf("스펙 제목은 줄바꿈 없이 1자부터 200자까지 작성하세요")
	}
	return nil
}

func isCanonicalSpec(rel string) bool {
	parts := strings.Split(rel, "/")
	return len(parts) == 4 && parts[0] == specsRoot && parts[3] == "spec.md"
}

func specSlugOf(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) >= 4 && parts[0] == specsRoot {
		return parts[2]
	}
	return ""
}

func specItemKind(id string) string {
	return strings.TrimRight(id, "0123456789")
}

func parseSpecItems(body string) ([]SpecItem, []string) {
	items := []SpecItem{}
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
		if m := specCheckItemPattern.FindStringSubmatch(trimmed); m != nil {
			checked := m[1] == "x" || m[1] == "X"
			id := m[2]
			if seen[id] {
				dups = appendUnique(dups, id)
			}
			seen[id] = true
			items = append(items, SpecItem{ID: id, Kind: specItemKind(id), Text: strings.TrimSpace(m[3]), Checked: &checked})
			continue
		}
		if m := specPlainItemPattern.FindStringSubmatch(trimmed); m != nil {
			id := m[1]
			if seen[id] {
				dups = appendUnique(dups, id)
			}
			seen[id] = true
			items = append(items, SpecItem{ID: id, Kind: specItemKind(id), Text: strings.TrimSpace(m[2])})
		}
	}
	return items, dups
}

func reservedNumbers(body, prefix string) map[int]bool {
	used := map[int]bool{}
	items, _ := parseSpecItems(body)
	for _, item := range items {
		if item.Kind == prefix {
			if n, err := strconv.Atoi(strings.TrimPrefix(item.ID, prefix)); err == nil {
				used[n] = true
			}
		}
	}
	return used
}

func formatSpecList(items []string, defaultPrefix string, checkbox bool, reserved map[int]bool) string {
	used := map[int]bool{}
	for n := range reserved {
		used[n] = true
	}
	type parsedEntry struct {
		checked  bool
		explicit string
		raw      bool
		text     string
	}
	entries := make([]parsedEntry, 0, len(items))
	for _, raw := range items {
		line := strings.TrimSpace(raw)
		line = strings.TrimPrefix(line, "- ")
		line = strings.TrimSpace(line)
		checked := false
		if checkbox {
			switch {
			case strings.HasPrefix(line, "[x] ") || strings.HasPrefix(line, "[X] "):
				checked = true
				line = strings.TrimSpace(line[4:])
			case strings.HasPrefix(line, "[ ] "):
				line = strings.TrimSpace(line[4:])
			}
		}
		if strings.HasPrefix(line, "**범위 밖**:") || strings.HasPrefix(line, "범위 밖:") {
			rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(line, "**범위 밖**:"), "범위 밖:"))
			entries = append(entries, parsedEntry{raw: true, text: "**범위 밖**: " + rest})
			continue
		}
		if m := specPlainItemPattern.FindStringSubmatch("- " + line); m != nil {
			id := m[1]
			if strings.HasPrefix(id, defaultPrefix) {
				if n, err := strconv.Atoi(strings.TrimPrefix(id, defaultPrefix)); err == nil {
					used[n] = true
				}
			}
			entries = append(entries, parsedEntry{checked: checked, explicit: id, text: strings.TrimSpace(m[2])})
			continue
		}
		if m := specRawIDPattern.FindStringSubmatch(line); m != nil {
			id := m[1]
			if strings.HasPrefix(id, defaultPrefix) {
				if n, err := strconv.Atoi(strings.TrimPrefix(id, defaultPrefix)); err == nil {
					used[n] = true
				}
			}
			entries = append(entries, parsedEntry{checked: checked, explicit: id, text: strings.TrimSpace(m[2])})
			continue
		}
		entries = append(entries, parsedEntry{checked: checked, text: line})
	}
	nextNum := 1
	alloc := func() string {
		for used[nextNum] {
			nextNum++
		}
		used[nextNum] = true
		return fmt.Sprintf("%s%d", defaultPrefix, nextNum)
	}
	lines := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.raw {
			lines = append(lines, "- "+strings.ReplaceAll(entry.text, "\n", "\n  "))
			continue
		}
		id := entry.explicit
		if id == "" {
			id = alloc()
		}
		prefix := "- "
		if checkbox {
			if entry.checked {
				prefix = "- [x] "
			} else {
				prefix = "- [ ] "
			}
		}
		lines = append(lines, prefix+"**"+id+"**: "+strings.ReplaceAll(entry.text, "\n", "\n  "))
	}
	return strings.Join(lines, "\n")
}

func specOf(doc *Doc) Spec {
	slug := specSlugOf(doc.Path)
	items, dups := parseSpecItems(doc.Body)
	openQ := []SpecItem{}
	decisions := []SpecItem{}
	for _, item := range items {
		if item.Kind == "Q" && (item.Checked == nil || !*item.Checked) {
			openQ = append(openQ, item)
		}
		if item.Kind == "D" {
			decisions = append(decisions, item)
		}
	}
	spec := Spec{
		ID:            slug,
		Path:          doc.Path,
		Title:         doc.Title,
		Description:   doc.Description,
		Status:        doc.Status,
		Trust:         doc.Trust,
		Demoted:       doc.Demoted,
		Stale:         doc.Stale,
		Sources:       doc.Sources,
		Generated:     doc.Generated,
		Verified:      doc.Verified,
		Items:         items,
		OpenQuestions: openQ,
		Decisions:     decisions,
		Coverage:      map[string][]string{},
	}
	if spec.Status == "" {
		spec.Status = "draft"
	}
	switch {
	case doc.MetaErr != "":
		spec.Problem = doc.MetaErr
	case doc.Type != "spec":
		spec.Problem = "스펙 문서의 type은 spec이어야 합니다"
	case !contains(specStatuses, spec.Status):
		spec.Problem = "status는 " + strings.Join(specStatuses, ", ") + " 중 하나여야 합니다"
	case len(dups) > 0:
		spec.Problem = "중복된 스펙 항목 ID가 있습니다: " + strings.Join(dups, ", ")
	}
	return spec
}

func specsIn(view *View, space string, includeClosed bool) []Spec {
	auxFiles := map[string][]string{}
	canonical := []*Doc{}
	for _, doc := range view.layer(space, LayerSpecs) {
		slug := specSlugOf(doc.Path)
		if isCanonicalSpec(doc.Path) {
			canonical = append(canonical, doc)
		} else if slug != "" {
			auxFiles[slug] = append(auxFiles[slug], doc.Path)
		}
	}
	allTasks := tasksIn(view, space, "", true)
	bySpec := map[string][]Task{}
	for _, task := range allTasks {
		if task.Spec != "" {
			bySpec[task.Spec] = append(bySpec[task.Spec], task)
		}
	}
	specs := []Spec{}
	for _, doc := range canonical {
		spec := specOf(doc)
		if !includeClosed && (spec.Status == "done" || spec.Status == "deprecated") {
			continue
		}
		if files := auxFiles[spec.ID]; len(files) > 0 {
			sort.Strings(files)
			spec.Files = files
		}
		linked := bySpec[spec.ID]
		for _, task := range linked {
			if strings.EqualFold(task.Status, "deprecated") {
				continue
			}
			spec.TasksTotal++
			if task.Status == "done" {
				spec.TasksDone++
			} else {
				spec.TasksOpen++
			}
			for _, cov := range task.Covers {
				spec.Coverage[cov] = appendUnique(spec.Coverage[cov], task.ID)
			}
		}
		for _, item := range spec.Items {
			if (item.Kind == "R" || item.Kind == "US") && len(spec.Coverage[item.ID]) == 0 {
				spec.Uncovered = append(spec.Uncovered, item.ID)
			}
		}
		specs = append(specs, spec)
	}
	order := map[string]int{"active": 0, "draft": 1, "done": 2, "deprecated": 3}
	sort.SliceStable(specs, func(i, j int) bool {
		if order[specs[i].Status] != order[specs[j].Status] {
			return order[specs[i].Status] < order[specs[j].Status]
		}
		return specs[i].ID < specs[j].ID
	})
	return specs
}

func (h Home) Specs(space string, includeClosed bool) ([]Spec, error) {
	if err := ValidateWorkspace(space); err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	return specsIn(view, space, includeClosed), nil
}

func (h Home) findSpec(space, target string) (Spec, error) {
	specs, err := h.Specs(space, true)
	if err != nil {
		return Spec{}, err
	}
	for _, spec := range specs {
		if spec.ID == target || spec.Path == target {
			return spec, nil
		}
	}
	return Spec{}, errf("%w: 스펙 %s", ErrNotFound, target)
}

func (h Home) SpecShow(space, target string) (Spec, *Doc, []Task, error) {
	if err := ValidateWorkspace(space); err != nil {
		return Spec{}, nil, nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return Spec{}, nil, nil, err
	}
	specs := specsIn(view, space, true)
	for _, spec := range specs {
		if spec.ID == target || spec.Path == target {
			doc, err := h.Read(spec.Path, space)
			if err != nil {
				return spec, nil, nil, err
			}
			tasks := tasksIn(view, space, spec.ID, true)
			return spec, doc, tasks, nil
		}
	}
	return Spec{}, nil, nil, errf("%w: 스펙 %s", ErrNotFound, target)
}

func applySpec(source string, in SpecInput, now time.Time) (string, error) {
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "agent:ctm"
	}
	updated, err := updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "type", stringNode("spec"))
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
		} else if findMappingNode(mapping, "status") == nil {
			setMappingNode(mapping, "status", stringNode("draft"))
		}
		if in.Sources.Set {
			removeMappingKey(mapping, "source")
			if refs := cleanSources(in.Sources.Value); len(refs) > 0 {
				setMappingNode(mapping, "sources", sourcesNode(refs))
			} else {
				removeMappingKey(mapping, "sources")
			}
		}
		if in.hasContent() {
			setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: by, At: now.UTC().Format(time.RFC3339)}))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if in.Verify {
		updated, err = appendVerified(updated, by, now, "")
		if err != nil {
			return "", err
		}
	}
	head, body := splitFrontmatter(updated)
	if in.Body.Set {
		trimmed := strings.TrimSpace(strings.ReplaceAll(in.Body.Value, "\r\n", "\n"))
		if trimmed == "" {
			return "---\n" + head + "---\n", nil
		}
		return "---\n" + head + "---\n\n" + trimmed + "\n", nil
	}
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
	if in.Intent.Set {
		body = setSection(body, sectionIntent, in.Intent.Value)
	}
	if in.Requirements.Set {
		body = setSection(body, sectionRequirements, formatSpecList(in.Requirements.Value, "R", false, reservedNumbers(body, "R")))
	}
	if in.Decisions.Set {
		body = setSection(body, sectionDecisions, formatSpecList(in.Decisions.Value, "D", false, reservedNumbers(body, "D")))
	}
	if in.Questions.Set {
		body = setSection(body, sectionQuestions, formatSpecList(in.Questions.Value, "Q", true, reservedNumbers(body, "Q")))
	}
	if in.Verification.Set {
		body = setSection(body, sectionVerification, in.Verification.Value)
	}
	return "---\n" + head + "---\n" + body, nil
}

func (h Home) SpecAdd(space, slug, title string, in SpecInput) (Spec, error) {
	if space == "" {
		return Spec{}, errf("스펙은 워크스페이스에 만듭니다. 워크스페이스를 지정하세요")
	}
	if err := ValidateWorkspace(space); err != nil {
		return Spec{}, err
	}
	slug = strings.TrimSpace(slug)
	if err := ValidateSpecID(slug); err != nil {
		return Spec{}, err
	}
	title = strings.TrimSpace(title)
	if err := validateSpecTitle(title); err != nil {
		return Spec{}, err
	}
	if in.Title.Set {
		return Spec{}, errf("새 스펙의 제목은 TITLE 인자로 지정하세요")
	}
	if err := in.validate(); err != nil {
		return Spec{}, err
	}
	if err := h.ensureSpace(space); err != nil {
		return Spec{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Spec{}, err
	}
	defer unlock()
	rel := specDocPath(space, slug)
	if _, err := os.Stat(h.path(rel)); err == nil {
		return Spec{}, errf("이미 존재하는 스펙입니다: %s", slug)
	}
	in.Title = Some(title)
	base := "---\ntype: spec\n---\n\n# " + title + "\n\n## " + sectionIntent + "\n\n## " + sectionRequirements + "\n\n## " + sectionDecisions + "\n\n## " + sectionQuestions + "\n\n## " + sectionVerification + "\n"
	source, err := applySpec(base, in, time.Now().UTC())
	if err != nil {
		return Spec{}, err
	}
	doc := h.parseDoc(rel, source)
	if _, dups := parseSpecItems(doc.Body); len(dups) > 0 {
		return Spec{}, errf("중복된 스펙 항목 ID가 있습니다: %s", strings.Join(dups, ", "))
	}
	if err := writeFile(h.path(rel), source); err != nil {
		return Spec{}, err
	}
	if err := h.commit("스펙 추가: "+title, rel); err != nil {
		return Spec{}, err
	}
	return specOf(doc), nil
}

func (h Home) specUpdateUnlocked(space, target string, in SpecInput) (Spec, error) {
	var (
		spec      *Spec
		view      *View
		sourceRaw string
	)
	if space == "" {
		rel := strings.TrimSpace(filepath.ToSlash(target))
		docSpace, layer, _, ok := locate(rel)
		if !ok || layer != LayerSpecs || !documentPath(rel) || !isCanonicalSpec(rel) {
			return Spec{}, errf("편집할 수 있는 스펙 문서가 아닙니다: %s", target)
		}
		raw, err := os.ReadFile(h.path(rel))
		if os.IsNotExist(err) {
			return Spec{}, errf("%w: 스펙 %s", ErrNotFound, rel)
		}
		if err != nil {
			return Spec{}, err
		}
		sourceRaw = string(raw)
		if !utf8.ValidString(sourceRaw) {
			return Spec{}, errf("UTF-8 문서가 아닙니다: %s", rel)
		}
		curDoc := h.parseDoc(rel, sourceRaw)
		if curDoc.MetaErr != "" {
			return Spec{}, errf("문서 속성이 손상되어 편집할 수 없습니다: %s", curDoc.MetaErr)
		}
		curSpec := specOf(curDoc)
		if curSpec.Problem != "" {
			return Spec{}, errf("스펙 문서에 문제가 있어 편집할 수 없습니다: %s", curSpec.Problem)
		}
		space = docSpace
		spec = &curSpec
		if in.hasContent() {
			view, err = h.Load(Scope{Spaces: []string{space}})
			if err != nil {
				return Spec{}, err
			}
		}
	} else {
		if err := ValidateWorkspace(space); err != nil {
			return Spec{}, err
		}
		var err error
		view, err = h.Load(Scope{Spaces: []string{space}})
		if err != nil {
			return Spec{}, err
		}
		for _, item := range specsIn(view, space, true) {
			if item.ID == target || item.Path == target {
				copyItem := item
				spec = &copyItem
				break
			}
		}
		if spec == nil {
			return Spec{}, errf("%w: 스펙 %s", ErrNotFound, target)
		}
		raw, err := os.ReadFile(h.path(spec.Path))
		if err != nil {
			return Spec{}, err
		}
		sourceRaw = string(raw)
	}
	merged, noop, err := h.mergeSpecInput(spec.Path, sourceRaw, in)
	if err != nil {
		return Spec{}, err
	}
	if noop {
		return *spec, nil
	}
	in = merged
	source, err := applySpec(sourceRaw, in, time.Now().UTC())
	if err != nil {
		return Spec{}, err
	}
	doc := h.parseDoc(spec.Path, source)
	updatedItems, dups := parseSpecItems(doc.Body)
	if len(dups) > 0 {
		return Spec{}, errf("중복된 스펙 항목 ID가 있습니다: %s", strings.Join(dups, ", "))
	}
	if in.hasContent() && view != nil {
		itemSet := map[string]bool{}
		for _, item := range updatedItems {
			itemSet[item.ID] = true
		}
		for _, task := range tasksIn(view, space, spec.ID, true) {
			for _, cov := range task.Covers {
				if !itemSet[cov] {
					return Spec{}, errf("작업 %s이(가) 참조 중인 스펙 항목 ID를 제거할 수 없습니다: %s", task.ID, cov)
				}
			}
		}
	}
	if err := writeFile(h.path(spec.Path), source); err != nil {
		return Spec{}, err
	}
	if err := h.commit("스펙 갱신: "+doc.Title, spec.Path); err != nil {
		return Spec{}, err
	}
	return specOf(doc), nil
}

func (h Home) SpecUpdate(space, target string, in SpecInput) (Spec, error) {
	if in.empty() {
		return Spec{}, errf("바꿀 항목을 하나 이상 지정하세요")
	}
	if err := in.validate(); err != nil {
		return Spec{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Spec{}, err
	}
	defer unlock()
	return h.specUpdateUnlocked(space, target, in)
}

func (h Home) SpecSetStatus(target, status string) (Spec, error) {
	rel, err := h.resolvePath(target, "")
	if err != nil {
		return Spec{}, err
	}
	docSpace, layer, _, ok := locate(rel)
	if !ok || layer != LayerSpecs || !isCanonicalSpec(rel) {
		return Spec{}, errf("스펙 문서만 상태를 변경할 수 있습니다: %s", rel)
	}
	in := SpecInput{Status: Some(status)}
	if err := in.validate(); err != nil {
		return Spec{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return Spec{}, err
	}
	defer unlock()
	return h.specUpdateUnlocked(docSpace, specSlugOf(rel), in)
}

func (h Home) SpecResolveQuestion(space, target, qid, answer, by string) (Spec, error) {
	qid = strings.TrimSpace(qid)
	if qid == "" || specItemKind(strings.ToUpper(qid)) != "Q" {
		return Spec{}, errf("해결할 미정 사항 ID를 지정하세요 (예: Q1): %s", qid)
	}
	if strings.TrimSpace(by) != "" && !validActor(by) {
		return Spec{}, errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return Spec{}, err
	}
	defer unlock()
	spec, err := h.findSpec(space, target)
	if err != nil {
		return Spec{}, err
	}
	raw, err := os.ReadFile(h.path(spec.Path))
	if err != nil {
		return Spec{}, err
	}
	head, body := splitFrontmatter(string(raw))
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
		if m := specCheckItemPattern.FindStringSubmatch(trimmed); m != nil && strings.EqualFold(m[2], qid) {
			if m[1] == "x" || m[1] == "X" {
				return Spec{}, errf("이미 해소된 미정 사항입니다: %s", m[2])
			}
			text := strings.TrimSpace(m[3])
			if ans := strings.TrimSpace(strings.ReplaceAll(answer, "\r\n", "\n")); ans != "" {
				text += " → " + strings.ReplaceAll(ans, "\n", "\n  ")
			}
			lines[i] = "- [x] **" + m[2] + "**: " + text
			found = true
			break
		}
		if m := specPlainItemPattern.FindStringSubmatch(trimmed); m != nil && strings.EqualFold(m[1], qid) {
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
		return Spec{}, errf("스펙 '%s'에서 미정 사항을 찾을 수 없습니다: %s", spec.ID, qid)
	}
	actor := strings.TrimSpace(by)
	if actor == "" {
		actor = "agent:ctm"
	}
	source := "---\n" + head + "---\n" + strings.Join(lines, "\n")
	source, err = updateFrontmatter(source, func(mapping *yaml.Node) error {
		setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: actor, At: time.Now().UTC().Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		return Spec{}, err
	}
	if err := writeFile(h.path(spec.Path), source); err != nil {
		return Spec{}, err
	}
	if err := h.commit("스펙 미정 사항 해결: "+spec.ID+" "+qid, spec.Path); err != nil {
		return Spec{}, err
	}
	return specOf(h.parseDoc(spec.Path, source)), nil
}

func (h Home) removeSpecUnlocked(space, slug string) (commitPaths []string, err error) {
	dirRel := specDir(space, slug)
	tasksDirRel := specTasksDir(space, slug)
	commitPaths = []string{}
	hasSubTasks := false
	_ = filepath.WalkDir(h.path(dirRel), func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if rel, relErr := filepath.Rel(h.Dir, p); relErr == nil {
			slashed := filepath.ToSlash(rel)
			if strings.HasPrefix(slashed, tasksDirRel+"/") {
				hasSubTasks = true
				return nil
			}
			commitPaths = append(commitPaths, slashed)
			_ = os.Remove(p)
		}
		return nil
	})
	if !hasSubTasks {
		if err = os.RemoveAll(h.path(dirRel)); err != nil {
			return nil, err
		}
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	for _, task := range tasksIn(view, space, slug, true) {
		raw, readErr := os.ReadFile(h.path(task.Path))
		if readErr != nil {
			return nil, readErr
		}
		detached, updErr := updateFrontmatter(string(raw), func(mapping *yaml.Node) error {
			if taskSpecSlugFromPath(task.Path) != "" {
				setMappingNode(mapping, "x-spec", stringNode(""))
			} else {
				removeMappingKey(mapping, "x-spec")
			}
			removeMappingKey(mapping, "spec")
			removeMappingKey(mapping, "x-covers")
			return nil
		})
		if updErr != nil {
			return nil, updErr
		}
		if err = writeFile(h.path(task.Path), detached); err != nil {
			return nil, err
		}
		commitPaths = appendUnique(commitPaths, task.Path)
	}
	return commitPaths, nil
}

func (h Home) SpecDone(space, target string) (SpecDoneResult, error) {
	if space == "" {
		rel := strings.TrimSpace(filepath.ToSlash(target))
		docSpace, layer, _, ok := locate(rel)
		if !ok || layer != LayerSpecs || !documentPath(rel) || !isCanonicalSpec(rel) {
			return SpecDoneResult{}, errf("완료할 수 있는 스펙 문서가 아닙니다: %s", target)
		}
		space = docSpace
		target = rel
	} else if err := ValidateWorkspace(space); err != nil {
		return SpecDoneResult{}, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return SpecDoneResult{}, err
	}
	defer unlock()
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return SpecDoneResult{}, err
	}
	var spec *Spec
	for _, item := range specsIn(view, space, true) {
		if item.ID == target || item.Path == target {
			copyItem := item
			spec = &copyItem
			break
		}
	}
	if spec == nil {
		return SpecDoneResult{}, errf("%w: 스펙 %s", ErrNotFound, target)
	}
	if spec.Status == "done" {
		return SpecDoneResult{}, errf("이미 완료된 스펙입니다: %s", spec.ID)
	}
	blocking := []BlockingItem{}
	hasOpenQ := false
	for _, q := range spec.OpenQuestions {
		hasOpenQ = true
		blocking = append(blocking, BlockingItem{Kind: "open_question", ID: q.ID, Text: q.Text})
	}
	linked := tasksIn(view, space, spec.ID, true)
	hasOpenTasks := false
	for _, task := range linked {
		if !isTaskClosed(task.Status) {
			hasOpenTasks = true
			blocking = append(blocking, BlockingItem{Kind: "open_task", ID: task.ID, Status: task.Status, Text: task.Title})
		}
	}
	if len(blocking) > 0 {
		msg := "미해결 미정 사항이 남아 있어 스펙을 완료할 수 없습니다"
		switch {
		case hasOpenQ && hasOpenTasks:
			msg = "미해결 미정 사항과 완료되지 않은 작업이 남아 있어 스펙을 완료할 수 없습니다"
		case hasOpenTasks:
			msg = "완료되지 않은 작업이 남아 있어 스펙을 완료할 수 없습니다"
		}
		return SpecDoneResult{}, &DoneBlockedError{
			Target:  "spec",
			Message: msg,
			Items:   blocking,
		}
	}
	raw, err := os.ReadFile(h.path(spec.Path))
	if err != nil {
		return SpecDoneResult{}, err
	}
	source, err := applySpec(string(raw), SpecInput{Status: Some("done")}, time.Now().UTC())
	if err != nil {
		return SpecDoneResult{}, err
	}
	if err := writeFile(h.path(spec.Path), source); err != nil {
		return SpecDoneResult{}, err
	}
	if err := h.commit("스펙 완료: "+spec.Title, spec.Path); err != nil {
		return SpecDoneResult{}, err
	}
	updated := specOf(h.parseDoc(spec.Path, source))
	updated.TasksTotal = spec.TasksTotal
	updated.TasksDone = spec.TasksDone
	updated.TasksOpen = spec.TasksOpen
	updated.Coverage = spec.Coverage
	updated.Uncovered = spec.Uncovered
	updated.Files = spec.Files
	return SpecDoneResult{
		Spec:      updated,
		Decisions: updated.Decisions,
	}, nil
}

func (h Home) SpecRemove(space, target, reason string) (Spec, error) {
	unlock, err := h.Lock()
	if err != nil {
		return Spec{}, err
	}
	defer unlock()
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return Spec{}, err
	}
	var spec *Spec
	for _, item := range specsIn(view, space, true) {
		if item.ID == target || item.Path == target {
			copyItem := item
			spec = &copyItem
			break
		}
	}
	if spec == nil {
		return Spec{}, errf("%w: 스펙 %s", ErrNotFound, target)
	}
	linked := tasksIn(view, space, spec.ID, true)
	openTasks := []string{}
	for _, task := range linked {
		if !isTaskClosed(task.Status) {
			openTasks = append(openTasks, fmt.Sprintf("- %s [%s] %s", task.ID, task.Status, task.Title))
		}
	}
	if len(openTasks) > 0 {
		return Spec{}, errf("열린 작업이 참조하고 있어 스펙을 삭제할 수 없습니다:\n%s", strings.Join(openTasks, "\n"))
	}
	commitPaths, err := h.removeSpecUnlocked(space, spec.ID)
	if err != nil {
		return Spec{}, err
	}
	msg := "스펙 삭제: " + spec.Title
	if reason = strings.TrimSpace(reason); reason != "" {
		msg += "\n\n" + reason
	}
	if err := h.commit(msg, commitPaths...); err != nil {
		return Spec{}, err
	}
	return *spec, nil
}
