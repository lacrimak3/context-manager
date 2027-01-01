package host

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ctm/internal/protocol"
	"ctm/internal/transport/tailcat"
)

const (
	DefaultPairingKeyExpiry = 10 * time.Minute
	DefaultTempPeerTTL      = 24 * time.Hour
	peersFileName           = "peers.json"
	ticketsFileName         = "pairing-tickets.json"
	hostKeyFileName         = "host-key.json"
)

type PairingPayload = tailcat.PairingPayload

var (
	EncodePairingKey = tailcat.EncodePairingKey
	DecodePairingKey = tailcat.DecodePairingKey
)

type StoredPeer struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	SecretHash string `json:"secret_hash"`
	CreatedAt  string `json:"created_at"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
}

type StoredTicket struct {
	Token     string `json:"token"`
	Kind      string `json:"kind"`
	ExpiresAt string `json:"expires_at"`
	TempTTL   string `json:"temp_ttl,omitempty"`
}

type tempPeer struct {
	id         string
	name       string
	secretHash string
	createdAt  time.Time
	expiresAt  time.Time
}

type PeerRPCCallFunc func(ctx context.Context, method string, params any, out any) error

type activeConn struct {
	closer     io.Closer
	disconnect func()
	rpcCall    PeerRPCCallFunc
}

type PeerManager struct {
	stateDir string
	lock     func() (func(), error)

	mu        sync.Mutex
	tempPeers map[string]*tempPeer
	active    map[string][]*activeConn
}

func NewPeerManager(stateDir string, lock func() (func(), error)) *PeerManager {
	return &PeerManager{
		stateDir:  stateDir,
		lock:      lock,
		tempPeers: map[string]*tempPeer{},
		active:    map[string][]*activeConn{},
	}
}

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func hashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func writeJSONPrivate(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ctm-priv-")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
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
	return os.Rename(tmp.Name(), path)
}

func (pm *PeerManager) loadPeersLocked() ([]StoredPeer, error) {
	raw, err := os.ReadFile(filepath.Join(pm.stateDir, peersFileName))
	if os.IsNotExist(err) {
		return []StoredPeer{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []StoredPeer
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (pm *PeerManager) savePeersLocked(peers []StoredPeer) error {
	return writeJSONPrivate(filepath.Join(pm.stateDir, peersFileName), peers)
}

func (pm *PeerManager) loadTicketsLocked() ([]StoredTicket, error) {
	raw, err := os.ReadFile(filepath.Join(pm.stateDir, ticketsFileName))
	if os.IsNotExist(err) {
		return []StoredTicket{}, nil
	}
	if err != nil {
		return nil, err
	}
	var out []StoredTicket
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (pm *PeerManager) saveTicketsLocked(tickets []StoredTicket) error {
	return writeJSONPrivate(filepath.Join(pm.stateDir, ticketsFileName), tickets)
}

func (pm *PeerManager) pruneExpiredTickets(tickets []StoredTicket, now time.Time) []StoredTicket {
	out := make([]StoredTicket, 0, len(tickets))
	for _, t := range tickets {
		exp, err := time.Parse(time.RFC3339, t.ExpiresAt)
		if err != nil || !now.Before(exp) {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (pm *PeerManager) IssueTicket(addr, kind, ttlRaw string) (*protocol.PairingKeyResult, error) {
	if kind == "" {
		kind = "permanent"
	}
	if kind != "permanent" && kind != "temporary" {
		return nil, fmt.Errorf("페어링 종류는 permanent 또는 temporary여야 합니다: %s", kind)
	}
	ttlStr := ""
	if kind == "temporary" {
		ttl := DefaultTempPeerTTL
		if strings.TrimSpace(ttlRaw) != "" {
			parsed, err := time.ParseDuration(strings.TrimSpace(ttlRaw))
			if err != nil || parsed <= 0 {
				return nil, fmt.Errorf("TTL 형식을 확인하세요 (예: 1h, 24h): %s", ttlRaw)
			}
			ttl = parsed
		}
		ttlStr = ttl.String()
	}
	token, err := randomToken(16)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	exp := now.Add(DefaultPairingKeyExpiry)

	unlock, err := pm.lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	tickets, err := pm.loadTicketsLocked()
	if err != nil {
		return nil, err
	}
	tickets = pm.pruneExpiredTickets(tickets, now)
	tickets = append(tickets, StoredTicket{
		Token:     token,
		Kind:      kind,
		ExpiresAt: exp.Format(time.RFC3339),
		TempTTL:   ttlStr,
	})
	if err := pm.saveTicketsLocked(tickets); err != nil {
		return nil, err
	}
	key, err := EncodePairingKey(PairingPayload{Addr: addr, Token: token, Kind: kind})
	if err != nil {
		return nil, err
	}
	return &protocol.PairingKeyResult{
		Key:       key,
		Kind:      kind,
		Addr:      addr,
		ExpiresAt: exp.Format(time.RFC3339),
		TTL:       ttlStr,
	}, nil
}

func (pm *PeerManager) RedeemTicket(token, deviceName string) (peerID, secret, role string, err error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return "", "", "", protocol.ErrUnauthorized
	}
	deviceName = strings.TrimSpace(deviceName)
	if deviceName == "" {
		deviceName = "device"
	}
	now := time.Now().UTC()

	unlock, err := pm.lock()
	if err != nil {
		return "", "", "", err
	}
	defer unlock()
	tickets, err := pm.loadTicketsLocked()
	if err != nil {
		return "", "", "", err
	}
	var matched *StoredTicket
	kept := make([]StoredTicket, 0, len(tickets))
	for i := range tickets {
		t := tickets[i]
		exp, perr := time.Parse(time.RFC3339, t.ExpiresAt)
		if perr != nil || !now.Before(exp) {
			continue
		}
		if t.Token == token && matched == nil {
			cp := t
			matched = &cp
			continue
		}
		kept = append(kept, t)
	}
	if err := pm.saveTicketsLocked(kept); err != nil {
		return "", "", "", err
	}
	if matched == nil {
		return "", "", "", &protocol.Error{Code: protocol.CodeUnauthorized, Message: "페어링 키가 유효하지 않거나 만료되었습니다"}
	}

	peerID, err = randomToken(8)
	if err != nil {
		return "", "", "", err
	}
	secret, err = randomToken(24)
	if err != nil {
		return "", "", "", err
	}
	secretHash := hashSecret(secret)
	role = matched.Kind

	if role == "temporary" {
		ttl := DefaultTempPeerTTL
		if matched.TempTTL != "" {
			if d, derr := time.ParseDuration(matched.TempTTL); derr == nil && d > 0 {
				ttl = d
			}
		}
		pm.mu.Lock()
		pm.tempPeers[peerID] = &tempPeer{
			id:         peerID,
			name:       deviceName,
			secretHash: secretHash,
			createdAt:  now,
			expiresAt:  now.Add(ttl),
		}
		pm.mu.Unlock()
		return peerID, secret, role, nil
	}

	peers, err := pm.loadPeersLocked()
	if err != nil {
		return "", "", "", err
	}
	peers = append(peers, StoredPeer{
		ID:         peerID,
		Name:       deviceName,
		SecretHash: secretHash,
		CreatedAt:  now.Format(time.RFC3339),
		LastSeenAt: now.Format(time.RFC3339),
	})
	if err := pm.savePeersLocked(peers); err != nil {
		return "", "", "", err
	}
	return peerID, secret, "permanent", nil
}

func (pm *PeerManager) Authenticate(peerID, secret string) (role string, err error) {
	if peerID == "" || secret == "" {
		return "", protocol.ErrUnauthorized
	}
	secretHash := hashSecret(secret)
	now := time.Now().UTC()

	pm.mu.Lock()
	if tp, ok := pm.tempPeers[peerID]; ok {
		if now.Before(tp.expiresAt) && tp.secretHash == secretHash {
			pm.mu.Unlock()
			return "temporary", nil
		}
		delete(pm.tempPeers, peerID)
	}
	pm.mu.Unlock()

	unlock, err := pm.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	peers, err := pm.loadPeersLocked()
	if err != nil {
		return "", err
	}
	for i := range peers {
		if peers[i].ID == peerID && peers[i].SecretHash == secretHash {
			peers[i].LastSeenAt = now.Format(time.RFC3339)
			_ = pm.savePeersLocked(peers)
			return "permanent", nil
		}
	}
	return "", &protocol.Error{Code: protocol.CodeUnauthorized, Message: "등록되지 않았거나 해지된 기기입니다"}
}

func (pm *PeerManager) TrackConn(peerID, role string, closer io.Closer, disconnect func(), rpcCall ...PeerRPCCallFunc) func() {
	var callFn PeerRPCCallFunc
	if len(rpcCall) > 0 {
		callFn = rpcCall[0]
	}
	entry := &activeConn{closer: closer, disconnect: disconnect, rpcCall: callFn}
	pm.mu.Lock()
	pm.active[peerID] = append(pm.active[peerID], entry)
	pm.mu.Unlock()
	return func() {
		pm.mu.Lock()
		list := pm.active[peerID]
		next := make([]*activeConn, 0, len(list))
		for _, item := range list {
			if item != entry {
				next = append(next, item)
			}
		}
		if len(next) == 0 {
			delete(pm.active, peerID)
			if role == "temporary" {
				delete(pm.tempPeers, peerID)
			}
		} else {
			pm.active[peerID] = next
		}
		pm.mu.Unlock()
	}
}

func (pm *PeerManager) CallPeer(ctx context.Context, peerID, method string, params any, out any) error {
	pm.mu.Lock()
	conns := pm.active[peerID]
	entries := make([]*activeConn, 0, len(conns))
	for i := len(conns) - 1; i >= 0; i-- {
		if conns[i].rpcCall != nil {
			entries = append(entries, conns[i])
		}
	}
	pm.mu.Unlock()
	if len(entries) == 0 {
		return &protocol.Error{Code: protocol.CodeUnavailable, Message: "기기가 오프라인 상태입니다: " + peerID}
	}
	var lastErr error
	for _, entry := range entries {
		err := entry.rpcCall(ctx, method, params, out)
		if err == nil {
			return nil
		}
		if errorsIs(err, context.DeadlineExceeded) {
			if entry.closer != nil {
				_ = entry.closer.Close()
			}
			lastErr = &protocol.Error{Code: protocol.CodeUnavailable, Message: "원격 기기 응답 시간이 초과되었습니다: " + peerID}
			continue
		}
		lastErr = err
		if !errorsIs(err, protocol.ErrUnavailable) && !errorsIs(err, protocol.ErrNotFound) {
			return err
		}
	}
	return lastErr
}

func (pm *PeerManager) ListPeers() ([]protocol.PeerInfo, error) {
	now := time.Now().UTC()
	unlock, err := pm.lock()
	if err != nil {
		return nil, err
	}
	peers, err := pm.loadPeersLocked()
	unlock()
	if err != nil {
		return nil, err
	}

	pm.mu.Lock()
	activeCounts := map[string]int{}
	for id, conns := range pm.active {
		activeCounts[id] = len(conns)
	}
	temps := make([]*tempPeer, 0, len(pm.tempPeers))
	for id, tp := range pm.tempPeers {
		if !now.Before(tp.expiresAt) {
			delete(pm.tempPeers, id)
			continue
		}
		temps = append(temps, tp)
	}
	pm.mu.Unlock()

	out := make([]protocol.PeerInfo, 0, len(peers)+len(temps))
	for _, p := range peers {
		cnt := activeCounts[p.ID]
		out = append(out, protocol.PeerInfo{
			ID:         p.ID,
			Name:       p.Name,
			Role:       "permanent",
			Online:     cnt > 0,
			ActiveConn: cnt,
			CreatedAt:  p.CreatedAt,
			LastSeenAt: p.LastSeenAt,
		})
	}
	for _, tp := range temps {
		cnt := activeCounts[tp.id]
		out = append(out, protocol.PeerInfo{
			ID:         tp.id,
			Name:       tp.name,
			Role:       "temporary",
			Online:     cnt > 0,
			ActiveConn: cnt,
			CreatedAt:  tp.createdAt.Format(time.RFC3339),
			ExpiresAt:  tp.expiresAt.Format(time.RFC3339),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Role != out[j].Role {
			return out[i].Role == "permanent"
		}
		return out[i].CreatedAt > out[j].CreatedAt
	})
	return out, nil
}

func (pm *PeerManager) RevokePeer(peerID string) error {
	peerID = strings.TrimSpace(peerID)
	if peerID == "" {
		return fmt.Errorf("해지할 피어 ID를 지정하세요")
	}
	found := false

	pm.mu.Lock()
	if _, ok := pm.tempPeers[peerID]; ok {
		delete(pm.tempPeers, peerID)
		found = true
	}
	conns := pm.active[peerID]
	delete(pm.active, peerID)
	pm.mu.Unlock()

	for _, c := range conns {
		if c.closer != nil {
			_ = c.closer.Close()
		}
		if c.disconnect != nil {
			c.disconnect()
		}
	}

	unlock, err := pm.lock()
	if err != nil {
		return err
	}
	defer unlock()
	peers, err := pm.loadPeersLocked()
	if err != nil {
		return err
	}
	kept := make([]StoredPeer, 0, len(peers))
	for _, p := range peers {
		if p.ID == peerID {
			found = true
			continue
		}
		kept = append(kept, p)
	}
	if err := pm.savePeersLocked(kept); err != nil {
		return err
	}
	if !found {
		return &protocol.Error{Code: protocol.CodeNotFound, Message: "피어를 찾을 수 없습니다: " + peerID}
	}
	return nil
}

func (pm *PeerManager) HostKeyPath() string {
	return filepath.Join(pm.stateDir, hostKeyFileName)
}

func errorsIs(err, target error) bool {
	return errors.Is(err, target)
}

func errorsAs(err error, target any) bool {
	return errors.As(err, target)
}
