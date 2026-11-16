// Package ctm keeps agent memory, tasks, and skills in one folder of plain
// files. The folder is a Git repository: what is committed is what passed
// review, and everything else waits for it.
package ctm

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/gofrs/flock"
)

const Version = "0.2.0"

var errf = fmt.Errorf

var (
	ErrNotFound    = errors.New("대상을 찾을 수 없습니다")
	ErrInvalidPath = errors.New("경로를 확인하세요")
	ErrConflict    = errors.New("다른 곳에서 내용이 바뀌었습니다")
)

// Memory is divided into layers by how often a document is read and who may
// change it. The folder decides the layer, so the rules need no per-file state.
const (
	LayerNotes = "notes" // reviewed knowledge: changes wait for approval
	LayerMemos = "memos" // unreviewed captures: added by command, never edited
	LayerTasks = "tasks" // in-flight work: freely rewritten, removed when done
)

var sharedLayers = []string{LayerNotes, LayerMemos}
var workspaceLayers = []string{LayerNotes, LayerMemos, LayerTasks}

// Home is the root folder that holds all memory, tasks, and skills.
type Home struct{ Dir string }

// Discover picks the home: an explicit path, then CTM_HOME, then ~/.ctm/home.
func Discover(explicit string) (Home, error) {
	dir := explicit
	if dir == "" {
		dir = os.Getenv("CTM_HOME")
	}
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return Home{}, err
		}
		dir = filepath.Join(user, ".ctm", "home")
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		user, err := os.UserHomeDir()
		if err != nil {
			return Home{}, err
		}
		dir = filepath.Join(user, strings.TrimPrefix(dir, "~"))
	}
	dir, err := filepath.Abs(dir)
	return Home{Dir: dir}, err
}

func (h Home) path(rel string) string { return filepath.Join(h.Dir, filepath.FromSlash(rel)) }
func (h Home) state(name string) string {
	return filepath.Join(h.Dir, ".ctm", filepath.FromSlash(name))
}

const ignoreRules = "/.ctm/\n/skills/vendor/\n"

// Open prepares the folders and the repository. It is cheap when they exist.
func (h Home) Open() error {
	for _, dir := range []string{"shared/notes", "shared/memos", "workspaces", "skills/own", "skills/vendor", ".ctm/tidy"} {
		if err := os.MkdirAll(h.path(dir), 0755); err != nil {
			return err
		}
	}
	ignore := h.path(".gitignore")
	current, err := os.ReadFile(ignore)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	missing := ""
	for _, rule := range strings.Split(strings.TrimSpace(ignoreRules), "\n") {
		if !strings.Contains("\n"+string(current)+"\n", "\n"+rule+"\n") {
			missing += rule + "\n"
		}
	}
	if missing != "" {
		if len(current) > 0 && !strings.HasSuffix(string(current), "\n") {
			missing = "\n" + missing
		}
		if err := os.WriteFile(ignore, append(current, missing...), 0644); err != nil {
			return err
		}
	}
	if _, err := os.Stat(h.path(".git")); err == nil && missing != "" {
		unlock, err := h.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		return h.commit("ctm 설정", ".gitignore")
	} else if os.IsNotExist(err) {
		unlock, err := h.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		if _, err := os.Stat(h.path(".git")); os.IsNotExist(err) {
			if _, err := h.git(nil, "init", "-q", "-b", "main"); err != nil {
				return err
			}
			// Whatever is already in the folder becomes the approved starting point.
			if _, err := h.git(nil, "add", "-A"); err != nil {
				return err
			}
			if _, err := h.git(nil, "commit", "-q", "--allow-empty", "-m", "ctm 시작"); err != nil {
				return err
			}
		}
	}
	return nil
}

// Lock serializes commands that write, so several agents can share one home.
func (h Home) Lock() (func(), error) {
	if err := os.MkdirAll(h.state(""), 0755); err != nil {
		return nil, err
	}
	lock := flock.New(h.state("lock"))
	if err := lock.Lock(); err != nil {
		return nil, err
	}
	return func() { _ = lock.Unlock() }, nil
}

func ValidateWorkspace(name string) error {
	valid := name != "" && name != "." && name != ".." && name != "shared" && name != "all"
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return errf("워크스페이스 이름에는 문자, 숫자, '-'와 '_'를 사용하세요: %s", name)
	}
	return nil
}

