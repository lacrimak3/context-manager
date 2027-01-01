package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"strings"
	"sync"
	"time"

	"ctm/internal/protocol"
	"ctm/internal/transport/ssh"
	"ctm/internal/transport/tailcat"
)

type LocalFactory func(homeDir string) (protocol.Backend, error)

type TailcatDialFunc func(ctx context.Context, addr, peerID, peerSecret string) (net.Conn, error)

type HostStatus struct {
	HostConfig
	Default bool   `json:"default"`
	Online  bool   `json:"online"`
	Error   string `json:"error,omitempty"`
}

type Manager struct {
	localHome      string
	localFactory   LocalFactory
	DialTailcat    TailcatDialFunc
	RetryBaseDelay time.Duration

	mu                 sync.Mutex
	backends           map[string]protocol.Backend
	hostErrors         map[string]string
	defaultWake        chan struct{}
	syncStarted        bool
	initialLocalSynced bool
	dialMuLock         sync.Mutex
	dialMu             map[string]*sync.Mutex
}

func NewManager(localHome string, factory LocalFactory) *Manager {
	return &Manager{
		localHome:    localHome,
		localFactory: factory,
		backends:     map[string]protocol.Backend{},
		hostErrors:   map[string]string{},
		defaultWake:  make(chan struct{}, 1),
		dialMu:       map[string]*sync.Mutex{},
	}
}

func (m *Manager) lockDial(hostID string) func() {
	m.dialMuLock.Lock()
	if m.dialMu == nil {
		m.dialMu = map[string]*sync.Mutex{}
	}
	mu := m.dialMu[hostID]
	if mu == nil {
		mu = &sync.Mutex{}
		m.dialMu[hostID] = mu
	}
	m.dialMuLock.Unlock()
	mu.Lock()
	return mu.Unlock
}

func isBackendClosed(b protocol.Backend) bool {
	rc, ok := b.(*protocol.RPCClient)
	if !ok {
		return false
	}
	select {
	case <-rc.Done():
		return true
	default:
		return false
	}
}

func (m *Manager) LocalHome() string {
	return m.localHome
}

func (m *Manager) DefaultHostID() string {
	hf, err := LoadHosts()
	if err != nil || strings.TrimSpace(hf.Default) == "" {
		return LocalHostID
	}
	return hf.Default
}

func (m *Manager) wakeDefaultSync() {
	select {
	case m.defaultWake <- struct{}{}:
	default:
	}
}

func (m *Manager) setHostError(hostID, msg string) {
	m.mu.Lock()
	if msg == "" {
		delete(m.hostErrors, hostID)
	} else {
		m.hostErrors[hostID] = msg
	}
	m.mu.Unlock()
}

func (m *Manager) HostError(hostID string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.hostErrors[hostID]
}

func isPermanentAuthError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, protocol.ErrUnauthorized) || errors.Is(err, tailcat.ErrAuthRejected) {
		return true
	}
	msg := err.Error()
	return strings.Contains(msg, "등록되지 않았거나 해지된 기기") ||
		strings.Contains(msg, "인증에 실패") ||
		strings.Contains(msg, "인증이 필요합니다") ||
		strings.Contains(msg, "unauthorized")
}

func (m *Manager) newRemoteRPCClient(hostID string, conn net.Conn) *protocol.RPCClient {
	rpcClient := protocol.NewRPCClientWithHandlers(conn, func(c *protocol.RPCClient) map[string]protocol.RPCHandlerFunc {
		return map[string]protocol.RPCHandlerFunc{
			"client.skill_sync": func(hctx context.Context, raw json.RawMessage) (any, error) {
				var req protocol.RemoteSkillSyncRequest
				if err := json.Unmarshal(raw, &req); err != nil {
					return nil, err
				}
				return SyncSkillsWithConfig(hctx, hostID, c, req.Skills, req.Catalog, req.Replace, true, req.RequiredTargets...)
			},
		}
	})
	if m.DialTailcat == nil {
		rpcClient.StartHeartbeat(15*time.Second, 10*time.Second)
	}
	return rpcClient
}

func (m *Manager) MarkLocalSynced() {
	m.mu.Lock()
	m.initialLocalSynced = true
	m.mu.Unlock()
}

