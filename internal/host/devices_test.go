package host

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ctm/internal/protocol"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func createHostSkillRepo(t *testing.T, files map[string]string) string {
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

func addPermanentPeer(t *testing.T, svc *Service, name string) (string, string) {
	t.Helper()
	tk, err := svc.Peers.IssueTicket("tcAddr", "permanent", "")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := DecodePairingKey(tk.Key)
	if err != nil {
		t.Fatal(err)
	}
	peerID, secret, role, err := svc.Peers.RedeemTicket(payload.Token, name)
	if err != nil || role != "permanent" {
		t.Fatalf("redeem failed: role=%s err=%v", role, err)
	}
	return peerID, secret
}

func connectMockPeer(
	t *testing.T,
	ctx context.Context,
	svc *Service,
	peerID string,
	syncHandler func(ctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error),
) (*protocol.RPCClient, func()) {
	t.Helper()
	cConn, sConn := net.Pipe()
	sess := protocol.NewRPCServer(sConn, ScopedBackend(svc, "permanent", peerID))
	untrack := svc.Peers.TrackConn(peerID, "permanent", sConn, nil, sess.Call)
	go func() {
		defer untrack()
		_ = sess.Serve(ctx)
	}()
	rpcClient := protocol.NewRPCClientWithHandlers(cConn, func(*protocol.RPCClient) map[string]protocol.RPCHandlerFunc {
		return map[string]protocol.RPCHandlerFunc{
			"client.skill_sync": func(hctx context.Context, raw json.RawMessage) (any, error) {
				var req protocol.RemoteSkillSyncRequest
				if err := json.Unmarshal(raw, &req); err != nil {
					return nil, err
				}
				return syncHandler(hctx, req)
			},
		}
	})
	cleanup := func() {
		_ = rpcClient.Close()
		_ = sConn.Close()
	}
	return rpcClient, cleanup
}

