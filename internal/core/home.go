package core

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/gofrs/flock"
)

const (
	Version    = "0.3.0"
	OKFVersion = "0.3"
)

var errf = fmt.Errorf

var (
	ErrNotFound    = errors.New("대상을 찾을 수 없습니다")
	ErrInvalidPath = errors.New("경로를 확인하세요")
	ErrConflict    = errors.New("다른 곳에서 내용이 바뀌었습니다")
	ErrDoneBlocked = errors.New("미완료 항목이 남아 있어 완료할 수 없습니다")
)

type ConflictError struct {
	Message   string
	Conflicts []string
}

func (e *ConflictError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = ErrConflict.Error()
	}
	if len(e.Conflicts) == 0 {
		return msg
	}
	return fmt.Sprintf("%s (%s)", msg, strings.Join(e.Conflicts, ", "))
}

func (e *ConflictError) Unwrap() error {
	return ErrConflict
}

type BlockingItem struct {
	Kind   string `json:"kind"`
	ID     string `json:"id,omitempty"`
	Status string `json:"status,omitempty"`
	Text   string `json:"text"`
}

type DoneBlockedError struct {
	Target  string         `json:"target"`
	Message string         `json:"message"`
	Items   []BlockingItem `json:"items"`
}

func (e *DoneBlockedError) Error() string {
	msg := strings.TrimSpace(e.Message)
	if msg == "" {
		msg = ErrDoneBlocked.Error()
	}
	if len(e.Items) == 0 {
		return msg
	}
	lines := make([]string, 0, len(e.Items))
	for _, item := range e.Items {
		switch item.Kind {
		case "open_question":
			lines = append(lines, "- [ ] "+item.ID+": "+item.Text)
		case "open_task":
			lines = append(lines, fmt.Sprintf("- %s [%s] %s", item.ID, item.Status, item.Text))
		default:
			lines = append(lines, "- [ ] "+item.Text)
		}
	}
	return msg + ":\n" + strings.Join(lines, "\n")
}

func (e *DoneBlockedError) Unwrap() error {
	return ErrDoneBlocked
}

const (
	LayerKnowledge = "knowledge"
	LayerSpecs     = "specs"
	LayerTasks     = "tasks"

	knowledgeRoot = "knowledge"
	specsRoot     = "specs"
	tasksRoot     = "tasks"
)

type Home struct{ Dir string }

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
	dir, err := expandHome(dir)
	if err != nil {
		return Home{}, err
	}
	dir, err = filepath.Abs(dir)
	return Home{Dir: dir}, err
}

func expandHome(p string) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(user, strings.TrimPrefix(p, "~")), nil
}

func (h Home) path(rel string) string { return filepath.Join(h.Dir, filepath.FromSlash(rel)) }
func (h Home) state(name string) string {
	return filepath.Join(h.Dir, ".ctm", filepath.FromSlash(name))
}

const ignoreRules = "/.ctm/\n/skills/vendor/\n"

func (h Home) Open() error {
	for _, dir := range []string{
		knowledgeRoot + "/shared",
		knowledgeRoot + "/workspaces",
		specsRoot,
		tasksRoot,
		"skills/own",
		"skills/vendor",
		".ctm",
	} {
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
			if err := h.initOKFFiles(); err != nil {
				return err
			}
			if _, err := h.git(nil, "init", "-q", "-b", "main"); err != nil {
				return err
			}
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

func (h Home) initOKFFiles() error {
	rootIndex := knowledgeRoot + "/index.md"
	if _, err := os.Stat(h.path(rootIndex)); os.IsNotExist(err) {
		if err := writeFile(h.path(rootIndex), renderRootIndex(nil)); err != nil {
			return err
		}
	}
	sharedIndex := knowledgeRoot + "/shared/index.md"
	if _, err := os.Stat(h.path(sharedIndex)); os.IsNotExist(err) {
		if err := writeFile(h.path(sharedIndex), renderDirIndex("Shared", nil, nil)); err != nil {
			return err
		}
	}
	logPath := knowledgeRoot + "/log.md"
	if _, err := os.Stat(h.path(logPath)); os.IsNotExist(err) {
		if err := writeFile(h.path(logPath), "# Log\n"); err != nil {
			return err
		}
	}
	return nil
}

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

func ValidateSpecID(name string) error {
	valid := name != "" && name != "." && name != ".."
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return errf("스펙 ID에는 문자, 숫자, '-'와 '_'를 사용하세요: %s", name)
	}
	return nil
}

func knowledgeSpaceRoot(space string) string {
	if space == "" {
		return knowledgeRoot + "/shared"
	}
	return knowledgeRoot + "/workspaces/" + space
}

func specSpaceRoot(space string) string {
	return specsRoot + "/" + space
}

func specDir(space, slug string) string {
	return specSpaceRoot(space) + "/" + slug
}

func specDocPath(space, slug string) string {
	return specDir(space, slug) + "/spec.md"
}

func specTasksDir(space, slug string) string {
	return specDir(space, slug) + "/" + tasksRoot
}

func taskSpecSlugFromPath(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) >= 5 && parts[0] == specsRoot && ValidateWorkspace(parts[1]) == nil && ValidateSpecID(parts[2]) == nil && parts[3] == tasksRoot {
		return parts[2]
	}
	return ""
}

