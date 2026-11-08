package ctm

import (
	"bytes"
	"os"
	"unicode/utf8"
)

type HistoryRestore struct {
	Path             string  `json:"path"`
	RestoredFrom     string  `json:"restored_from"`
	BeforeRevision   string  `json:"before_revision"`
	RecordedRevision string  `json:"recorded_revision"`
	Changed          bool    `json:"changed"`
	Warning          *string `json:"warning"`
}

// Restore serializes against snapshots and in-app writes, preserves the
// current version before overwriting, and never rewinds the history branch.
func (h *History) Restore(path, revision string) (HistoryRestore, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files.mu.Lock()
	defer h.files.mu.Unlock()
	result := HistoryRestore{Path: path}
	p, e := h.files.document(path)
	if e != nil {
		return result, e
	}
	full, e := h.revision(revision)
	if e != nil {
		return result, e
	}
	content, exists, e := h.content(path, full)
	if e != nil {
		return result, e
	}
	if !exists {
		return result, errf("이 기록에는 문서가 없습니다. 내용이 있는 기록을 선택하세요")
	}
	if !utf8.Valid(content) {
		return result, errf("UTF-8 문서인 기록을 선택하세요")
	}
	result.RestoredFrom = full
	current, e := os.ReadFile(p)
	missing := os.IsNotExist(e)
	if e != nil && !missing {
		return result, e
	}
	if !missing && bytes.Equal(current, content) {
		result.RecordedRevision, e = h.head()
		return result, e
	}
	excluded, e := h.historyExcluded(path)
	if e != nil {
		return result, e
	}
	if excluded {
		return result, errf("%w. 제외 설정을 해제한 뒤 복원해 주세요", ErrHistoryExcluded)
	}
	result.BeforeRevision, _, e = h.capture(path, "문서 복원 전 기록")
	if e != nil {
		return result, e
	}
	e = h.files.replaceLocked(path, string(content))
	if e != nil {
		return result, e
	}
	result.Changed = true
	result.RecordedRevision, _, e = h.capture(path, "문서 복원")
	if e != nil {
		result.Warning = ptr("문서는 복원했지만 복원 기록을 남기지 못했습니다. 다음 자동 기록 때 다시 시도합니다.")
	}
	return result, nil
}