func (m *Manager) Open(ctx context.Context, hostID string) (protocol.Backend, string, error) {
	hostID = strings.TrimSpace(hostID)
	if hostID == "" {
		hf, err := LoadHosts()
		if err != nil {
			return nil, "", err
		}
		hostID = hf.Default
	}

	m.mu.Lock()
	if b, ok := m.backends[hostID]; ok {
		if !isBackendClosed(b) {
			m.mu.Unlock()
			return b, hostID, nil
		}
		delete(m.backends, hostID)
	}
	m.mu.Unlock()

	unlockDial := m.lockDial(hostID)
	defer unlockDial()

	m.mu.Lock()
	if b, ok := m.backends[hostID]; ok {
		if !isBackendClosed(b) {
			m.mu.Unlock()
			return b, hostID, nil
		}
		delete(m.backends, hostID)
	}
	m.mu.Unlock()

	if hostID == LocalHostID {
		if m.localFactory == nil {
			return nil, "", fmt.Errorf("로컬 홈 팩토리가 설정되지 않았습니다")
		}
		b, err := m.localFactory(m.localHome)
		if err != nil {
			return nil, "", err
		}
		if setter, ok := b.(protocol.LocalSkillSyncSetter); ok {
			setter.SetLocalSkillSyncer(func(sctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error) {
				return SyncSkillsWithConfig(sctx, LocalHostID, b, req.Skills, req.Catalog, req.Replace, true, req.RequiredTargets...)
			})
		}
		m.mu.Lock()
		if existing, ok := m.backends[hostID]; ok && !isBackendClosed(existing) {
			m.mu.Unlock()
			_ = b.Close()
			return existing, hostID, nil
		}
		m.backends[hostID] = b
		m.mu.Unlock()
		return b, hostID, nil
	}

	hf, err := LoadHosts()
	if err != nil {
		return nil, "", err
	}
	cfg, ok := hf.Find(hostID)
	if !ok {
		return nil, "", fmt.Errorf("등록되지 않은 홈입니다: %s", hostID)
	}

	var rpcClient *protocol.RPCClient
	switch cfg.Kind {
	case "tailcat":
		dialFn := m.DialTailcat
		if dialFn == nil {
			dialFn = tailcat.Dial
		}
		conn, err := dialFn(ctx, cfg.Addr, cfg.PeerID, cfg.PeerSecret)
		if err != nil {
			return nil, "", err
		}
		rpcClient = m.newRemoteRPCClient(hostID, conn)
	case "ssh":
		stream, err := ssh.Dial(ctx, cfg.SSHHost)
		if err != nil {
			return nil, "", err
		}
		rpcClient = protocol.NewRPCClient(stream)
	default:
		return nil, "", fmt.Errorf("지원하지 않는 연결 방식입니다: %s", cfg.Kind)
	}

	m.mu.Lock()
	if existing, ok := m.backends[hostID]; ok && !isBackendClosed(existing) {
		m.mu.Unlock()
		_ = rpcClient.Close()
		return existing, hostID, nil
	}
	m.backends[hostID] = rpcClient
	delete(m.hostErrors, hostID)
	m.mu.Unlock()
	return rpcClient, hostID, nil
}

func (m *Manager) StartDefaultHostSync(ctx context.Context) {
	m.mu.Lock()
	if m.syncStarted {
		m.mu.Unlock()
		return
	}
	m.syncStarted = true
	m.mu.Unlock()

	go m.runDefaultHostSync(ctx)
}

