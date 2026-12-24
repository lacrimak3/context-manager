package server

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ctm/internal/client"
	"ctm/internal/core"
	"ctm/internal/protocol"
)

func TestServerAutoStartSecretAndLiveSSE(t *testing.T) {
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOSTS", filepath.Join(root, "hosts.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var startOnce sync.Once
	starter := func(dir string) error {
		startOnce.Do(func() {
			go func() {
				defer close(done)
				_ = Run(ctx, Options{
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

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := client.EnsureServer(ctx, homeDir, starter); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent EnsureServer failed: %v", err)
	}

	st, err := client.LoadServerState(homeDir)
	if err != nil {
		t.Fatal(err)
	}

	badConn, err := net.DialTimeout("tcp", st.Addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = badConn.Write([]byte(`{"secret":"wrong","mode":"status"}` + "\n"))
	line, _ := bufio.NewReader(badConn).ReadBytes('\n')
	_ = badConn.Close()
	var badResp client.BridgeResponse
	if json.Unmarshal(line, &badResp) != nil || badResp.OK {
		t.Fatalf("expected invalid secret rejection, got %q", string(line))
	}

	info, err := client.QueryServerStatus(ctx, homeDir)
	if err != nil || !info.Running || info.WebURL == "" {
		t.Fatalf("status: %+v err=%v", info, err)
	}

	sseCtx, sseCancel := context.WithTimeout(ctx, 5*time.Second)
	defer sseCancel()
	req, err := http.NewRequestWithContext(sseCtx, http.MethodGet, info.WebURL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	revs := make(chan string, 4)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		for sc.Scan() {
			if d, ok := strings.CutPrefix(sc.Text(), "data: "); ok {
				revs <- d
			}
		}
	}()

	var first string
	select {
	case first = <-revs:
	case <-sseCtx.Done():
		t.Fatal("timed out waiting for initial SSE revision")
	}

	b, err := client.DialServerRPC(ctx, homeDir, "local", starter)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	if _, err := b.WriteDoc(ctx, protocol.WriteDocRequest{
		Space: "demo",
		Path:  "bridge.md",
		Input: protocol.DocInput{
			Type:   protocol.Some("concept"),
			Title:  protocol.Some("브리지 테스트"),
			Status: protocol.Some("active"),
			Body:   protocol.Some("bridge write"),
			By:     "agent:test",
		},
	}); err != nil {
		t.Fatal(err)
	}

	select {
	case next := <-revs:
		if next == "" || next == first {
			t.Fatalf("expected SSE revision update after bridge write, first=%q next=%q", first, next)
		}
	case <-sseCtx.Done():
		t.Fatal("timed out waiting for SSE revision after bridge write")
	}

	if err := client.StopServer(context.Background(), homeDir); err != nil {
		t.Fatalf("StopServer failed: %v", err)
	}
	<-done
}
