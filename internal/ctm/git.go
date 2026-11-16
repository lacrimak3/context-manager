package ctm

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"
)

// Change is a difference between a file and its approved (committed) version.
type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"` // added, modified, deleted
}

func runGit(dir string, input []byte, args ...string) (string, int, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return "", -1, errf("ctm은 Git을 사용합니다. Git을 설치하세요")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	prefix := []string{"--no-pager", "-C", dir,
		"-c", "user.name=ctm", "-c", "user.email=ctm@localhost", "-c", "commit.gpgsign=false",
		"-c", "core.hooksPath=/dev/null", "-c", "core.quotePath=false", "-c", "core.autocrlf=false"}
	cmd := exec.CommandContext(ctx, bin, append(prefix, args...)...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "GIT_") && !strings.HasPrefix(entry, "LC_ALL=") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	// Reads must not take the index lock, or they would fail a concurrent write.
	cmd.Env = append(cmd.Env, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
	cmd.Stdin = bytes.NewReader(input)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		code := -1
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		return string(out), code, errf("git %s: %s", args[0], strings.TrimSpace(stderr.String()))
	}
	return string(out), 0, nil
}

func (h Home) git(input []byte, args ...string) (string, error) {
	out, _, err := runGit(h.Dir, input, args...)
	return out, err
}

// status lists working-tree differences from the last commit.
func (h Home) status() ([]Change, error) {
	out, err := h.git(nil, "status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		return nil, err
	}
	changes := []Change{}
	entries := strings.Split(out, "\x00")
	for i := 0; i < len(entries); i++ {
		entry := entries[i]
		if len(entry) < 4 {
			continue
		}
		x, y, path := entry[0], entry[1], entry[3:]
		if x == 'R' || x == 'C' {
			i++ // the original path follows; the new path is treated as added
		}
		kind := "modified"
		switch {
		case x == '?' || x == 'A' || x == 'R' || x == 'C':
			kind = "added"
		case x == 'D' || y == 'D':
			kind = "deleted"
		}
		changes = append(changes, Change{path, kind})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

// Pending lists reviewed files that differ from their approved version.
func (h Home) Pending() ([]Change, error) {
	all, err := h.status()
	if err != nil {
		return nil, err
	}
	out := []Change{}
	for _, change := range all {
		if reviewed(change.Path) {
			out = append(out, change)
		}
	}
	return out, nil
}

// approved returns the committed version of a file.
func (h Home) approved(path string) (string, bool, error) {
	out, code, err := runGit(h.Dir, nil, "show", "HEAD:"+path)
	if code == 128 {
		return "", false, nil
	}
	return out, err == nil, err
}

// commit records the given paths, whether they were added, changed, or removed.
func (h Home) commit(message string, paths ...string) error {
	if len(paths) == 0 {
		return nil
	}
	args := append([]string{"--literal-pathspecs", "add", "-A", "--"}, paths...)
	if _, err := h.git(nil, args...); err != nil {
		return err
	}
	args = append([]string{"--literal-pathspecs", "diff", "--cached", "--quiet", "--"}, paths...)
	if _, code, _ := runGit(h.Dir, nil, args...); code == 0 {
		return nil
	}
	args = append([]string{"--literal-pathspecs", "commit", "-q", "-m", message, "--"}, paths...)
	_, err := h.git(nil, args...)
	return err
}

// commitTasks records task files, which are never held for review.
func (h Home) commitTasks(message string) error {
	changes, err := h.status()
	if err != nil {
		return err
	}
	paths := []string{}
	for _, change := range changes {
		if _, layer, _, _ := locate(change.Path); layer == LayerTasks && documentPath(change.Path) {
			paths = append(paths, change.Path)
		}
	}
	return h.commit(message, paths...)
}

// restore puts the approved version back, removing a file that never had one.
func (h Home) restore(path string) error {
	if _, ok, err := h.approved(path); err != nil {
		return err
	} else if !ok {
		if _, err := h.git(nil, "--literal-pathspecs", "rm", "-q", "--cached", "--ignore-unmatch", "--", path); err != nil {
			return err
		}
		if err := os.Remove(h.path(path)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	_, err := h.git(nil, "--literal-pathspecs", "checkout", "-q", "HEAD", "--", path)
	return err
}

// revert records the opposite of a commit. Files with unrelated pending
// changes are left alone; a conflict leaves nothing half-applied in the index.
func (h Home) revert(hash, message string) error {
	if _, err := h.git(nil, "reset", "-q"); err != nil {
		return err
	}
	if _, err := h.git(nil, "revert", "--no-commit", hash); err != nil {
		_, _ = h.git(nil, "revert", "--quit")
		_, _ = h.git(nil, "reset", "-q")
		return err
	}
	_, err := h.git(nil, "commit", "-q", "-m", message)
	return err
}

// diff shows how a file differs from its approved version.
func (h Home) diff(path string) (string, error) {
	if _, ok, err := h.approved(path); err != nil {
		return "", err
	} else if !ok {
		out, code, err := runGit(h.Dir, nil, "diff", "--no-color", "--no-ext-diff", "--no-index", "--", os.DevNull, path)
		if code == 1 {
			return out, nil
		}
		return out, err
	}
	return h.git(nil, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "HEAD", "--", path)
}
