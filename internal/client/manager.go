package client

import (
	"context"
	"fmt"
	"os"
	"strings"
	"sync"

	"ctm/internal/protocol"
	"ctm/internal/transport/ssh"
	"ctm/internal/transport/tailcat"
)

type LocalFactory func(homeDir string) (protocol.Backend, error)

type HostStatus struct {
	HostConfig
	Default bool   `json:"default"`
	Online  bool   `json:"online"`
	Error   string `json:"error,omitempty"`
}

type Manager struct {
	localHome    string
	localFactory LocalFactory

	mu       sync.Mutex
	backends map[string]protocol.Backend
}

func NewManager(localHome string, factory LocalFactory) *Manager {
	return &Manager{
		localHome:    localHome,
		localFactory: factory,
		backends:     map[string]protocol.Backend{},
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
		m.mu.Unlock()
		return b, hostID, nil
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
		m.mu.Lock()
		if existing, ok := m.backends[hostID]; ok {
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

	var b protocol.Backend
	switch cfg.Kind {
	case "tailcat":
		conn, err := tailcat.Dial(ctx, cfg.Addr, cfg.PeerID, cfg.PeerSecret)
		if err != nil {
			return nil, "", err
		}
		b = protocol.NewRPCClient(conn)
	case "ssh":
		stream, err := ssh.Dial(ctx, cfg.SSHHost)
		if err != nil {
			return nil, "", err
		}
		b = protocol.NewRPCClient(stream)
	default:
		return nil, "", fmt.Errorf("지원하지 않는 연결 방식입니다: %s", cfg.Kind)
	}

	m.mu.Lock()
	if existing, ok := m.backends[hostID]; ok {
		m.mu.Unlock()
		_ = b.Close()
		return existing, hostID, nil
	}
	m.backends[hostID] = b
	m.mu.Unlock()
	return b, hostID, nil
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
			m.mu.Unlock()
			if b != nil {
				if _, err := b.Revision(ctx); err == nil {
					st.Online = true
				} else {
					st.Error = err.Error()
					m.Evict(h.ID)
				}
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
	return SaveHosts(hf)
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
	b := protocol.NewRPCClient(stream)
	if _, err := b.Revision(ctx); err != nil {
		_ = b.Close()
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
		_ = b.Close()
		return HostConfig{}, err
	}
	hf = hf.Upsert(cfg)
	if err := SaveHosts(hf); err != nil {
		_ = b.Close()
		return HostConfig{}, err
	}
	m.Evict(name)
	m.mu.Lock()
	m.backends[name] = b
	m.mu.Unlock()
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
