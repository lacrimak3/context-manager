package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"ctm/internal/core"
)

const SessionCookieName = "ctm_session"

type ServerOptions struct {
	Home             core.Home
	Peers            *PeerStore
	Help             []core.HelpPage
	AllowLocalUnauth bool
	HostToken        string
}

type SessionInfo struct {
	Authenticated bool   `json:"authenticated"`
	RequireAuth   bool   `json:"require_auth"`
	DeviceID      string `json:"device_id,omitempty"`
	DeviceName    string `json:"device_name,omitempty"`
}

type webSession struct {
	deviceID   string
	deviceName string
	createdAt  time.Time
}

type callerInfo struct {
	ID   string
	Name string
}

type callerCtxKey struct{}

func withCaller(ctx context.Context, caller callerInfo) context.Context {
	return context.WithValue(ctx, callerCtxKey{}, caller)
}

func callerFromContext(ctx context.Context) callerInfo {
	if c, ok := ctx.Value(callerCtxKey{}).(callerInfo); ok && c.ID != "" {
		return c
	}
	return callerInfo{ID: core.HostDeviceID, Name: core.HostDeviceID}
}

func (s *Server) hostDeviceName() string {
	dev, _, err := s.home.DeviceConfig(core.HostDeviceID)
	if err == nil && strings.TrimSpace(dev.Name) != "" {
		return dev.Name
	}
	return core.HostDeviceID
}

func extractBearerToken(r *http.Request) (token string, hasHeader bool, validScheme bool) {
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if raw == "" {
		return "", false, false
	}
	parts := strings.SplitN(raw, " ", 2)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return "", true, false
	}
	tok := strings.TrimSpace(parts[1])
	if tok == "" {
		return "", true, false
	}
	return tok, true, true
}

func (s *Server) verifyToken(token string) (callerInfo, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return callerInfo{}, &Error{Code: CodeUnauthorized, Message: "인증 토큰을 입력하세요"}
	}
	if s.hostToken != "" && len(token) == len(s.hostToken) && subtle.ConstantTimeCompare([]byte(token), []byte(s.hostToken)) == 1 {
		return callerInfo{ID: core.HostDeviceID, Name: s.hostDeviceName()}, nil
	}
	peer, err := s.peers.Authenticate(token)
	if err != nil {
		return callerInfo{}, err
	}
	return callerInfo{ID: peer.ID, Name: peer.Name}, nil
}

func (s *Server) resolveSessionCookie(r *http.Request) (callerInfo, bool) {
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return callerInfo{}, false
	}
	sid := strings.TrimSpace(cookie.Value)
	s.sessionsMu.RLock()
	sess, ok := s.sessions[sid]
	s.sessionsMu.RUnlock()
	if !ok {
		return callerInfo{}, false
	}
	if sess.deviceID != core.HostDeviceID && !s.peers.HasPeer(sess.deviceID) {
		s.sessionsMu.Lock()
		delete(s.sessions, sid)
		s.sessionsMu.Unlock()
		return callerInfo{}, false
	}
	name := sess.deviceName
	if sess.deviceID == core.HostDeviceID {
		name = s.hostDeviceName()
	}
	return callerInfo{ID: sess.deviceID, Name: name}, true
}

func (s *Server) authenticateRequest(r *http.Request) (callerInfo, bool, error) {
	tok, hasAuthHeader, validScheme := extractBearerToken(r)
	if hasAuthHeader {
		if !validScheme {
			return callerInfo{}, true, &Error{Code: CodeUnauthorized, Message: "Bearer 인증 형식을 확인하세요"}
		}
		caller, err := s.verifyToken(tok)
		if err != nil {
			return callerInfo{}, true, err
		}
		return caller, true, nil
	}
	if caller, ok := s.resolveSessionCookie(r); ok {
		return caller, false, nil
	}
	if s.allowLocalUnauth {
		return callerInfo{ID: core.HostDeviceID, Name: s.hostDeviceName()}, false, nil
	}
	return callerInfo{}, false, &Error{Code: CodeUnauthorized, Message: "인증이 필요합니다"}
}

func checkCSRF(r *http.Request, hasBearer bool) error {
	if r.Method != http.MethodPost || hasBearer {
		return nil
	}
	if r.Header.Get("X-CTM") != "1" {
		return &Error{Code: CodeForbidden, Message: "요청 확인 헤더(X-CTM)가 필요합니다"}
	}
	return nil
}

func isSecureRequest(r *http.Request) bool {
	return r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https")
}

func (s *Server) dropDeviceSessions(deviceID string) {
	s.sessionsMu.Lock()
	for sid, sess := range s.sessions {
		if sess.deviceID == deviceID {
			delete(s.sessions, sid)
		}
	}
	s.sessionsMu.Unlock()
}

func (s *Server) handleAuthSession(w http.ResponseWriter, r *http.Request) {
	caller, _, err := s.authenticateRequest(r)
	if err != nil {
		writeJSON(w, http.StatusOK, SessionInfo{
			Authenticated: false,
			RequireAuth:   !s.allowLocalUnauth,
		})
		return
	}
	writeJSON(w, http.StatusOK, SessionInfo{
		Authenticated: true,
		RequireAuth:   !s.allowLocalUnauth,
		DeviceID:      caller.ID,
		DeviceName:    caller.Name,
	})
}

func (s *Server) handleAuthLogin(w http.ResponseWriter, r *http.Request, body []byte) {
	var req struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(body, &req); err != nil {
		writeError(w, &Error{Code: CodeFailed, Message: "요청 형식을 확인하세요"})
		return
	}
	caller, err := s.verifyToken(req.Token)
	if err != nil {
		writeError(w, err)
		return
	}
	sid, err := randomHex(32)
	if err != nil {
		writeError(w, err)
		return
	}
	s.sessionsMu.Lock()
	s.sessions[sid] = webSession{
		deviceID:   caller.ID,
		deviceName: caller.Name,
		createdAt:  time.Now().UTC(),
	}
	s.sessionsMu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
	writeJSON(w, http.StatusOK, SessionInfo{
		Authenticated: true,
		RequireAuth:   !s.allowLocalUnauth,
		DeviceID:      caller.ID,
		DeviceName:    caller.Name,
	})
}

func (s *Server) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && strings.TrimSpace(cookie.Value) != "" {
		s.sessionsMu.Lock()
		delete(s.sessions, strings.TrimSpace(cookie.Value))
		s.sessionsMu.Unlock()
	}
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   isSecureRequest(r),
	})
	info := SessionInfo{
		Authenticated: s.allowLocalUnauth,
		RequireAuth:   !s.allowLocalUnauth,
	}
	if s.allowLocalUnauth {
		info.DeviceID = core.HostDeviceID
		info.DeviceName = s.hostDeviceName()
	}
	writeJSON(w, http.StatusOK, info)
}
