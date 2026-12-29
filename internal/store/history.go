package store

import (
	"errors"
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
	changes, err := s.revChanges(target)
	if err != nil {
		return nil, "", err
	}
	diff, err := s.revChangesDiff(changes, "")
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
	changes, err := s.revChanges(target)
	if err != nil {
		return nil, "", err
	}
	diff, err := s.revChangesDiff(changes, resolved)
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
	revs, err := s.listRevs()
	if err != nil {
		return nil, nil, "", err
	}
	var fromRev, toRev *revision
	for _, r := range revs {
		if fromRev == nil && (r.ID == fromID || strings.HasPrefix(r.ID, fromID)) {
			fromRev = r
		}
		if toRev == nil && (r.ID == toID || strings.HasPrefix(r.ID, toID)) {
			toRev = r
		}
	}
	if fromRev == nil {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, fromID)
	}
	if toRev == nil {
		return nil, nil, "", errf("%w: 이력 %s", ErrNotFound, toID)
	}
	fromEntry := revToEntry(fromRev)
	toEntry := revToEntry(toRev)
	if fromRev.ID == toRev.ID {
		return &fromEntry, &toEntry, "", nil
	}
	headTree, err := s.loadHeadTree()
	if err != nil {
		return nil, nil, "", err
	}
	fh, fOk := s.fileHashAt(revs, fromRev, resolved, headTree)
	th, tOk := s.fileHashAt(revs, toRev, resolved, headTree)
	if fOk == tOk && fh == th {
		return &fromEntry, &toEntry, "", nil
	}
	var fromContent, toContent string
	if fOk {
		fromContent, _, _ = s.getObject(fh)
	}
	if tOk {
		toContent, _, _ = s.getObject(th)
	}
	diff := UnifiedDiff(resolved, fromContent, toContent, fOk, tOk)
	return &fromEntry, &toEntry, diff, nil
}

func (s Store) RevertCommit(id string, force bool, afterRevert func() ([]string, error)) (*CommitEntry, error) {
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
	if err := s.Revert(entry.ID, "이력 되돌림: "+entry.Subject, force); err != nil {
		if errors.Is(err, ErrConflict) {
			return nil, errf("%w. 이 변경 뒤에 같은 문서가 다시 바뀌어 되돌릴 수 없습니다. --force로 강제 되돌리거나 문서를 직접 수정하세요", err)
		}
		return nil, err
	}
	if afterRevert != nil {
		if _, err := afterRevert(); err != nil {
			return nil, err
		}
	}
	return entry, nil
}
