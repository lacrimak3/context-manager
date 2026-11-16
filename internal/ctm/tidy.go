package ctm

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	noteMaxLines        = 100
	descriptionMaxRunes = 200
	indexLimit          = 60

	// Tidying is due when unreviewed memos pile up or prove useful.
	tidyMemoCount  = 10
	tidyReusedMemo = 3
	tidyMemoAge    = 14 * 24 * time.Hour
)

var datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// contentLines counts non-empty body lines, the measure of how much there is
// to read. Frontmatter and spacing do not count.
func contentLines(body string) int {
	count := 0
	for _, line := range strings.Split(body, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

// NoteLine is one entry of the always-loaded index.
type NoteLine struct {
	Path        string `json:"path"`
	Description string `json:"description"`
	Verified    string `json:"verified,omitempty"`
}

// Summary is what a session needs before it starts working.
type Summary struct {
	Workspace     string     `json:"workspace"`
	Home          string     `json:"home"`
	Tasks         []Task     `json:"tasks"`
	Notes         []NoteLine `json:"notes"`
	NotesMore     int        `json:"notes_more"`
	Shared        []NoteLine `json:"shared_notes"`
	SharedMore    int        `json:"shared_notes_more"`
	Memos         int        `json:"memos"`
	ReusedMemos   int        `json:"reused_memos"`
	PendingReview int        `json:"pending_review"`
	Tidy          string     `json:"tidy"` // "", due, in_progress, awaiting_review
	TidyReason    string     `json:"tidy_reason,omitempty"`
}

func noteLines(docs []*Doc) ([]NoteLine, int) {
	lines := []NoteLine{}
	for _, doc := range docs {
		description := doc.Description
		if description == "" {
			description = doc.Title
		}
		lines = append(lines, NoteLine{doc.Path, shorten(description, descriptionMaxRunes), metaText(doc.Meta, "verified")})
	}
	if len(lines) > indexLimit {
		return lines[:indexLimit], len(lines) - indexLimit
	}
	return lines, 0
}

// Start gathers the short index a session reads first: open tasks, one line
// per approved note, and whether tidying is due. Note bodies stay unread until
// a description says they are needed.
func (h Home) Start(space string) (*Summary, error) {
	if space == "" {
		return nil, errf("--scope에 워크스페이스를 지정하세요")
	}
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space, ""}})
	if err != nil {
		return nil, err
	}
	summary := &Summary{Workspace: space, Home: h.Dir, Tasks: tasksIn(view, space), PendingReview: len(view.Pending)}
	summary.Notes, summary.NotesMore = noteLines(view.layer(space, LayerNotes))
	summary.Shared, summary.SharedMore = noteLines(view.layer("", LayerNotes))
	usage, err := h.usage(view)
	if err != nil {
		return nil, err
	}
	memos := view.layer(space, LayerMemos)
	summary.Memos = len(memos)
	oldest := time.Now()
	for _, memo := range memos {
		if usage[memo.Path].Reads > 0 {
			summary.ReusedMemos++
		}
		if created := createdAt(memo); !created.IsZero() && created.Before(oldest) {
			oldest = created
		}
	}
	state, err := h.tidyState(space)
	if err != nil {
		return nil, err
	}
	switch {
	case state != nil && state.Finished:
		summary.Tidy, summary.TidyReason = "awaiting_review", "정리 결과가 검토를 기다리고 있습니다"
	case state != nil:
		summary.Tidy, summary.TidyReason = "in_progress", "시작한 정리가 끝나지 않았습니다"
	case summary.Memos >= tidyMemoCount:
		summary.Tidy, summary.TidyReason = "due", "정리하지 않은 메모가 많습니다"
	case summary.ReusedMemos >= tidyReusedMemo:
		summary.Tidy, summary.TidyReason = "due", "다시 읽힌 메모가 여러 개입니다"
	case summary.Memos > 0 && time.Since(oldest) >= tidyMemoAge:
		summary.Tidy, summary.TidyReason = "due", "오래된 메모가 있습니다"
	}
	return summary, nil
}

// TidyDecision records what happened to one memo.
type TidyDecision struct {
	As     string `json:"as"` // promoted, dropped, kept
	Note   string `json:"note,omitempty"`
	Reason string `json:"reason,omitempty"`
}