func (m *Manager) runDefaultHostSync(ctx context.Context) {
	baseDelay := m.RetryBaseDelay
	if baseDelay <= 0 {
		baseDelay = time.Second
	}
	maxDelay := 30 * time.Second
	if baseDelay > maxDelay {
		maxDelay = baseDelay
	}
	backoff := baseDelay
	m.mu.Lock()
	lastLocalSynced := m.initialLocalSynced
	m.mu.Unlock()

	waitWakeOrCancel := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-m.defaultWake:
			return true
		}
	}

	for {
		if ctx.Err() != nil {
			return
		}
		hf, err := LoadHosts()
		if err != nil {
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			case <-m.defaultWake:
			}
			continue
		}
		defID := strings.TrimSpace(hf.Default)
		if defID == "" {
			defID = LocalHostID
		}
		cfg, ok := hf.Find(defID)
		if !ok || defID == LocalHostID || cfg.Kind == "local" {
			if !lastLocalSynced {
				if syncRes, serr := m.SyncSkills(ctx, LocalHostID, false); serr != nil {
					log.Printf("스킬 동기화 실패: %v", serr)
				} else if len(syncRes.Conflicts) > 0 {
					log.Printf("같은 이름의 항목이 있어 동기화하지 못한 스킬: %v", syncRes.Conflicts)
				}
				lastLocalSynced = true
			}
			if !waitWakeOrCancel() {
				return
			}
			continue
		}
		lastLocalSynced = false
		if cfg.Role == "temporary" {
			if !waitWakeOrCancel() {
				return
			}
			continue
		}

		b, _, err := m.Open(ctx, defID)
		if err != nil {
			m.setHostError(defID, err.Error())
			if isPermanentAuthError(err) {
				log.Printf("기본 원격 홈(%s) 인증 오류로 자동 재연결을 중지합니다: %v", defID, err)
				if !waitWakeOrCancel() {
					return
				}
				backoff = baseDelay
				continue
			}
			log.Printf("기본 원격 홈(%s) 연결 실패 (재시도 예정): %v", defID, err)
			timer := time.NewTimer(backoff)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-m.defaultWake:
				timer.Stop()
				backoff = baseDelay
			case <-timer.C:
				backoff *= 2
				if backoff > maxDelay {
					backoff = maxDelay
				}
			}
			continue
		}

		m.setHostError(defID, "")
		backoff = baseDelay
		if syncRes, serr := m.SyncSkills(ctx, defID, false); serr != nil {
			log.Printf("원격 홈(%s) 스킬 동기화 실패: %v", defID, serr)
		} else if len(syncRes.Conflicts) > 0 {
			log.Printf("원격 홈(%s) 스킬 동기화 충돌: %v", defID, syncRes.Conflicts)
		}

		if rpcClient, ok := b.(*protocol.RPCClient); ok {
			select {
			case <-ctx.Done():
				return
			case <-m.defaultWake:
			case <-rpcClient.Done():
				m.evictIf(defID, rpcClient)
				timer := time.NewTimer(backoff)
				select {
				case <-ctx.Done():
					timer.Stop()
					return
				case <-m.defaultWake:
					timer.Stop()
					backoff = baseDelay
				case <-timer.C:
					backoff *= 2
					if backoff > maxDelay {
						backoff = maxDelay
					}
				}
			}
		} else {
			if !waitWakeOrCancel() {
				return
			}
		}
	}
}

func (m *Manager) Evict(hostID string) {
	m.mu.Lock()
	b := m.backends[hostID]
	delete(m.backends, hostID)
	m.mu.Unlock()
	if b != nil && hostID != LocalHostID {
		_ = b.Close()
	}
}

func (m *Manager) evictIf(hostID string, target protocol.Backend) {
	if target == nil {
		return
	}
	m.mu.Lock()
	current, ok := m.backends[hostID]
	if !ok || current != target {
		m.mu.Unlock()
		return
	}
	delete(m.backends, hostID)
	m.mu.Unlock()
	if hostID != LocalHostID {
		_ = current.Close()
	}
}

func (m *Manager) Close() error {
	m.mu.Lock()
	all := make([]protocol.Backend, 0, len(m.backends))
	for id, b := range m.backends {
		all = append(all, b)
		delete(m.backends, id)
	}
	m.mu.Unlock()
	for _, b := range all {
		_ = b.Close()
	}
	return nil
}

func (m *Manager) ListHosts(ctx context.Context) ([]HostStatus, string, error) {
	hf, err := LoadHosts()
	if err != nil {
		return nil, "", err
	}
	out := make([]HostStatus, 0, len(hf.Hosts))
	for _, h := range hf.Hosts {
		st := HostStatus{
			HostConfig: h,
			Default:    h.ID == hf.Default,
		}
		if h.Kind == "local" {
			st.Online = true
			if st.Role == "" {
				st.Role = "local"
			}
		} else {
			m.mu.Lock()
			b := m.backends[h.ID]
			savedErr := m.hostErrors[h.ID]
			m.mu.Unlock()
			if b != nil {
				if _, err := b.Revision(ctx); err == nil {
					st.Online = true
				} else {
					st.Error = err.Error()
					m.evictIf(h.ID, b)
				}
			} else if savedErr != "" {
				st.Error = savedErr
			}
		}
		out = append(out, st)
	}
	return out, hf.Default, nil
}

