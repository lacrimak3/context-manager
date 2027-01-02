package contract

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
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

func doHTTPJSON(t *testing.T, client *http.Client, method, target string, headers map[string]string, payload any) (int, map[string]any, []byte) {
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
	return resp.StatusCode, out, rawResp
}

func TestSingleHTTPAPICrossClientEquivalence(t *testing.T) {
	root := t.TempDir()
	serverHome := filepath.Join(root, "server-home")
	remoteLocalHome := filepath.Join(root, "remote-local-home")
	agentsDir := filepath.Join(root, ".agents", "skills")

	t.Setenv("CTM_HOME", remoteLocalHome)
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

	apiSrv := api.NewServer(api.ServerOptions{
		Home:             h,
		AllowLocalUnauth: false,
		HostToken:        "host-contract-secret",
	})
	defer apiSrv.Close()

	webHandler, err := web.NewHandler("", apiSrv)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(webHandler)
	defer ts.Close()

	rawClient := &http.Client{Timeout: 10 * time.Second}

	if st, _, _ := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/info", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET /api/info expected 401, got %d", st)
	}

	issueTicket := func() string {
		t.Helper()
		res := runCLIJSON(t, serverHome, "pair", "--json")
		code, _ := res["code"].(string)
		if code == "" {
			t.Fatalf("expected non-empty pairing ticket: %+v", res)
		}
		return code
	}

	remoteTicket := issueTicket()
	connRes := runRemoteCLIJSON(t, "connect", ts.URL, "--pair", remoteTicket, "--name", "remote-cli", "--json")
	if connRes["connected"] != true {
		t.Fatalf("remote cli connect failed: %+v", connRes)
	}
	remoteDeviceID, _ := connRes["device_id"].(string)
	if remoteDeviceID == "" {
		t.Fatalf("expected remote device_id: %+v", connRes)
	}

	webTicket := issueTicket()
	st, webExch, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/pair/exchange", map[string]string{"X-CTM": "1"}, map[string]any{
		"code": webTicket,
		"name": "web-browser",
	})
	if st != http.StatusOK {
		t.Fatalf("web pair exchange failed: %d %+v", st, webExch)
	}
	webDeviceID, _ := webExch["device_id"].(string)
	webToken, _ := webExch["token"].(string)

	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal(err)
	}
	webClient := &http.Client{Jar: jar, Timeout: 10 * time.Second}
	st, loginRes, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/auth/login", map[string]string{"X-CTM": "1"}, map[string]any{
		"token": webToken,
	})
	if st != http.StatusOK || loginRes["authenticated"] != true || loginRes["device_id"] != webDeviceID {
		t.Fatalf("web auth login failed: %d %+v", st, loginRes)
	}

	if st, _, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/create", nil, map[string]any{
		"space": "demo",
		"path":  "csrf-blocked.md",
		"title": "Blocked",
	}); st != http.StatusForbidden {
		t.Fatalf("web POST without X-CTM expected 403, got %d", st)
	}

	extTicket := issueTicket()
	st, extExch, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/pair/exchange", map[string]string{"X-CTM": "1"}, map[string]any{
		"code": extTicket,
		"name": "third-party-app",
	})
	if st != http.StatusOK {
		t.Fatalf("third-party pair exchange failed: %d %+v", st, extExch)
	}
	extDeviceID, _ := extExch["device_id"].(string)
	extToken, _ := extExch["token"].(string)
	extHeaders := map[string]string{"Authorization": "Bearer " + extToken}
	webPostHeaders := map[string]string{"X-CTM": "1"}

	offlineTicket := issueTicket()
	st, offlineExch, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/pair/exchange", map[string]string{"X-CTM": "1"}, map[string]any{
		"code": offlineTicket,
		"name": "offline-laptop",
	})
	if st != http.StatusOK {
		t.Fatalf("offline peer pair exchange failed: %d %+v", st, offlineExch)
	}
	offlineDeviceID, _ := offlineExch["device_id"].(string)

	sseCtx, sseCancel := context.WithCancel(context.Background())
	defer sseCancel()
	sseReq, err := http.NewRequestWithContext(sseCtx, http.MethodGet, ts.URL+"/api/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	sseClient := &http.Client{Jar: jar}
	sseResp, err := sseClient.Do(sseReq)
	if err != nil {
		t.Fatalf("web SSE connect failed: %v", err)
	}
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("web SSE status expected 200, got %d", sseResp.StatusCode)
	}
	sseRevs := make(chan string, 16)
	go func() {
		defer sseResp.Body.Close()
		scanner := bufio.NewScanner(sseResp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if rev, ok := strings.CutPrefix(line, "data: "); ok {
				select {
				case sseRevs <- strings.TrimSpace(rev):
				default:
				}
			}
		}
	}()

	var initialRev string
	select {
	case initialRev = <-sseRevs:
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for initial SSE revision")
	}

	if code, _, stderr := runCLI(t, serverHome, "write", "--scope", "demo", "--by", "agent:local", "shared-doc.md",
		"--type", "concept",
		"--title", "초기 제목",
		"--description", "초기 설명",
		"--tag", "alpha",
		"--body", "첫 문단\n\n둘째 문단\n\n셋째 문단",
	); code != 0 {
		t.Fatalf("local cli write failed: %s", stderr)
	}

	var afterCreateRev string
	deadline := time.After(5 * time.Second)
	for afterCreateRev == "" || afterCreateRev == initialRev {
		select {
		case r := <-sseRevs:
			afterCreateRev = r
		case <-deadline:
			t.Fatalf("timed out waiting for SSE revision broadcast after write (initial=%q)", initialRev)
		}
	}

	localDoc := runCLIJSON(t, serverHome, "read", "--scope", "demo", "--json", "shared-doc.md")
	remoteDoc := runRemoteCLIJSON(t, "read", "--scope", "demo", "--json", "shared-doc.md")
	st, webDocResp, _ := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/doc?space=demo&path=shared-doc.md", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("web GET /api/doc failed: %d %+v", st, webDocResp)
	}
	st, extDocResp, _ := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/doc?space=demo&path=shared-doc.md", extHeaders, nil)
	if st != http.StatusOK {
		t.Fatalf("third-party GET /api/doc failed: %d %+v", st, extDocResp)
	}

	docPath := localDoc["path"].(string)
	base1 := localDoc["base"].(string)
	webDoc := webDocResp["doc"].(map[string]any)
	extDoc := extDocResp["doc"].(map[string]any)
	if len(base1) != 40 || remoteDoc["base"] != base1 || webDoc["base"] != base1 || extDoc["base"] != base1 {
		t.Fatalf("base mismatch across clients: local=%q remote=%v web=%v ext=%v", base1, remoteDoc["base"], webDoc["base"], extDoc["base"])
	}

	if code, _, stderr := runRemoteCLI(t, "write", "--scope", "demo", "--by", "agent:remote", docPath,
		"--base", base1,
		"--description", "원격 설명",
		"--body", "첫 문단(원격)\n\n둘째 문단\n\n셋째 문단",
	); code != 0 {
		t.Fatalf("remote cli update failed: %s", stderr)
	}

	st, extMergeResp, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/update", extHeaders, map[string]any{
		"path":  docPath,
		"base":  base1,
		"title": "외부 병합 제목",
		"body":  "첫 문단\n\n둘째 문단\n\n셋째 문단(외부)",
		"by":    "agent:ext",
	})
	if st != http.StatusOK {
		t.Fatalf("third-party 3-way merge expected 200, got %d %+v", st, extMergeResp)
	}

	st, mergedWebResp, _ := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/doc?path="+url.QueryEscape(docPath), nil, nil)
	if st != http.StatusOK {
		t.Fatalf("web read merged doc failed: %d %+v", st, mergedWebResp)
	}
	mergedDoc := mergedWebResp["doc"].(map[string]any)
	mergedBody, _ := mergedDoc["body"].(string)
	if mergedDoc["title"] != "외부 병합 제목" || mergedDoc["description"] != "원격 설명" || !strings.Contains(mergedBody, "첫 문단(원격)") || !strings.Contains(mergedBody, "셋째 문단(외부)") {
		t.Fatalf("unexpected 3-way merged doc: %+v", mergedDoc)
	}
	base2 := mergedDoc["base"].(string)

	st, webTitleResp, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/update", webPostHeaders, map[string]any{
		"path":  docPath,
		"base":  base2,
		"title": "웹 확정 제목",
		"by":    "human:web",
	})
	if st != http.StatusOK {
		t.Fatalf("web title update failed: %d %+v", st, webTitleResp)
	}

	st, extConflict, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/update", extHeaders, map[string]any{
		"path":  docPath,
		"base":  base2,
		"title": "외부 충돌 제목",
		"by":    "agent:ext",
	})
	if st != http.StatusConflict || extConflict["code"] != "conflict" {
		t.Fatalf("third-party conflict expected 409 conflict, got %d %+v", st, extConflict)
	}
	if code, _, _ := runRemoteCLI(t, "write", "--scope", "demo", "--by", "agent:remote", docPath, "--base", base2, "--title", "원격 충돌 제목"); code == 0 {
		t.Fatal("remote cli stale base title conflict should fail")
	}

	st, specCreated, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/write", webPostHeaders, map[string]any{
		"space": "demo",
		"path":  "specs/api-spec/spec.md",
		"input": map[string]any{
			"type":   "spec",
			"title":  "단일 API 스펙",
			"status": "active",
			"meta":   map[string]any{"x-id": "api-spec"},
			"body":   "# 단일 API 스펙\n\n## 요구사항\n- **R1**: 단일 HTTP API\n\n## 미정 사항\n- [ ] **Q1**: 마감 기준\n",
			"by":     "human:web",
			"verify": true,
		},
	})
	if st != http.StatusOK {
		t.Fatalf("web spec write failed: %d %+v", st, specCreated)
	}
	specPath := specCreated["path"].(string)

	st, taskCreated, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/write", extHeaders, map[string]any{
		"space": "demo",
		"path":  "tasks/api-t1.md",
		"input": map[string]any{
			"type":   "task",
			"title":  "라우터 전환 구현",
			"status": "todo",
			"meta":   map[string]any{"x-id": "api-t1", "x-spec": "api-spec", "x-covers": []string{"R1"}},
			"body":   "# 라우터 전환 구현\n\n## 완료 조건\n- [ ] 항목 하나\n- [ ] 항목 둘\n",
			"by":     "agent:ext",
		},
	})
	if st != http.StatusOK {
		t.Fatalf("third-party task write failed: %d %+v", st, taskCreated)
	}
	taskPath := taskCreated["path"].(string)

	if code, _, stderr := runCLI(t, serverHome, "write", "--scope", "demo", "--by", "agent:local", taskPath, "--status", "done"); code == 0 || !strings.Contains(stderr, "항목 하나") || !strings.Contains(stderr, "항목 둘") {
		t.Fatalf("local cli task write_blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	if code, _, stderr := runRemoteCLI(t, "write", "--scope", "demo", "--by", "agent:remote", taskPath, "--status", "done"); code == 0 || !strings.Contains(stderr, "항목 하나") || !strings.Contains(stderr, "항목 둘") {
		t.Fatalf("remote cli task write_blocked mismatch: code=%d stderr=%q", code, stderr)
	}
	st, webBlocked, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/update", webPostHeaders, map[string]any{
		"path":   taskPath,
		"status": "done",
		"by":     "human:web",
	})
	if st != http.StatusConflict || webBlocked["code"] != "write_blocked" || len(webBlocked["issues"].([]any)) != 2 {
		t.Fatalf("web task write_blocked mismatch: %d %+v", st, webBlocked)
	}
	st, extBlocked, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/update", extHeaders, map[string]any{
		"path":   taskPath,
		"status": "done",
		"by":     "agent:ext",
	})
	if st != http.StatusConflict || extBlocked["code"] != "write_blocked" || len(extBlocked["issues"].([]any)) != 2 {
		t.Fatalf("third-party task write_blocked mismatch: %d %+v", st, extBlocked)
	}

	st, specBlocked, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/doc/update", extHeaders, map[string]any{
		"path":   specPath,
		"status": "done",
		"by":     "agent:ext",
	})
	if st != http.StatusConflict || specBlocked["code"] != "write_blocked" || len(specBlocked["issues"].([]any)) != 2 {
		t.Fatalf("third-party spec write_blocked mismatch: %d %+v", st, specBlocked)
	}

	localNext := runCLIJSON(t, serverHome, "task", "next", "--scope", "demo", "--json")
	remoteNext := runRemoteCLIJSON(t, "task", "next", "--scope", "demo", "--json")
	st, webNext, _ := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/plugins/task/next?space=demo", nil, nil)
	if st != http.StatusOK {
		t.Fatalf("web task/next failed: %d %+v", st, webNext)
	}
	st, extNext, _ := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/plugins/task/next?space=demo", extHeaders, nil)
	if st != http.StatusOK {
		t.Fatalf("third-party task/next failed: %d %+v", st, extNext)
	}

	extractNextID := func(m map[string]any) (string, string) {
		choice, _ := m["choice"].(map[string]any)
		taskObj, _ := choice["task"].(map[string]any)
		id, _ := taskObj["id"].(string)
		base, _ := m["base"].(string)
		return id, base
	}
	localNextID, localNextBase := extractNextID(localNext)
	remoteNextID, remoteNextBase := extractNextID(remoteNext)
	webNextID, webNextBase := extractNextID(webNext)
	extNextID, extNextBase := extractNextID(extNext)
	if localNextID != "api-t1" || remoteNextID != "api-t1" || webNextID != "api-t1" || extNextID != "api-t1" {
		t.Fatalf("task/next id mismatch: local=%q remote=%q web=%q ext=%q", localNextID, remoteNextID, webNextID, extNextID)
	}
	if localNextBase == "" || remoteNextBase != localNextBase || webNextBase != localNextBase || extNextBase != localNextBase {
		t.Fatalf("task/next base mismatch: local=%q remote=%q web=%q ext=%q", localNextBase, remoteNextBase, webNextBase, extNextBase)
	}

	inlineQuery := `scope:demo #alpha "둘째 문단"`
	decodeSearch := func(raw []byte) core.EnrichedSearchResult {
		t.Helper()
		var res core.EnrichedSearchResult
		if err := json.Unmarshal(raw, &res); err != nil {
			t.Fatalf("search decode failed: %v\n%s", err, string(raw))
		}
		return res
	}

	code, localSearchOut, localSearchErr := runCLI(t, serverHome, "search", "--json", inlineQuery)
	if code != 0 {
		t.Fatalf("local cli search failed: %s", localSearchErr)
	}
	localSearch := decodeSearch([]byte(localSearchOut))

	code, remoteSearchOut, remoteSearchErr := runRemoteCLI(t, "search", "--json", inlineQuery)
	if code != 0 {
		t.Fatalf("remote cli search failed: %s", remoteSearchErr)
	}
	remoteSearch := decodeSearch([]byte(remoteSearchOut))

	st, _, webSearchRaw := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/search?q="+url.QueryEscape(inlineQuery), nil, nil)
	if st != http.StatusOK {
		t.Fatalf("web search failed: %d %s", st, string(webSearchRaw))
	}
	webSearch := decodeSearch(webSearchRaw)

	st, _, extSearchRaw := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/search?q="+url.QueryEscape(inlineQuery), extHeaders, nil)
	if st != http.StatusOK {
		t.Fatalf("third-party search failed: %d %s", st, string(extSearchRaw))
	}
	extSearch := decodeSearch(extSearchRaw)

	if localSearch.Total != 1 || len(localSearch.Items) != 1 {
		t.Fatalf("expected 1 search hit, got total=%d items=%d", localSearch.Total, len(localSearch.Items))
	}
	for name, other := range map[string]core.EnrichedSearchResult{
		"remote":      remoteSearch,
		"web":         webSearch,
		"third-party": extSearch,
	} {
		if !reflect.DeepEqual(hitKeys(localSearch.Items), hitKeys(other.Items)) || localSearch.Total != other.Total || !reflect.DeepEqual(localSearch.Parsed, other.Parsed) {
			t.Fatalf("search mismatch between local and %s:\nlocal=%+v\nother=%+v", name, localSearch, other)
		}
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

	st, uploadResp, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/skills/upload", extHeaders, core.SkillUploadRequest{
		Name: "http-skill",
		Files: map[string][]byte{
			"SKILL.md": []byte("---\nname: http-skill\ndescription: HTTP 업로드 스킬\n---\n# HTTP Skill\n"),
		},
	})
	if st != http.StatusOK || uploadResp["id"] != "own/http-skill" {
		t.Fatalf("third-party skills/upload failed: %d %+v", st, uploadResp)
	}

	st, toggleResp, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/devices/skills/toggle", webPostHeaders, map[string]any{
		"device_id": offlineDeviceID,
		"patterns":  []string{"own/cli-skill"},
		"on":        true,
	})
	if st != http.StatusOK {
		t.Fatalf("web offline device skill toggle failed: %d %+v", st, toggleResp)
	}

	st, copyResp, _ := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/devices/skills/copy", extHeaders, map[string]any{
		"from_device_id": offlineDeviceID,
		"to_device_id":   remoteDeviceID,
	})
	if st != http.StatusOK {
		t.Fatalf("third-party device skill copy failed: %d %+v", st, copyResp)
	}

	if code, _, stderr := runRemoteCLI(t, "skill", "sync"); code != 0 {
		t.Fatalf("remote cli skill sync failed: %s", stderr)
	}
	deployedSkill, err := os.ReadFile(filepath.Join(agentsDir, "cli-skill", "SKILL.md"))
	if err != nil || !strings.Contains(string(deployedSkill), "# CLI Skill") {
		t.Fatalf("expected synced cli-skill in agentsDir, err=%v content=%q", err, string(deployedSkill))
	}

	st, _, bundleRaw := doHTTPJSON(t, rawClient, http.MethodPost, ts.URL+"/api/skills/bundle", extHeaders, map[string]any{
		"ids": []string{"own/http-skill"},
	})
	if st != http.StatusOK {
		t.Fatalf("third-party skills/bundle failed: %d %s", st, string(bundleRaw))
	}
	var bundle api.SkillBundleResult
	if err := json.Unmarshal(bundleRaw, &bundle); err != nil {
		t.Fatalf("bundle decode failed: %v", err)
	}
	if len(bundle.Items) != 1 || bundle.Items[0].ID != "own/http-skill" || !strings.Contains(string(bundle.Items[0].Files["SKILL.md"]), "# HTTP Skill") {
		t.Fatalf("unexpected skill bundle: %+v", bundle)
	}

	if code, _, stderr := runCLI(t, serverHome, "pair", "revoke", extDeviceID); code != 0 {
		t.Fatalf("pair revoke third-party failed: %s", stderr)
	}
	if code, _, stderr := runCLI(t, serverHome, "pair", "revoke", webDeviceID); code != 0 {
		t.Fatalf("pair revoke web failed: %s", stderr)
	}

	if st, _, _ := doHTTPJSON(t, rawClient, http.MethodGet, ts.URL+"/api/info", extHeaders, nil); st != http.StatusUnauthorized {
		t.Fatalf("revoked third-party Bearer expected 401, got %d", st)
	}
	if st, _, _ := doHTTPJSON(t, webClient, http.MethodGet, ts.URL+"/api/info", nil, nil); st != http.StatusUnauthorized {
		t.Fatalf("revoked web session cookie GET expected 401, got %d", st)
	}
	if st, _, _ := doHTTPJSON(t, webClient, http.MethodPost, ts.URL+"/api/doc/create", webPostHeaders, map[string]any{
		"space": "demo",
		"path":  "after-revoke.md",
		"title": "Blocked",
	}); st != http.StatusUnauthorized {
		t.Fatalf("revoked web session cookie POST expected 401, got %d", st)
	}
}
