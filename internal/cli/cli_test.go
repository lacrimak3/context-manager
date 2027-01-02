package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ctm/internal/api"
	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/plugins/defaults"
	"ctm/internal/server"
)

func testCLIConfig(t *testing.T) cli.Config {
	t.Helper()
	reg := defaults.Registry()
	entries := make([]cli.PluginEntry, 0, len(reg.Plugins()))
	for _, p := range reg.Plugins() {
		g := p.Guide()
		e := cli.PluginEntry{
			Name:  p.Name(),
			Guide: api.GuideDoc{Name: g.Name, Title: g.Title, Description: g.Description, Content: g.Content},
		}
		if cp, ok := p.(cli.CommandPlugin); ok {
			e.Command = cp
		}
		entries = append(entries, e)
	}
	return cli.Config{
		Plugins: entries,
		OpenLocal: func(homeDir string) (*api.Client, error) {
			h, err := core.Discover(homeDir)
			if err != nil {
				return nil, err
			}
			h = h.WithPlugins(reg)
			if err := h.Open(); err != nil {
				return nil, err
			}
			srv := api.NewServer(api.ServerOptions{
				Home:             h,
				AllowLocalUnauth: true,
			})
			return api.NewLocalClient(srv), nil
		},
		RunServer: func(ctx context.Context, opts cli.ServeOptions) error {
			return server.Run(ctx, server.Options{
				HomeDir:  opts.HomeDir,
				Host:     opts.Host,
				Port:     opts.Port,
				BasePath: opts.BasePath,
				Pair:     opts.Pair,
				TTL:      opts.TTL,
				Registry: reg,
				OnReady:  opts.OnReady,
			})
		},
	}
}

func ctmRun(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), args, &out, &stderr, testCLIConfig(t))
	return code, out.String(), stderr.String()
}

func setup(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_HOME", filepath.Join(root, "home"))
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	return root
}

func ok(t *testing.T, args ...string) string {
	t.Helper()
	code, out, stderr := ctmRun(t, args...)
	if code != 0 {
		t.Fatalf("ctm %s: exit %d\n%s%s", strings.Join(args, " "), code, out, stderr)
	}
	return out
}

