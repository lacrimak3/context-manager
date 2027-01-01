package host

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"

	"ctm/internal/core"
	"ctm/internal/plugins/spec"
	"ctm/internal/plugins/task"
	"ctm/internal/protocol"
)

func testService(t *testing.T) *Service {
	t.Helper()
	reg := core.NewRegistry(spec.New(), task.New())
	h := core.Home{Dir: filepath.Join(t.TempDir(), "home")}.WithPlugins(reg)
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	return NewService(h)
}

func TestRPCParityAndEvents(t *testing.T) {
	svc := testService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cConn, sConn := net.Pipe()
	go func() {
		_ = protocol.ServeRPC(ctx, sConn, ScopedBackend(svc, "permanent", "peer_test"))
	}()
	rpc := protocol.NewRPCClient(cConn)
	defer rpc.Close()

	evCh, err := rpc.SubscribeRevision(ctx)
	if err != nil {
		t.Fatal(err)
	}

	created, err := rpc.WriteDoc(ctx, protocol.WriteDocRequest{
		Space: "demo",
		Path:  "note.md",
		Input: protocol.DocInput{
			Type:   protocol.Some("concept"),
			Title:  protocol.Some("RPC 테스트"),
			Status: protocol.Some("active"),
			Body:   protocol.Some("hello world"),
			By:     "agent:test",
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case rev := <-evCh:
		if rev == "" {
			t.Fatal("expected non-empty revision event")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for revision_changed event")
	}

	localDoc, err := svc.Read(ctx, created.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	remoteDoc, err := rpc.Read(ctx, created.Path, "")
	if err != nil {
		t.Fatal(err)
	}
	if localDoc.Title != remoteDoc.Title || localDoc.Base != remoteDoc.Base {
		t.Fatalf("mismatch: local=%+v remote=%+v", localDoc, remoteDoc)
	}

	_, err = rpc.Read(ctx, "missing.md", "demo")
	if !errors.Is(err, protocol.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	searchRes, err := rpc.Search(ctx, protocol.SearchOptions{Query: "RPC", Scope: protocol.Scope{All: true}})
	if err != nil || searchRes.Total != 1 {
		t.Fatalf("search: %+v err=%v", searchRes, err)
	}

	detail, err := rpc.ReadDetail(ctx, created.Path, "")
	if err != nil || !detail.Editable {
		t.Fatalf("detail: %+v err=%v", detail, err)
	}
}

func TestTemporaryPeerRBACAndRevoke(t *testing.T) {
	svc := testService(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ticket, err := svc.Peers.IssueTicket("tcTestAddr", "temporary", "1h")
	if err != nil {
		t.Fatal(err)
	}
	if ticket.Kind != "temporary" {
		t.Fatalf("expected temporary ticket, got %s", ticket.Kind)
	}
	peerID, secret, role, err := svc.Peers.RedeemTicket("invalid", "dev")
	if err == nil || peerID != "" {
		t.Fatal("expected invalid token to fail")
	}
	var payload PairingPayload
	payload, err = DecodePairingKey(ticket.Key)
	if err != nil {
		t.Fatal(err)
	}
	peerID, secret, role, err = svc.Peers.RedeemTicket(payload.Token, "temp-vm")
	if err != nil {
		t.Fatal(err)
	}
	if role != "temporary" {
		t.Fatalf("expected temporary role, got %s", role)
	}
	if _, _, _, err := svc.Peers.RedeemTicket(payload.Token, "replay"); err == nil {
		t.Fatal("pairing ticket must be single-use")
	}
	if authRole, err := svc.Peers.Authenticate(peerID, secret); err != nil || authRole != "temporary" {
		t.Fatalf("auth temp failed: role=%s err=%v", authRole, err)
	}

	cConn, sConn := net.Pipe()
	untrack := svc.Peers.TrackConn(peerID, role, sConn, nil)
	go func() {
		defer untrack()
		_ = protocol.ServeRPC(ctx, sConn, ScopedBackend(svc, role, peerID))
	}()
	rpc := protocol.NewRPCClient(cConn)
	defer rpc.Close()

	if _, err := rpc.IssuePairingKey(ctx, protocol.IssuePairingKeyRequest{Kind: "permanent"}); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp IssuePairingKey, got %v", err)
	}
	if _, err := rpc.ListPeers(ctx); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp ListPeers, got %v", err)
	}
	if err := rpc.RevokePeer(ctx, peerID); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp RevokePeer, got %v", err)
	}
	if _, err := rpc.StartSharing(ctx); !errors.Is(err, protocol.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for temp StartSharing, got %v", err)
	}

	if err := svc.Peers.RevokePeer(peerID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Peers.Authenticate(peerID, secret); err == nil {
		t.Fatal("revoked temp peer must not authenticate")
	}
}
