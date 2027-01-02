package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"reflect"
	"testing"

	"ctm/internal/api"
	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/plugins/defaults"
	"ctm/internal/web"
)

func seedContractHome(t *testing.T) core.Home {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "")
	t.Setenv("CTM_CLIENT_CONFIG", filepath.Join(root, "client.json"))
	t.Setenv("CTM_SERVER", "")
	t.Setenv("CTM_TOKEN", "")
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}.WithPlugins(defaults.Registry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := h.WriteDoc("demo", "staging.md", core.DocInput{
		Type:        core.Some("runbook"),
		Title:       core.Some("Staging DB 초기화"),
		Description: core.Some("매일 03:00에 초기화된다"),
		Tags:        core.Some([]string{"ops", "db"}),
		Status:      core.Some("active"),
		Body:        core.Some("03:00 전후 통합 테스트는 초기화 때문에 실패할 수 있다."),
		By:          "human:reviewer",
		Verify:      true,
	})
	must(err)
	_, err = h.WriteDoc("demo", "legacy.md", core.DocInput{
		Type:        core.Some("concept"),
		Title:       core.Some("구버전 초기화"),
		Description: core.Some("폐기된 문서"),
		Tags:        core.Some([]string{"ops"}),
		Status:      core.Some("deprecated"),
		Body:        core.Some("옛날 초기화 가이드"),
		Force:       true,
		By:          "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("", "rules.md", core.DocInput{
		Type:        core.Some("policy"),
		Title:       core.Some("공용 배포 규칙"),
		Description: core.Some("main 배포 규칙"),
		Tags:        core.Some([]string{"ops"}),
		Status:      core.Some("active"),
		Body:        core.Some("모든 저장소는 main에서 배포한다."),
		By:          "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("other", "arch.md", core.DocInput{
		Type:        core.Some("decision"),
		Title:       core.Some("다른 워크스페이스 결정"),
		Description: core.Some("other 아키텍처"),
		Tags:        core.Some([]string{"arch"}),
		Status:      core.Some("active"),
		Body:        core.Some("초기화 정책은 다름"),
		By:          "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("demo", "specs/init-spec/spec.md", core.DocInput{
		Type:        core.Some("spec"),
		Title:       core.Some("초기화 개선 스펙"),
		Description: core.Some("초기화 스펙 설명"),
		Status:      core.Some("draft"),
		Meta:        map[string]any{"x-id": "init-spec"},
		Force:       true,
		By:          "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("demo", "tasks/t1.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("초기화 선행 작업"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "t1", "x-spec": "init-spec", "x-priority": "high"},
		Force:  true,
		By:     "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("demo", "tasks/t2.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("초기화 후속 작업"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "t2", "x-spec": "init-spec", "x-depends-on": []string{"t1"}},
		Force:  true,
		By:     "agent:test",
	})
	must(err)
	_, err = h.WriteDoc("demo", "tasks/t-done.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("초기화 완료 작업"),
		Status: core.Some("done"),
		Meta:   map[string]any{"x-id": "t-done", "x-spec": "init-spec"},
		Body:   core.Some("# 초기화 완료 작업\n\n## 완료 조건\n- [x] 완료됨\n"),
		Force:  true,
		By:     "agent:test",
	})
	must(err)
	for i := 0; i < 23; i++ {
		_, err = h.WriteDoc("bulk", fmt.Sprintf("b-%02d.md", i), core.DocInput{
			Type:   core.Some("concept"),
			Title:  core.Some(fmt.Sprintf("대량문서 %02d", i)),
			Status: core.Some("active"),
			Body:   core.Some("bulktoken 본문"),
			Force:  true,
			By:     "agent:test",
		})
		must(err)
	}
	return h
}

func runCLISearch(t *testing.T, args ...string) (int, core.EnrichedSearchResult, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	full := append([]string{"search", "--json"}, args...)
	code := cli.Run(context.Background(), full, &out, &stderr, testCLIConfig(t))
	if code != 0 {
		return code, core.EnrichedSearchResult{}, stderr.String()
	}
	var res core.EnrichedSearchResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("cli json decode: %v\n%s", err, out.String())
	}
	return code, res, ""
}

func runWebSearch(t *testing.T, h core.Home, params url.Values) (int, core.EnrichedSearchResult, string) {
	t.Helper()
	apiSrv := api.NewServer(api.ServerOptions{Home: h, AllowLocalUnauth: true})
	defer apiSrv.Close()
	srv, err := web.NewHandler("", apiSrv)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/search?"+params.Encode(), nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return rec.Code, core.EnrichedSearchResult{}, rec.Body.String()
	}
	var res core.EnrichedSearchResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("web json decode: %v\n%s", err, rec.Body.String())
	}
	return rec.Code, res, ""
}

