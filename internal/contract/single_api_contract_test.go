package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/plugins/defaults"
	"ctm/internal/web"
)

func runRemoteCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), args, &out, &stderr, testCLIConfig(t))
	return code, out.String(), stderr.String()
}

func runRemoteCLIJSON(t *testing.T, args ...string) map[string]any {
	t.Helper()
	code, out, stderr := runRemoteCLI(t, args...)
	if code != 0 {
		t.Fatalf("remote cli %v failed (%d): %s", args, code, stderr)
	}
	res := map[string]any{}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("remote cli %v json decode: %v\n%s", args, err, out)
	}
	return res
}

func doHTTPJSON(t *testing.T, client *http.Client, method, target string, headers map[string]string, payload any) (int, map[string]any) {
	t.Helper()
	var bodyReader io.Reader
	if payload != nil {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		bodyReader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, target, bodyReader)
	if err != nil {
		t.Fatal(err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("%s %s failed: %v", method, target, err)
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	_ = json.Unmarshal(rawResp, &out)
	return resp.StatusCode, out
}

func TestSingleHTTPAPICrossClientEquivalence(t *testing.T) {
	root := t.TempDir()
	serverHome := filepath.Join(root, "server-home")
	agentsDir := filepath.Join(root, ".agents", "skills")

	t.Setenv("CTM_HOME", filepath.Join(root, "remote-local-home"))
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", agentsDir)
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")

	h := core.Home{Dir: serverHome}.WithPlugins(defaults.Registry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	apiSrv := api.NewServer(api.ServerOptions{Home: h, AllowLocalUnauth: false})
	defer apiSrv.Close()
	webHandler, err := web.NewHandler("", apiSrv)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(webHandler)
	defer ts.Close()

	rawClient := &http.Client{Timeout: 10 * time.Second}
	pairPeer := func(name string) (string, string) {
		t.Helper()
		ticket := runCLIJSON(t, serverHome, "pair", "--json")["code"].(string)
		st, exch := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/pair/exchange", map[string]string{"X-CTM": "1"}, map[string]any{
			"code": ticket, "name": name,
		})
		if st != http.StatusOK {
			t.Fatalf("pair exchange %s failed: %d %+v", name, st, exch)
		}
		return exch["device_id"].(string), exch["token"].(string)
	}

	remoteTicket := runCLIJSON(t, serverHome, "pair", "--json")["code"].(string)
	connRes := runRemoteCLIJSON(t, "connect", ts.URL, "--pair", remoteTicket, "--name", "remote-cli", "--json")
	remoteDeviceID := connRes["device_id"].(string)

	webDeviceID, webToken := pairPeer("web-browser")
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	webClient := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	webPostHeaders := map[string]string{"X-CTM": "1"}
	if st, res := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/auth/login", webPostHeaders, map[string]any{"token": webToken}); st != http.StatusOK || res["authenticated"] != true {
		t.Fatalf("web login failed: %d %+v", st, res)
	}

	extDeviceID, extToken := pairPeer("third-party-app")
	extHeaders := map[string]string{"Authorization": "Bearer " + extToken}
	offlineDeviceID, _ := pairPeer("offline-laptop")

	if code, _, stderr := runCLI(t, serverHome, "write", "--scope", "demo", "--by", "agent:local", "shared-doc.md",
		"--type", "concept", "--title", "초기 제목", "--body", "공유 본문",
	); code != 0 {
		t.Fatalf("local cli write failed: %s", stderr)
	}

	localDoc := runCLIJSON(t, serverHome, "read", "--scope", "demo", "--json", "shared-doc.md")
	remoteDoc := runRemoteCLIJSON(t, "read", "--scope", "demo", "--json", "shared-doc.md")
	st, webDocResp := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/doc?space=demo&path=shared-doc.md", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("web GET /api/doc failed: %d", st)
	}
	st, extDocResp := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/doc?space=demo&path=shared-doc.md", extHeaders, nil)
	if st != http.StatusOK {
		t.Fatalf("ext GET /api/doc failed: %d", st)
	}
	base1 := localDoc["base"].(string)
	if len(base1) != 40 || remoteDoc["base"] != base1 || webDocResp["doc"].(map[string]any)["base"] != base1 || extDocResp["doc"].(map[string]any)["base"] != base1 {
		t.Fatalf("base mismatch across clients")
	}

	if st, _ = doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/write", webPostHeaders, map[string]any{
		"space": "demo",
		"path":  "specs/api-spec/spec.md",
		"input": map[string]any{
			"type": "spec", "title": "단일 API 스펙", "status": "active",
			"meta": map[string]any{"x-id": "api-spec"},
			"body": "# 단일 API 스펙\n\n## 요구사항\n- **R1**: 단일 HTTP API\n", "by": "human:web",
		},
	}); st != http.StatusOK {
		t.Fatalf("web spec write failed: %d", st)
	}
	if st, _ = doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/write", extHeaders, map[string]any{
		"space": "demo",
		"path":  "tasks/api-t1.md",
		"input": map[string]any{
			"type": "task", "title": "라우터 전환", "status": "todo",
			"meta": map[string]any{"x-id": "api-t1", "x-spec": "api-spec", "x-covers": []string{"R1"}},
			"body": "# 라우터 전환\n\n## 완료 조건\n- [ ] 확인\n", "by": "agent:ext",
		},
	}); st != http.StatusOK {
		t.Fatalf("ext task write failed: %d", st)
	}

	nextID := func(m map[string]any) (string, string) {
		choice, _ := m["choice"].(map[string]any)
		taskObj, _ := choice["task"].(map[string]any)
		id, _ := taskObj["id"].(string)
		base, _ := m["base"].(string)
		return id, base
	}
	lID, lBase := nextID(runCLIJSON(t, serverHome, "task", "next", "--scope", "demo", "--json"))
	rID, rBase := nextID(runRemoteCLIJSON(t, "task", "next", "--scope", "demo", "--json"))
	_, webNext := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/plugins/task/next?space=demo", nil, nil)
	_, extNext := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/plugins/task/next?space=demo", extHeaders, nil)
	wID, wBase := nextID(webNext)
	eID, eBase := nextID(extNext)
	if lID != "api-t1" || rID != lID || wID != lID || eID != lID || lBase == "" || rBase != lBase || wBase != lBase || eBase != lBase {
		t.Fatalf("task/next mismatch: local=(%s,%s) remote=(%s,%s) web=(%s,%s) ext=(%s,%s)", lID, lBase, rID, rBase, wID, wBase, eID, eBase)
	}

	cliSkillDir := filepath.Join(root, "cli-skill")
	if err := os.MkdirAll(cliSkillDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cliSkillDir, "SKILL.md"), []byte("---\nname: cli-skill\ndescription: CLI 업로드 스킬\n---\n# CLI Skill\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := runRemoteCLI(t, "skill", "push", cliSkillDir); code != 0 || !strings.Contains(out, "own/cli-skill") {
		t.Fatalf("remote cli skill push failed: code=%d out=%s stderr=%s", code, out, stderr)
	}
	if st, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/devices/skills/toggle", webPostHeaders, map[string]any{
		"device_id": offlineDeviceID, "patterns": []string{"own/cli-skill"}, "on": true,
	}); st != http.StatusOK {
		t.Fatalf("offline device toggle failed: %d", st)
	}
	if st, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/devices/skills/copy", extHeaders, map[string]any{
		"from_device_id": offlineDeviceID, "to_device_id": remoteDeviceID,
	}); st != http.StatusOK {
		t.Fatalf("device skill copy failed: %d", st)
	}
	if code, _, stderr := runRemoteCLI(t, "skill", "sync"); code != 0 {
		t.Fatalf("remote cli skill sync failed: %s", stderr)
	}
	deployed, err := os.ReadFile(filepath.Join(agentsDir, "cli-skill", "SKILL.md"))
	if err != nil || !strings.Contains(string(deployed), "# CLI Skill") {
		t.Fatalf("expected synced cli-skill in agentsDir, err=%v", err)
	}

	for _, id := range []string{extDeviceID, webDeviceID} {
		if code, _, stderr := runCLI(t, serverHome, "pair", "revoke", id); code != 0 {
			t.Fatalf("pair revoke %s failed: %s", id, stderr)
		}
	}
	if st, _ := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/info", extHeaders, nil); st != http.StatusUnauthorized {
		t.Fatalf("revoked Bearer expected 401, got %d", st)
	}
	if st, _ := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/info", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("revoked web session expected 401, got %d", st)
	}
}