func TestUnifiedAgentAndPluginFlow(t *testing.T) {
	setup(t)
	if out := ok(t, "start"); !strings.Contains(out, "워크스페이스: demo") || !strings.Contains(out, "ctm spec -h") || !strings.Contains(out, "ctm task -h") || strings.Contains(out, "ctm guide") {
		t.Fatalf("start:\n%s", out)
	}
	if code, _, _ := ctmRun(t, "guide"); code == 0 {
		t.Fatal("removed top-level guide command should fail")
	}
	if out := ok(t, "spec", "-h"); !strings.Contains(out, "type: spec") || !strings.Contains(out, "x-id") || !strings.Contains(out, "ctm write") || !strings.Contains(out, "ctm spec guide") || !strings.Contains(out, "guide") {
		t.Fatalf("spec -h:\n%s", out)
	}
	if out := ok(t, "task", "-h"); !strings.Contains(out, "type: task") || !strings.Contains(out, "x-spec") || !strings.Contains(out, "x-covers") || !strings.Contains(out, "x-depends-on") || !strings.Contains(out, "ctm task guide") || !strings.Contains(out, "guide") || !strings.Contains(out, "next") {
		t.Fatalf("task -h:\n%s", out)
	}
	if out := ok(t, "spec", "guide"); !strings.Contains(out, "핵심 원칙") || !strings.Contains(out, "작성 예시") {
		t.Fatalf("spec guide:\n%s", out)
	}
	if out := ok(t, "task", "guide"); !strings.Contains(out, "분할 전 점검") || !strings.Contains(out, "작성 예시") {
		t.Fatalf("task guide:\n%s", out)
	}

	if code, _, _ := ctmRun(t, "spec", "list"); code == 0 {
		t.Fatal("removed spec CRUD command should fail")
	}
	if code, _, _ := ctmRun(t, "task", "add", "nope"); code == 0 {
		t.Fatal("removed task add command should fail")
	}
	if code, _, _ := ctmRun(t, "search", "--include-specs", "x"); code == 0 {
		t.Fatal("removed --include-specs flag should fail")
	}

	specBody := "# Auth Spec\n\n## 요구사항\n- **R1**: Login\n- **R2**: Logout\n\n## 미정 사항\n- [ ] **Q1**: TTL?\n"
	if code, _, stderr := ctmRun(t, "write", "specs/auth/spec.md", "--type", "spec", "--body", specBody); code == 0 || !strings.Contains(stderr, "--by") {
		t.Fatalf("write without --by should fail: code=%d stderr=%s", code, stderr)
	}
	ok(t, "write", "specs/auth/spec.md", "--by", "agent:test", "--type", "spec", "--status", "active", "--title", "Auth Spec", "--meta", "x-id=auth", "--body", specBody)
	ok(t, "write", "tasks/login.md", "--by", "agent:test", "--type", "task", "--status", "todo", "--title", "Login Task", "--meta", "x-id=login", "--meta", "x-spec=auth", "--meta", "x-covers=R1", "--meta", "x-priority=high", "--body", "# Login Task\n\n## 완료 조건\n- [ ] unit tests\n")

	if out := ok(t, "ls", "-R", "--type", "task", "--meta", "x-spec=auth"); !strings.Contains(out, "login.md") || strings.Contains(out, "spec.md") {
		t.Fatalf("ls meta filter:\n%s", out)
	}
	if out := ok(t, "search", "type:task [x-spec:auth] [x-priority:high]"); !strings.Contains(out, "login.md") {
		t.Fatalf("search inline meta:\n%s", out)
	}
	if out := ok(t, "search", "[x-spec]"); !strings.Contains(out, "login.md") || strings.Contains(out, "spec.md") {
		t.Fatalf("search meta exists:\n%s", out)
	}

	readSpec := ok(t, "read", "specs/auth/spec.md")
	if !strings.Contains(readSpec, "R1: login") || !strings.Contains(readSpec, "R2: 미배정") {
		t.Fatalf("read spec inspect:\n%s", readSpec)
	}
	var specJSON map[string]any
	if err := json.Unmarshal([]byte(ok(t, "read", "--json", "specs/auth/spec.md")), &specJSON); err != nil {
		t.Fatal(err)
	}
	if specJSON["inspect"] == nil || specJSON["base"] == "" {
		t.Fatalf("read json missing inspect/base: %+v", specJSON)
	}

	if out := ok(t, "task", "next"); !strings.Contains(out, "login") {
		t.Fatalf("task next:\n%s", out)
	}

	if code, _, stderr := ctmRun(t, "write", "tasks/login.md", "--by", "agent:test", "--status", "done"); code == 0 || !strings.Contains(stderr, "unit tests") {
		t.Fatalf("CheckWrite should block unchecked task done: code=%d stderr=%s", code, stderr)
	}
	ok(t, "write", "tasks/login.md", "--by", "agent:test", "--status", "done", "--body", "# Login Task\n\n## 완료 조건\n- [x] unit tests\n")

	if code, _, stderr := ctmRun(t, "write", "specs/auth/spec.md", "--by", "agent:test", "--status", "done"); code == 0 || !strings.Contains(stderr, "Q1") {
		t.Fatalf("CheckWrite should block spec done with open Q: code=%d stderr=%s", code, stderr)
	}
	ok(t, "write", "specs/auth/spec.md", "--by", "agent:test", "--status", "done", "--body", strings.Replace(specBody, "- [ ] **Q1**", "- [x] **Q1**", 1))

	rawFile := filepath.Join(t.TempDir(), "raw.md")
	if err := os.WriteFile(rawFile, []byte("---\ntype: concept\nstatus: active\ntitle: Raw\ncustom: preserved\n---\n\nBody\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if code, _, stderr := ctmRun(t, "write", "raw.md", "--raw", "--file", rawFile); code == 0 || !strings.Contains(stderr, "--by") {
		t.Fatalf("write --raw without --by should fail: code=%d stderr=%s", code, stderr)
	}
	ok(t, "write", "raw.md", "--by", "agent:test", "--raw", "--file", rawFile)
	if out := ok(t, "read", "raw.md"); !strings.Contains(out, "custom: preserved") {
		t.Fatalf("raw write did not preserve custom field:\n%s", out)
	}
	ok(t, "write", "start.md", "--by", "agent:test", "--title", "Demo Start", "--body", "See [Raw](raw.md).")
	if out := ok(t, "validate"); !strings.Contains(out, "문제 없음") {
		t.Fatalf("validate:\n%s", out)
	}
}

func TestDistillCorrectDedupAndForceFlow(t *testing.T) {
	setup(t)
	if out := ok(t, "distill"); !strings.Contains(out, "세션 지식 정리 가이드") {
		t.Fatalf("distill:\n%s", out)
	}
	if out := ok(t, "curate"); !strings.Contains(out, "지식 성찰 및 정비 가이드") {
		t.Fatalf("curate:\n%s", out)
	}
	if out := ok(t, "correct", "-h"); !strings.Contains(out, "AUTHORITATIVE") || !strings.Contains(out, "ctm correct guide") {
		t.Fatalf("correct help:\n%s", out)
	}
	if out := ok(t, "correct", "guide"); !strings.Contains(out, "deprecate") {
		t.Fatalf("correct guide:\n%s", out)
	}

	ok(t, "write", "primary.md", "--by", "agent:test", "--title", "Deploy Strategy", "--body", "Use old-cluster.local for staging.")
	if code, _, stderr := ctmRun(t, "write", "dup.md", "--by", "agent:test", "--title", "Deploy Strategy", "--body", "Use old-cluster.local for staging."); code == 0 || !strings.Contains(stderr, "유사") {
		t.Fatalf("duplicate write should fail: code=%d stderr=%s", code, stderr)
	}
	ok(t, "write", "dup.md", "--by", "agent:test", "--title", "Deploy Strategy", "--body", "Extra note.", "--force")

	if out := ok(t, "correct", "--stale", "old-cluster.local", "--replacement", "new-cluster.local", "--target", "primary.md"); !strings.Contains(out, "미리보기") {
		t.Fatalf("correct preview:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "correct", "--stale", "old-cluster.local", "--replacement", "new-cluster.local", "--target", "primary.md", "--apply"); code == 0 || !strings.Contains(stderr, "--by") {
		t.Fatalf("correct --apply without --by should fail: code=%d stderr=%s", code, stderr)
	}
	if out := ok(t, "correct", "--stale", "old-cluster.local", "--replacement", "new-cluster.local", "--target", "primary.md", "--apply", "--by", "agent:test"); !strings.Contains(out, "적용 완료") {
		t.Fatalf("correct apply:\n%s", out)
	}
	if out := ok(t, "read", "primary.md"); !strings.Contains(out, "new-cluster.local") {
		t.Fatalf("primary not updated:\n%s", out)
	}

	if out := ok(t, "dedup", "primary.md", "dup.md"); !strings.Contains(out, "미리보기") {
		t.Fatalf("dedup preview:\n%s", out)
	}
	if code, _, stderr := ctmRun(t, "dedup", "primary.md", "dup.md", "--apply"); code == 0 || !strings.Contains(stderr, "--by") {
		t.Fatalf("dedup --apply without --by should fail: code=%d stderr=%s", code, stderr)
	}
	if out := ok(t, "dedup", "primary.md", "dup.md", "--apply", "--by", "agent:test"); !strings.Contains(out, "병합 완료") {
		t.Fatalf("dedup apply:\n%s", out)
	}
}

func TestBindAndStartAutoBind(t *testing.T) {
	root := setup(t)
	t.Setenv("CTM_SCOPE", "")
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0755); err != nil {
		t.Fatal(err)
	}
	ok(t, "bind", "set", "demo", proj)
	if out := ok(t, "bind", "ls"); !strings.Contains(out, "demo") {
		t.Fatalf("bind ls:\n%s", out)
	}
	prevWD, _ := os.Getwd()
	if err := os.Chdir(proj); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(prevWD) }()
	if out := ok(t, "start", "--if-bound"); !strings.Contains(out, "워크스페이스: demo") {
		t.Fatalf("start --if-bound:\n%s", out)
	}
	ok(t, "bind", "rm", proj)
}

