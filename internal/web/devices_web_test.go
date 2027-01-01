package web_test

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ctm/internal/client"
	"ctm/internal/core"
	"ctm/internal/host"
	"ctm/internal/protocol"
	"ctm/internal/server"
	"ctm/internal/web"
)

func TestWebDeviceSkillsAPIsAndConflictHandling(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("alpha", "알파 스킬")
	check(t, err)
	_, err = h.SkillNew("dup", "내 중복 스킬")
	check(t, err)
	origin := gitRepo(t, map[string]string{
		"skills/dup/SKILL.md": "---\nname: dup\ndescription: 외부 중복 스킬\n---\nbody\n",
	})
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)

	svc := host.NewService(h)
	tk, err := svc.Peers.IssueTicket("tcAddr", "permanent", "")
	check(t, err)
	payload, err := host.DecodePairingKey(tk.Key)
	check(t, err)
	offlinePeerID, _, _, err := svc.Peers.RedeemTicket(payload.Token, "offline-laptop")
	check(t, err)
	_, err = h.SaveDeviceSkills(offlinePeerID, "offline-laptop", core.DeviceSkillsConfig{
		Selected: []string{"own/alpha"},
	}, nil)
	check(t, err)

	mgr := client.NewManager(h.Dir, func(string) (protocol.Backend, error) {
		return svc, nil
	})
	srv := httptest.NewServer(&web.Web{Manager: mgr})
	defer srv.Close()
	call := apiCaller(t, srv)

	status, devRes := call("GET", "/api/devices", "", false)
	equal(t, status, http.StatusOK)
	devices := devRes["devices"].([]any)
	equal(t, len(devices), 2)

	status, toggleRes := call("POST", "/api/device-skills/toggle", `{"device_id":"host","patterns":["own/alpha"],"on":true}`, true)
	equal(t, status, http.StatusOK)
	devObj := toggleRes["device"].(map[string]any)
	skillsObj := devObj["skills"].(map[string]any)
	equal(t, len(skillsObj["selected"].([]any)), 1)

	targets, err := client.SkillTargetList()
	check(t, err)
	claudePath := ""
	for _, tg := range targets {
		if tg.Key == "claude" {
			claudePath = tg.Path
		}
	}
	if _, err := os.Stat(filepath.Join(claudePath, "alpha", "SKILL.md")); err != nil {
		t.Fatalf("expected alpha in claude before exclude: %v", err)
	}

	status, claudeRes := call("POST", "/api/device-skills/toggle", `{"device_id":"host","patterns":["own/alpha"],"target":"claude","on":false}`, true)
	equal(t, status, http.StatusOK)
	claudeTargets := claudeRes["device"].(map[string]any)["skills"].(map[string]any)["targets"].(map[string]any)
	claudeExc := claudeTargets["claude"].(map[string]any)["exclude"].([]any)
	equal(t, len(claudeExc), 1)
	equal(t, claudeExc[0].(string), "own/alpha")
	if _, err := os.Stat(filepath.Join(claudePath, "alpha", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("alpha must be removed from claude directory after target exclude")
	}

	status, offRes := call("POST", "/api/device-skills/toggle", `{"device_id":"`+offlinePeerID+`","patterns":["own/alpha"],"on":false}`, true)
	equal(t, status, http.StatusServiceUnavailable)
	equal(t, offRes["code"].(string), "unavailable")

	status, offCopyRes := call("POST", "/api/device-skills/copy", `{"from_device_id":"host","to_device_id":"`+offlinePeerID+`"}`, true)
	equal(t, status, http.StatusServiceUnavailable)
	equal(t, offCopyRes["code"].(string), "unavailable")

	status, missCopyRes := call("POST", "/api/device-skills/copy", `{"from_device_id":"missing-dev","to_device_id":"host"}`, true)
	equal(t, status, http.StatusNotFound)
	equal(t, missCopyRes["code"].(string), "not_found")

	status, copyRes := call("POST", "/api/device-skills/copy", `{"from_device_id":"`+offlinePeerID+`","to_device_id":"host"}`, true)
	equal(t, status, http.StatusOK)
	copiedDev := copyRes["device"].(map[string]any)
	copiedSkills := copiedDev["skills"].(map[string]any)
	equal(t, len(copiedSkills["selected"].([]any)), 1)

	status, applyOK := call("POST", "/api/device-skills/apply", `{"device_id":"host","skills":{"selected":["own/alpha"],"targets":{"gemini":{"exclude":["own/alpha"]}}}}`, true)
	equal(t, status, http.StatusOK)
	applyTargets := applyOK["device"].(map[string]any)["skills"].(map[string]any)["targets"].(map[string]any)
	equal(t, len(applyTargets["gemini"].(map[string]any)["exclude"].([]any)), 1)

	status, conflictRes := call("POST", "/api/device-skills/apply", `{"device_id":"host","skills":{"selected":["own/dup","pack/dup"]}}`, true)
	equal(t, status, http.StatusConflict)
	equal(t, conflictRes["code"].(string), "skill_conflict")

	localAlpha := filepath.Join(targets[0].Path, "alpha", "SKILL.md")
	check(t, os.WriteFile(localAlpha, []byte("modified locally"), 0o644))
	status, localConflict := call("POST", "/api/device-skills/toggle", `{"device_id":"host","patterns":["own/alpha"],"on":false}`, true)
	equal(t, status, http.StatusConflict)
	equal(t, localConflict["code"].(string), "conflict")
	if len(localConflict["conflicts"].([]any)) == 0 {
		t.Fatalf("expected conflict paths in response: %+v", localConflict)
	}

	status, afterDevRes := call("GET", "/api/devices", "", false)
	equal(t, status, http.StatusOK)
	hostAfter := afterDevRes["devices"].([]any)[0].(map[string]any)
	selectedAfter := hostAfter["skills"].(map[string]any)["selected"].([]any)
	equal(t, len(selectedAfter), 1)

	status, setRes := call("POST", "/api/skill-set", `{"ids":["own/alpha"],"on":false,"replace":true}`, true)
	equal(t, status, http.StatusOK)
	setDev := setRes["device"].(map[string]any)["skills"].(map[string]any)["selected"].([]any)
	equal(t, len(setDev), 0)
}

