package ctm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const historyRef = "refs/heads/history"
const historyInterval = 5 * time.Minute

type HistoryStatus struct {
	RecordedAt *int64  `json:"recorded_at"`
	LastError  *string `json:"last_error"`
}
type HistoryVersion struct {
	Revision   string `json:"revision"`
	RecordedAt int64  `json:"recorded_at"`
	Change     string `json:"change"`
}
type HistoryPage struct {
	Path       string           `json:"path"`
	Items      []HistoryVersion `json:"items"`
	NextCursor *int             `json:"next_cursor"`
	Pending    bool             `json:"pending"`
	Deleted    bool             `json:"deleted"`
	Status     HistoryStatus    `json:"status"`
}
type HistoryDocument struct {
	Path     string `json:"path"`
	Revision string `json:"revision"`
	Content  string `json:"content"`
	Exists   bool   `json:"exists"`
	Current  bool   `json:"current"`
}
type HistoryDifference struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
	Diff   string `json:"diff"`
}
type HistoryRequest struct {
	Operation string `json:"operation"`
	Path      string `json:"path"`
	Revision  string `json:"revision,omitempty"`
	Before    string `json:"before,omitempty"`
	After     string `json:"after,omitempty"`
	Limit     int    `json:"limit,omitempty"`
	Cursor    int    `json:"cursor,omitempty"`
}

// History owns a private Git repository. Its index and refs never touch a
// document directory's own Git repository.
type History struct {
	mu     sync.Mutex
	root   string
	dir    string
	git    string
	files  *MemoryFiles
	status HistoryStatus
	ctx    context.Context
	cancel context.CancelFunc
}

