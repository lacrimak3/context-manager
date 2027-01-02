package client_test

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ctm/internal/api"
	"ctm/internal/client"
	"ctm/internal/core"
)

func TestConnectionConfigAndEnvOverride(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "client.json")
	t.Setenv("CTM_CLIENT_CONFIG", cfgPath)
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")

	_, ok, err := client.LoadConnection()
	if err != nil || ok {
		t.Fatalf("expected empty connection, got ok=%v err=%v", ok, err)
	}

	if err := client.SaveConnection(client.ConnectionConfig{
		ServerURL: "http://127.0.0.1:7420/",
		DeviceID:  "dev-abc",
		Name:      "laptop",
		Token:     "ctmt_test",
	}); err != nil {
		t.Fatal(err)
	}

	loaded, ok, err := client.LoadConnection()
	if err != nil || !ok {
		t.Fatalf("LoadConnection failed: ok=%v err=%v", ok, err)
	}
	if loaded.ServerURL != "http://127.0.0.1:7420" || loaded.DeviceID != "dev-abc" || loaded.Token != "ctmt_test" {
		t.Fatalf("unexpected loaded config: %+v", loaded)
	}

	t.Setenv("CTM_SERVER", "https://ctm.example.com/sub/")
	t.Setenv("CTM_TOKEN", "ctmt_env")
	envCfg, ok, err := client.LoadConnection()
	if err != nil || !ok {
		t.Fatalf("env LoadConnection failed: ok=%v err=%v", ok, err)
	}
	if envCfg.ServerURL != "https://ctm.example.com/sub" || envCfg.Token != "ctmt_env" {
		t.Fatalf("unexpected env config: %+v", envCfg)
	}

	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")
	if err := client.ClearConnection(); err != nil {
		t.Fatal(err)
	}
	_, ok, err = client.LoadConnection()
	if err != nil || ok {
		t.Fatalf("expected cleared connection, got ok=%v err=%v", ok, err)
	}
}

func TestConnectWithPairCodeAndSkillPushSync(t *testing.T) {
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")

	agentsDir := filepath.Join(root, ".agents", "skills")
	claudeDir := filepath.Join(root, ".claude", "skills")
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{agentsDir, claudeDir}, string(os.PathListSeparator)))

	h := core.Home{Dir: homeDir}.WithPlugins(core.NewRegistry())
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

	ticket, err := srv.Peers().IssueTicket(0)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	conn, err := client.ConnectWithPairCode(ctx, ts.URL, ticket.Code, "my-laptop")
	if err != nil {
		t.Fatal(err)
	}
	if conn.DeviceID == "" || conn.Token == "" || conn.Name != "my-laptop" {
		t.Fatalf("unexpected conn: %+v", conn)
	}

	remote := api.NewRemoteClient(conn.ServerURL, conn.Token)

	localSkill := filepath.Join(root, "my-skill")
	if err := os.MkdirAll(filepath.Join(localSkill, ".git"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localSkill, "SKILL.md"), []byte("---\nname: my-skill\ndescription: 테스트 스킬\n---\n# Body\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localSkill, ".git", "ignored"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	pushed, err := client.PushSkill(ctx, remote, localSkill, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if pushed.ID != "own/my-skill" {
		t.Fatalf("unexpected pushed skill: %+v", pushed)
	}

	if _, err := remote.ToggleDeviceSkills(ctx, api.DeviceSkillToggleRequest{
		Patterns: []string{"own/my-skill"},
		On:       true,
	}); err != nil {
		t.Fatal(err)
	}

	syncRes, err := client.SyncSkills(ctx, remote, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(syncRes.Added) != 1 || syncRes.Added[0] != "own/my-skill" {
		t.Fatalf("unexpected syncRes: %+v", syncRes)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "my-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected deployed skill in agentsDir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "my-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected deployed skill in claudeDir: %v", err)
	}

	dev, err := remote.DeviceSkills(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if dev.LastSyncedAt == "" {
		t.Fatal("expected LastSyncedAt to be updated after clean sync")
	}
}
