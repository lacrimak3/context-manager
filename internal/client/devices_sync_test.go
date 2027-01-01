package client

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ctm/internal/core"
	"ctm/internal/host"
	"ctm/internal/protocol"
	"ctm/internal/transport/tailcat"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func createSkillGitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	repo, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	if err != nil {
		t.Fatal(err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Add("."); err != nil {
		t.Fatal(err)
	}
	if _, err := wt.Commit("init", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@t", When: time.Now()},
	}); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPerTargetSyncManualPreservationCopySkipAndTemporaryPeer(t *testing.T) {
	tmp := t.TempDir()
	agentsDir := filepath.Join(tmp, ".agents", "skills")
	claudeDir := filepath.Join(tmp, ".claude", "skills")
	geminiDir := filepath.Join(tmp, ".gemini", "config", "skills")
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{agentsDir, claudeDir, geminiDir}, string(os.PathListSeparator)))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(tmp, "skills-state.json"))

	h := core.Home{Dir: filepath.Join(tmp, "home")}.WithPlugins(core.NewRegistry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	svc := host.NewService(h)
	svc.SetLocalSkillSyncer(func(sctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		return SyncSkillsWithConfig(sctx, LocalHostID, svc, req.Skills, req.Catalog, req.Replace, true, req.RequiredTargets...)
	})
	ctx := context.Background()

	if _, err := svc.SkillNew(ctx, "alpha", "Alpha"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillNew(ctx, "beta", "Beta"); err != nil {
		t.Fatal(err)
	}

	manualDir := filepath.Join(agentsDir, "manual-skill")
	if err := os.MkdirAll(manualDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manualDir, "SKILL.md"), []byte("manual"), 0o644); err != nil {
		t.Fatal(err)
	}

	tk, err := svc.Peers.IssueTicket("tcAddr", "permanent", "")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := host.DecodePairingKey(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	linuxPeerID, _, _, err := svc.Peers.RedeemTicket(payload.Token, "linux-box")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.SaveDeviceSkills(linuxPeerID, "linux-box", core.DeviceSkillsConfig{
		Selected: []string{"own/alpha"},
		Targets: map[string]core.SkillTargetOverride{
			"claude":          {Exclude: []string{"own/alpha"}},
			"agents":          {Include: []string{"own/beta"}},
			"/opt/linux-only": {Include: []string{"own/beta"}},
		},
	}, nil); err != nil {
		t.Fatal(err)
	}

	copyRes, err := svc.CopyDeviceSkills(ctx, protocol.DeviceSkillCopyRequest{
		FromDeviceID: linuxPeerID,
		ToDeviceID:   protocol.HostDeviceID,
	})
	if err != nil {
		t.Fatalf("real SyncSkillsWithConfig cross-OS copy failed: %v", err)
	}
	if len(copyRes.Sync.SkippedTargets) != 1 || copyRes.Sync.SkippedTargets[0] != "/opt/linux-only" {
		t.Fatalf("expected /opt/linux-only skipped by real client sync, got %+v", copyRes.Sync)
	}
	if _, exists := copyRes.Device.Skills.Targets["/opt/linux-only"]; exists {
		t.Fatalf("skipped custom target must not be saved on target device: %+v", copyRes.Device.Skills.Targets)
	}

	if _, err := os.Stat(filepath.Join(agentsDir, "alpha", "SKILL.md")); err != nil {
		t.Fatal("alpha missing from agents")
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "beta", "SKILL.md")); err != nil {
		t.Fatal("beta missing from agents")
	}
	if _, err := os.Stat(filepath.Join(claudeDir, "alpha", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("alpha should be excluded from claude")
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "alpha", "SKILL.md")); err != nil {
		t.Fatal("alpha missing from gemini")
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "beta", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("beta should not be in gemini")
	}
	if _, err := os.Stat(filepath.Join(manualDir, "SKILL.md")); err != nil {
		t.Fatal("manual unmanaged skill must be preserved")
	}

	tempBackend := host.ScopedBackend(svc, "temporary", "temp_1")
	if _, err := tempBackend.ListDevices(ctx); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp ListDevices, got %v", err)
	}
	if _, err := tempBackend.DeviceSkills(ctx, ""); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp DeviceSkills, got %v", err)
	}
	if _, err := tempBackend.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{Patterns: []string{"beta"}, On: true}); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp ToggleDeviceSkills, got %v", err)
	}
	if _, err := SyncSkills(ctx, "temp-host", tempBackend, false); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SyncSkills, got %v", err)
	}
	if _, err := tempBackend.SkillBundle(ctx, []string{"own/alpha"}); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SkillBundle, got %v", err)
	}
	if _, err := tempBackend.Skills(ctx); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp Skills, got %v", err)
	}
	if _, err := tempBackend.SkillBrowse(ctx, ""); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SkillBrowse, got %v", err)
	}
	if _, err := tempBackend.SkillManifest(ctx); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SkillManifest, got %v", err)
	}
	if _, err := tempBackend.SkillNew(ctx, "nope", "nope"); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SkillNew, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "beta", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("temporary peer must not deploy skills locally")
	}

	if _, err := svc.SkillNew(ctx, "dup", "Own dup skill"); err != nil {
		t.Fatal(err)
	}
	origin := createSkillGitRepo(t, map[string]string{
		"skills/dup/SKILL.md": "---\nname: dup\ndescription: Vendor dup skill\n---\nvendor body\n",
	})
	if _, err := svc.SkillAdd(ctx, origin, "pack"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApplyDeviceSkills(ctx, protocol.DeviceSkillApplyRequest{
		DeviceID: protocol.HostDeviceID,
		Skills: protocol.DeviceSkillsConfig{
			Selected: []string{"own/alpha"},
			Targets: map[string]protocol.SkillTargetOverride{
				"agents": {Include: []string{"own/dup"}},
				"claude": {Include: []string{"pack/dup"}},
			},
		},
	}); err != nil {
		t.Fatalf("cross-target same-name skills should deploy cleanly: %v", err)
	}
	ownDupRaw, err := os.ReadFile(filepath.Join(agentsDir, "dup", "SKILL.md"))
	if err != nil || !strings.Contains(string(ownDupRaw), "Own dup skill") {
		t.Fatalf("expected own/dup in agentsDir: %q err=%v", string(ownDupRaw), err)
	}
	packDupRaw, err := os.ReadFile(filepath.Join(claudeDir, "dup", "SKILL.md"))
	if err != nil || !strings.Contains(string(packDupRaw), "Vendor dup skill") {
		t.Fatalf("expected pack/dup in claudeDir: %q err=%v", string(packDupRaw), err)
	}

	if _, err := svc.ApplyDeviceSkills(ctx, protocol.DeviceSkillApplyRequest{
		DeviceID: protocol.HostDeviceID,
		Skills: protocol.DeviceSkillsConfig{
			Selected: []string{"own/beta"},
			Targets: map[string]protocol.SkillTargetOverride{
				"/missing/target": {Include: []string{"own/alpha"}},
			},
		},
	}); err == nil {
		t.Fatal("expected error for unsupported target in ApplyDeviceSkills")
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "beta", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("failed ApplyDeviceSkills with unsupported target must not mutate disk")
	}

	if _, err := h.SaveDeviceSkills(protocol.HostDeviceID, "host", core.DeviceSkillsConfig{
		Selected: []string{"own/alpha"},
		Targets: map[string]core.SkillTargetOverride{
			"/old/custom": {Include: []string{"own/beta"}},
		},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: protocol.HostDeviceID,
		Patterns: []string{"own/beta"},
		On:       true,
	}); err != nil {
		t.Fatalf("common toggle should succeed even when an older custom target exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(geminiDir, "beta", "SKILL.md")); err != nil {
		t.Fatalf("expected beta deployed to geminiDir: %v", err)
	}
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestDefaultRemoteHostAutoConnectSyncAndAuthStop(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CTM_HOSTS", filepath.Join(tmp, "hosts.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(tmp, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(tmp, "skills-state.json"))
	agentsDir := filepath.Join(tmp, ".agents", "skills")
	t.Setenv("CTM_SKILL_TARGETS", agentsDir)

	remoteHome := core.Home{Dir: filepath.Join(tmp, "remote-home")}.WithPlugins(core.NewRegistry())
	if err := remoteHome.Open(); err != nil {
		t.Fatal(err)
	}
	remoteSvc := host.NewService(remoteHome)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	if _, err := remoteSvc.SkillNew(ctx, "srv-skill", "Server skill"); err != nil {
		t.Fatal(err)
	}
	tk, err := remoteSvc.Peers.IssueTicket("tcRemote", "permanent", "")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := host.DecodePairingKey(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	peerID, peerSecret, _, err := remoteSvc.Peers.RedeemTicket(payload.Token, "client-pc")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := remoteHome.SaveDeviceSkills(peerID, "client-pc", core.DeviceSkillsConfig{
		Selected: []string{"own/srv-skill"},
	}, nil); err != nil {
		t.Fatal(err)
	}

	hf, err := LoadHosts()
	if err != nil {
		t.Fatal(err)
	}
	hf = hf.Upsert(HostConfig{
		ID:         "remote",
		Name:       "remote",
		Kind:       "tailcat",
		Addr:       "tcRemote",
		PeerID:     peerID,
		PeerSecret: peerSecret,
		Role:       "permanent",
	})
	hf.Default = "remote"
	if err := SaveHosts(hf); err != nil {
		t.Fatal(err)
	}

	var online atomic.Bool
	var attempts atomic.Int32
	var lastConnMu atomic.Value

	mgr := NewManager(filepath.Join(tmp, "local-home"), nil)
	mgr.RetryBaseDelay = 15 * time.Millisecond
	mgr.DialTailcat = func(_ context.Context, _ string, pID, pSec string) (net.Conn, error) {
		attempts.Add(1)
		if !online.Load() {
			return nil, os.ErrDeadlineExceeded
		}
		role, err := remoteSvc.Peers.Authenticate(pID, pSec)
		if err != nil {
			return nil, fmt.Errorf("%w: %s", tailcat.ErrAuthRejected, err.Error())
		}
		cConn, sConn := net.Pipe()
		lastConnMu.Store(sConn)
		sess := protocol.NewRPCServer(sConn, host.ScopedBackend(remoteSvc, role, pID))
		untrack := remoteSvc.Peers.TrackConn(pID, role, sConn, nil, sess.Call)
		go func() {
			defer untrack()
			_ = sess.Serve(ctx)
		}()
		return cConn, nil
	}
	defer mgr.Close()

	mgr.StartDefaultHostSync(ctx)
	waitUntil(t, 2*time.Second, "offline dial attempt", func() bool {
		return attempts.Load() > 0 && mgr.HostError("remote") != ""
	})

	online.Store(true)
	waitUntil(t, 3*time.Second, "automatic sync on connect", func() bool {
		_, err := os.Stat(filepath.Join(agentsDir, "srv-skill", "SKILL.md"))
		return err == nil
	})

	if _, err := remoteSvc.SkillNew(ctx, "pushed-skill", "Pushed from host"); err != nil {
		t.Fatal(err)
	}
	if _, err := remoteSvc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerID,
		Patterns: []string{"pushed-skill"},
		On:       true,
	}); err != nil {
		t.Fatalf("host push toggle to connected client failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "pushed-skill", "SKILL.md")); err != nil {
		t.Fatalf("expected host-initiated push sync on client disk: %v", err)
	}

	if _, err := remoteSvc.SkillNew(ctx, "reconn-skill", "Synced on reconnect"); err != nil {
		t.Fatal(err)
	}
	if _, err := remoteHome.SaveDeviceSkills(peerID, "client-pc", core.DeviceSkillsConfig{
		Selected: []string{"own/srv-skill", "own/pushed-skill", "own/reconn-skill"},
	}, nil); err != nil {
		t.Fatal(err)
	}
	if prevConn, ok := lastConnMu.Load().(net.Conn); ok && prevConn != nil {
		_ = prevConn.Close()
	}
	waitUntil(t, 3*time.Second, "automatic reconnect and resync after transient drop", func() bool {
		_, err := os.Stat(filepath.Join(agentsDir, "reconn-skill", "SKILL.md"))
		return err == nil
	})

	if err := remoteSvc.RevokePeer(ctx, peerID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 3*time.Second, "auth rejection recorded", func() bool {
		return strings.Contains(mgr.HostError("remote"), "인증") || strings.Contains(mgr.HostError("remote"), "해지")
	})
	afterRevoke := attempts.Load()
	time.Sleep(100 * time.Millisecond)
	if attempts.Load() != afterRevoke {
		t.Fatalf("expected retry loop to stop after permanent auth error: before=%d after=%d", afterRevoke, attempts.Load())
	}

	if df, err := remoteHome.Devices(); err == nil {
		if _, exists := df.Devices[peerID]; exists {
			t.Fatal("RevokePeer must remove peer from devices.json")
		}
	}
}

func TestManagerOpenEvictsClosedRPCClient(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CTM_HOSTS", filepath.Join(tmp, "hosts.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(tmp, "skills-state.json"))

	remoteHome := core.Home{Dir: filepath.Join(tmp, "remote")}.WithPlugins(core.NewRegistry())
	if err := remoteHome.Open(); err != nil {
		t.Fatal(err)
	}
	remoteSvc := host.NewService(remoteHome)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hf, err := LoadHosts()
	if err != nil {
		t.Fatal(err)
	}
	hf = hf.Upsert(HostConfig{
		ID:         "secondary",
		Name:       "secondary",
		Kind:       "tailcat",
		Addr:       "tcSec",
		PeerID:     "p_sec",
		PeerSecret: "s_sec",
		Role:       "permanent",
	})
	if err := SaveHosts(hf); err != nil {
		t.Fatal(err)
	}

	var dialCount atomic.Int32
	var lastServerConn net.Conn
	mgr := NewManager(filepath.Join(tmp, "local"), nil)
	mgr.DialTailcat = func(_ context.Context, _ string, pID, _ string) (net.Conn, error) {
		dialCount.Add(1)
		cConn, sConn := net.Pipe()
		lastServerConn = sConn
		sess := protocol.NewRPCServer(sConn, host.ScopedBackend(remoteSvc, "permanent", pID))
		go func() {
			_ = sess.Serve(ctx)
		}()
		return cConn, nil
	}
	defer mgr.Close()

	b1, _, err := mgr.Open(ctx, "secondary")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b1.Revision(ctx); err != nil {
		t.Fatal(err)
	}
	_ = lastServerConn.Close()
	waitUntil(t, 2*time.Second, "rpc client closed", func() bool {
		return isBackendClosed(b1)
	})

	b2, _, err := mgr.Open(ctx, "secondary")
	if err != nil {
		t.Fatalf("expected Open to evict closed client and redial: %v", err)
	}
	if _, err := b2.Revision(ctx); err != nil {
		t.Fatalf("expected fresh redialed client to succeed: %v", err)
	}
	if dialCount.Load() != 2 {
		t.Fatalf("expected 2 dials, got %d", dialCount.Load())
	}
}

func TestSyncDoesNotCreateEmptyTargetDirs(t *testing.T) {
	tmp := t.TempDir()
	agentsDir := filepath.Join(tmp, ".agents", "skills")
	claudeDir := filepath.Join(tmp, ".claude", "skills")
	geminiDir := filepath.Join(tmp, ".gemini", "config", "skills")
	stateFile := filepath.Join(tmp, "state", "skills-state.json")
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{agentsDir, claudeDir, geminiDir}, string(os.PathListSeparator)))
	t.Setenv("CTM_SKILLS_STATE", stateFile)

	h := core.Home{Dir: filepath.Join(tmp, "home")}.WithPlugins(core.NewRegistry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	svc := host.NewService(h)
	ctx := context.Background()

	if _, err := svc.SkillNew(ctx, "alpha", "Alpha"); err != nil {
		t.Fatal(err)
	}

	res, err := SyncSkills(ctx, LocalHostID, svc, false)
	if err != nil {
		t.Fatalf("empty sync failed: %v", err)
	}
	if len(res.Added) != 0 || len(res.Removed) != 0 {
		t.Fatalf("unexpected sync result: %+v", res)
	}
	for _, dir := range []string{agentsDir, claudeDir, geminiDir} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected %s not to be created when nothing is synced", dir)
		}
	}
	if _, err := os.Stat(stateFile); !os.IsNotExist(err) {
		t.Fatalf("expected %s not to be written when nothing changed", stateFile)
	}

	res, err = SyncSkillsWithConfig(ctx, LocalHostID, svc, protocol.DeviceSkillsConfig{
		Targets: map[string]protocol.SkillTargetOverride{
			"agents": {Include: []string{"own/alpha"}},
		},
	}, nil, false, false)
	if err != nil {
		t.Fatalf("agents-only sync failed: %v", err)
	}
	if len(res.Added) != 1 || res.Added[0] != "own/alpha" {
		t.Fatalf("unexpected agents-only sync result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(agentsDir, "alpha", "SKILL.md")); err != nil {
		t.Fatalf("expected alpha synced to agentsDir: %v", err)
	}
	for _, dir := range []string{claudeDir, geminiDir} {
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Fatalf("expected unused target %s not to be created", dir)
		}
	}
}
