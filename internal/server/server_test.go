package server

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
)

func TestServerRunHTTPPairAndLiveSSE(t *testing.T) {
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")

	ctx, cancel := context.WithCancel(context.Background())
	readyCh := make(chan struct {
		url    string
		ticket *api.PairingTicket
	}, 1)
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
				readyCh <- struct {
					url    string
					ticket *api.PairingTicket
				}{url: webURL, ticket: ticket}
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

	var webURL string
	var ticket *api.PairingTicket
	select {
	case ready := <-readyCh:
		webURL = ready.url
		ticket = ready.ticket
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for server ready")
	}
	if webURL == "" || ticket == nil || ticket.Code == "" {
		t.Fatalf("expected webURL and pairing ticket, got url=%q ticket=%+v", webURL, ticket)
	}

	c := api.NewRemoteClient(webURL, "")
	exch, err := c.ExchangePairingTicket(ctx, ticket.Code, "test-client")
	if err != nil {
		t.Fatalf("ExchangePairingTicket failed: %v", err)
	}
	authed := api.NewRemoteClient(webURL, exch.Token)

	sseCtx, sseCancel := context.WithTimeout(ctx, 5*time.Second)
	defer sseCancel()
	revs, err := authed.SubscribeEvents(sseCtx)
	if err != nil {
		t.Fatalf("SubscribeEvents failed: %v", err)
	}

	var first string
	select {
	case first = <-revs:
	case <-sseCtx.Done():
		t.Fatal("timed out waiting for initial SSE revision")
	}

	if _, err := authed.WriteDoc(ctx, "demo", "hello.md", api.DocInput{
		Type:   api.Some("concept"),
		Title:  api.Some("서버 테스트"),
		Status: api.Some("active"),
		Body:   api.Some("hello over http"),
		By:     "agent:test",
	}); err != nil {
		t.Fatalf("WriteDoc failed: %v", err)
	}

	select {
	case next := <-revs:
		if next == "" || next == first {
			t.Fatalf("expected SSE revision update, first=%q next=%q", first, next)
		}
	case <-sseCtx.Done():
		t.Fatal("timed out waiting for SSE revision update")
	}

	doc, err := authed.ReadDetail(ctx, "hello.md", "demo")
	if err != nil {
		t.Fatalf("ReadDetail failed: %v", err)
	}
	if doc.Doc.Title != "서버 테스트" {
		t.Fatalf("unexpected doc title: %q", doc.Doc.Title)
	}
}