func (m *Manager) SetDefaultHost(id string) error {
	hf, err := LoadHosts()
	if err != nil {
		return err
	}
	if _, ok := hf.Find(id); !ok {
		return fmt.Errorf("등록되지 않은 홈입니다: %s", id)
	}
	hf.Default = id
	if err := SaveHosts(hf); err != nil {
		return err
	}
	m.setHostError(id, "")
	m.wakeDefaultSync()
	return nil
}

func (m *Manager) ConnectPair(ctx context.Context, name, pairingKey string) (HostConfig, error) {
	name = strings.TrimSpace(name)
	if err := ValidateHostID(name); err != nil {
		return HostConfig{}, err
	}
	if name == LocalHostID {
		return HostConfig{}, fmt.Errorf("local은 예약된 이름입니다. 다른 이름을 지정하세요")
	}
	payload, err := tailcat.DecodePairingKey(pairingKey)
	if err != nil {
		return HostConfig{}, err
	}
	deviceName, _ := os.Hostname()
	if strings.TrimSpace(deviceName) == "" {
		deviceName = "ctm-client"
	}
	peerID, peerSecret, role, err := tailcat.Pair(ctx, payload.Addr, payload.Token, deviceName)
	if err != nil {
		return HostConfig{}, err
	}
	cfg := HostConfig{
		ID:         name,
		Name:       name,
		Kind:       "tailcat",
		Addr:       payload.Addr,
		PeerID:     peerID,
		PeerSecret: peerSecret,
		Role:       role,
	}
	hf, err := LoadHosts()
	if err != nil {
		return HostConfig{}, err
	}
	hf = hf.Upsert(cfg)
	if err := SaveHosts(hf); err != nil {
		return HostConfig{}, err
	}
	m.Evict(name)
	m.setHostError(name, "")
	m.wakeDefaultSync()
	return cfg, nil
}

func (m *Manager) ConnectSSH(ctx context.Context, name, sshHost string) (HostConfig, error) {
	name = strings.TrimSpace(name)
	if err := ValidateHostID(name); err != nil {
		return HostConfig{}, err
	}
	if name == LocalHostID {
		return HostConfig{}, fmt.Errorf("local은 예약된 이름입니다. 다른 이름을 지정하세요")
	}
	sshHost = strings.TrimSpace(sshHost)
	if sshHost == "" {
		return HostConfig{}, fmt.Errorf("SSH 호스트를 지정하세요")
	}
	stream, err := ssh.Dial(ctx, sshHost)
	if err != nil {
		return HostConfig{}, err
	}
	rpcClient := protocol.NewRPCClient(stream)
	if _, err := rpcClient.Revision(ctx); err != nil {
		_ = rpcClient.Close()
		return HostConfig{}, err
	}
	cfg := HostConfig{
		ID:      name,
		Name:    name,
		Kind:    "ssh",
		SSHHost: sshHost,
		Role:    "permanent",
	}
	hf, err := LoadHosts()
	if err != nil {
		_ = rpcClient.Close()
		return HostConfig{}, err
	}
	hf = hf.Upsert(cfg)
	if err := SaveHosts(hf); err != nil {
		_ = rpcClient.Close()
		return HostConfig{}, err
	}
	m.Evict(name)
	m.mu.Lock()
	m.backends[name] = rpcClient
	delete(m.hostErrors, name)
	m.mu.Unlock()
	m.wakeDefaultSync()
	return cfg, nil
}

func (m *Manager) RemoveHost(id string) error {
	hf, err := LoadHosts()
	if err != nil {
		return err
	}
	hf, err = hf.Remove(id)
	if err != nil {
		return err
	}
	if err := SaveHosts(hf); err != nil {
		return err
	}
	m.Evict(id)
	m.setHostError(id, "")
	m.wakeDefaultSync()
	return nil
}

func (m *Manager) ListSSHHosts() []ssh.HostEntry {
	return ssh.ListConfigHosts()
}

func (m *Manager) SyncSkills(ctx context.Context, hostID string, replace bool) (*SkillSyncResult, error) {
	b, resolved, err := m.Open(ctx, hostID)
	if err != nil {
		return nil, err
	}
	return SyncSkills(ctx, resolved, b, replace)
}