func taskSpaceRoot(space string) string {
	return tasksRoot + "/" + space
}

func spaceName(space string) string {
	if space == "" {
		return "shared"
	}
	return space
}

func (h Home) ensureSpace(space string) error {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return err
		}
		if err := os.MkdirAll(h.path(specSpaceRoot(space)), 0755); err != nil {
			return err
		}
		if err := os.MkdirAll(h.path(taskSpaceRoot(space)), 0755); err != nil {
			return err
		}
	}
	return os.MkdirAll(h.path(knowledgeSpaceRoot(space)), 0755)
}

func (h Home) Workspaces() ([]string, error) {
	seen := map[string]bool{}
	for _, base := range []string{knowledgeRoot + "/workspaces", specsRoot, tasksRoot} {
		entries, err := os.ReadDir(h.path(base))
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		for _, entry := range entries {
			if entry.IsDir() && ValidateWorkspace(entry.Name()) == nil {
				seen[entry.Name()] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

type Scope struct {
	All    bool
	Spaces []string
}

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
			return scope, errf("범위(scope)에 워크스페이스 이름, shared 또는 all을 지정하세요")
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

func ParseSpace(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "shared" {
		return "", nil
	}
	if text == "" || text == "all" || strings.Contains(text, ",") {
		return "", errf("범위(scope)에 워크스페이스 하나 또는 shared를 지정하세요")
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

func isReservedOKF(rel string) bool {
	if !strings.HasPrefix(rel, knowledgeRoot+"/") {
		return false
	}
	base := path.Base(rel)
	return base == "index.md" || base == "log.md"
}

func locate(rel string) (space, layer, rest string, ok bool) {
	parts := strings.Split(rel, "/")
	switch {
	case len(parts) >= 3 && parts[0] == knowledgeRoot && parts[1] == "shared":
		if isReservedOKF(rel) {
			return "", "", "", false
		}
		return "", LayerKnowledge, strings.Join(parts[2:], "/"), true
	case len(parts) >= 4 && parts[0] == knowledgeRoot && parts[1] == "workspaces" && ValidateWorkspace(parts[2]) == nil:
		if isReservedOKF(rel) {
			return "", "", "", false
		}
		return parts[2], LayerKnowledge, strings.Join(parts[3:], "/"), true
	case len(parts) >= 5 && parts[0] == specsRoot && ValidateWorkspace(parts[1]) == nil && ValidateSpecID(parts[2]) == nil && parts[3] == tasksRoot:
		return parts[1], LayerTasks, strings.Join(parts[4:], "/"), true
	case len(parts) >= 4 && parts[0] == specsRoot && ValidateWorkspace(parts[1]) == nil && ValidateSpecID(parts[2]) == nil:
		return parts[1], LayerSpecs, strings.Join(parts[2:], "/"), true
	case len(parts) >= 3 && parts[0] == tasksRoot && ValidateWorkspace(parts[1]) == nil:
		return parts[1], LayerTasks, strings.Join(parts[2:], "/"), true
	}
	return "", "", "", false
}

func cleanRelative(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || filepath.IsAbs(rel) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func isMarkdown(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	return ext == ".md" || ext == ".markdown"
}

func documentPath(rel string) bool {
	_, _, rest, ok := locate(rel)
	return ok && rest != "" && cleanRelative(rel) && isMarkdown(rel)
}

func readablePath(rel string) bool {
	return documentPath(rel) || (cleanRelative(rel) && isReservedOKF(rel))
}

func reviewed(rel string) bool {
	return cleanRelative(rel) && strings.HasPrefix(rel, "skills/own/")
}

func (h Home) Info() map[string]any {
	return map[string]any{
		"version":     Version,
		"okf_version": OKFVersion,
		"home":        h.Dir,
		"knowledge":   h.path(knowledgeRoot),
		"shared":      h.path(knowledgeRoot + "/shared"),
		"workspaces":  h.path(knowledgeRoot + "/workspaces"),
		"specs":       h.path(specsRoot),
		"tasks":       h.path(tasksRoot),
		"skills":      h.path("skills"),
	}
}