func waitPeerOffline(t *testing.T, ctx context.Context, svc *Service, peerID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		dev, err := svc.DeviceSkills(ctx, peerID)
		if err == nil && !dev.Online {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for peer %s to become offline", peerID)
}

func TestPerDeviceRemoteSyncCommitRollbackAndCopy(t *testing.T) {
	svc := testService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var localSyncCalls atomic.Int32
	svc.SetLocalSkillSyncer(func(_ context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		localSyncCalls.Add(1)
		skipped := []string{}
		for tk := range req.Skills.Targets {
			if tk == "/unsupported/path" {
				skipped = append(skipped, tk)
			}
		}
		return &protocol.SkillSyncResult{
			Added:          append([]string{}, req.Skills.Selected...),
			SkippedTargets: skipped,
		}, nil
	})

	if _, err := svc.SkillNew(ctx, "alpha", "Alpha skill"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillNew(ctx, "beta", "Beta skill"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SkillNew(ctx, "gamma", "Gamma skill"); err != nil {
		t.Fatal(err)
	}

	peerA, _ := addPermanentPeer(t, svc, "desktop-win")
	peerB, _ := addPermanentPeer(t, svc, "laptop-linux")
	offlinePeer, _ := addPermanentPeer(t, svc, "offline-box")

	var peerAMu sync.Mutex
	var peerASynced []protocol.DeviceSkillsConfig
	var failPeerA atomic.Bool
	var conflictPeerA atomic.Bool

	rpcA, closeA := connectMockPeer(t, ctx, svc, peerA, func(_ context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		if failPeerA.Load() {
			return nil, errors.New("permission denied")
		}
		if conflictPeerA.Load() && !req.Replace {
			return &protocol.SkillSyncResult{Conflicts: []string{"~/.claude/skills/alpha"}}, nil
		}
		peerAMu.Lock()
		peerASynced = append(peerASynced, req.Skills)
		peerAMu.Unlock()
		skipped := []string{}
		for tk := range req.Skills.Targets {
			if tk == "/opt/linux-only" {
				skipped = append(skipped, tk)
			}
		}
		return &protocol.SkillSyncResult{
			Added:          append([]string{}, req.Skills.Selected...),
			SkippedTargets: skipped,
		}, nil
	})
	defer closeA()

	_, closeB := connectMockPeer(t, ctx, svc, peerB, func(_ context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		return &protocol.SkillSyncResult{Added: append([]string{}, req.Skills.Selected...)}, nil
	})
	defer closeB()

	if _, err := svc.SkillSet(ctx, []string{"alpha"}, true, false); err != nil {
		t.Fatalf("host SkillSet alpha failed: %v", err)
	}
	if localSyncCalls.Load() != 1 {
		t.Fatalf("expected Service.SkillSet to invoke localSyncer, got %d", localSyncCalls.Load())
	}

	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: protocol.HostDeviceID,
		Patterns: []string{"beta"},
		Target:   "/unsupported/path",
		On:       true,
	}); err == nil {
		t.Fatal("expected error when explicit toggle target is unsupported on device")
	}

	resA, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerA,
		Patterns: []string{"beta"},
		On:       true,
	})
	if err != nil {
		t.Fatalf("remote toggle peerA failed: %v", err)
	}
	if len(resA.Device.Skills.Selected) != 1 || resA.Device.Skills.Selected[0] != "own/beta" {
		t.Fatalf("unexpected peerA state: dev=%+v", resA.Device)
	}

	failPeerA.Store(true)
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerA,
		Patterns: []string{"alpha"},
		On:       true,
	}); err == nil {
		t.Fatal("expected error when remote sync fails")
	}
	failPeerA.Store(false)
	devA, err := svc.DeviceSkills(ctx, peerA)
	if err != nil || len(devA.Skills.Selected) != 1 || devA.Skills.Selected[0] != "own/beta" {
		t.Fatalf("host config must not change on remote sync failure: %+v err=%v", devA, err)
	}

	conflictPeerA.Store(true)
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerA,
		Patterns: []string{"alpha"},
		On:       true,
	}); !errors.Is(err, protocol.ErrConflict) {
		t.Fatalf("expected ErrConflict when remote reports local conflicts, got %v", err)
	}
	devA, err = svc.DeviceSkills(ctx, peerA)
	if err != nil || len(devA.Skills.Selected) != 1 || devA.Skills.Selected[0] != "own/beta" {
		t.Fatalf("host config must not change on local conflict: %+v err=%v", devA, err)
	}
	conflictPeerA.Store(false)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
			DeviceID: peerA,
			Patterns: []string{"alpha"},
			On:       true,
		})
		errs <- err
	}()
	go func() {
		defer wg.Done()
		_, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
			DeviceID: peerA,
			Patterns: []string{"gamma"},
			On:       true,
		})
		errs <- err
	}()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("concurrent device toggle failed: %v", err)
		}
	}
	devA, err = svc.DeviceSkills(ctx, peerA)
	if err != nil || len(devA.Skills.Selected) != 3 {
		t.Fatalf("concurrent device toggles must not lose updates: %+v err=%v", devA, err)
	}

	selfDevA, err := rpcA.DeviceSkills(ctx, "")
	if err != nil || selfDevA.ID != peerA || !selfDevA.Self {
		t.Fatalf("remote peer self DeviceSkills failed: %+v err=%v", selfDevA, err)
	}
	if _, err := rpcA.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		Patterns: []string{"gamma"},
		On:       false,
	}); err != nil {
		t.Fatalf("remote peer self ToggleDeviceSkills failed: %v", err)
	}
	if _, err := rpcA.SkillSet(ctx, []string{"gamma"}, true, false); err != nil {
		t.Fatalf("remote peer self SkillSet failed: %v", err)
	}

	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: offlinePeer,
		Patterns: []string{"alpha"},
		On:       true,
	}); !errors.Is(err, protocol.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable for offline peer toggle, got %v", err)
	}

	if _, err := svc.Home.SaveDeviceSkills(offlinePeer, "offline-box", toCoreDeviceSkills(protocol.DeviceSkillsConfig{
		Selected: []string{"own/alpha"},
		Targets: map[string]protocol.SkillTargetOverride{
			"claude":          {Exclude: []string{"own/alpha"}},
			"agents":          {Include: []string{"own/beta"}},
			"/opt/linux-only": {Include: []string{"own/beta"}},
		},
	}), nil); err != nil {
		t.Fatal(err)
	}

	devices, err := rpcA.ListDevices(ctx)
	if err != nil || len(devices) != 4 {
		t.Fatalf("list devices: %+v err=%v", devices, err)
	}

	copyRes, err := svc.CopyDeviceSkills(ctx, protocol.DeviceSkillCopyRequest{
		FromDeviceID: offlinePeer,
		ToDeviceID:   peerA,
	})
	if err != nil {
		t.Fatalf("copy from offline to online peerA failed: %v", err)
	}
	if len(copyRes.Sync.SkippedTargets) != 1 || copyRes.Sync.SkippedTargets[0] != "/opt/linux-only" {
		t.Fatalf("expected skipped custom target, got %+v", copyRes.Sync.SkippedTargets)
	}
	if _, hasCustom := copyRes.Device.Skills.Targets["/opt/linux-only"]; hasCustom {
		t.Fatalf("skipped custom target should be omitted from target config: %+v", copyRes.Device.Skills.Targets)
	}

	if _, err := svc.CopyDeviceSkills(ctx, protocol.DeviceSkillCopyRequest{
		FromDeviceID: peerA,
		ToDeviceID:   offlinePeer,
	}); !errors.Is(err, protocol.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable copying to offline target, got %v", err)
	}

	if _, err := svc.CopyDeviceSkills(ctx, protocol.DeviceSkillCopyRequest{
		FromDeviceID: "missing-device",
		ToDeviceID:   peerA,
	}); !errors.Is(err, protocol.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing source device, got %v", err)
	}

	if err := os.RemoveAll(filepath.Join(svc.Home.Dir, "skills", "own", "alpha")); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: protocol.HostDeviceID,
		Patterns: []string{"own/alpha"},
		On:       false,
	}); err != nil {
		t.Fatalf("expected stale deleted skill to remain removable: %v", err)
	}

	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerB,
		Patterns: []string{"beta"},
		Target:   "gemini",
		On:       true,
	}); err != nil {
		t.Fatalf("peerB target override toggle failed: %v", err)
	}
	hostAfterB, err := svc.DeviceSkills(ctx, protocol.HostDeviceID)
	if err != nil || len(hostAfterB.Skills.Selected) != 0 {
		t.Fatalf("peerB toggle must not affect host: %+v err=%v", hostAfterB, err)
	}
	peerAAfterB, err := svc.DeviceSkills(ctx, peerA)
	if err != nil || len(peerAAfterB.Skills.Selected) != 1 || peerAAfterB.Skills.Selected[0] != "own/alpha" {
		t.Fatalf("peerB toggle must not affect peerA: %+v err=%v", peerAAfterB, err)
	}

	dropPeer, _ := addPermanentPeer(t, svc, "drop-mid-sync")
	inFlightStarted := make(chan struct{})
	var closeDrop func()
	_, closeDrop = connectMockPeer(t, ctx, svc, dropPeer, func(_ context.Context, _ protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		close(inFlightStarted)
		go closeDrop()
		time.Sleep(200 * time.Millisecond)
		return &protocol.SkillSyncResult{}, nil
	})
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: dropPeer,
		Patterns: []string{"beta"},
		On:       true,
	}); err == nil {
		t.Fatal("expected error when peer disconnects mid-sync")
	}
	<-inFlightStarted
	dropDev, err := svc.DeviceSkills(ctx, dropPeer)
	if err != nil || len(dropDev.Skills.Selected) != 0 {
		t.Fatalf("host devices config must not change on in-flight disconnect: %+v err=%v", dropDev, err)
	}

	closeA()
	waitPeerOffline(t, ctx, svc, peerA)
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: peerA,
		Patterns: []string{"beta"},
		On:       true,
	}); !errors.Is(err, protocol.ErrUnavailable) {
		t.Fatalf("expected ErrUnavailable after peerA disconnect, got %v", err)
	}

	origin := createHostSkillRepo(t, map[string]string{
		"skills/forkme/SKILL.md": "---\nname: forkme\ndescription: Fork test skill\n---\nbody\n",
	})
	if _, err := svc.SkillAdd(ctx, origin, "vendorpack"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		DeviceID: protocol.HostDeviceID,
		Patterns: []string{"vendorpack/forkme"},
		On:       true,
	}); err != nil {
		t.Fatal(err)
	}
	peerC, _ := addPermanentPeer(t, svc, "peer-c")
	rpcC, closeC := connectMockPeer(t, ctx, svc, peerC, func(_ context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		return &protocol.SkillSyncResult{Added: append([]string{}, req.Skills.Selected...)}, nil
	})
	defer closeC()
	if _, err := rpcC.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
		Patterns: []string{"vendorpack/forkme"},
		On:       true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := rpcC.SkillFork(ctx, "vendorpack/forkme"); err != nil {
		t.Fatalf("remote peer SkillFork failed: %v", err)
	}
	devC, err := svc.DeviceSkills(ctx, peerC)
	if err != nil || len(devC.Skills.Selected) != 1 || devC.Skills.Selected[0] != "own/forkme" {
		t.Fatalf("expected peerC to swap to own/forkme: %+v err=%v", devC, err)
	}
	hostAfterFork, err := svc.DeviceSkills(ctx, protocol.HostDeviceID)
	if err != nil || len(hostAfterFork.Skills.Selected) != 1 || hostAfterFork.Skills.Selected[0] != "vendorpack/forkme" {
		t.Fatalf("remote peer SkillFork must not modify host device config: %+v err=%v", hostAfterFork, err)
	}
	tempBackend := ScopedBackend(svc, "temporary", "temp_fork")
	if _, err := tempBackend.SkillFork(ctx, "vendorpack/forkme"); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp SkillFork, got %v", err)
	}
}