type TidySummary struct {
	Promoted     int `json:"promoted"`
	Dropped      int `json:"dropped"`
	Kept         int `json:"kept"`
	NotesAdded   int `json:"notes_added"`
	NotesChanged int `json:"notes_changed"`
	NotesDeleted int `json:"notes_deleted"`
	LinesBefore  int `json:"lines_before"`
	LinesAfter   int `json:"lines_after"`
}

// TidyState is the bookkeeping of one tidy pass over a space.
type TidyState struct {
	Space     string                  `json:"space"`
	StartedAt int64                   `json:"started_at"`
	Baseline  int                     `json:"baseline_lines"`
	Memos     []string                `json:"memos"`
	Decisions map[string]TidyDecision `json:"decisions"`
	Finished  bool                    `json:"finished"`
	Summary   *TidySummary            `json:"summary,omitempty"`
}

func (h Home) tidyFile(space string) string { return h.state("tidy/" + spaceName(space) + ".json") }

func (h Home) tidyState(space string) (*TidyState, error) {
	raw, err := os.ReadFile(h.tidyFile(space))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	state := &TidyState{}
	if err := json.Unmarshal(raw, state); err != nil {
		return nil, errf("정리 상태를 읽을 수 없습니다: %v", err)
	}
	if state.Decisions == nil {
		state.Decisions = map[string]TidyDecision{}
	}
	return state, nil
}

func (h Home) saveTidy(state *TidyState) error {
	raw, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(h.tidyFile(state.Space), string(raw)+"\n")
}

type TidyMemo struct {
	Path     string        `json:"path"`
	Created  string        `json:"created"`
	Source   string        `json:"source"`
	Reads    int           `json:"reads"`
	LastRead int64         `json:"last_read,omitempty"`
	Content  string        `json:"content"`
	Decision *TidyDecision `json:"decision,omitempty"`
}

type TidyNote struct {
	Path        string `json:"path"`
	Absolute    string `json:"absolute_path"`
	Description string `json:"description"`
	Verified    string `json:"verified"`
	Lines       int    `json:"lines"`
	Reads       int    `json:"reads"`
	LastRead    int64  `json:"last_read,omitempty"`
}

// TidyWork is the worklist handed to the agent that tidies.
type TidyWork struct {
	Space    string     `json:"space"`
	Resumed  bool       `json:"resumed"`
	NotesDir string     `json:"notes_dir"`
	Baseline int        `json:"baseline_lines"`
	Memos    []TidyMemo `json:"memos"`
	Notes    []TidyNote `json:"notes"`
	// Rejected lists what recent reviews turned down, with the reasons.
	Rejected []Decision `json:"rejected"`
}

func (h Home) spacePending(space string) ([]Change, error) {
	pending, err := h.Pending()
	if err != nil {
		return nil, err
	}
	out := []Change{}
	for _, change := range pending {
		if s, _, _, ok := locate(change.Path); ok && s == space {
			out = append(out, change)
		}
	}
	return out, nil
}

