package ctm

import (
	"errors"
	"os"
	"path/filepath"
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
	if _, _, e = h.capture(path, "삭제 전 기록"); e != nil {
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
	if _, _, e = h.capture(path, "문서 삭제"); e != nil {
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
