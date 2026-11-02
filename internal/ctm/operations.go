package ctm

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

var ErrProtectedPath = errors.New("이 위치에서는 생성하거나 삭제할 수 없습니다")

type FileMutation struct {
	Path    string  `json:"path"`
	Type    string  `json:"type"`
	Warning *string `json:"warning"`
}

func (f *MemoryFiles) mutablePath(name string) (string, error) {
	if name == "" || name == "shared" || name == "workspaces" {
		return "", ErrProtectedPath
	}
	return f.path(name)
}
func (f *MemoryFiles) CreateDirectory(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	p, e := f.mutablePath(name)
	if e != nil {
		return e
	}
	info, e := os.Stat(filepath.Dir(p))
	if os.IsNotExist(e) {
		return ErrNotFound
	}
	if e != nil {
		return e
	}
	if !info.IsDir() {
		return ErrInvalidPath
	}
	if e = os.Mkdir(p, 0755); os.IsExist(e) {
		return ErrExists
	}
	return e
}
func (f *MemoryFiles) deleteTarget(name string) (string, string, error) {
	p, e := f.mutablePath(name)
	if e != nil {
		return "", "", e
	}
	info, e := os.Lstat(p)
	if os.IsNotExist(e) {
		return "", "", ErrNotFound
	}
	if e != nil {
		return "", "", e
	}
	if info.IsDir() {
		return p, "directory", nil
	}
	if !info.Mode().IsRegular() {
		return "", "", ErrInvalidPath
	}
	if _, e = f.document(name); e != nil {
		return "", "", e
	}
	return p, "file", nil
}

// checkpointSelection updates only the selected path and its descendants.
func (h *History) checkpointSelection(path string, documents map[string][]byte, message string) (err error) {
	defer func() {
		h.status.LastError = nil
		if err != nil {
			h.status.LastError = ptr(err.Error())
		}
	}()
	head, err := h.head()
	if err != nil {
		return err
	}
	tree := head
	if tree == "" {
		tree = "--empty"
	}
	if _, err = h.run(nil, "read-tree", tree); err != nil {
		return err
	}
	tracked, err := h.run(nil, "ls-files", "-z", "--", path)
	if err != nil {
		return err
	}
	var entries bytes.Buffer
	for _, name := range strings.Split(string(tracked), "\x00") {
		if name != "" {
			fmt.Fprintf(&entries, "0 %s\t%s\x00", strings.Repeat("0", 40), name)
		}
	}
	for name, content := range documents {
		blob, e := h.run(content, "hash-object", "-w", "--stdin")
		if e != nil {
			return e
		}
		fmt.Fprintf(&entries, "100644 %s\t%s\x00", strings.TrimSpace(string(blob)), name)
	}
	if _, err = h.run(entries.Bytes(), "update-index", "-z", "--index-info"); err != nil {
		return err
	}
	_, _, err = h.commit(message)
	return err
}
func (h *History) Delete(path string) (FileMutation, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files.mu.Lock()
	defer h.files.mu.Unlock()
	result := FileMutation{Path: path}
	p, kind, e := h.files.deleteTarget(path)
	if e != nil {
		return result, e
	}
	result.Type = kind
	documents := map[string][]byte{}
	e = filepath.WalkDir(p, func(current string, entry fs.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if strings.HasPrefix(entry.Name(), ".") {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		rel, e := filepath.Rel(h.root, current)
		if e != nil {
			return e
		}
		rel = filepath.ToSlash(rel)
		if _, e = h.files.document(rel); e != nil {
			if errors.Is(e, ErrInvalidPath) {
				return nil
			}
			return e
		}
		documents[rel], e = os.ReadFile(current)
		return e
	})
	if e != nil {
		return result, e
	}
	if e = h.checkpointSelection(path, documents, "삭제 전 기록"); e != nil {
		return result, e
	}
	// Revalidate confinement before removal; nested symlinks are not followed.
	p, kind, e = h.files.deleteTarget(path)
	if e != nil {
		return result, e
	}
	if kind == "directory" {
		e = os.RemoveAll(p)
	} else {
		e = os.Remove(p)
	}
	if e != nil {
		return result, e
	}
	if e = h.checkpointSelection(path, nil, "문서 삭제"); e != nil {
		result.Warning = ptr("삭제했지만 이력을 갱신하지 못했어요. 다음 자동 기록 때 다시 시도해요.")
	}
	return result, nil
}
func (m *MemoryService) CreateDirectory(path string) (FileMutation, error) {
	result := FileMutation{Path: path, Type: "directory"}
	if e := m.files.CreateDirectory(path); e != nil {
		return result, e
	}
	if _, e := m.Refresh(); e != nil {
		result.Warning = ptr("폴더를 만들었지만 화면을 갱신하지 못했어요. 새로고침해 주세요.")
	}
	return result, nil
}
func (m *MemoryService) DeleteEntry(path string) (FileMutation, error) {
	result, e := m.history.Delete(path)
	if e != nil {
		return result, e
	}
	if _, e = m.Refresh(); e != nil {
		result.Warning = ptr("삭제했지만 화면을 갱신하지 못했어요. 새로고침해 주세요.")
	}
	return result, nil
}
