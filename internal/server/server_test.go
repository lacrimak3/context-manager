package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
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