// spaceRoot maps a workspace ID, or "" for shared memory, to its folder.
func spaceRoot(space string) string {
	if space == "" {
		return "shared"
	}
	return "workspaces/" + space
}

func spaceName(space string) string {
	if space == "" {
		return "shared"
	}
	return space
}

func (h Home) ensureSpace(space string) error {
	layers := sharedLayers
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return err
		}
		layers = workspaceLayers
	}
	for _, layer := range layers {
		if err := os.MkdirAll(h.path(spaceRoot(space)+"/"+layer), 0755); err != nil {
			return err
		}
	}
	return nil
}

// Workspaces lists existing workspace IDs.
func (h Home) Workspaces() ([]string, error) {
	entries, err := os.ReadDir(h.path("workspaces"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	out := []string{}
	for _, entry := range entries {
		if entry.IsDir() && ValidateWorkspace(entry.Name()) == nil {
			out = append(out, entry.Name())
		}
	}
	return out, nil
}

// Scope selects the spaces a query looks at.
type Scope struct {
	All    bool
	Spaces []string // "" is shared memory
}

// ParseScope reads "all", "shared", a workspace ID, or a comma-separated list.
// A lone workspace also includes shared memory, which it is meant to reuse.
func ParseScope(text string) (Scope, error) {
	scope := Scope{}
	for _, value := range strings.Split(text, ",") {
		value = strings.TrimSpace(value)
		switch value {
		case "all":
			scope.All = true
		case "shared":
			scope.Spaces = appendUnique(scope.Spaces, "")
		case "":
			return scope, errf("--scope에 워크스페이스 이름, shared 또는 all을 지정하세요")
		default:
			if err := ValidateWorkspace(value); err != nil {
				return scope, err
			}
			scope.Spaces = appendUnique(scope.Spaces, value)
		}
	}
	if len(scope.Spaces) == 1 && scope.Spaces[0] != "" {
		scope.Spaces = append(scope.Spaces, "")
	}
	return scope, nil
}

// ParseSpace reads the single space that a writing command targets.
func ParseSpace(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "shared" {
		return "", nil
	}
	if text == "" || text == "all" || strings.Contains(text, ",") {
		return "", errf("--scope에 워크스페이스 하나 또는 shared를 지정하세요")
	}
	return text, ValidateWorkspace(text)
}

func (s Scope) includes(space string) bool { return s.All || contains(s.Spaces, space) }

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func appendUnique(items []string, value string) []string {
	if contains(items, value) {
		return items
	}
	return append(items, value)
}

// locate splits a home-relative path into its space, layer, and the rest.
func locate(path string) (space, layer, rest string, ok bool) {
	parts := strings.Split(path, "/")
	switch {
	case len(parts) >= 2 && parts[0] == "shared" && contains(sharedLayers, parts[1]):
		return "", parts[1], strings.Join(parts[2:], "/"), true
	case len(parts) >= 3 && parts[0] == "workspaces" && ValidateWorkspace(parts[1]) == nil && contains(workspaceLayers, parts[2]):
		return parts[1], parts[2], strings.Join(parts[3:], "/"), true
	}
	return "", "", "", false
}

func cleanRelative(path string) bool {
	if path == "" || strings.Contains(path, "\\") || filepath.IsAbs(path) {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

// documentPath reports whether a path names a Markdown document in a layer.
func documentPath(path string) bool {
	_, _, rest, ok := locate(path)
	ext := filepath.Ext(path)
	return ok && rest != "" && cleanRelative(path) && (ext == ".md" || ext == ".markdown")
}

// reviewed reports whether changes to a path wait for approval.
func reviewed(path string) bool {
	if !cleanRelative(path) {
		return false
	}
	if strings.HasPrefix(path, "skills/own/") {
		return true
	}
	_, layer, _, _ := locate(path)
	return documentPath(path) && (layer == LayerNotes || layer == LayerMemos)
}

// Info describes the home for people and for setup.
func (h Home) Info() map[string]any {
	return map[string]any{"version": Version, "home": h.Dir, "shared": h.path("shared"), "workspaces": h.path("workspaces"), "skills": h.path("skills")}
}
