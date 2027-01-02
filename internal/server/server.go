package server

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"ctm/internal/api"
	"ctm/internal/client"
	"ctm/internal/core"
	"ctm/internal/host"
	"ctm/internal/protocol"
	"ctm/internal/web"
)

type Options struct {
	HomeDir   string
	WebHost   string
	WebPort   int
	BasePath  string
	Autostart bool
	Pair      bool
	Temp      bool
	TTL       string
	Registry  *core.Registry
	Help      []api.HelpPage
	OnReady   func(st client.ServerState, pairKey string)
}

type shareConfigFile struct {
	Enabled bool `json:"enabled"`
}

func shareConfigPath(homeDir string) string {
	return filepath.Join(homeDir, ".ctm", "share.json")
}

func loadShareEnabled(homeDir string) bool {
	raw, err := os.ReadFile(shareConfigPath(homeDir))
	if err != nil {
		return false
	}
	var cfg shareConfigFile
	if json.Unmarshal(raw, &cfg) != nil {
		return false
	}
	return cfg.Enabled
}

func saveShareEnabled(homeDir string, enabled bool) {
	path := shareConfigPath(homeDir)
	_ = os.MkdirAll(filepath.Dir(path), 0700)
	data, err := json.MarshalIndent(shareConfigFile{Enabled: enabled}, "", "  ")
	if err != nil {
		return
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ctm-share-")
	if err != nil {
		return
	}
	defer os.Remove(tmp.Name())
	_ = tmp.Chmod(0600)
	_, err = tmp.Write(append(data, '\n'))
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		_ = os.Rename(tmp.Name(), path)
	}
}

type persistentShareController struct {
	homeDir      string
	inner        *host.TailcatShare
	mu           sync.Mutex
	shuttingDown bool
}

func (p *persistentShareController) markShuttingDown() {
	p.mu.Lock()
	p.shuttingDown = true
	p.mu.Unlock()
}

func (p *persistentShareController) Start(ctx context.Context, svc *host.Service) (string, error) {
	addr, err := p.inner.Start(ctx, svc)
	if err == nil {
		saveShareEnabled(p.homeDir, true)
	}
	return addr, err
}

func (p *persistentShareController) Stop() error {
	p.mu.Lock()
	shuttingDown := p.shuttingDown
	p.mu.Unlock()
	err := p.inner.Stop()
	if err == nil && !shuttingDown {
		saveShareEnabled(p.homeDir, false)
	}
	return err
}

func (p *persistentShareController) Addr() string {
	return p.inner.Addr()
}

func (p *persistentShareController) Running() bool {
	return p.inner.Running()
}

