package ctm

import (
	"bytes"
	"fmt"
	"os"
	"strings"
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

// checkpoint records only this path on top of the latest committed tree.
func (h *History) checkpoint(path string, content []byte, exists bool, message string) (revision string, err error) {
	defer func() {
		h.status.LastError = nil
		if err != nil {
			h.status.LastError = ptr(err.Error())
		}
	}()
	head, err := h.head()
	if err != nil {
		return "", err
	}
	tree := head
	if tree == "" {
		tree = "--empty"
	}
	if _, err = h.run(nil, "read-tree", tree); err != nil {
		return "", err
	}
	entry := "0 " + strings.Repeat("0", 40) + "\t" + path + "\x00"
	if exists {
		blob, e := h.run(content, "hash-object", "-w", "--stdin")
		if e != nil {
			return "", e
		}
		entry = fmt.Sprintf("100644 %s\t%s\x00", strings.TrimSpace(string(blob)), path)
	}
	if _, err = h.run([]byte(entry), "update-index", "-z", "--index-info"); err != nil {
		return "", err
	}
	revision, _, err = h.commit(message)
	return revision, err
}

// Restore serializes against snapshots and in-app writes, preserves the
// current bytes before overwriting, and never rewinds the history branch.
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
	result.BeforeRevision, e = h.checkpoint(path, current, !missing, "문서 복원 전 기록")
	if e != nil {
		return result, e
	}
	e = h.files.replaceLocked(path, string(content))
	if e != nil {
		return result, e
	}
	result.Changed = true
	result.RecordedRevision, e = h.checkpoint(path, content, true, "문서 복원")
	if e != nil {
		result.Warning = ptr("문서는 복원했지만 복원 기록을 남기지 못했습니다. 다음 자동 기록 때 다시 시도합니다.")
	}
	return result, nil
}
