package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
	"ctm/internal/updater"
)

func TestServerRunHTTPPairAndShutdown(t *testing.T) {
	homeDir := filepath.Join(t.TempDir(), "home")
	ctx, cancel := context.WithCancel(context.Background())

	type readyEvent struct {
		url    string
		ticket *api.PairingTicket
	}
	readyCh := make(chan readyEvent, 1)
	doneCh := make(chan error, 1)

	go func() {
		doneCh <- Run(ctx, Options{
			HomeDir:  homeDir,
			Host:     "127.0.0.1",
			Port:     0,
			Pair:     true,
			TTL:      "5m",
			Registry: core.NewRegistry(),
			OnReady: func(webURL string, ticket *api.PairingTicket) {
				readyCh <- readyEvent{url: webURL, ticket: ticket}
			},
		})
	}()

	defer func() {
		cancel()
		select {
		case err := <-doneCh:
			if err != nil {
				t.Errorf("server exited with error: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("timed out waiting for server shutdown")
		}
	}()

	var ready readyEvent
	select {
	case ready = <-readyCh:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server ready")
	}
	if ready.url == "" || ready.ticket == nil || ready.ticket.Code == "" {
		t.Fatalf("expected webURL and pairing ticket, got %+v", ready)
	}

	exch, err := api.NewRemoteClient(ready.url, "").ExchangePairingTicket(ctx, ready.ticket.Code, "test-client")
	if err != nil {
		t.Fatalf("ExchangePairingTicket failed: %v", err)
	}
	authed := api.NewRemoteClient(ready.url, exch.Token)
	if _, err := authed.WriteDoc(ctx, "demo", "hello.md", api.DocInput{
		Title: api.Some("서버 테스트"),
		Body:  api.Some("hello over http"),
		By:    "agent:test",
	}); err != nil {
		t.Fatalf("WriteDoc failed: %v", err)
	}
	doc, err := authed.ReadDetail(ctx, "hello.md", "demo")
	if err != nil || doc.Doc.Title != "서버 테스트" {
		t.Fatalf("ReadDetail failed: err=%v doc=%+v", err, doc)
	}
}

func TestServerAutoUpdateTriggersRestart(t *testing.T) {
	t.Setenv("CTM_NO_AUTO_UPDATE", "")
	t.Setenv("CTM_AUTO_UPDATE", "")

	tmp := t.TempDir()
	homeDir := filepath.Join(tmp, "home")
	exePath := filepath.Join(tmp, "ctm")
	if err := os.WriteFile(exePath, []byte("old-server-bin"), 0755); err != nil {
		t.Fatal(err)
	}
	newBytes := []byte("new-server-bin-v9.9.9")
	sum := sha256.Sum256(newBytes)
	asset := updater.AssetName(runtime.GOOS, runtime.GOARCH)
	checksums := fmt.Sprintf("%s  %s\n", hex.EncodeToString(sum[:]), asset)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v9.9.9", http.StatusFound)
		case "/releases/download/v9.9.9/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case "/releases/download/v9.9.9/" + asset:
			_, _ = w.Write(newBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	var restarted atomic.Bool
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := Run(ctx, Options{
		HomeDir:            homeDir,
		Host:               "127.0.0.1",
		Port:               0,
		AutoUpdate:         true,
		UpdateInitialDelay: 10 * time.Millisecond,
		UpdateInterval:     time.Hour,
		UpdateBaseURL:      ts.URL,
		UpdateExePath:      exePath,
		UpdateStateDir:     filepath.Join(tmp, "state"),
		Registry:           core.NewRegistry(),
		OnRestart: func() error {
			restarted.Store(true)
			return nil
		},
	})
	if err != nil {
		t.Fatalf("Run returned error: %v", err)
	}
	if !restarted.Load() {
		t.Fatal("expected OnRestart to be called after server auto-update")
	}
	got, err := os.ReadFile(exePath)
	if err != nil || string(got) != string(newBytes) {
		t.Fatalf("expected replaced server binary, got %q err=%v", string(got), err)
	}
}
