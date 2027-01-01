package tailcat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	tc "github.com/tailscale/tailcat"
	"tailscale.com/types/key"
)

const ServicePort uint16 = 4280

var ErrAuthRejected = errors.New("원격 홈 인증에 실패했습니다")

type Identity struct {
	NodeKey      key.NodePrivate
	PresharedKey tc.PresharedKey
}

type storedIdentity struct {
	NodeKey      string `json:"node_key"`
	PresharedKey string `json:"preshared_key"`
	Addr         string `json:"addr,omitempty"`
}

func LoadOrCreateIdentity(path string) (Identity, error) {
	raw, err := os.ReadFile(path)
	if err == nil {
		var s storedIdentity
		if err := json.Unmarshal(raw, &s); err == nil && s.NodeKey != "" {
			var nk key.NodePrivate
			if err := nk.UnmarshalText([]byte(s.NodeKey)); err != nil {
				return Identity{}, err
			}
			var psk tc.PresharedKey
			if s.PresharedKey != "" {
				if err := psk.UnmarshalText([]byte(s.PresharedKey)); err != nil {
					return Identity{}, err
				}
			} else {
				psk = tc.NewPresharedKey()
			}
			return Identity{NodeKey: nk, PresharedKey: psk}, nil
		}
	} else if !os.IsNotExist(err) {
		return Identity{}, err
	}

	id := Identity{
		NodeKey:      key.NewNode(),
		PresharedKey: tc.NewPresharedKey(),
	}
	if err := SaveIdentity(path, id, ""); err != nil {
		return Identity{}, err
	}
	return id, nil
}

func SaveIdentity(path string, id Identity, addr string) error {
	nkBytes, err := id.NodeKey.MarshalText()
	if err != nil {
		return err
	}
	pskBytes, err := id.PresharedKey.MarshalText()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(storedIdentity{
		NodeKey:      string(nkBytes),
		PresharedKey: string(pskBytes),
		Addr:         addr,
	}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ctm-key-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(raw, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func LoadSavedAddr(path string) string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var s storedIdentity
	if json.Unmarshal(raw, &s) != nil {
		return ""
	}
	return strings.TrimSpace(s.Addr)
}

type HandshakeRequest struct {
	Mode       string `json:"mode"`
	Token      string `json:"token,omitempty"`
	DeviceName string `json:"device_name,omitempty"`
	PeerID     string `json:"peer_id,omitempty"`
	PeerSecret string `json:"peer_secret,omitempty"`
}

type HandshakeResponse struct {
	OK         bool   `json:"ok"`
	Error      string `json:"error,omitempty"`
	PeerID     string `json:"peer_id,omitempty"`
	PeerSecret string `json:"peer_secret,omitempty"`
	Role       string `json:"role,omitempty"`
}

func WriteHandshake(conn net.Conn, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = conn.Write(data)
	return err
}

func ReadHandshake[T any](conn net.Conn) (T, error) {
	var v T
	_ = conn.SetReadDeadline(time.Now().Add(15 * time.Second))
	defer conn.SetReadDeadline(time.Time{})
	reader := bufio.NewReaderSize(conn, 8192)
	line, err := reader.ReadBytes('\n')
	if err != nil {
		return v, err
	}
	if err := json.Unmarshal(line, &v); err != nil {
		return v, err
	}
	return v, nil
}

type Listener struct {
	keyPath string
	mu      sync.Mutex
	server  *tc.Server
	addr    string
	running bool
}

func NewListener(keyPath string) *Listener {
	return &Listener{keyPath: keyPath}
}

func (l *Listener) Start(ctx context.Context, onConn func(conn net.Conn, disconnect func())) (string, error) {
	l.mu.Lock()
	if l.running && l.server != nil {
		addr := l.addr
		l.mu.Unlock()
		return addr, nil
	}
	l.mu.Unlock()

	id, err := LoadOrCreateIdentity(l.keyPath)
	if err != nil {
		return "", err
	}

	var srv *tc.Server
	srv = &tc.Server{
		Key:          id.NodeKey,
		PresharedKey: id.PresharedKey,
		Logf:         func(string, ...any) {},
		OnTCP: func(port uint16) func(net.Conn) {
			if port != ServicePort {
				return nil
			}
			return func(conn net.Conn) {
				var disc func()
				if pk, ok := srv.PeerKey(conn.RemoteAddr()); ok {
					disc = func() {
						srv.DisconnectClient(pk)
					}
				}
				onConn(conn, disc)
			}
		},
	}

	if err := srv.StartContext(ctx); err != nil {
		return "", fmt.Errorf("tailcat 공유 시작 실패: %w", err)
	}
	addr := string(srv.TailcatAddr())
	_ = SaveIdentity(l.keyPath, id, addr)

	l.mu.Lock()
	l.server = srv
	l.addr = addr
	l.running = true
	l.mu.Unlock()
	return addr, nil
}

func (l *Listener) Stop() error {
	l.mu.Lock()
	srv := l.server
	l.server = nil
	l.running = false
	l.mu.Unlock()
	if srv != nil {
		return srv.Close()
	}
	return nil
}

func (l *Listener) Addr() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.addr != "" {
		return l.addr
	}
	return LoadSavedAddr(l.keyPath)
}

func (l *Listener) Running() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.running
}

