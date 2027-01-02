package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ctm/internal/api"
	"ctm/internal/web"
)

func TestWebDeclarativeDevicesAndPairing(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("alpha", "알파 스킬")
	check(t, err)
	_, err = h.SkillNew("dup", "내 중복 스킬")
	check(t, err)
	origin := gitRepo(t, map[string]string{
		"skills/dup/SKILL.md": "---\nname: dup\ndescription: 외부 중복 스킬\n---\nbody\n",
	})
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)

	srv := newTestWebServer(t, h, "", nil)
	call := apiCaller(t, srv)

	status, ticketRes := call("POST", "/api/pair/tickets", `{"ttl":"10m"}`, true)
	equal(t, status, http.StatusOK)
	code := ticketRes["code"].(string)
	if !strings.HasPrefix(code, "ctmp_") {
		t.Fatalf("expected ctmp_ pairing code, got %q", code)
	}

	status, exchRes := call("POST", "/api/pair/exchange", `{"code":"`+code+`","name":"laptop"}`, true)
	equal(t, status, http.StatusOK)
	peerID := exchRes["device_id"].(string)

	status, devRes := call("GET", "/api/devices", "", false)
	equal(t, status, http.StatusOK)
	devices := devRes["devices"].([]any)
	equal(t, len(devices), 2)

	status, toggleRes := call("POST", "/api/devices/skills/toggle", `{"device_id":"`+peerID+`","patterns":["own/alpha"],"on":true}`, true)
	equal(t, status, http.StatusOK)
	peerObj := toggleRes["device"].(map[string]any)
	peerSkills := peerObj["skills"].(map[string]any)
	equal(t, len(peerSkills["selected"].([]any)), 1)

	status, claudeRes := call("POST", "/api/devices/skills/toggle", `{"device_id":"`+peerID+`","patterns":["own/alpha"],"target":"claude","on":false}`, true)
	equal(t, status, http.StatusOK)
	claudeTargets := claudeRes["device"].(map[string]any)["skills"].(map[string]any)["targets"].(map[string]any)
	claudeExc := claudeTargets["claude"].(map[string]any)["exclude"].([]any)
	equal(t, len(claudeExc), 1)
	equal(t, claudeExc[0].(string), "own/alpha")

	status, copyRes := call("POST", "/api/devices/skills/copy", `{"from_device_id":"`+peerID+`","to_device_id":"host"}`, true)
	equal(t, status, http.StatusOK)
	copiedSkills := copyRes["device"].(map[string]any)["skills"].(map[string]any)
	equal(t, len(copiedSkills["selected"].([]any)), 1)

	status, conflictRes := call("POST", "/api/devices/skills/apply", `{"device_id":"host","skills":{"selected":["own/dup","pack/dup"]}}`, true)
	equal(t, status, http.StatusConflict)
	equal(t, conflictRes["code"].(string), "skill_conflict")

	status, peersRes := call("GET", "/api/peers", "", false)
	equal(t, status, http.StatusOK)
	equal(t, len(peersRes["peers"].([]any)), 1)

	status, revokeRes := call("POST", "/api/peers/revoke", `{"device_id":"`+peerID+`"}`, true)
	equal(t, status, http.StatusOK)
	equal(t, revokeRes["device_id"].(string), peerID)

	status, peersAfter := call("GET", "/api/peers", "", false)
	equal(t, status, http.StatusOK)
	equal(t, len(peersAfter["peers"].([]any)), 0)
}

func TestWebRemoteAuthSessionFlow(t *testing.T) {
	h := testHome(t)
	apiSrv := api.NewServer(api.ServerOptions{
		Home:             h,
		AllowLocalUnauth: false,
		HostToken:        "host-secret-token",
	})
	defer apiSrv.Close()
	handler, err := web.NewHandler("/ctm", apiSrv)
	check(t, err)
	srv := httptest.NewServer(handler)
	defer srv.Close()

	res, err := srv.Client().Get(srv.URL + "/ctm/api/auth/session")
	check(t, err)
	var sess map[string]any
	check(t, json.NewDecoder(res.Body).Decode(&sess))
	res.Body.Close()
	equal(t, res.StatusCode, http.StatusOK)
	equal(t, sess["authenticated"].(bool), false)
	equal(t, sess["require_auth"].(bool), true)

	res, err = srv.Client().Get(srv.URL + "/ctm/api/overview")
	check(t, err)
	res.Body.Close()
	equal(t, res.StatusCode, http.StatusUnauthorized)

	loginReq, err := http.NewRequest(http.MethodPost, srv.URL+"/ctm/api/auth/login", strings.NewReader(`{"token":"host-secret-token"}`))
	check(t, err)
	loginReq.Header.Set("X-CTM", "1")
	loginRes, err := srv.Client().Do(loginReq)
	check(t, err)
	cookies := loginRes.Cookies()
	loginRes.Body.Close()
	equal(t, loginRes.StatusCode, http.StatusOK)
	if len(cookies) == 0 {
		t.Fatal("expected session cookie on login")
	}

	authedReq, err := http.NewRequest(http.MethodGet, srv.URL+"/ctm/api/overview", nil)
	check(t, err)
	for _, c := range cookies {
		authedReq.AddCookie(c)
	}
	authedRes, err := srv.Client().Do(authedReq)
	check(t, err)
	authedRes.Body.Close()
	equal(t, authedRes.StatusCode, http.StatusOK)

	logoutReq, err := http.NewRequest(http.MethodPost, srv.URL+"/ctm/api/auth/logout", strings.NewReader(`{}`))
	check(t, err)
	logoutReq.Header.Set("X-CTM", "1")
	for _, c := range cookies {
		logoutReq.AddCookie(c)
	}
	logoutRes, err := srv.Client().Do(logoutReq)
	check(t, err)
	logoutRes.Body.Close()
	equal(t, logoutRes.StatusCode, http.StatusOK)
}