func isLoopbackHost(host string) bool {
	h := strings.TrimSpace(host)
	if h == "" || strings.EqualFold(h, "localhost") {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func Run(ctx context.Context, opts Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	if opts.WebHost == "" {
		opts.WebHost = "127.0.0.1"
	}
	base, err := web.NormalizeBasePath(opts.BasePath)
	if err != nil {
		return err
	}

	h, err := core.Discover(opts.HomeDir)
	if err != nil {
		return err
	}
	if opts.Registry != nil {
		h = h.WithPlugins(opts.Registry)
	} else {
		h = h.WithPlugins(core.NewRegistry())
	}
	if err := h.Open(); err != nil {
		return err
	}

	svc := host.NewService(h)
	svc.SetLocalSkillSyncer(func(sctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
		return client.SyncSkillsWithConfig(sctx, client.LocalHostID, svc, req.Skills, req.Catalog, req.Replace, true, req.RequiredTargets...)
	})
	shareCtrl := &persistentShareController{
		homeDir: h.Dir,
		inner:   host.NewTailcatShare(svc),
	}
	svc.WithShareController(shareCtrl)
	defer svc.Close()

	mgr := client.NewManager(h.Dir, func(string) (protocol.Backend, error) {
		return svc, nil
	})
	defer mgr.Close()
	defer shareCtrl.markShuttingDown()

	if _, err := svc.SkillUpdates(ctx); err != nil {
		log.Printf("스킬 업데이트 확인 실패: %v", err)
	}
	if mgr.DefaultHostID() == client.LocalHostID {
		if syncRes, err := mgr.SyncSkills(ctx, client.LocalHostID, false); err != nil {
			log.Printf("스킬 동기화 실패: %v", err)
		} else if len(syncRes.Conflicts) > 0 {
			log.Printf("같은 이름의 항목이 있어 동기화하지 못한 스킬: %v", syncRes.Conflicts)
		}
		mgr.MarkLocalSynced()
	}
	mgr.StartDefaultHostSync(ctx)

	pairKey := ""
	if opts.Pair || loadShareEnabled(h.Dir) {
		if _, err := svc.StartSharing(ctx); err != nil {
			if opts.Pair {
				return err
			}
			log.Printf("자동 홈 공유 시작 실패: %v", err)
		} else if opts.Pair {
			kind := "permanent"
			if opts.Temp {
				kind = "temporary"
			}
			keyRes, err := svc.IssuePairingKey(ctx, protocol.IssuePairingKeyRequest{Kind: kind, TTL: opts.TTL})
			if err != nil {
				return err
			}
			pairKey = keyRes.Key
		}
	}

	webListener, err := net.Listen("tcp", net.JoinHostPort(opts.WebHost, strconv.Itoa(opts.WebPort)))
	if err != nil {
		if opts.Autostart {
			webListener, err = net.Listen("tcp", net.JoinHostPort("127.0.0.1", "0"))
		}
		if err != nil {
			return err
		}
	}
	defer webListener.Close()

	webURL := "http://" + webListener.Addr().String()
	if base != "" {
		webURL += base + "/"
	}

	bridgeListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer bridgeListener.Close()

	secret, err := randomSecret()
	if err != nil {
		return err
	}

	state := client.ServerState{
		Addr:   bridgeListener.Addr().String(),
		Secret: secret,
		WebURL: webURL,
		PID:    os.Getpid(),
		Home:   h.Dir,
	}
	if err := client.SaveServerState(h.Dir, state); err != nil {
		return err
	}
	defer client.RemoveServerStateIfSecret(h.Dir, secret)

	apiSrv := api.NewServer(api.ServerOptions{
		Home:             h,
		Help:             opts.Help,
		AllowLocalUnauth: isLoopbackHost(opts.WebHost),
	})
	defer apiSrv.Close()

	webHandler, err := web.NewHandler(base, apiSrv)
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Handler:           webHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		if serveErr := httpServer.Serve(webListener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			log.Printf("웹 서버 오류: %v", serveErr)
			cancel()
		}
	}()

	wg.Add(1)
	go func() {
		defer wg.Done()
		serveBridge(ctx, cancel, bridgeListener, secret, state, svc, mgr)
	}()

	if opts.OnReady != nil {
		opts.OnReady(state, pairKey)
	}

	<-ctx.Done()

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer shutCancel()
	if httpServer.Shutdown(shutCtx) != nil {
		_ = httpServer.Close()
	}
	_ = bridgeListener.Close()
	wg.Wait()
	return nil
}

func writeBridgeResp(conn net.Conn, resp client.BridgeResponse) {
	data, err := json.Marshal(resp)
	if err != nil {
		return
	}
	_, _ = conn.Write(append(data, '\n'))
}

func serveBridge(
	ctx context.Context,
	cancel context.CancelFunc,
	ln net.Listener,
	secret string,
	state client.ServerState,
	svc *host.Service,
	mgr *client.Manager,
) {
	secretBytes := []byte(secret)
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go func(c net.Conn) {
			_ = c.SetReadDeadline(time.Now().Add(5 * time.Second))
			reader := bufio.NewReaderSize(c, 8192)
			line, err := reader.ReadBytes('\n')
			_ = c.SetReadDeadline(time.Time{})
			if err != nil {
				_ = c.Close()
				return
			}
			var req client.BridgeRequest
			if err := json.Unmarshal(line, &req); err != nil {
				writeBridgeResp(c, client.BridgeResponse{OK: false, Error: "요청 형식을 확인하세요"})
				_ = c.Close()
				return
			}
			if subtle.ConstantTimeCompare([]byte(req.Secret), secretBytes) != 1 {
				writeBridgeResp(c, client.BridgeResponse{OK: false, Error: "인증에 실패했습니다"})
				_ = c.Close()
				return
			}
			switch req.Mode {
			case "status":
				shareSt, _ := svc.ShareStatus(ctx)
				sharing := false
				shareAddr := ""
				if shareSt != nil {
					sharing = shareSt.Sharing
					shareAddr = shareSt.Addr
				}
				writeBridgeResp(c, client.BridgeResponse{
					OK: true,
					Status: &client.ServerStatusInfo{
						Running:   true,
						PID:       state.PID,
						WebURL:    state.WebURL,
						Home:      state.Home,
						Addr:      state.Addr,
						Sharing:   sharing,
						ShareAddr: shareAddr,
					},
				})
				_ = c.Close()
			case "shutdown":
				writeBridgeResp(c, client.BridgeResponse{OK: true})
				_ = c.Close()
				cancel()
			case "rpc":
				backend, _, err := mgr.Open(ctx, req.Host)
				if err != nil {
					writeBridgeResp(c, client.BridgeResponse{OK: false, Error: err.Error()})
					_ = c.Close()
					return
				}
				writeBridgeResp(c, client.BridgeResponse{OK: true})
				_ = protocol.ServeRPC(ctx, c, backend)
			default:
				writeBridgeResp(c, client.BridgeResponse{OK: false, Error: fmt.Sprintf("지원하지 않는 요청 모드: %s", req.Mode)})
				_ = c.Close()
			}
		}(conn)
	}
}
