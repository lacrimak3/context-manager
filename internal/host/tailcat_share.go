package host

import (
	"context"
	"net"
	"time"

	"ctm/internal/protocol"
	"ctm/internal/transport/tailcat"
)

type TailcatShare struct {
	listener *tailcat.Listener
	cancel   context.CancelFunc
}

func NewTailcatShare(svc *Service) *TailcatShare {
	return &TailcatShare{
		listener: tailcat.NewListener(svc.Peers.HostKeyPath()),
	}
}

func (t *TailcatShare) Start(ctx context.Context, svc *Service) (string, error) {
	shareCtx, cancel := context.WithCancel(ctx)
	addr, err := t.listener.Start(shareCtx, func(conn net.Conn, disconnect func()) {
		handleTailcatConn(shareCtx, svc, conn, disconnect)
	})
	if err != nil {
		cancel()
		return "", err
	}
	t.cancel = cancel
	return addr, nil
}

func (t *TailcatShare) Stop() error {
	if t.cancel != nil {
		t.cancel()
		t.cancel = nil
	}
	return t.listener.Stop()
}

func (t *TailcatShare) Addr() string {
	return t.listener.Addr()
}

func (t *TailcatShare) Running() bool {
	return t.listener.Running()
}

func handleTailcatConn(ctx context.Context, svc *Service, conn net.Conn, disconnect func()) {
	req, err := tailcat.ReadHandshake[tailcat.HandshakeRequest](conn)
	if err != nil {
		_ = conn.Close()
		return
	}
	switch req.Mode {
	case "pair":
		peerID, secret, role, err := svc.Peers.RedeemTicket(req.Token, req.DeviceName)
		if err != nil {
			_ = tailcat.WriteHandshake(conn, tailcat.HandshakeResponse{OK: false, Error: err.Error()})
			_ = conn.Close()
			return
		}
		_ = tailcat.WriteHandshake(conn, tailcat.HandshakeResponse{
			OK:         true,
			PeerID:     peerID,
			PeerSecret: secret,
			Role:       role,
		})
		_ = conn.Close()
	case "auth":
		role, err := svc.Peers.Authenticate(req.PeerID, req.PeerSecret)
		if err != nil {
			_ = tailcat.WriteHandshake(conn, tailcat.HandshakeResponse{OK: false, Error: err.Error()})
			_ = conn.Close()
			return
		}
		if err := tailcat.WriteHandshake(conn, tailcat.HandshakeResponse{
			OK:     true,
			PeerID: req.PeerID,
			Role:   role,
		}); err != nil {
			_ = conn.Close()
			return
		}
		sess := protocol.NewRPCServer(conn, ScopedBackend(svc, role, req.PeerID))
		untrack := svc.Peers.TrackConn(req.PeerID, role, conn, disconnect, sess.Call)
		defer untrack()
		sess.StartHeartbeat(ctx, 15*time.Second, 10*time.Second)
		_ = sess.Serve(ctx)
	default:
		_ = tailcat.WriteHandshake(conn, tailcat.HandshakeResponse{OK: false, Error: "지원하지 않는 연결 요청입니다"})
		_ = conn.Close()
	}
}