func Dial(ctx context.Context, addr, peerID, peerSecret string) (net.Conn, error) {
	cl := &tc.Client{
		Server: tc.Addr(strings.TrimSpace(addr)),
		Logf:   func(string, ...any) {},
	}
	conn, err := cl.DialTCPPort(ctx, ServicePort)
	if err != nil {
		_ = cl.Close()
		return nil, fmt.Errorf("원격 홈 연결 실패: %w", err)
	}
	if err := WriteHandshake(conn, HandshakeRequest{
		Mode:       "auth",
		PeerID:     peerID,
		PeerSecret: peerSecret,
	}); err != nil {
		_ = conn.Close()
		_ = cl.Close()
		return nil, err
	}
	resp, err := ReadHandshake[HandshakeResponse](conn)
	if err != nil {
		_ = conn.Close()
		_ = cl.Close()
		return nil, fmt.Errorf("원격 홈 응답 실패: %w", err)
	}
	if !resp.OK {
		_ = conn.Close()
		_ = cl.Close()
		if resp.Error != "" {
			return nil, fmt.Errorf("%w: %s", ErrAuthRejected, resp.Error)
		}
		return nil, ErrAuthRejected
	}
	return &clientConn{Conn: conn, client: cl}, nil
}

func Pair(ctx context.Context, addr, token, deviceName string) (peerID, peerSecret, role string, err error) {
	cl := &tc.Client{
		Server: tc.Addr(strings.TrimSpace(addr)),
		Logf:   func(string, ...any) {},
	}
	defer cl.Close()
	conn, err := cl.DialTCPPort(ctx, ServicePort)
	if err != nil {
		return "", "", "", fmt.Errorf("원격 홈 연결 실패: %w", err)
	}
	defer conn.Close()
	if err := WriteHandshake(conn, HandshakeRequest{
		Mode:       "pair",
		Token:      token,
		DeviceName: deviceName,
	}); err != nil {
		return "", "", "", err
	}
	resp, err := ReadHandshake[HandshakeResponse](conn)
	if err != nil {
		return "", "", "", fmt.Errorf("페어링 응답 실패: %w", err)
	}
	if !resp.OK {
		if resp.Error != "" {
			return "", "", "", fmt.Errorf("%s", resp.Error)
		}
		return "", "", "", fmt.Errorf("페어링에 실패했습니다")
	}
	return resp.PeerID, resp.PeerSecret, resp.Role, nil
}

type clientConn struct {
	net.Conn
	client *tc.Client
	once   sync.Once
}

func (c *clientConn) Close() error {
	var err error
	c.once.Do(func() {
		err = c.Conn.Close()
		_ = c.client.Close()
	})
	return err
}