func hitKeys(items []core.EnrichedHit) []string {
	out := make([]string, len(items))
	for i, hit := range items {
		out[i] = hit.Path + "|" + hit.Type + "|" + hit.Status
	}
	return out
}

func TestSearchContractEquivalence(t *testing.T) {
	h := seedContractHome(t)

	cases := []struct {
		name      string
		cliArgs   []string
		webParams url.Values
		wantCount int
		wantTotal int
	}{
		{
			name:      "unified search returns concepts, specs, and tasks",
			cliArgs:   []string{"초기화"},
			webParams: url.Values{"q": {"초기화"}},
			wantCount: 5,
			wantTotal: 5,
		},
		{
			name:      "default limit 20 with total truncation",
			cliArgs:   []string{"bulktoken"},
			webParams: url.Values{"q": {"bulktoken"}},
			wantCount: 20,
			wantTotal: 23,
		},
		{
			name:      "inline meta filter with type",
			cliArgs:   []string{"type:task [x-spec:init-spec] [x-priority:high]"},
			webParams: url.Values{"q": {"type:task [x-spec:init-spec] [x-priority:high]"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "inline meta exists filter",
			cliArgs:   []string{"[x-priority]"},
			webParams: url.Values{"q": {"[x-priority]"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "inline meta empty filter",
			cliArgs:   []string{"[x-spec:]"},
			webParams: url.Values{"q": {"[x-spec:]"}},
			wantCount: 20,
			wantTotal: 27,
		},
		{
			name:      "explicit meta flag matches inline",
			cliArgs:   []string{"--type", "task", "--meta", "x-depends-on=t1"},
			webParams: url.Values{"type": {"task"}, "meta": {"x-depends-on=t1"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "inline merge with quoted time",
			cliArgs:   []string{"--scope", "other", "--type", "runbook", "--tag", "ops", `scope:demo #db "03:00"`},
			webParams: url.Values{"scope": {"other"}, "type": {"runbook"}, "tag": {"ops"}, "q": {`scope:demo #db "03:00"`}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "inline trust filter",
			cliArgs:   []string{"trust:human-reviewed"},
			webParams: url.Values{"q": {"trust:human-reviewed"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "include deprecated inline",
			cliArgs:   []string{"include:deprecated #ops"},
			webParams: url.Values{"q": {"include:deprecated #ops"}},
			wantCount: 3,
			wantTotal: 3,
		},
		{
			name:      "include done inline",
			cliArgs:   []string{"include:done 초기화"},
			webParams: url.Values{"q": {"include:done 초기화"}},
			wantCount: 6,
			wantTotal: 6,
		},
		{
			name:      "include done flag matches web param",
			cliArgs:   []string{"--include-done", "초기화"},
			webParams: url.Values{"q": {"초기화"}, "done": {"1"}},
			wantCount: 6,
			wantTotal: 6,
		},
		{
			name:      "explicit status done includes done",
			cliArgs:   []string{"--status", "done", "초기화"},
			webParams: url.Values{"q": {"초기화"}, "status": {"done"}},
			wantCount: 1,
			wantTotal: 1,
		},
		{
			name:      "include done and deprecated together",
			cliArgs:   []string{"include:done,deprecated 초기화"},
			webParams: url.Values{"q": {"include:done,deprecated 초기화"}},
			wantCount: 7,
			wantTotal: 7,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cliCode, cliRes, cliErr := runCLISearch(t, tc.cliArgs...)
			if cliCode != 0 {
				t.Fatalf("cli failed: %s", cliErr)
			}
			webCode, webRes, webErr := runWebSearch(t, h, tc.webParams)
			if webCode != http.StatusOK {
				t.Fatalf("web failed (%d): %s", webCode, webErr)
			}
			if len(cliRes.Items) != tc.wantCount || cliRes.Total != tc.wantTotal {
				t.Fatalf("cli count=%d total=%d, want count=%d total=%d", len(cliRes.Items), cliRes.Total, tc.wantCount, tc.wantTotal)
			}
			if !reflect.DeepEqual(hitKeys(cliRes.Items), hitKeys(webRes.Items)) || cliRes.Total != webRes.Total || !reflect.DeepEqual(cliRes.Parsed, webRes.Parsed) {
				t.Fatalf("cli != web:\ncli=%+v\nweb=%+v", cliRes, webRes)
			}
		})
	}

	t.Run("empty query and empty filters error on all interfaces", func(t *testing.T) {
		if code, _, _ := runCLISearch(t, "   "); code == 0 {
			t.Fatal("cli should fail on empty query and empty filters")
		}
		if code, _, _ := runWebSearch(t, h, url.Values{"q": {"   "}}); code == http.StatusOK {
			t.Fatal("web should fail on empty query and empty filters")
		}
	})
}
