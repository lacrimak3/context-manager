package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/server"
)

func TestCLISkillTargetOverridesAndValidation(t *testing.T) {
	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	agentsDir := filepath.Join(tmp, ".agents", "skills")
	claudeDir := filepath.Join(tmp, ".claude", "skills")
	geminiDir := filepath.Join(tmp, ".gemini", "config", "skills")

	t.Setenv("CTM_HOSTS", filepath.Join(tmp, "hosts.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(tmp, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(tmp, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{agentsDir, claudeDir, geminiDir}, string(os.PathListSeparator)))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var startOnce sync.Once
	starter := func(dir string) error {
		startOnce.Do(func() {
			go func() {
				defer close(done)
				_ = server.Run(ctx, server.Options{
					HomeDir:   dir,
					WebHost:   "127.0.0.1",
					WebPort:   0,
					Autostart: true,
					Registry:  core.NewRegistry(),
				})
			}()
		})
		return nil
	}
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	}()

	runCLI := func(args ...string) (string, string, int) {
		var out, errBuf bytes.Buffer
		full := append([]string{"--home", homeDir}, args...)
		code := cli.Run(context.Background(), full, &out, &errBuf, cli.Config{StartServer: starter})
		return out.String(), errBuf.String(), code
	}

	_, errOut, code := runCLI("skill", "new", "alpha", "--description", "알파 스킬")
	if code != 0 {
		t.Fatalf("skill new alpha failed: code=%d err=%s", code, errOut)
	}
	_, errOut, code = runCLI("skill", "new", "beta", "--description", "베타 스킬")
	if code != 0 {
		t.Fatalf("skill new beta failed: code=%d err=%s", code, errOut)
	}

	_, errOut, code = runCLI("skill", "on", "own/alpha")
	if code != 0 {
		t.Fatalf("skill on failed: code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "alpha", "SKILL.md")); err != nil {
		t.Fatalf("expected alpha in claudeDir: %v", err)
	}

	_, errOut, code = runCLI("skill", "off", "own/alpha", "--target", "claude")
	if code != 0 {
		t.Fatalf("skill off --target claude failed: code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "alpha", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("alpha should be removed from claudeDir")
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "alpha", "SKILL.md")); err != nil {
		t.Fatal("alpha should stay in agentsDir")
	}

	_, errOut, code = runCLI("skill", "on", "own/beta", "--target", agentsDir)
	if code != 0 {
		t.Fatalf("skill on --target <path> failed: code=%d err=%s", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "beta", "SKILL.md")); err != nil {
		t.Fatal("beta should be deployed to agentsDir via path target")
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "beta", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("beta should not be deployed to claudeDir")
	}

	if err := os.WriteFile(filepath.Join(agentsDir, "alpha", "SKILL.md"), []byte("user edit"), 0o644); err != nil {
		t.Fatal(err)
	}

	out, errOut, code := runCLI("skill", "ls")
	if code != 0 {
		t.Fatalf("skill ls failed: code=%d err=%s", code, errOut)
	}
	if !strings.Contains(out, "[켜짐] own/alpha") || !strings.Contains(out, "제외: claude") || !strings.Contains(out, "미동기화") {
		t.Fatalf("unexpected skill ls output:\n%s", out)
	}
	if !strings.Contains(out, "[꺼짐] own/beta") || !strings.Contains(out, "포함: agents") {
		t.Fatalf("expected target include note for beta:\n%s", out)
	}

	jsonOut, errOut, code := runCLI("skill", "ls", "--json")
	if code != 0 {
		t.Fatalf("skill ls --json failed: code=%d err=%s", code, errOut)
	}
	var parsed map[string]any
	if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil {
		t.Fatalf("invalid skill ls --json: %v", err)
	}
	if parsed["device"] != "host" {
		t.Fatalf("expected device=host in json output: %+v", parsed)
	}

	_, errOut, conflictCode := runCLI("skill", "off", "own/alpha")
	if conflictCode == 0 || !strings.Contains(errOut, "--replace") {
		t.Fatalf("expected local conflict error with --replace hint, code=%d err=%s", conflictCode, errOut)
	}

	lsAfterConflict, errOut, code := runCLI("skill", "ls")
	if code != 0 || !strings.Contains(lsAfterConflict, "[켜짐] own/alpha") {
		t.Fatalf("host config must remain enabled after conflict failure: code=%d out=%s err=%s", code, lsAfterConflict, errOut)
	}

	syncOut, errOut, code := runCLI("skill", "sync")
	if code != 0 || !strings.Contains(syncOut, "충돌") {
		t.Fatalf("expected skill sync to report local conflict: code=%d out=%s err=%s", code, syncOut, errOut)
	}

	_, errOut, replaceCode := runCLI("skill", "off", "own/alpha", "--replace")
	if replaceCode != 0 {
		t.Fatalf("expected --replace to resolve conflict, code=%d err=%s", replaceCode, errOut)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "alpha", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("alpha should be removed after --replace")
	}

	_, _, badTargetCode := runCLI("skill", "on", "own/alpha", "--target", "unknown-target")
	if badTargetCode == 0 {
		t.Fatal("expected error for unregistered --target")
	}

	_, _, blankTargetCode := runCLI("skill", "on", "own/alpha", "--target", "   ")
	if blankTargetCode == 0 {
		t.Fatal("expected error for whitespace-only --target")
	}

	_, _, emptyArgCode := runCLI("skill", "on", " ")
	if emptyArgCode == 0 {
		t.Fatal("expected error for empty skill id")
	}
}
