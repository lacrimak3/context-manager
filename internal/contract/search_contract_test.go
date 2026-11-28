package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/mcp"
	"ctm/internal/web"
)

func seedContractHome(t *testing.T) core.Home {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "")
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.WriteConcept("demo", "staging.md", core.ConceptInput{
		Type:        core.Some("runbook"),
		Title:       core.Some("Staging DB 초기화"),
		Description: core.Some("매일 03:00에 초기화된다"),
		Tags:        core.Some([]string{"ops", "db"}),
		Body:        core.Some("03:00 전후 통합 테스트는 초기화 때문에 실패할 수 있다."),
		By:          "human:reviewer",
		Verify:      true,
	})
	must(err)
	_, err = h.WriteConcept("demo", "legacy.md", core.ConceptInput{
		Type:        core.Some("concept"),
		Title:       core.Some("구버전 초기화"),
		Description: core.Some("폐기된 문서"),
		Tags:        core.Some([]string{"ops"}),
		Status:      core.Some("deprecated"),
		Body:        core.Some("옛날 초기화 가이드"),
	})
	must(err)
	_, err = h.WriteConcept("", "rules.md", core.ConceptInput{
		Type:        core.Some("policy"),
		Title:       core.Some("공용 배포 규칙"),
		Description: core.Some("main 배포 규칙"),
		Tags:        core.Some([]string{"ops"}),
		Body:        core.Some("모든 저장소는 main에서 배포한다."),
	})
	must(err)
	_, err = h.WriteConcept("other", "arch.md", core.ConceptInput{
		Type:        core.Some("decision"),
		Title:       core.Some("다른 워크스페이스 결정"),
		Description: core.Some("other 아키텍처"),
		Tags:        core.Some([]string{"arch"}),
		Body:        core.Some("초기화 정책은 다름"),
	})
	must(err)
	_, err = h.SpecAdd("demo", "init-spec", "초기화 개선 스펙", core.SpecInput{Description: core.Some("초기화 스펙 설명")})
	must(err)
	t1, err := h.TaskAdd("demo", "초기화 선행 작업", core.TaskInput{})
	must(err)
	_, err = h.TaskAdd("demo", "초기화 후속 작업", core.TaskInput{DependsOn: core.Some([]string{t1.ID})})
	must(err)
	for i := 0; i < 23; i++ {
		_, err = h.WriteConcept("bulk", fmt.Sprintf("b-%02d.md", i), core.ConceptInput{
			Type:  core.Some("concept"),
			Title: core.Some(fmt.Sprintf("대량문서 %02d", i)),
			Body:  core.Some("bulktoken 본문"),
		})
		must(err)
	}
	return h
}

func runCLISearch(t *testing.T, args ...string) (int, core.SearchResult, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	full := append([]string{"search", "--json"}, args...)
	code := cli.Run(context.Background(), full, &out, &stderr)
	if code != 0 {
		return code, core.SearchResult{}, stderr.String()
	}
	var res core.SearchResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("cli json decode: %v\n%s", err, out.String())
	}
	return code, res, ""
}