func TestWebTemporaryPeerForbiddenAndRemoteOfflineServe(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("alpha", "알파 스킬")
	check(t, err)
	svc := host.NewService(h)

	tempMgr := client.NewManager(h.Dir, func(string) (protocol.Backend, error) {
		return host.ScopedBackend(svc, "temporary", "temp_1"), nil
	})
	tempSrv := httptest.NewServer(&web.Web{Manager: tempMgr})
	defer tempSrv.Close()
	call := apiCaller(t, tempSrv)

	status, devRes := call("GET", "/api/devices", "", false)
	equal(t, status, http.StatusOK)
	equal(t, devRes["role"].(string), "temporary")
	equal(t, len(devRes["devices"].([]any)), 0)
	equal(t, len(devRes["catalog"].([]any)), 0)

	status, browseRes := call("GET", "/api/skill-browse", "", false)
	equal(t, status, http.StatusForbidden)
	equal(t, browseRes["code"].(string), "forbidden")

	for _, tc := range []struct {
		op   string
		body string
	}{
		{"/api/device-skills/toggle", `{"patterns":["own/alpha"],"on":true}`},
		{"/api/device-skills/apply", `{"skills":{"selected":["own/alpha"]}}`},
		{"/api/device-skills/copy", `{"from_device_id":"host","to_device_id":"temp_1"}`},
		{"/api/skill-set", `{"ids":["own/alpha"],"on":true}`},
		{"/api/skill-sync", `{}`},
	} {
		st, res := call("POST", tc.op, tc.body, true)
		equal(t, st, http.StatusForbidden)
		equal(t, res["code"].(string), "forbidden")
	}

	hf, err := client.LoadHosts()
	check(t, err)
	hf = hf.Upsert(client.HostConfig{
		ID:         "offline-remote",
		Name:       "offline-remote",
		Kind:       "tailcat",
		Addr:       "tcOffline",
		PeerID:     "p1",
		PeerSecret: "s1",
		Role:       "permanent",
	})
	hf.Default = "offline-remote"
	check(t, client.SaveHosts(hf))

	offlineMgr := testManager(h)
	offlineMgr.DialTailcat = func(context.Context, string, string, string) (net.Conn, error) {
		return nil, os.ErrDeadlineExceeded
	}
	ctx, cancel := context.WithCancel(context.Background())
	readyCh := make(chan string, 1)
	errCh := make(chan error, 1)
	go func() {
		errCh <- web.Serve(ctx, offlineMgr, "127.0.0.1", 0, "", nil, func(addr string) {
			readyCh <- addr
		})
	}()

	select {
	case addr := <-readyCh:
		if addr == "" {
			t.Fatal("expected ready web URL even when default remote host is offline")
		}
	case err := <-errCh:
		t.Fatalf("web.Serve must not fail when default remote host is offline: %v", err)
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for web.Serve with offline default remote host")
	}
	cancel()
	check(t, <-errCh)

	srvCtx, srvCancel := context.WithCancel(context.Background())
	srvReady := make(chan client.ServerState, 1)
	srvErr := make(chan error, 1)
	go func() {
		srvErr <- server.Run(srvCtx, server.Options{
			HomeDir:   h.Dir,
			WebHost:   "127.0.0.1",
			WebPort:   0,
			Autostart: true,
			Registry:  h.Plugins,
			OnReady: func(st client.ServerState, _ string) {
				srvReady <- st
			},
		})
	}()
	select {
	case st := <-srvReady:
		if st.WebURL == "" {
			t.Fatal("expected server.Run ready even with offline default remote host")
		}
	case err := <-srvErr:
		t.Fatalf("server.Run must not fail when default remote host is offline: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server.Run with offline default remote host")
	}
	srvCancel()
	check(t, <-srvErr)
}
