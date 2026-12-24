package ssh

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type HostEntry struct {
	Alias    string `json:"alias"`
	HostName string `json:"hostname,omitempty"`
	User     string `json:"user,omitempty"`
	Port     string `json:"port,omitempty"`
}

func ListConfigHosts() []HostEntry {
	home, err := os.UserHomeDir()
	if err != nil {
		return []HostEntry{}
	}
	cfgPath := filepath.Join(home, ".ssh", "config")
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return []HostEntry{}
	}
	entries := []HostEntry{}
	var cur *HostEntry
	flush := func() {
		if cur != nil && cur.Alias != "" {
			entries = append(entries, *cur)
		}
		cur = nil
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, val, ok := cutField(line)
		if !ok {
			continue
		}
		switch strings.ToLower(key) {
		case "host":
			flush()
			fields := strings.Fields(val)
			if len(fields) == 0 {
				continue
			}
			alias := fields[0]
			if strings.ContainsAny(alias, "*?!") {
				continue
			}
			cur = &HostEntry{Alias: alias}
		case "hostname":
			if cur != nil {
				cur.HostName = val
			}
		case "user":
			if cur != nil {
				cur.User = val
			}
		case "port":
			if cur != nil {
				cur.Port = val
			}
		}
	}
	flush()
	sort.Slice(entries, func(i, j int) bool {
		return strings.ToLower(entries[i].Alias) < strings.ToLower(entries[j].Alias)
	})
	return entries
}

func cutField(line string) (string, string, bool) {
	idx := strings.IndexAny(line, " \t=")
	if idx <= 0 {
		return "", "", false
	}
	key := strings.TrimSpace(line[:idx])
	val := strings.TrimLeft(line[idx:], " \t=")
	val = strings.TrimSpace(val)
	if key == "" || val == "" {
		return "", "", false
	}
	return key, val, true
}

func Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	target = strings.TrimSpace(target)
	if target == "" {
		return nil, fmt.Errorf("SSH 호스트를 지정하세요")
	}
	if strings.HasPrefix(target, "-") {
		return nil, fmt.Errorf("올바르지 않은 SSH 호스트입니다: %s", target)
	}
	sshBin, err := exec.LookPath("ssh")
	if err != nil {
		return nil, fmt.Errorf("이 기기에 ssh 명령이 설치되어 있지 않습니다")
	}
	remoteCmd := "sh -c 'command -v ctm >/dev/null 2>&1 || exit 127; exec ctm server --bridge'"
	cmd := exec.CommandContext(ctx, sshBin, "-T", "-o", "BatchMode=yes", "-o", "ConnectTimeout=10", target, remoteCmd)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		_ = stdout.Close()
		return nil, fmt.Errorf("SSH 연결 실패 (%s): %w", target, err)
	}
	return &sshStream{
		cmd:    cmd,
		stdin:  stdin,
		stdout: stdout,
		stderr: &stderr,
	}, nil
}

type sshStream struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr *bytes.Buffer
	once   sync.Once
	err    error
}

func (s *sshStream) Read(p []byte) (int, error) {
	n, err := s.stdout.Read(p)
	if err != nil && err != io.EOF {
		return n, err
	}
	if err == io.EOF && n == 0 {
		waitErr := s.wait()
		if waitErr != nil {
			return 0, waitErr
		}
	}
	return n, err
}

func (s *sshStream) Write(p []byte) (int, error) {
	return s.stdin.Write(p)
}

func (s *sshStream) wait() error {
	s.once.Do(func() {
		err := s.cmd.Wait()
		if err != nil {
			if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 127 {
				s.err = fmt.Errorf("원격 호스트에 ctm이 설치되어 있지 않습니다. 원격 기기에 ctm을 설치하고 PATH에 추가한 뒤 다시 연결하세요")
				return
			}
			msg := strings.TrimSpace(s.stderr.String())
			if msg != "" {
				s.err = fmt.Errorf("SSH 연결 종료: %s", msg)
				return
			}
			s.err = err
		}
	})
	return s.err
}

func (s *sshStream) Close() error {
	_ = s.stdin.Close()
	_ = s.stdout.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.wait()
	return nil
}
