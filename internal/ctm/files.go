package ctm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

var ErrInvalidPath = errors.New("경로 오류")
var ErrNotFound = errors.New("문서 없음")
var ErrExists = errors.New("이름 중복")
var ErrConflict = errors.New("변경 충돌")

type Entry struct {
	Path       string `json:"path"`
	Type       string `json:"type"`
	SizeBytes  *int64 `json:"size_bytes"`
	ModifiedAt *int64 `json:"modified_at"`
}
type MemoryFiles struct {
	root string
	mu   sync.Mutex
}

func NewMemoryFiles(root string) (*MemoryFiles, error) {
	p, e := filepath.EvalSymlinks(root)
	if e != nil {
		return nil, e
	}
	return &MemoryFiles{root: p}, nil
}
func (f *MemoryFiles) path(name string) (string, error) {
	if strings.Contains(name, "\\") || filepath.IsAbs(name) {
		return "", ErrInvalidPath
	}
	parts := strings.Split(name, "/")
	if name != "" {
		if parts[0] != "shared" && parts[0] != "workspaces" {
			return "", ErrInvalidPath
		}
		if parts[0] == "workspaces" && len(parts) > 1 {
			if e := ValidateWorkspace(parts[1]); e != nil {
				return "", ErrInvalidPath
			}
		}
	}
	p := f.root
	if name != "" {
		for _, part := range parts {
			if part == "" || strings.HasPrefix(part, ".") {
				return "", ErrInvalidPath
			}
			p = filepath.Join(p, part)
			info, e := os.Lstat(p)
			if e != nil && !os.IsNotExist(e) {
				return "", e
			}
			if e == nil && info.Mode()&os.ModeSymlink != 0 {
				return "", ErrInvalidPath
			}
		}
	}
	return p, nil
}
func (f *MemoryFiles) document(name string) (string, error) {
	p, e := f.path(name)
	if e != nil {
		return "", e
	}
	ps := strings.Split(name, "/")
	ext := filepath.Ext(p)
	if !((ps[0] == "shared" && len(ps) >= 2) || (ps[0] == "workspaces" && len(ps) >= 3)) || (ext != ".md" && ext != ".markdown") {
		return "", ErrInvalidPath
	}
	return p, nil
}
func (f *MemoryFiles) List(name string) ([]Entry, error) {
	p, e := f.path(name)
	if e != nil {
		return nil, e
	}
	items, e := os.ReadDir(p)
	if os.IsNotExist(e) {
		return nil, ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	out := []Entry{}
	for _, item := range items {
		if strings.HasPrefix(item.Name(), ".") || item.Type()&os.ModeSymlink != 0 {
			continue
		}
		rel := item.Name()
		if name != "" {
			rel = name + "/" + rel
		}
		if _, e = f.path(rel); e != nil {
			continue
		}
		if !item.IsDir() {
			if _, e = f.document(rel); e != nil {
				continue
			}
			if !item.Type().IsRegular() {
				continue
			}
		}
		info, e := item.Info()
		if e != nil {
			return nil, e
		}
		kind := "file"
		var size *int64
		if item.IsDir() {
			kind = "directory"
		} else {
			size = ptr(info.Size())
		}
		out = append(out, Entry{rel, kind, size, ptr(info.ModTime().UnixMilli())})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type == "directory"
		}
		return strings.ToLower(out[i].Path) < strings.ToLower(out[j].Path)
	})
	return out, nil
}
func FileVersion(s string) string {
	h := uint64(0xcbf29ce484222325)
	for i := 0; i < len(s); i++ {
		h = (h ^ uint64(s[i])) * 0x100000001b3
	}
	return fmt.Sprintf("%016x-%d", h, len(s))
}
func (f *MemoryFiles) Write(name, content string, expected *string, create bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.writeLocked(name, content, expected, create)
}
func (f *MemoryFiles) writeLocked(name, content string, expected *string, create bool) error {
	p, e := f.document(name)
	if e != nil {
		return e
	}
	var mode os.FileMode = 0644
	if !create {
		original, e := os.ReadFile(p)
		if os.IsNotExist(e) {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		if expected == nil || *expected != FileVersion(string(original)) {
			return ErrConflict
		}
		info, e := os.Stat(p)
		if e != nil {
			return e
		}
		mode = info.Mode().Perm()
	}
	if e = os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		return e
	}
	if create {
		f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if os.IsExist(e) {
			return ErrExists
		}
		if e != nil {
			return e
		}
		_, e = f.WriteString(content)
		ce := f.Close()
		if e != nil {
			return e
		}
		return ce
	}
	return atomicDocumentWrite(p, content, mode)
}

// replaceLocked applies an explicit restore to the path, including a file that
// was edited or recreated since the history screen was opened.
func (f *MemoryFiles) replaceLocked(name, content string) error {
	p, e := f.document(name)
	if e != nil {
		return e
	}
	mode := os.FileMode(0644)
	info, e := os.Stat(p)
	if e != nil && !os.IsNotExist(e) {
		return e
	}
	if e == nil {
		if !info.Mode().IsRegular() {
			return ErrInvalidPath
		}
		mode = info.Mode().Perm()
	}
	if e = os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		return e
	}
	return atomicDocumentWrite(p, content, mode)
}
func atomicDocumentWrite(p, content string, mode os.FileMode) error {
	tmp, e := os.CreateTemp(filepath.Dir(p), ".ctm-save-")
	if e != nil {
		return e
	}
	defer os.Remove(tmp.Name())
	if e = tmp.Chmod(mode); e == nil {
		_, e = tmp.WriteString(content)
	}
	ce := tmp.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	return os.Rename(tmp.Name(), p)
}
func (f *MemoryFiles) Asset(name string) ([]byte, error) {
	p, e := f.path(name)
	if e != nil {
		return nil, e
	}
	info, e := os.Stat(p)
	if os.IsNotExist(e) || e == nil && !info.Mode().IsRegular() {
		return nil, ErrNotFound
	}
	if e != nil {
		return nil, e
	}
	return os.ReadFile(p)
}
