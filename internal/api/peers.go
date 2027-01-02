package api

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ctm/internal/core"
)

const (
	DefaultPairingTTL     = 10 * time.Minute
	lastSeenFlushInterval = 60 * time.Second
	peersFileName         = "peers.json"
	ticketsFileName       = "pairing-tickets.json"
)

type PeerInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
}

type PairingTicket struct {
	Code      string `json:"code"`
	ExpiresAt string `json:"expires_at"`
}

type PairExchangeResult struct {
	DeviceID string `json:"device_id"`
	Name     string `json:"name"`
	Token    string `json:"token"`
}

type storedPeer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	TokenHash  string `json:"token_hash"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
}

type storedTicket struct {
	CodeHash  string `json:"code_hash"`
	ExpiresAt string `json:"expires_at"`
}

type PeerStore struct {
	home     core.Home
	stateDir string

	mu        sync.Mutex
	loaded    bool
	peersMod  time.Time
	peers     []storedPeer
	lastSeen  map[string]string
	lastFlush map[string]time.Time
}

func NewPeerStore(home core.Home) *PeerStore {
	return &PeerStore{
		home:      home,
		stateDir:  filepath.Join(home.Dir, ".ctm"),
		lastSeen:  map[string]string{},
		lastFlush: map[string]time.Time{},
	}
}

func randomHex(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func sha256Hex(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func constantTimeHexEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func writePrivateJSON(path string, value any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".ctm-priv-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err := tmp.Chmod(0600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	return os.Chmod(path, 0600)
}

func (ps *PeerStore) peersPath() string {
	return filepath.Join(ps.stateDir, peersFileName)
}

func (ps *PeerStore) ticketsPath() string {
	return filepath.Join(ps.stateDir, ticketsFileName)
}

func (ps *PeerStore) readPeersDiskLocked() ([]storedPeer, time.Time, error) {
	p := ps.peersPath()
	info, statErr := os.Stat(p)
	if os.IsNotExist(statErr) {
		return []storedPeer{}, time.Time{}, nil
	}
	if statErr != nil {
		return nil, time.Time{}, statErr
	}
	raw, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return []storedPeer{}, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	var out []storedPeer
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, time.Time{}, err
	}
	return out, info.ModTime(), nil
}

func (ps *PeerStore) ensurePeersCachedLocked() error {
	info, statErr := os.Stat(ps.peersPath())
	if ps.loaded {
		if os.IsNotExist(statErr) && ps.peersMod.IsZero() {
			return nil
		}
		if statErr == nil && info.ModTime().Equal(ps.peersMod) {
			return nil
		}
	}
	peers, modTime, err := ps.readPeersDiskLocked()
	if err != nil {
		return err
	}
	for i := range peers {
		if memSeen := ps.lastSeen[peers[i].ID]; memSeen > peers[i].LastSeenAt {
			peers[i].LastSeenAt = memSeen
		} else if peers[i].LastSeenAt != "" {
			ps.lastSeen[peers[i].ID] = peers[i].LastSeenAt
		}
	}
	ps.peers = peers
	ps.peersMod = modTime
	ps.loaded = true
	return nil
}

func (ps *PeerStore) savePeersDiskLocked(peers []storedPeer) error {
	p := ps.peersPath()
	if err := writePrivateJSON(p, peers); err != nil {
		return err
	}
	var modTime time.Time
	if info, err := os.Stat(p); err == nil {
		modTime = info.ModTime()
	}
	cp := make([]storedPeer, len(peers))
	copy(cp, peers)
	ps.peers = cp
	ps.peersMod = modTime
	ps.loaded = true
	return nil
}

func (ps *PeerStore) readTicketsDiskLocked() ([]storedTicket, error) {
	raw, err := os.ReadFile(ps.ticketsPath())
	if os.IsNotExist(err) {
		return []storedTicket{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []storedTicket
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func pruneTickets(tickets []storedTicket, now time.Time) []storedTicket {
	out := make([]storedTicket, 0, len(tickets))
	for _, t := range tickets {
		exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
		if err != nil || !now.Before(exp) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (ps *PeerStore) IssueTicket(ttl time.Duration) (PairingTicket, error) {
	if ttl <= 0 {
		ttl = DefaultPairingTTL
	}
	hexPart, err := randomHex(16)
	if err != nil {
		return PairingTicket{}, err
	}
	code := "ctmp_" + hexPart
	codeHash := sha256Hex(code)
	now := time.Now().UTC()
	exp := now.Add(ttl).Format(time.RFC3339)

	ps.mu.Lock()
	defer ps.mu.Unlock()

	unlock, err := ps.home.Lock()
	if err != nil {
		return PairingTicket{}, err
	}
	defer unlock()

	tickets, err := ps.readTicketsDiskLocked()
	if err != nil {
		return PairingTicket{}, err
	}
	tickets = pruneTickets(tickets, now)
	tickets = append(tickets, storedTicket{
		CodeHash:  codeHash,
		ExpiresAt: exp,
	})
	if err := writePrivateJSON(ps.ticketsPath(), tickets); err != nil {
		return PairingTicket{}, err
	}
	return PairingTicket{
		Code:      code,
		ExpiresAt: exp,
	}, nil
}

func (ps *PeerStore) ExchangeTicket(code, deviceName string) (PairExchangeResult, error) {
	code = strings.TrimSpace(code)
	if !strings.HasPrefix(code, "ctmp_") || len(code) != len("ctmp_")+32 {
		return PairExchangeResult{}, &Error{Code: CodeUnauthorized, Message: "페어링 코드가 유효하지 않거나 만료되었습니다"}
	}
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		deviceName = "device"
	}
	codeHash := sha256Hex(code)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	var deviceID, token string
	err := func() error {
		ps.mu.Lock()
		defer ps.mu.Unlock()

		unlock, err := ps.home.Lock()
		if err != nil {
			return err
		}
		defer unlock()

		tickets, err := ps.readTicketsDiskLocked()
		if err != nil {
			return err
		}
		matched := false
		kept := make([]storedTicket, 0, len(tickets))
		for _, t := range tickets {
			exp, perr := time.Parse(time.RFC3339, t.ExpiresAt)
			if perr != nil || !now.Before(exp) {
				continue
			}
			if !matched && constantTimeHexEqual(t.CodeHash, codeHash) {
				matched = true
				continue
			}
			kept = append(kept, t)
		}
		if err := writePrivateJSON(ps.ticketsPath(), kept); err != nil {
			return err
		}
		if !matched {
			return &Error{Code: CodeUnauthorized, Message: "페어링 코드가 유효하지 않거나 만료되었습니다"}
		}

		peers, _, err := ps.readPeersDiskLocked()
		if err != nil {
			return err
		}
		existingIDs := make(map[string]bool, len(peers))
		for _, p := range peers {
			existingIDs[p.ID] = true
		}
		for {
			idHex, rerr := randomHex(6)
			if rerr != nil {
				return rerr
			}
			candidate := "dev-" + idHex
			if !existingIDs[candidate] {
				deviceID = candidate
				break
			}
		}
		tokHex, err := randomHex(24)
		if err != nil {
			return err
		}
		token = "ctmt_" + tokHex
		peers = append(peers, storedPeer{
			ID:         deviceID,
			Name:       deviceName,
			TokenHash:  sha256Hex(token),
			CreatedAt:  nowStr,
			LastSeenAt: nowStr,
		})
		if err := ps.savePeersDiskLocked(peers); err != nil {
			return err
		}
		ps.lastSeen[deviceID] = nowStr
		ps.lastFlush[deviceID] = now
		return nil
	}()
	if err != nil {
		return PairExchangeResult{}, err
	}

	if _, exists, derr := ps.home.DeviceConfig(deviceID); derr == nil && !exists {
		_, _ = ps.home.SaveDeviceSkills(deviceID, deviceName, core.DeviceSkillsConfig{}, nil)
	}
	return PairExchangeResult{
		DeviceID: deviceID,
		Name:     deviceName,
		Token:    token,
	}, nil
}

func (ps *PeerStore) Authenticate(token string) (PeerInfo, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return PeerInfo{}, &Error{Code: CodeUnauthorized, Message: "인증이 필요합니다"}
	}
	wantHash := sha256Hex(token)
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	ps.mu.Lock()
	defer ps.mu.Unlock()

	if err := ps.ensurePeersCachedLocked(); err != nil {
		return PeerInfo{}, err
	}
	matchedIdx := -1
	for i := range ps.peers {
		if constantTimeHexEqual(ps.peers[i].TokenHash, wantHash) {
			matchedIdx = i
		}
	}
	if matchedIdx < 0 {
		return PeerInfo{}, &Error{Code: CodeUnauthorized, Message: "유효하지 않거나 해지된 토큰입니다"}
	}

	ps.peers[matchedIdx].LastSeenAt = nowStr
	peerID := ps.peers[matchedIdx].ID
	ps.lastSeen[peerID] = nowStr

	lastFlushed := ps.lastFlush[peerID]
	if lastFlushed.IsZero() || now.Sub(lastFlushed) >= lastSeenFlushInterval {
		if unlock, lerr := ps.home.Lock(); lerr == nil {
			if diskPeers, _, rerr := ps.readPeersDiskLocked(); rerr == nil {
				for i := range diskPeers {
					if seen := ps.lastSeen[diskPeers[i].ID]; seen > diskPeers[i].LastSeenAt {
						diskPeers[i].LastSeenAt = seen
					}
				}
				if ps.savePeersDiskLocked(diskPeers) == nil {
					ps.lastFlush[peerID] = now
				}
			}
			unlock()
		}
	}

	p := ps.peers[matchedIdx]
	return PeerInfo{
		ID:         p.ID,
		Name:       p.Name,
		CreatedAt:  p.CreatedAt,
		LastSeenAt: p.LastSeenAt,
	}, nil
}

func (ps *PeerStore) HasPeer(deviceID string) bool {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" {
		return false
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if err := ps.ensurePeersCachedLocked(); err != nil {
		return false
	}
	for _, p := range ps.peers {
		if p.ID == deviceID {
			return true
		}
	}
	return false
}

func (ps *PeerStore) ListPeers() ([]PeerInfo, error) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if err := ps.ensurePeersCachedLocked(); err != nil {
		return nil, err
	}
	out := make([]PeerInfo, 0, len(ps.peers))
	for _, p := range ps.peers {
		seen := p.LastSeenAt
		if memSeen := ps.lastSeen[p.ID]; memSeen > seen {
			seen = memSeen
		}
		out = append(out, PeerInfo{
			ID:         p.ID,
			Name:       p.Name,
			CreatedAt:  p.CreatedAt,
			LastSeenAt: seen,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CreatedAt != out[j].CreatedAt {
			return out[i].CreatedAt < out[j].CreatedAt
		}
		return out[i].ID < out[j].ID
	})
	return out, nil
}

func (ps *PeerStore) RevokePeer(deviceID string) error {
	deviceID = strings.TrimSpace(deviceID)
	if deviceID == "" || deviceID == core.HostDeviceID {
		return &Error{Code: CodeFailed, Message: "해지할 기기 ID를 확인하세요"}
	}
	err := func() error {
		ps.mu.Lock()
		defer ps.mu.Unlock()

		unlock, err := ps.home.Lock()
		if err != nil {
			return err
		}
		defer unlock()

		peers, _, err := ps.readPeersDiskLocked()
		if err != nil {
			return err
		}
		found := false
		kept := make([]storedPeer, 0, len(peers))
		for _, p := range peers {
			if p.ID == deviceID {
				found = true
				continue
			}
			if seen := ps.lastSeen[p.ID]; seen > p.LastSeenAt {
				p.LastSeenAt = seen
			}
			kept = append(kept, p)
		}
		if !found {
			return &Error{Code: CodeNotFound, Message: "등록된 기기를 찾을 수 없습니다: " + deviceID}
		}
		delete(ps.lastSeen, deviceID)
		delete(ps.lastFlush, deviceID)
		return ps.savePeersDiskLocked(kept)
	}()
	if err != nil {
		return err
	}
	_ = ps.home.RemoveDevice(deviceID)
	return nil
}
