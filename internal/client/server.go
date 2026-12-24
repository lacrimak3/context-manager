package client

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"ctm/internal/protocol"
	"github.com/gofrs/flock"
)

type ServerState struct {
	Addr   string `json:"addr"`
	Secret string `json:"secret"`
	WebURL string `json:"web_url"`
	PID    int    `json:"pid"`
	Home   string `json:"home"`
}

type ServerStatusInfo struct {
	Running   bool   `json:"running"`
	PID       int    `json:"pid,omitempty"`
	WebURL    string `json:"web_url,omitempty"`
	Home      string `json:"home,omitempty"`
	Addr      string `json:"addr,omitempty"`
	Sharing   bool   `json:"sharing"`
	ShareAddr string `json:"share_addr,omitempty"`
}

type BridgeRequest struct {
	Secret string `json:"secret"`
	Mode   string `json:"mode"`
	Host   string `json:"host,omitempty"`
}

type BridgeResponse struct {
	OK     bool              `json:"ok"`
	Error  string            `json:"error,omitempty"`
	Status *ServerStatusInfo `json:"status,omitempty"`
}

type StartServerFunc func(homeDir string) error

func ServerStatePath(homeDir string) string {
	return filepath.Join(homeDir, ".ctm", "server.json")
}

func serverLockPath(homeDir string) string {
	return filepath.Join(homeDir, ".ctm", "server.lock")
}

func LoadServerState(homeDir string) (ServerState, error) {
	raw, err := os.ReadFile(ServerStatePath(homeDir))
	if err != nil {
		return ServerState{}, err
	}
	var st ServerState
	if err := json.Unmarshal(raw, &st); err != nil {
		return ServerState{}, err
	}
	if st.Addr == "" || st.Secret == "" {
		return ServerState{}, fmt.Errorf("서버 상태 정보가 비어 있습니다")
	}
	return st, nil
}

func SaveServerState(homeDir string, st ServerState) error {
	return writeJSONFile(ServerStatePath(homeDir), st, 0600)
}

func RemoveServerStateIfSecret(homeDir, secret string) {
	st, err := LoadServerState(homeDir)
	if err != nil || st.Secret != secret {
		return
	}
	_ = os.Remove(ServerStatePath(homeDir))
}

func SpawnDetachedServer(homeDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	args := []string{"server", "--autostart"}
	if strings.TrimSpace(homeDir) != "" {
		args = append(args, "--home", homeDir)
	}
	cmd := exec.Command(exe, args...)
	cmd.Stdin = nil
	cmd.Stdout = nil
	cmd.Stderr = nil
	setDetachedSysProcAttr(cmd)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("서버 자동 실행 실패: %w", err)
	}
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func sendBridgeHandshake(ctx context.Context, addr string, req BridgeRequest) (net.Conn, BridgeResponse, error) {
	dialer := net.Dialer{Timeout: 2 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, BridgeResponse{}, err
	}
	data, err := json.Marshal(req)
	if err != nil {
		_ = conn.Close()
		return nil, BridgeResponse{}, err
	}
	data = append(data, '\n')
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write(data); err != nil {
		_ = conn.Close()
		return nil, BridgeResponse{}, err
	}
	reader := bufio.NewReaderSize(conn, 8192)
	line, err := reader.ReadBytes('\n')
	_ = conn.SetDeadline(time.Time{})
	if err != nil {
		_ = conn.Close()
		return nil, BridgeResponse{}, err
	}
	var resp BridgeResponse
	if err := json.Unmarshal(line, &resp); err != nil {
		_ = conn.Close()
		return nil, BridgeResponse{}, err
	}
	if !resp.OK {
		_ = conn.Close()
		if resp.Error != "" {
			return nil, resp, fmt.Errorf("%s", resp.Error)
		}
		return nil, resp, fmt.Errorf("서버 연결 거부")
	}
	return conn, resp, nil
}

func probeServer(ctx context.Context, homeDir string) (ServerState, *ServerStatusInfo, bool) {
	st, err := LoadServerState(homeDir)
	if err != nil {
		return ServerState{}, nil, false
	}
	pCtx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	conn, resp, err := sendBridgeHandshake(pCtx, st.Addr, BridgeRequest{
		Secret: st.Secret,
		Mode:   "status",
	})
	if err != nil {
		return ServerState{}, nil, false
	}
	_ = conn.Close()
	if resp.Status == nil {
		return st, &ServerStatusInfo{Running: true, PID: st.PID, WebURL: st.WebURL, Home: st.Home, Addr: st.Addr}, true
	}
	return st, resp.Status, true
}

func EnsureServer(ctx context.Context, homeDir string, starter StartServerFunc) (ServerState, error) {
	absHome, err := expandAbsPath(homeDir)
	if err != nil {
		return ServerState{}, err
	}
	if st, _, ok := probeServer(ctx, absHome); ok {
		return st, nil
	}
	if err := os.MkdirAll(filepath.Join(absHome, ".ctm"), 0700); err != nil {
		return ServerState{}, err
	}
	lock := flock.New(serverLockPath(absHome))
	if err := lock.Lock(); err != nil {
		return ServerState{}, err
	}
	defer func() { _ = lock.Unlock() }()

	if st, _, ok := probeServer(ctx, absHome); ok {
		return st, nil
	}
	if starter == nil {
		starter = SpawnDetachedServer
	}
	if err := starter(absHome); err != nil {
		return ServerState{}, err
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ServerState{}, ctx.Err()
		default:
		}
		if st, _, ok := probeServer(ctx, absHome); ok {
			return st, nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return ServerState{}, fmt.Errorf("서버 시작 응답 시간이 초과되었습니다")
}

func DialServerRaw(ctx context.Context, homeDir, hostID string, starter StartServerFunc) (net.Conn, error) {
	st, err := EnsureServer(ctx, homeDir, starter)
	if err != nil {
		return nil, err
	}
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		hostID = LocalHostID
	}
	conn, _, err := sendBridgeHandshake(ctx, st.Addr, BridgeRequest{
		Secret: st.Secret,
		Mode:   "rpc",
		Host:   hostID,
	})
	if err != nil {
		return nil, err
	}
	return conn, nil
}

func DialServerRPC(ctx context.Context, homeDir, hostID string, starter StartServerFunc) (protocol.Backend, error) {
	conn, err := DialServerRaw(ctx, homeDir, hostID, starter)
	if err != nil {
		return nil, err
	}
	return protocol.NewRPCClient(conn), nil
}

func QueryServerStatus(ctx context.Context, homeDir string) (*ServerStatusInfo, error) {
	absHome, err := expandAbsPath(homeDir)
	if err != nil {
		return nil, err
	}
	_, info, ok := probeServer(ctx, absHome)
	if !ok {
		return &ServerStatusInfo{Running: false, Home: absHome}, nil
	}
	return info, nil
}

func StopServer(ctx context.Context, homeDir string) error {
	absHome, err := expandAbsPath(homeDir)
	if err != nil {
		return err
	}
	st, err := LoadServerState(absHome)
	if err != nil {
		if os.IsNotExist(err) {
			return fmt.Errorf("실행 중인 서버가 없습니다")
		}
		return err
	}
	sCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	conn, _, err := sendBridgeHandshake(sCtx, st.Addr, BridgeRequest{
		Secret: st.Secret,
		Mode:   "shutdown",
	})
	if err != nil {
		_ = os.Remove(ServerStatePath(absHome))
		return fmt.Errorf("실행 중인 서버가 없습니다")
	}
	_ = conn.Close()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, _, ok := probeServer(ctx, absHome); !ok {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return nil
}