func TestHelpPagesSeparatesSkillsAndPlugins(t *testing.T) {
	helpOut := ok(t, "-h")
	if !strings.Contains(helpOut, "스킬:") || !strings.Contains(helpOut, "플러그인:") || !strings.Contains(helpOut, "spec") || !strings.Contains(helpOut, "task") || strings.Contains(helpOut, "플러그인 · 스킬:") {
		t.Fatalf("root help groups mismatch:\n%s", helpOut)
	}
	pages := cli.HelpPages(testCLIConfig(t))
	var sawSkill, sawSpec, sawTask, sawTaskNext bool
	for _, p := range pages {
		switch p.Command {
		case "ctm skill":
			sawSkill = true
			if p.Group != "스킬" || p.Plugin != "" {
				t.Fatalf("unexpected skill page metadata: %+v", p)
			}
		case "ctm spec":
			sawSpec = true
			if p.Group != "플러그인" || p.Plugin != "spec" {
				t.Fatalf("unexpected spec page metadata: %+v", p)
			}
		case "ctm task":
			sawTask = true
			if p.Group != "플러그인" || p.Plugin != "task" {
				t.Fatalf("unexpected task page metadata: %+v", p)
			}
		case "ctm task next":
			sawTaskNext = true
			if p.Group != "플러그인" || p.Plugin != "task" {
				t.Fatalf("unexpected task next page metadata: %+v", p)
			}
		case "ctm spec guide", "ctm task guide":
			t.Fatalf("plugin guide stub should be omitted from HelpPages: %+v", p)
		}
	}
	if !sawSkill || !sawSpec || !sawTask || !sawTaskNext {
		t.Fatalf("missing expected help pages: skill=%v spec=%v task=%v taskNext=%v", sawSkill, sawSpec, sawTask, sawTaskNext)
	}
}

