package store

import (
	"regexp"
	"strings"
)

type CommitEntry struct {
	ID      string   `json:"id"`
	At      int64    `json:"at"`
	Subject string   `json:"subject"`
	Body    string   `json:"body,omitempty"`
	Paths   []string `json:"paths"`
}

var commitIDPattern = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

func revToEntry(r *revision) CommitEntry {
	paths := make([]string, len(r.Paths))
	copy(paths, r.Paths)
	return CommitEntry{
		ID:      r.ID,
		At:      r.At,
		Subject: r.Subject,
		Body:    r.Body,
		Paths:   paths,
	}
}

func (s Store) History(space, rel string, limit int) ([]CommitEntry, error) {
	if limit <= 0 {
		limit = 20
	}
	filterPath := ""
	if rel != "" {
		resolved, err := s.ResolvePath(rel, space)
		if err != nil {
			return nil, err
		}
		filterPath = resolved
	}
	revs, err := s.listRevs()
	if err != nil {
		return nil, err
	}
	entries := []CommitEntry{}
	for _, r := range revs {
		if filterPath != "" {
			if !contains(r.Paths, filterPath) {
				continue
			}
		} else {
			matched := false
			for _, p := range r.Paths {
				if strings.HasPrefix(p, KnowledgeRoot+"/") {
					matched = true
					break
				}
			}
			if !matched {
				continue
			}
		}
		entries = append(entries, revToEntry(r))
		if len(entries) >= limit {
			break
		}
	}
	return entries, nil
}

func (s Store) CommitDiff(id string) (*CommitEntry, string, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, "", errf("이력 ID를 확인하세요: %s", id)
	}
	target, ok, err := s.loadRevByID(id)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errf("%w: 이력 %s", ErrNotFound, id)
	}
	parentTree := map[string]string{}
	if target.Parent != "" {
		parent, found, err := s.loadRevByID(target.Parent)
		if err != nil {
			return nil, "", err
		}
		if found {
			parentTree = parent.Tree
		}
	}
	diff, err := s.revTreeDiff(parentTree, target.Tree, "")
	if err != nil {
		return nil, "", err
	}
	entry := revToEntry(target)
	return &entry, diff, nil
}

func (s Store) DocCommitDiff(rel, id string) (*CommitEntry, string, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, "", errf("이력 ID를 확인하세요: %s", id)
	}
	resolved, err := s.ResolvePath(rel, "")
	if err != nil {
		return nil, "", err
	}
	target, ok, err := s.loadRevByID(id)
	if err != nil {
		return nil, "", err
	}
	if !ok {
		return nil, "", errf("%w: 이력 %s", ErrNotFound, id)
	}
	parentTree := map[string]string{}
	if target.Parent != "" {
		parent, found, err := s.loadRevByID(target.Parent)
		if err != nil {
			return nil, "", err
		}
		if found {
			parentTree = parent.Tree
		}
	}
	diff, err := s.revTreeDiff(parentTree, target.Tree, resolved)
	if err != nil {
		return nil, "", err
	}
	entry := revToEntry(target)
	return &entry, diff, nil
}

func (s Store) DocRangeDiff(rel, fromID, toID string) (*CommitEntry, *CommitEntry, string, error) {
	if !commitIDPattern.MatchString(fromID) {
		return nil, nil, "", errf("이력 ID를 확인하세요: %s", fromID)
	}
	if !commitIDPattern.MatchString(toID) {
		return nil, nil, "", errf("이력 ID를 확인하세요: %s", toID)
	}
	resolved, err := s.ResolvePath(rel, "")
	if err != nil {
		return nil, nil, "", err
	}
	fromRev, ok, err := s.loadRevByID(fromID)
	if err != nil {
		return nil, nil, "", err
	}
	if !ok {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, fromID)
	}
	toRev, ok, err := s.loadRevByID(toID)
	if err != nil {
		return nil, nil, "", err
	}
	if !ok {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, toID)
	}
	fromEntry := revToEntry(fromRev)
	toEntry := revToEntry(toRev)
	if fromRev.ID == toRev.ID {
		return &fromEntry, &toEntry, "", nil
	}
	diff, err := s.revTreeDiff(fromRev.Tree, toRev.Tree, resolved)
	if err != nil {
		return nil, nil, "", err
	}
	return &fromEntry, &toEntry, diff, nil
}

func (s Store) RevertCommit(id string, afterRevert func() ([]string, error)) (*CommitEntry, error) {
	if !commitIDPattern.MatchString(id) {
		return nil, errf("이력 ID를 확인하세요: %s", id)
	}
	unlock, err := s.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	entry, _, err := s.CommitDiff(id)
	if err != nil {
		return nil, err
	}
	if err := s.Revert(entry.ID, "이력 되돌림: "+entry.Subject); err != nil {
		return nil, errf("%w. 이 변경 뒤에 같은 문서가 다시 바뀌어 되돌릴 수 없습니다. 문서를 직접 수정하세요", ErrConflict)
	}
	if afterRevert != nil {
		synced, err := afterRevert()
		if err != nil {
			return nil, err
		}
		if len(synced) > 0 {
			if err := s.Commit("목차 갱신", synced...); err != nil {
				return nil, err
			}
		}
	}
	return entry, nil
}
