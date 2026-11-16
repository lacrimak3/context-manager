package ctm

import (
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ReviewItem is one change waiting for review.
type ReviewItem struct {
	Path     string        `json:"path"`
	Kind     string        `json:"kind"` // added, modified, deleted
	Type     string        `json:"type"` // note, memo, skill
	Space    string        `json:"space"`
	Title    string        `json:"title"`
	Decision *TidyDecision `json:"decision,omitempty"`
}

type TidyInfo struct {
	Space    string       `json:"space"`
	Finished bool         `json:"finished"`
	Summary  *TidySummary `json:"summary,omitempty"`
}

// Review is everything that waits for a decision, and what was decided lately.
type Review struct {
	Items   []ReviewItem  `json:"items"`
	Tidy    []TidyInfo    `json:"tidy"`
	Skills  []SkillUpdate `json:"skills"`
	History []Decision    `json:"history,omitempty"`
}

func (r *Review) Count() int { return len(r.Items) + len(r.Skills) }

func (h Home) tidyStates() (map[string]*TidyState, error) {
	states := map[string]*TidyState{}
	spaces, err := h.Workspaces()
	if err != nil {
		return nil, err
	}
	for _, space := range append(spaces, "") {
		state, err := h.tidyState(space)
		if err != nil {
			return nil, err
		}
		if state != nil {
			states[space] = state
		}
	}
	return states, nil
}

// Review lists pending changes with enough context to judge them.
func (h Home) Review() (*Review, error) {
	pending, err := h.Pending()
	if err != nil {
		return nil, err
	}
	review := &Review{Items: []ReviewItem{}, Tidy: []TidyInfo{}}
	states, err := h.tidyStates()
	if err != nil {
		return nil, err
	}
	for space, state := range states {
		review.Tidy = append(review.Tidy, TidyInfo{spaceName(space), state.Finished, state.Summary})
	}
	sort.Slice(review.Tidy, func(i, j int) bool { return review.Tidy[i].Space < review.Tidy[j].Space })
	for _, change := range pending {
		item := ReviewItem{Path: change.Path, Kind: change.Kind, Type: "skill", Space: "skills", Title: strings.TrimPrefix(change.Path, "skills/own/")}
		if space, layer, _, ok := locate(change.Path); ok {
			item.Type, item.Space = strings.TrimSuffix(layer, "s"), spaceName(space)
			source, found := "", false
			if change.Kind == "deleted" {
				source, found, err = h.approved(change.Path)
				if err != nil {
					return nil, err
				}
			} else if raw, err := os.ReadFile(h.path(change.Path)); err == nil {
				source, found = string(raw), true
			}
			if found {
				item.Title = h.parseDoc(change.Path, source).Title
			}
			if state := states[space]; state != nil {
				if decision, ok := state.Decisions[change.Path]; ok {
					item.Decision = &decision
				}
			}
		}
		review.Items = append(review.Items, item)
	}
	review.Skills, err = h.SkillUpdates()
	return review, err
}

// selectPending checks the chosen paths against what is pending; with no
// paths it chooses everything. It also returns the kind of every pending path.
func (h Home) selectPending(paths []string) ([]string, map[string]string, error) {
	pending, err := h.Pending()
	if err != nil {
		return nil, nil, err
	}
	known := map[string]string{}
	all := []string{}
	for _, change := range pending {
		known[change.Path] = change.Kind
		all = append(all, change.Path)
	}
	if len(paths) == 0 {
		return all, known, nil
	}
	for _, path := range paths {
		if known[path] == "" {
			return nil, nil, errf("검토를 기다리는 변경이 아닙니다: %s", path)
		}
	}
	return paths, known, nil
}

// ReviewDiff shows one pending change against its approved version.
func (h Home) ReviewDiff(path string) (string, error) {
	if _, _, err := h.selectPending([]string{path}); err != nil {
		return "", err
	}
	return h.diff(path)
}

// Decision is one recorded review decision. Decisions are commits, so what
// was accepted, and why, is kept with the memory and can be undone later.
type Decision struct {
	ID     string   `json:"id"`
	At     int64    `json:"at"`
	Kind   string   `json:"kind"` // approved, rejected, undone
	Reason string   `json:"reason,omitempty"`
	Paths  []string `json:"paths"`
	Undone bool     `json:"undone,omitempty"`
	undoes string
}

func decisionMessage(subject, kind, reason string, trailers ...string) string {
	message := subject + "\n\n"
	if reason = shorten(strings.Join(strings.Fields(reason), " "), 500); reason != "" {
		message += reason + "\n\n"
	}
	message += "Ctm-Review: " + kind + "\n"
	for _, trailer := range trailers {
		message += trailer + "\n"
	}
	return message
}

// ReviewApprove accepts pending changes; with no paths it accepts all.
func (h Home) ReviewApprove(paths []string, reason string) (int, error) {
	unlock, err := h.Lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	selected, pending, err := h.selectPending(paths)
	if err != nil || len(selected) == 0 {
		return 0, err
	}
	states, err := h.tidyStates()
	if err != nil {
		return 0, err
	}
	// A memo may only disappear together with the note that took its content.
	for _, path := range selected {
		space, layer, _, _ := locate(path)
		if state := states[space]; layer == LayerMemos && state != nil {
			if decision := state.Decisions[path]; decision.As == "promoted" && pending[decision.Note] != "" && !contains(selected, decision.Note) {
				return 0, errf("%s: 이 메모를 올린 노트와 함께 승인하세요: %s", path, decision.Note)
			}
		}
	}
	if err := h.commit(decisionMessage("검토 승인: "+summarize(selected), "approved", reason), selected...); err != nil {
		return 0, err
	}
	h.pruneUsage()
	return len(selected), h.closeTidy()
}

// ReviewReject puts the approved version back; with no paths it rejects all.
// The rejected proposal is committed and then reverted, so it stays in the
// history where a person can read it and bring it back.
func (h Home) ReviewReject(paths []string, reason string) (int, error) {
	unlock, err := h.Lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	selected, pending, err := h.selectPending(paths)
	if err != nil || len(selected) == 0 {
		return 0, err
	}
	states, err := h.tidyStates()
	if err != nil {
		return 0, err
	}
	// Rejecting a note also returns the memos that were promoted into it.
	selected = append([]string{}, selected...)
	for _, path := range append([]string{}, selected...) {
		space, layer, _, _ := locate(path)
		if state := states[space]; layer == LayerNotes && state != nil {
			for memo, decision := range state.Decisions {
				if decision.As == "promoted" && decision.Note == path && pending[memo] != "" {
					selected = appendUnique(selected, memo)
				}
			}
		}
	}
	sort.Strings(selected)
	if err := h.commit("되돌린 제안: "+summarize(selected), selected...); err != nil {
		return 0, err
	}
	proposal := gitText(h.Dir, "rev-parse", "HEAD")
	if err := h.revert(proposal, decisionMessage("검토 되돌림: "+summarize(selected), "rejected", reason)); err != nil {
		return 0, err
	}
	return len(selected), h.closeTidy()
}

var decisionID = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// Decisions lists recent review decisions, newest first.
func (h Home) Decisions(limit int) ([]Decision, error) {
	out, err := h.git(nil, "log", "-n", "300", "--grep=^Ctm-Review: ", "--name-only", "--no-renames", "--format=%x1e%H%x1f%ct%x1f%B%x1f")
	if err != nil {
		return nil, err
	}
	decisions := []Decision{}
	undone := map[string]bool{}
	for _, record := range strings.Split(out, "\x1e") {
		fields := strings.SplitN(record, "\x1f", 4)
		if len(fields) != 4 {
			continue
		}
		decision := Decision{ID: fields[0], Paths: []string{}}
		decision.At, _ = strconv.ParseInt(fields[1], 10, 64)
		reason := []string{}
		for i, line := range strings.Split(strings.TrimSpace(fields[2]), "\n") {
			switch {
			case i == 0:
			case strings.HasPrefix(line, "Ctm-Review: "):
				decision.Kind = strings.TrimPrefix(line, "Ctm-Review: ")
			case strings.HasPrefix(line, "Ctm-Undo: "):
				decision.undoes = strings.TrimPrefix(line, "Ctm-Undo: ")
				undone[decision.undoes] = true
			default:
				reason = append(reason, line)
			}
		}
		decision.Reason = strings.Join(strings.Fields(strings.Join(reason, " ")), " ")
		for _, path := range strings.Split(fields[3], "\n") {
			if path = strings.TrimSpace(path); path != "" {
				decision.Paths = append(decision.Paths, path)
			}
		}
		if decision.Kind != "" {
			decisions = append(decisions, decision)
		}
	}
	for i := range decisions {
		decisions[i].Undone = undone[decisions[i].ID]
	}
	if limit > 0 && len(decisions) > limit {
		decisions = decisions[:limit]
	}
	return decisions, nil
}

func (h Home) decision(id string) (*Decision, error) {
	if !decisionID.MatchString(id) {
		return nil, errf("결정 ID를 확인하세요: %s", id)
	}
	decisions, err := h.Decisions(0)
	if err != nil {
		return nil, err
	}
	for _, decision := range decisions {
		if strings.HasPrefix(decision.ID, id) {
			return &decision, nil
		}
	}
	return nil, errf("%w: 결정 %s", ErrNotFound, id)
}

// ReviewDecision returns a past decision and what it changed.
func (h Home) ReviewDecision(id string) (*Decision, string, error) {
	decision, err := h.decision(id)
	if err != nil {
		return nil, "", err
	}
	diff, err := h.git(nil, "show", "--no-color", "--no-ext-diff", "--no-renames", "--format=", decision.ID)
	return decision, diff, err
}

// ReviewUndo takes back a decision: an approved change is removed again, a
// rejected proposal is applied after all. It is how a wrong review is
// corrected after the fact.
func (h Home) ReviewUndo(id string) (*Decision, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	decision, err := h.decision(id)
	if err != nil {
		return nil, err
	}
	if decision.Kind == "undone" || decision.Undone {
		return nil, errf("이미 번복한 결정입니다")
	}
	_, pending, err := h.selectPending(nil)
	if err != nil {
		return nil, err
	}
	for _, path := range decision.Paths {
		if pending[path] != "" {
			return nil, errf("%w. 검토를 기다리는 변경을 먼저 처리하세요: %s", ErrConflict, path)
		}
	}
	message := decisionMessage("결정 번복: "+summarize(decision.Paths), "undone", "", "Ctm-Undo: "+decision.ID)
	if err := h.revert(decision.ID, message); err != nil {
		for _, path := range decision.Paths {
			_ = h.restore(path)
		}
		return nil, errf("%w. 이 결정 뒤에 같은 문서가 다시 바뀌어 번복할 수 없습니다. 문서를 직접 고치세요", ErrConflict)
	}
	return decision, h.closeTidy()
}

// rejectedLately lists recent rejections in a space, so the next tidy pass
// does not propose the same change again.
func (h Home) rejectedLately(space string) ([]Decision, error) {
	decisions, err := h.Decisions(0)
	if err != nil {
		return nil, err
	}
	out := []Decision{}
	since := time.Now().Add(-30 * 24 * time.Hour).Unix()
	for _, decision := range decisions {
		if decision.Kind != "rejected" || decision.Undone || decision.At < since || len(out) == 5 {
			continue
		}
		for _, path := range decision.Paths {
			if s, _, _, ok := locate(path); ok && s == space {
				out = append(out, decision)
				break
			}
		}
	}
	return out, nil
}

func summarize(paths []string) string {
	if len(paths) == 0 {
		return "변경 없음"
	}
	if len(paths) == 1 {
		return paths[0]
	}
	return paths[0] + " 외 " + itoa(len(paths)-1) + "건"
}