func TestStandaloneLocalExecutionWithoutServer(t *testing.T) {
	setup(t)
	if out := ok(t, "connect"); !strings.Contains(out, "로컬 단독 모드") {
		t.Fatalf("expected standalone mode output, got:\n%s", out)
	}
	ok(t, "write", "standalone.md", "--by", "agent:test", "--title", "Standalone Note", "--body", "No background server needed.")
	if out := ok(t, "read", "standalone.md"); !strings.Contains(out, "No background server needed.") {
		t.Fatalf("read standalone failed:\n%s", out)
	}
	if out := ok(t, "search", "background server"); !strings.Contains(out, "standalone.md") {
		t.Fatalf("search standalone failed:\n%s", out)
	}
}

func TestRemoteCLIEndToEndFlow(t *testing.T) {
	root := t.TempDir()
	serverHome := filepath.Join(root, "server-home")
	localHome := filepath.Join(root, "local-home")
	agentsDir := filepath.Join(root, ".agents", "skills")
	claudeDir := filepath.Join(root, ".claude", "skills")

	t.Setenv("CTM_HOME", localHome)
	t.Setenv("CTM_SCOPE", "remote-ws")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{agentsDir, claudeDir}, string(os.PathListSeparator)))
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")

	h := core.Home{Dir: serverHome}.WithPlugins(defaults.Registry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	srv := api.NewServer(api.ServerOptions{
		Home:             h,
		AllowLocalUnauth: false,
	})
	defer srv.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	pairJSON := ok(t, "--home", serverHome, "pair", "--json")
	var ticket api.PairingTicket
	if err := json.Unmarshal([]byte(pairJSON), &ticket); err != nil {
		t.Fatalf("pair --json unmarshal failed: %v\n%s", err, pairJSON)
	}
	if ticket.Code == "" {
		t.Fatalf("expected non-empty pairing code: %+v", ticket)
	}

	connOut := ok(t, "connect", ts.URL, "--pair", ticket.Code, "--name", "remote-box")
	if !strings.Contains(connOut, ts.URL) {
		t.Fatalf("unexpected connect output:\n%s", connOut)
	}
	statusOut := ok(t, "connect")
	if !strings.Contains(statusOut, "연결됨:") || !strings.Contains(statusOut, ts.URL) {
		t.Fatalf("unexpected connect status:\n%s", statusOut)
	}

	ok(t, "write", "remote.md", "--by", "agent:test", "--title", "Remote Doc", "--body", "Synced over single HTTP API.")
	if out := ok(t, "read", "remote.md"); !strings.Contains(out, "Synced over single HTTP API.") {
		t.Fatalf("remote read failed:\n%s", out)
	}
	if out := ok(t, "search", "single HTTP API"); !strings.Contains(out, "remote.md") {
		t.Fatalf("remote search failed:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(localHome, "knowledge", "workspaces", "remote-ws", "remote.md")); !os.IsNotExist(err) {
		t.Fatal("remote write must not write to localHome")
	}

	localSkillDir := filepath.Join(root, "pushed-skill")
	if err := os.MkdirAll(localSkillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localSkillDir, "SKILL.md"), []byte("---\nname: pushed-skill\ndescription: 원격 업로드 스킬\n---\n# Remote Skill\n"), 0644); err != nil {
		t.Fatal(err)
	}
	pushOut := ok(t, "skill", "push", localSkillDir)
	if !strings.Contains(pushOut, "own/pushed-skill") {
		t.Fatalf("skill push failed:\n%s", pushOut)
	}
	ok(t, "skill", "on", "own/pushed-skill")
	if _, err := os.Stat(filepath.Join(agentsDir, "pushed-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected pushed-skill deployed in agentsDir: %v", err)
	}
	ok(t, "skill", "sync")

	peersOut := ok(t, "--home", serverHome, "pair", "ls")
	if !strings.Contains(peersOut, "remote-box") {
		t.Fatalf("expected remote-box in pair ls:\n%s", peersOut)
	}

	disOut := ok(t, "disconnect")
	if !strings.Contains(disOut, "해제") {
		t.Fatalf("unexpected disconnect output:\n%s", disOut)
	}
	if afterOut := ok(t, "connect"); !strings.Contains(afterOut, "로컬 단독 모드") {
		t.Fatalf("expected local standalone mode after disconnect:\n%s", afterOut)
	}
}