func runMCPSearch(t *testing.T, h core.Home, arguments map[string]any) (bool, core.SearchResult, string) {
	t.Helper()
	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      "search",
			"arguments": arguments,
		},
	})
	var out bytes.Buffer
	if err := mcp.Serve(context.Background(), h, strings.NewReader(string(reqBytes)+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	var resp struct {
		Result struct {
			IsError bool `json:"isError"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out.Bytes(), &resp); err != nil {
		t.Fatalf("mcp decode: %v\n%s", err, out.String())
	}
	text := ""
	if len(resp.Result.Content) > 0 {
		text = resp.Result.Content[0].Text
	}
	if resp.Result.IsError {
		return false, core.SearchResult{}, text
	}
	var res core.SearchResult
	if err := json.Unmarshal([]byte(text), &res); err != nil {
		t.Fatalf("mcp search result decode: %v\n%s", err, text)
	}
	return true, res, ""
}

func runWebSearch(t *testing.T, h core.Home, params url.Values) (int, core.SearchResult, string) {
	t.Helper()
	srv := &web.Web{Home: h}
	req := httptest.NewRequest(http.MethodGet, "/api/search?"+params.Encode(), nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, core.SearchResult{}, rec.Body.String()
	}
	var res core.SearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("web json decode: %v\n%s", err, rec.Body.String())
	}
	return rec.Code, res, ""
}

func hitKeys(items []core.Hit) []string {
	out := make([]string, len(items))
	for i, hit := range items {
		out[i] = hit.Path + "|" + hit.Layer + "|" + hit.Status
	}
	return out
}

func TestSearchContractEquivalence(t *testing.T) {
	h := seedContractHome(t)
	_ = os.Getenv("CTM_HOME")

	cases := []struct {
		name      string
		cliArgs   []string
		mcpArgs   map[string]any
		webParams url.Values
		wantCount int
		wantTotal int
	}{
		{
			name:      "default knowledge-only search",
			cliArgs:   []string{"초기화"},
			mcpArgs:   map[string]any{"query": "초기화"},
			webParams: url.Values{"q": {"초기화"}},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "default limit 20 with total truncation",
			cliArgs:   []string{"bulktoken"},
			mcpArgs:   map[string]any{"query": "bulktoken"},
			webParams: url.Values{"q": {"bulktoken"}},
			wantCount: 20,
			wantTotal: 23,
		},
		{
			name:      "inline filters with type:task and status:blocked",
			cliArgs:   []string{"type:task status:blocked"},
			mcpArgs:   map[string]any{"query": "type:task status:blocked"},
			webParams: url.Values{"q": {"type:task status:blocked"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "inline merge with explicit options and quoted time",
			cliArgs:   []string{"--scope", "other", "--type", "runbook", "--tag", "ops", "--include-tasks", `scope:demo #db include:specs "03:00"`},
			mcpArgs:   map[string]any{"scope": "other", "type": "runbook", "tag": "ops", "include_tasks": true, "query": `scope:demo #db include:specs "03:00"`},
			webParams: url.Values{"scope": {"other"}, "type": {"runbook"}, "tag": {"ops"}, "tasks": {"1"}, "q": {`scope:demo #db include:specs "03:00"`}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "filter-only scope search without keyword",
			cliArgs:   []string{"--scope", "demo"},
			mcpArgs:   map[string]any{"scope": "demo"},
			webParams: url.Values{"scope": {"demo"}},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "comma-separated type and tag filters",
			cliArgs:   []string{"--type", "runbook,policy", "--tag", "ops,db"},
			mcpArgs:   map[string]any{"type": "runbook,policy", "tag": "ops,db"},
			webParams: url.Values{"type": {"runbook,policy"}, "tag": {"ops,db"}},
			wantCount: 2,
			wantTotal: 2,
		},
		{
			name:      "include deprecated inline",
			cliArgs:   []string{"include:deprecated #ops"},
			mcpArgs:   map[string]any{"query": "include:deprecated #ops"},
			webParams: url.Values{"q": {"include:deprecated #ops"}},
			wantCount: 3,
			wantTotal: 3,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cliCode, cliRes, cliErr := runCLISearch(t, tc.cliArgs...)
			if cliCode != 0 {
				t.Fatalf("cli failed: %s", cliErr)
			}
			mcpOK, mcpRes, mcpErr := runMCPSearch(t, h, tc.mcpArgs)
			if !mcpOK {
				t.Fatalf("mcp failed: %s", mcpErr)
			}
			webCode, webRes, webErr := runWebSearch(t, h, tc.webParams)
			if webCode != http.StatusOK {
				t.Fatalf("web failed (%d): %s", webCode, webErr)
			}
			if len(cliRes.Items) != tc.wantCount || cliRes.Total != tc.wantTotal {
				t.Fatalf("cli count=%d total=%d, want count=%d total=%d", len(cliRes.Items), cliRes.Total, tc.wantCount, tc.wantTotal)
			}
			if !reflect.DeepEqual(hitKeys(cliRes.Items), hitKeys(mcpRes.Items)) || cliRes.Total != mcpRes.Total || !reflect.DeepEqual(cliRes.Parsed, mcpRes.Parsed) {
				t.Fatalf("cli != mcp:\ncli=%+v\nmcp=%+v", cliRes, mcpRes)
			}
			if !reflect.DeepEqual(hitKeys(cliRes.Items), hitKeys(webRes.Items)) || cliRes.Total != webRes.Total || !reflect.DeepEqual(cliRes.Parsed, webRes.Parsed) {
				t.Fatalf("cli != web:\ncli=%+v\nweb=%+v", cliRes, webRes)
			}
		})
	}

	t.Run("empty query and empty filters error on all interfaces", func(t *testing.T) {
		cliCode, _, _ := runCLISearch(t, "   ")
		if cliCode == 0 {
			t.Fatal("cli should fail on empty query and empty filters")
		}
		mcpOK, _, _ := runMCPSearch(t, h, map[string]any{"query": "   "})
		if mcpOK {
			t.Fatal("mcp should fail on empty query and empty filters")
		}
		webCode, _, _ := runWebSearch(t, h, url.Values{"q": {"   "}})
		if webCode == http.StatusOK {
			t.Fatal("web should fail on empty query and empty filters")
		}
	})
}
