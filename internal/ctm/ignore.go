package ctm

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

const ignoreFilename = ".gitignore"

var ErrInvalidIgnoreText = errors.New(".gitignore는 UTF-8 텍스트로 저장해 주세요")
var ErrHistoryExcluded = errors.New("변경 이력에서 제외된 문서입니다")

func validIgnoreText(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0)
}

func readIgnoreFile(filename string) (string, fs.FileMode, error) {
	info, err := os.Lstat(filename)
	if errors.Is(err, os.ErrNotExist) {
		return "", 0600, nil
	}
	if err != nil {
		return "", 0, err
	}
	if !info.Mode().IsRegular() {
		return "", 0, ErrInvalidPath
	}
	raw, err := os.ReadFile(filename)
	if err != nil {
		return "", 0, err
	}
	text := string(raw)
	if !validIgnoreText(text) {
		return "", 0, ErrInvalidIgnoreText
	}
	return text, info.Mode().Perm(), nil
}

type ignoreDocument struct {
	Text    string `json:"text"`
	Version string `json:"version"`
}

func (m *MemoryService) ignoreFile(workspace string) (string, error) {
	if workspace == "" {
		return filepath.Join(m.files.root, ignoreFilename), nil
	}
	if err := ValidateWorkspace(workspace); err != nil {
		return "", ErrInvalidPath
	}
	dir, err := m.files.path("workspaces/" + workspace)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(dir)
	if errors.Is(err, os.ErrNotExist) || err == nil && !info.IsDir() {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, ignoreFilename), nil
}

func (m *MemoryService) ignoreDocument(workspace string) (ignoreDocument, error) {
	filename, err := m.ignoreFile(workspace)
	if err != nil {
		return ignoreDocument{}, err
	}
	text, _, err := readIgnoreFile(filename)
	return ignoreDocument{Text: text, Version: FileVersion(text)}, err
}

func (m *MemoryService) saveIgnore(workspace, text, version string) (ignoreDocument, error) {
	if !validIgnoreText(text) {
		return ignoreDocument{}, ErrInvalidIgnoreText
	}
	m.files.mu.Lock()
	defer m.files.mu.Unlock()
	filename, err := m.ignoreFile(workspace)
	if err != nil {
		return ignoreDocument{}, err
	}
	current, mode, err := readIgnoreFile(filename)
	if err != nil {
		return ignoreDocument{}, err
	}
	if FileVersion(current) != version {
		return ignoreDocument{}, ErrConflict
	}
	if text != current {
		if err := atomicDocumentWrite(filename, text, mode); err != nil {
			return ignoreDocument{}, err
		}
	}
	return ignoreDocument{Text: text, Version: FileVersion(text)}, nil
}