func OpenHistory(l Layout) (*History, error) {
	git, e := exec.LookPath("git")
	if e != nil {
		return nil, errf("문서 이력을 기록하려면 Git을 설치하세요")
	}
	files, e := NewMemoryFiles(l.Home)
	if e != nil {
		return nil, e
	}
	key := sha256.Sum256([]byte(files.root))
	ctx, cancel := context.WithCancel(context.Background())
	h := &History{root: files.root, dir: filepath.Join(l.System, "history", hex.EncodeToString(key[:])), git: git, files: files, ctx: ctx, cancel: cancel}
	if e = os.MkdirAll(h.dir, 0700); e == nil {
		_, e = h.run(nil, "init", "--initial-branch=history", "--object-format=sha1")
	}
	if e != nil {
		cancel()
		return nil, e
	}
	head, e := h.head()
	if e != nil {
		cancel()
		return nil, e
	}
	if head != "" {
		b, e := h.run(nil, "log", "-1", "--format=%ct", historyRef)
		if e != nil {
			cancel()
			return nil, e
		}
		at, e := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
		if e != nil {
			cancel()
			return nil, e
		}
		h.status.RecordedAt = &at
	}
	return h, nil
}
func (h *History) Close() { h.cancel() }
func (h *History) run(input []byte, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(h.ctx, 30*time.Second)
	defer cancel()
	prefix := []string{"--no-pager", "--git-dir=" + h.dir, "--work-tree=" + h.root, "-c", "core.hooksPath=" + filepath.Join(h.dir, "unused-hooks"), "-c", "core.autocrlf=false", "-c", "core.quotePath=false", "-c", "commit.gpgsign=false"}
	if args[0] != "check-ignore" {
		prefix = append(prefix, "--literal-pathspecs")
	}
	cmd := exec.CommandContext(ctx, h.git, append(prefix, args...)...)
	cmd.Dir = h.root
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") && !strings.HasPrefix(entry, "LC_ALL=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_ATTR_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0", "GIT_AUTHOR_NAME=CTM", "GIT_AUTHOR_EMAIL=ctm@localhost", "GIT_COMMITTER_NAME=CTM", "GIT_COMMITTER_EMAIL=ctm@localhost", "LC_ALL=C")
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, e := cmd.Output()
	if e != nil {
		var exit *exec.ExitError
		if args[0] == "check-ignore" && errors.As(e, &exit) && exit.ExitCode() == 1 {
			return nil, nil
		}
		return nil, errf("문서 이력 처리 실패 (%s): %w: %s", args[0], e, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
func (h *History) head() (string, error) {
	b, e := h.run(nil, "for-each-ref", "--format=%(objectname)", historyRef)
	return strings.TrimSpace(string(b)), e
}
func (h *History) Status() HistoryStatus {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.status
}

// Record publishes a commit only after staging succeeds.
func (h *History) Record() (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.files.mu.Lock()
	defer h.files.mu.Unlock()
	_, changed, err := h.capture("", "기억 자동 기록")
	return changed, err
}

// capture stages either all memory documents or only the selected subtree.
func (h *History) capture(scope, message string) (revision string, changed bool, err error) {
	defer func() {
		h.status.LastError = nil
		if err != nil {
			h.status.LastError = ptr(err.Error())
		}
	}()
	head, err := h.head()
	if err != nil {
		return "", false, err
	}
	tree := head
	if tree == "" {
		tree = "--empty"
	}
	if _, err := h.run(nil, "read-tree", tree); err != nil {
		return "", false, err
	}

	paths := []string{scope}
	if scope == "" {
		paths = []string{"shared", "workspaces"}
		for _, name := range paths {
			info, err := os.Lstat(filepath.Join(h.root, name))
			if err != nil {
				return "", false, err
			}
			if !info.IsDir() {
				return "", false, ErrInvalidPath
			}
		}
	}
	tracked, err := h.run(nil, append([]string{"ls-files", "-z", "--cached", "--"}, paths...)...)
	if err != nil {
		return "", false, err
	}
	untracked, err := h.run(nil, append([]string{"ls-files", "-z", "--others", "--exclude-standard", "--"}, paths...)...)
	if err != nil {
		return "", false, err
	}
	ignored, err := h.run(nil, append([]string{"ls-files", "-z", "--cached", "--ignored", "--exclude-standard", "--"}, paths...)...)
	if err != nil {
		return "", false, err
	}
	// Keep the last recorded version of paths now matched by Git ignore rules.
	gitExcluded := make(map[string]bool)
	for name := range strings.SplitSeq(string(ignored), "\x00") {
		gitExcluded[name] = true
	}

	var add, remove strings.Builder
	for _, group := range []struct {
		files   []byte
		tracked bool
	}{{tracked, true}, {untracked, false}} {
		for name := range strings.SplitSeq(string(group.files), "\x00") {
			if name == "" || gitExcluded[name] {
				continue
			}
			regular, err := h.regularDocument(name)
			if err != nil {
				return "", false, err
			}
			if regular {
				add.WriteString(name)
				add.WriteByte(0)
			} else if group.tracked {
				remove.WriteString(name)
				remove.WriteByte(0)
			}
		}
	}
	if remove.Len() > 0 {
		if _, err := h.run([]byte(remove.String()), "rm", "-q", "-f", "--cached", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", false, err
		}
	}
	if add.Len() > 0 {
		if _, err := h.run([]byte(add.String()), "add", "--chmod=-x", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
			return "", false, err
		}
	}
	if add.Len() == 0 && remove.Len() == 0 {
		return head, false, nil
	}
	return h.commit(message)
}

func (h *History) regularDocument(name string) (bool, error) {
	p, err := h.files.document(name)
	if errors.Is(err, ErrInvalidPath) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(p)
	if os.IsNotExist(err) {
		return false, nil
	}
	return err == nil && info.Mode().IsRegular(), err
}

func (h *History) historyExcluded(path string) (bool, error) {
	out, err := h.run([]byte(path+"\x00"), "check-ignore", "--no-index", "-z", "--stdin")
	return len(out) > 0, err
}

func (h *History) commit(message string) (revision string, changed bool, err error) {
	head, err := h.head()
	if err != nil {
		return "", false, err
	}
	tree, err := h.run(nil, "write-tree")
	if err != nil {
		return "", false, err
	}
	args := []string{"commit-tree", strings.TrimSpace(string(tree))}
	parent := ""
	if head != "" {
		oldTree, e := h.run(nil, "rev-parse", historyRef+"^{tree}")
		if e != nil {
			return "", false, e
		}
		if bytes.Equal(tree, oldTree) {
			return head, false, nil
		}
		oldHead, e := h.run(nil, "rev-parse", historyRef)
		if e != nil {
			return "", false, e
		}
		parent = strings.TrimSpace(string(oldHead))
		args = append(args, "-p", parent)
	}
	commit, err := h.run([]byte(message+"\n"), args...)
	if err != nil {
		return "", false, err
	}
	if _, err = h.run(nil, "update-ref", historyRef, strings.TrimSpace(string(commit)), parent); err != nil {
		return "", false, err
	}
	b, err := h.run(nil, "log", "-1", "--format=%ct", historyRef)
	if err != nil {
		return "", true, err
	}
	at, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return "", true, err
	}
	h.status.RecordedAt = &at
	return strings.TrimSpace(string(commit)), true, nil
}
func (h *History) revision(value string) (string, error) {
	if len(value) < 7 || len(value) > 40 {
		return "", errf("기록 목록에 나온 버전 ID를 지정하세요")
	}
	for _, c := range value {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return "", errf("기록 목록에 나온 버전 ID를 지정하세요")
		}
	}
	b, e := h.run(nil, "rev-parse", "--verify", value+"^{commit}")
	if e != nil {
		return "", ErrNotFound
	}
	full := strings.TrimSpace(string(b))
	if _, e = h.run(nil, "merge-base", "--is-ancestor", full, historyRef); e != nil {
		return "", ErrNotFound
	}
	return full, nil
}
func (h *History) blob(path, revision string) (string, error) {
	b, e := h.run(nil, "ls-tree", "-z", revision, "--", path)
	if e != nil || len(b) == 0 {
		return "", e
	}
	header, _, ok := strings.Cut(string(b), "\t")
	fields := strings.Fields(header)
	if !ok || len(fields) != 3 || fields[1] != "blob" || fields[0] != "100644" {
		return "", ErrInvalidPath
	}
	return fields[2], nil
}

func (h *History) content(path, revision string) ([]byte, bool, error) {
	blob, e := h.blob(path, revision)
	if e != nil || blob == "" {
		return nil, false, e
	}
	b, e := h.run(nil, "cat-file", "blob", blob)
	return b, e == nil, e
}
func (h *History) List(path string, limit, cursor int) (HistoryPage, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	page := HistoryPage{Path: path, Items: []HistoryVersion{}, Status: h.status}
	p, e := h.files.document(path)
	if e != nil {
		return page, e
	}
	if limit < 1 || limit > 1000 || cursor < 0 || cursor > 1000000 {
		return page, errf("기록 수는 1부터 1000까지 지정하세요")
	}
	current, e := os.ReadFile(p)
	page.Deleted = os.IsNotExist(e)
	if e != nil && !page.Deleted {
		return page, e
	}
	head, e := h.head()
	if e != nil {
		return page, e
	}
	blob := ""
	if head != "" {
		blob, e = h.blob(path, historyRef)
		if e != nil {
			return page, e
		}
	}
	excluded, e := h.historyExcluded(path)
	if e != nil {
		return page, e
	}
	if !excluded {
		switch {
		case page.Deleted:
			page.Pending = blob != ""
		case blob == "":
			page.Pending = true
		default:
			staged, e := h.run(current, "hash-object", "--path="+path, "--stdin")
			if e != nil {
				return page, e
			}
			page.Pending = strings.TrimSpace(string(staged)) != blob
		}
	}
	if head == "" {
		return page, nil
	}
	b, e := h.run(nil, "log", "--format=%H %ct", "--no-renames", "--max-count="+strconv.Itoa(limit+1), "--skip="+strconv.Itoa(cursor), historyRef, "--", path)
	if e != nil {
		return page, e
	}
	lines := strings.FieldsFunc(string(b), func(c rune) bool { return c == '\n' })
	if len(lines) > limit {
		page.NextCursor = ptr(cursor + limit)
		lines = lines[:limit]
	}
	for _, line := range lines {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			return page, errf("문서 이력 응답 오류")
		}
		at, e := strconv.ParseInt(fields[1], 10, 64)
		if e != nil {
			return page, e
		}
		change, e := h.run(nil, "diff-tree", "--root", "--no-commit-id", "--name-status", "--no-renames", "-r", "-z", fields[0], "--", path)
		if e != nil {
			return page, e
		}
		kind, _, _ := strings.Cut(string(change), "\x00")
		page.Items = append(page.Items, HistoryVersion{fields[0], at, kind})
	}
	return page, nil
}
func (h *History) Read(path, revision string) (HistoryDocument, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	doc := HistoryDocument{Path: path}
	if _, e := h.files.document(path); e != nil {
		return doc, e
	}
	full, e := h.revision(revision)
	if e != nil {
		return doc, e
	}
	b, exists, e := h.content(path, full)
	doc.Revision, doc.Content, doc.Exists = full, string(b), exists
	if exists {
		current, readErr := os.ReadFile(filepath.Join(h.root, filepath.FromSlash(path)))
		doc.Current = readErr == nil && bytes.Equal(current, b)
	}
	return doc, e
}
func (h *History) Diff(path, before, after string) (HistoryDifference, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	diff := HistoryDifference{Path: path}
	if _, e := h.files.document(path); e != nil {
		return diff, e
	}
	full, e := h.revision(after)
	if e != nil {
		return diff, e
	}
	diff.After = full
	args := []string{"diff-tree", "--root", "--no-commit-id", "-r", "-p"}
	if before != "" {
		diff.Before, e = h.revision(before)
		if e != nil {
			return diff, e
		}
		args = []string{"diff", diff.Before}
	}
	args = append(args, full, "--no-ext-diff", "--no-textconv", "--no-renames", "--", path)
	b, e := h.run(nil, args...)
	diff.Diff = string(b)
	return diff, e
}
func (h *History) Deleted(prefix string, limit, cursor int) (Object, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if _, e := h.files.path(prefix); e != nil {
		return nil, e
	}
	if limit < 1 || limit > 1000 || cursor < 0 || cursor > 1000000 {
		return nil, errf("기록 수는 1부터 1000까지 지정하세요")
	}
	items := []Object{}
	head, e := h.head()
	if e != nil {
		return nil, e
	}
	if head != "" {
		b, e := h.run(nil, "log", "--format=", "--name-only", "-z", "--no-renames", "--diff-filter=D", historyRef)
		if e != nil {
			return nil, e
		}
		seen := map[string]bool{}
		for _, name := range strings.Split(string(b), "\x00") {
			name = strings.TrimLeft(name, "\n")
			if name == "" || seen[name] || prefix != "" && !strings.HasPrefix(name, prefix+"/") {
				continue
			}
			seen[name] = true
			p, e := h.files.document(name)
			if e != nil {
				continue
			}
			if _, e = os.Lstat(p); os.IsNotExist(e) {
				items = append(items, Object{"path": name, "type": "file", "deleted": true})
			} else if e != nil {
				return nil, e
			}
		}
	}
	sort.Slice(items, func(i, j int) bool { return str(items[i]["path"]) < str(items[j]["path"]) })
	end := min(len(items), cursor+limit)
	var next *int
	if end < len(items) {
		next = &end
	}
	return Object{"items": items[min(cursor, len(items)):end], "next_cursor": next}, nil
}
func (m *MemoryService) History(r HistoryRequest) (any, error) {
	switch r.Operation {
	case "list":
		return m.history.List(r.Path, r.Limit, r.Cursor)
	case "show":
		return m.history.Read(r.Path, r.Revision)
	case "diff":
		return m.history.Diff(r.Path, r.Before, r.After)
	case "deleted":
		return m.history.Deleted(r.Path, r.Limit, r.Cursor)
	case "restore":
		result, e := m.history.Restore(r.Path, r.Revision)
		if e != nil {
			return nil, e
		}
		if _, e = m.Refresh(); e != nil {
			result.Warning = ptr("문서는 복원했지만 화면을 갱신하지 못했습니다. 새로고침해 주세요.")
		}
		return result, nil
	}
	return nil, errf("지원하지 않는 이력 요청")
}
func (m *MemoryService) recordHistory(interval time.Duration) {
	defer close(m.historyDone)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-m.stop:
			return
		case <-ticker.C:
			_, _ = m.history.Record()
		}
	}
}
