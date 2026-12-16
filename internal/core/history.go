package core

import (
	"regexp"
	"strconv"
	"strings"
)

type CommitEntry struct {
	ID      string   `json:"id"`
	At      int64    `json:"at"`
	Subject string   `json:"subject"`
	Body    string   `json:"body,omitempty"`
	Paths   []string `json:"paths"`
}

var commitIDPattern = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

func (h Home) History(space, rel string, limit int) ([]CommitEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	args := []string{"log", "-n", strconv.Itoa(limit), "--name-only", "--no-renames", "--format=%x1e%H%x1f%ct%x1f%s%x1f%b%x1f"}
	if rel != "" {
		resolved, err := h.resolvePath(rel, space)
		if err != nil {
			return nil, err
		}
		args = append(args, "--", resolved)
	} else {
		args = append(args, "--", knowledgeRoot, specsRoot, tasksRoot)
	}
	out, err := h.git(nil, args...)
	if err != nil {
		return nil, err
	}
	entries := []CommitEntry{}
	for _, record := range strings.Split(out, "\x1e") {
		fields := strings.SplitN(record, "\x1f", 5)
		if len(fields) != 5 {
			continue
		}
		id := strings.TrimSpace(fields[0])
		if id == "" {
			continue
		}
		at, _ := strconv.ParseInt(strings.TrimSpace(fields[1]), 10, 64)
		paths := []string{}
		for _, p := range strings.Split(fields[4], "\n") {
			if p = strings.TrimSpace(p); p != "" {
				paths = append(paths, p)
			}
		}
		entries = append(entries, CommitEntry{
			ID:      id,
			At:      at,
			Subject: strings.TrimSpace(fields[2]),
			Body:    strings.TrimSpace(fields[3]),
			Paths:   paths,
		})
	}
	return entries, nil
}

func (h Home) CommitDiff(id string) (*CommitEntry, string, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, "", errf("이력 ID를 확인하세요: %s", id)
	}
	entries, err := h.History("", "", 200)
	if err != nil {
		return nil, "", err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.ID, id) {
			diff, err := h.git(nil, "show", "--no-color", "--no-ext-diff", "--no-renames", "--format=", entry.ID)
			return &entry, diff, err
		}
	}
	return nil, "", errf("%w: 이력 %s", ErrNotFound, id)
}

func (h Home) DocCommitDiff(rel, id string) (*CommitEntry, string, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, "", errf("이력 ID를 확인하세요: %s", id)
	}
	resolved, err := h.resolvePath(rel, "")
	if err != nil {
		return nil, "", err
	}
	entries, err := h.History("", resolved, 200)
	if err != nil {
		return nil, "", err
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.ID, id) {
			diff, err := h.git(nil, "show", "--no-color", "--no-ext-diff", "--no-renames", "--format=", entry.ID, "--", resolved)
			return &entry, diff, err
		}
	}
	return nil, "", errf("%w: 이력 %s", ErrNotFound, id)
}

func (h Home) DocRangeDiff(rel, fromID, toID string) (*CommitEntry, *CommitEntry, string, error) {
	if !commitIDPattern.MatchString(fromID) {
		return nil, nil, "", errf("이력 ID를 확인하세요: %s", fromID)
	}
	if !commitIDPattern.MatchString(toID) {
		return nil, nil, "", errf("이력 ID를 확인하세요: %s", toID)
	}
	resolved, err := h.resolvePath(rel, "")
	if err != nil {
		return nil, nil, "", err
	}
	entries, err := h.History("", resolved, 200)
	if err != nil {
		return nil, nil, "", err
	}
	var fromEntry, toEntry *CommitEntry
	for i := range entries {
		if fromEntry == nil && strings.HasPrefix(entries[i].ID, fromID) {
			e := entries[i]
			fromEntry = &e
		}
		if toEntry == nil && strings.HasPrefix(entries[i].ID, toID) {
			e := entries[i]
			toEntry = &e
		}
	}
	if fromEntry == nil {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, fromID)
	}
	if toEntry == nil {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, toID)
	}
	if fromEntry.ID == toEntry.ID {
		return fromEntry, toEntry, "", nil
	}
	diff, err := h.git(nil, "diff", "--no-color", "--no-ext-diff", "--no-renames", fromEntry.ID, toEntry.ID, "--", resolved)
	return fromEntry, toEntry, diff, err
}

func (h Home) RevertCommit(id string) (*CommitEntry, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, errf("이력 ID를 확인하세요: %s", id)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	entry, _, err := h.CommitDiff(id)
	if err != nil {
		return nil, err
	}
	if err := h.revert(entry.ID, "이력 되돌림: "+entry.Subject); err != nil {
		return nil, errf("%w. 이 변경 뒤에 같은 문서가 다시 바뀌어 되돌릴 수 없습니다. 문서를 직접 수정하세요", ErrConflict)
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	logPath, err := h.appendLog("Reverted `" + entry.ID[:10] + "` (" + entry.Subject + ")")
	if err != nil {
		return nil, err
	}
	if err := h.commit("목차 갱신", append(synced, logPath)...); err != nil {
		return nil, err
	}
	return entry, nil
}

type AttentionItem struct {
	Path        string `json:"path"`
	Space       string `json:"space"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Trust       string `json:"trust"`
	Status      string `json:"status,omitempty"`
	Demoted     bool   `json:"demoted,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
	StaleAfter  string `json:"stale_after,omitempty"`
	GeneratedBy string `json:"generated_by,omitempty"`
	GeneratedAt string `json:"generated_at,omitempty"`
}

type AttentionReport struct {
	Items   []AttentionItem `json:"items"`
	Skills  []SkillUpdate   `json:"skills"`
	History []CommitEntry   `json:"history,omitempty"`
}

func (r *AttentionReport) Count() int { return len(r.Items) + len(r.Skills) }

func (h Home) Attention(scope Scope) (*AttentionReport, error) {
	view, err := h.Load(scope)
	if err != nil {
		return nil, err
	}
	items := []AttentionItem{}
	for _, doc := range view.Docs {
		if !doc.NeedsAttention() {
			continue
		}
		item := AttentionItem{
			Path:        doc.Path,
			Space:       spaceName(doc.Space),
			Type:        doc.Type,
			Title:       doc.Title,
			Description: doc.Description,
			Trust:       doc.Trust,
			Status:      doc.Status,
			Demoted:     doc.Demoted,
			Stale:       doc.Stale,
			StaleAfter:  doc.StaleAfter,
		}
		if doc.Generated != nil {
			item.GeneratedBy = doc.Generated.By
			item.GeneratedAt = doc.Generated.At
		}
		items = append(items, item)
	}
	skills, err := h.SkillUpdates()
	if err != nil {
		return nil, err
	}
	return &AttentionReport{Items: items, Skills: skills}, nil
}
