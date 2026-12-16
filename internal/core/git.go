package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

type Change struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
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

func (h Home) status(paths ...string) ([]Change, error) {
	args := []string{"--literal-pathspecs", "status", "--porcelain=v1", "-z", "--untracked-files=all"}
	if len(paths) > 0 {
		args = append(append(args, "--"), paths...)
	}
	out, err := h.git(nil, args...)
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
		x, y, rel := entry[0], entry[1], entry[3:]
		if x == 'R' || x == 'C' {
			i++
		}
		kind := "modified"
		switch {
		case x == '?' || x == 'A' || x == 'R' || x == 'C':
			kind = "added"
		case x == 'D' || y == 'D':
			kind = "deleted"
		}
		changes = append(changes, Change{rel, kind})
	}
	sort.Slice(changes, func(i, j int) bool { return changes[i].Path < changes[j].Path })
	return changes, nil
}

func (h Home) Pending(paths ...string) ([]Change, error) {
	all, err := h.status(paths...)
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

func (h Home) approvedAll(paths []string) (map[string]string, error) {
	out := map[string]string{}
	if len(paths) == 0 {
		return out, nil
	}
	input := ""
	for _, rel := range paths {
		input += "HEAD:" + rel + "\n"
	}
	raw, err := h.git([]byte(input), "cat-file", "--batch")
	if err != nil {
		return nil, err
	}
	for _, rel := range paths {
		line, rest, _ := strings.Cut(raw, "\n")
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[1] != "blob" {
			raw = rest
			continue
		}
		size, err := strconv.Atoi(fields[2])
		if err != nil || size > len(rest) {
			return nil, errf("Git 출력을 읽을 수 없습니다")
		}
		out[rel], raw = rest[:size], strings.TrimPrefix(rest[size:], "\n")
	}
	return out, nil
}

func (h Home) approved(rel string) (string, bool, error) {
	out, code, err := runGit(h.Dir, nil, "show", "HEAD:"+rel)
	if code == 128 {
		return "", false, nil
	}
	return out, err == nil, err
}

func (h Home) headCommit() (string, error) {
	out, err := h.git(nil, "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(out), nil
}

func (h Home) Revision() string {
	rev, err := h.headCommit()
	if err != nil {
		return ""
	}
	return rev
}

func (h Home) fileAt(rev, rel string) (string, bool, error) {
	rev = strings.TrimSpace(rev)
	if rev == "" || strings.HasPrefix(rev, "-") || strings.ContainsAny(rev, " \t\r\n:") {
		return "", false, nil
	}
	commit, code, err := runGit(h.Dir, nil, "rev-parse", "--verify", "--quiet", rev+"^{commit}")
	if err != nil {
		if code == 1 || code == 128 {
			return "", false, nil
		}
		return "", false, err
	}
	commit = strings.TrimSpace(commit)
	out, code, err := runGit(h.Dir, nil, "show", commit+":"+rel)
	if err != nil {
		if code == 128 {
			return "", false, nil
		}
		return "", false, err
	}
	return out, true, nil
}

func mergeFileText(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" {
		return ""
	}
	return s + "\n"
}

func (h Home) mergeFile(current, base, incoming string) (string, bool, error) {
	tmpDir, err := os.MkdirTemp("", "ctm-merge-*")
	if err != nil {
		return "", false, err
	}
	defer os.RemoveAll(tmpDir)
	curPath := filepath.Join(tmpDir, "current")
	basePath := filepath.Join(tmpDir, "base")
	incPath := filepath.Join(tmpDir, "incoming")
	if err := os.WriteFile(curPath, []byte(mergeFileText(current)), 0600); err != nil {
		return "", false, err
	}
	if err := os.WriteFile(basePath, []byte(mergeFileText(base)), 0600); err != nil {
		return "", false, err
	}
	if err := os.WriteFile(incPath, []byte(mergeFileText(incoming)), 0600); err != nil {
		return "", false, err
	}
	out, code, err := runGit(h.Dir, nil, "merge-file", "-p", curPath, basePath, incPath)
	if code == 0 {
		return out, false, nil
	}
	if code >= 1 && code <= 127 {
		return "", true, nil
	}
	return "", false, err
}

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

func (h Home) restore(rel string) error {
	if _, ok, err := h.approved(rel); err != nil {
		return err
	} else if !ok {
		if _, err := h.git(nil, "--literal-pathspecs", "rm", "-q", "--cached", "--ignore-unmatch", "--", rel); err != nil {
			return err
		}
		if err := os.Remove(h.path(rel)); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	_, err := h.git(nil, "--literal-pathspecs", "checkout", "-q", "HEAD", "--", rel)
	return err
}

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

func (h Home) diff(rel string) (string, error) {
	if _, ok, err := h.approved(rel); err != nil {
		return "", err
	} else if !ok {
		out, code, err := runGit(h.Dir, nil, "diff", "--no-color", "--no-ext-diff", "--no-index", "--", os.DevNull, rel)
		if code == 1 {
			return out, nil
		}
		return out, err
	}
	return h.git(nil, "--literal-pathspecs", "diff", "--no-color", "--no-ext-diff", "HEAD", "--", rel)
}