// TidyStart opens a tidy pass: it fixes the list of memos to decide on and
// the amount of text that the result may not exceed.
func (h Home) TidyStart(space string) (*TidyWork, error) {
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	state, err := h.tidyState(space)
	if err != nil {
		return nil, err
	}
	if state != nil && state.Finished {
		return nil, errf("이전 정리 결과가 검토를 기다리고 있습니다. ctm review start로 검토한 뒤 다시 시작하세요")
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	memos, notes := view.layer(space, LayerMemos), view.layer(space, LayerNotes)
	work := &TidyWork{Space: spaceName(space), Resumed: state != nil, NotesDir: h.path(spaceRoot(space) + "/" + LayerNotes), Memos: []TidyMemo{}, Notes: []TidyNote{}}
	if state == nil {
		if pending, err := h.spacePending(space); err != nil {
			return nil, err
		} else if len(pending) > 0 {
			return nil, errf("검토를 기다리는 변경이 %d건 있습니다. ctm review start로 검토한 뒤 정리를 시작하세요", len(pending))
		}
		if len(memos) == 0 && len(notes) == 0 {
			return nil, errf("정리할 메모와 노트가 없습니다")
		}
		state = &TidyState{Space: space, StartedAt: time.Now().Unix(), Decisions: map[string]TidyDecision{}, Memos: []string{}}
		for _, doc := range append(append([]*Doc{}, memos...), notes...) {
			state.Baseline += contentLines(doc.Body)
		}
		for _, memo := range memos {
			state.Memos = append(state.Memos, memo.Path)
		}
		if err := h.saveTidy(state); err != nil {
			return nil, err
		}
	}
	usage, err := h.usage(view)
	if err != nil {
		return nil, err
	}
	work.Baseline = state.Baseline
	for _, path := range state.Memos {
		memo := view.find(path)
		if memo == nil {
			continue
		}
		item := TidyMemo{Path: path, Created: metaText(memo.Meta, "created"), Source: metaText(memo.Meta, "source"), Reads: usage[path].Reads, LastRead: usage[path].LastRead, Content: strings.TrimSpace(memo.Body)}
		if decision, ok := state.Decisions[path]; ok {
			item.Decision = &decision
		}
		work.Memos = append(work.Memos, item)
	}
	// Memos that were read again come first: they are the ones worth keeping.
	sort.SliceStable(work.Memos, func(i, j int) bool { return work.Memos[i].Reads > work.Memos[j].Reads })
	for _, note := range notes {
		work.Notes = append(work.Notes, TidyNote{note.Path, note.Absolute, note.Description, metaText(note.Meta, "verified"), note.Lines, usage[note.Path].Reads, usage[note.Path].LastRead})
	}
	work.Rejected, err = h.rejectedLately(space)
	return work, err
}

func (h Home) openTidy(space string) (*TidyState, error) {
	state, err := h.tidyState(space)
	if err != nil {
		return nil, err
	}
	if state == nil {
		return nil, errf("시작한 정리가 없습니다. ctm tidy start로 시작하세요")
	}
	if state.Finished {
		return nil, errf("정리를 이미 마쳤고 검토를 기다리고 있습니다")
	}
	return state, nil
}

// TidyResolve records the decision for one memo. A promoted or dropped memo
// is removed from disk; the removal itself waits for review.
func (h Home) TidyResolve(space, memo, as, note, reason string) (TidyDecision, error) {
	unlock, err := h.Lock()
	if err != nil {
		return TidyDecision{}, err
	}
	defer unlock()
	state, err := h.openTidy(space)
	if err != nil {
		return TidyDecision{}, err
	}
	path, err := h.resolvePath(memo, space)
	if err != nil {
		return TidyDecision{}, err
	}
	if !contains(state.Memos, path) {
		return TidyDecision{}, errf("이번 정리 목록에 없는 메모입니다: %s", path)
	}
	decision := TidyDecision{As: as, Reason: strings.Join(strings.Fields(reason), " ")}
	switch as {
	case "promoted":
		if note == "" {
			return decision, errf("--note에 내용을 옮긴 노트를 지정하세요")
		}
		decision.Note, err = h.resolvePath(note, space)
		if err != nil {
			return decision, err
		}
		if _, layer, _, _ := locate(decision.Note); layer != LayerNotes {
			return decision, errf("--note에는 notes 폴더의 문서를 지정하세요: %s", decision.Note)
		}
		if _, err := os.Stat(h.path(decision.Note)); err != nil {
			return decision, errf("노트를 먼저 작성한 뒤 지정하세요: %s", decision.Note)
		}
	case "dropped":
		if decision.Reason == "" {
			return decision, errf("--reason에 버리는 이유를 적으세요")
		}
	case "kept":
	default:
		return decision, errf("--as에 promoted, dropped, kept 중 하나를 지정하세요")
	}
	if as == "kept" {
		if err := h.restore(path); err != nil {
			return decision, err
		}
	} else if err := os.Remove(h.path(path)); err != nil && !os.IsNotExist(err) {
		return decision, err
	}
	state.Decisions[path] = decision
	return decision, h.saveTidy(state)
}

// checkNote reports why a note is not ready for review, or "".
func checkNote(doc *Doc) string {
	switch {
	case doc.MetaErr != "":
		return doc.MetaErr
	case doc.Description == "":
		return "description에 이 노트가 언제 필요한지 한 줄로 적으세요"
	case utf8.RuneCountInString(doc.Description) > descriptionMaxRunes:
		return "description은 200자 이내로 줄이세요"
	case metaText(doc.Meta, "source") == "":
		return "source에 근거를 적으세요"
	case !datePattern.MatchString(metaText(doc.Meta, "verified")):
		return "verified에 내용을 확인한 날짜를 YYYY-MM-DD로 적으세요"
	case doc.Lines > noteMaxLines:
		return "100줄을 넘습니다. 주제를 나눠 여러 노트로 쪼개세요"
	}
	return ""
}

// TidyFinish checks the result and leaves it for review by another session.
func (h Home) TidyFinish(space string) (*TidySummary, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	state, err := h.openTidy(space)
	if err != nil {
		return nil, err
	}
	summary := &TidySummary{LinesBefore: state.Baseline}
	undecided := []string{}
	for _, memo := range state.Memos {
		switch state.Decisions[memo].As {
		case "promoted":
			summary.Promoted++
		case "dropped":
			summary.Dropped++
		case "kept":
			summary.Kept++
		default:
			undecided = append(undecided, memo)
		}
	}
	if len(undecided) > 0 {
		return nil, errf("결정하지 않은 메모가 %d개 있습니다. ctm tidy resolve로 정하세요:\n  %s", len(undecided), strings.Join(undecided[:min(5, len(undecided))], "\n  "))
	}
	pending, err := h.spacePending(space)
	if err != nil {
		return nil, err
	}
	problems := []string{}
	for _, change := range pending {
		if _, layer, _, _ := locate(change.Path); layer != LayerNotes {
			continue
		}
		switch change.Kind {
		case "deleted":
			summary.NotesDeleted++
			continue
		case "added":
			summary.NotesAdded++
		default:
			summary.NotesChanged++
		}
		raw, err := os.ReadFile(h.path(change.Path))
		if err != nil {
			return nil, err
		}
		if problem := checkNote(h.parseDoc(change.Path, string(raw))); problem != "" {
			problems = append(problems, change.Path+": "+problem)
		}
	}
	paths, err := h.walkDocs()
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		if s, layer, _, _ := locate(path); s != space || layer == LayerTasks {
			continue
		}
		raw, err := os.ReadFile(h.path(path))
		if err != nil {
			return nil, err
		}
		_, body := splitFrontmatter(string(raw))
		summary.LinesAfter += contentLines(body)
	}
	if summary.LinesAfter > summary.LinesBefore {
		problems = append(problems, errf("전체 분량이 %d줄에서 %d줄로 늘었습니다. 겹치는 내용을 합치거나 낡은 내용을 지워 %d줄 이하로 줄이세요", summary.LinesBefore, summary.LinesAfter, summary.LinesBefore).Error())
	}
	if len(problems) > 0 {
		return nil, errf("정리를 마칠 수 없습니다:\n  %s", strings.Join(problems, "\n  "))
	}
	if len(pending) == 0 {
		// Nothing to review; the pass is simply over.
		return summary, os.Remove(h.tidyFile(space))
	}
	state.Finished, state.Summary = true, summary
	return summary, h.saveTidy(state)
}

// TidyCancel discards an unfinished or unreviewed tidy pass.
func (h Home) TidyCancel(space string) (int, error) {
	unlock, err := h.Lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	state, err := h.tidyState(space)
	if err != nil {
		return 0, err
	}
	if state == nil {
		return 0, errf("시작한 정리가 없습니다")
	}
	pending, err := h.spacePending(space)
	if err != nil {
		return 0, err
	}
	for _, change := range pending {
		if err := h.restore(change.Path); err != nil {
			return 0, err
		}
	}
	return len(pending), os.Remove(h.tidyFile(space))
}

// closeTidy forgets tidy passes whose changes have all been reviewed.
func (h Home) closeTidy() error {
	spaces, err := h.Workspaces()
	if err != nil {
		return err
	}
	for _, space := range append(spaces, "") {
		state, err := h.tidyState(space)
		if err != nil || state == nil || !state.Finished {
			continue
		}
		if pending, err := h.spacePending(space); err == nil && len(pending) == 0 {
			_ = os.Remove(h.tidyFile(space))
		}
	}
	return nil
}
