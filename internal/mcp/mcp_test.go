package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/core"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	h := core.Home{Dir: filepath.Join(root, "home")}
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestMCPServer(t *testing.T) {
	h := testHome(t)
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"auth.md","type":"decision","title":"인증 방식","description":"JWT 대신 세션 쿠키 사용","body":"세션 쿠키를 사용한다.","sources":["adr-01"]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"search","arguments":{"query":"쿠키","scope":"demo"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"verify","arguments":{"path":"knowledge/workspaces/demo/auth.md","by":"human"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"read","arguments":{"path":"auth.md","scope":"demo"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":8,"method":"resources/read","params":{"uri":"ctm:///knowledge/index.md"}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"spec_add","arguments":{"scope":"demo","id":"auth-v2","title":"인증 v2","requirements":["세션 미들웨어 동작"],"questions":["쿠키 만료 시간"]}}}`,
		`{"jsonrpc":"2.0","id":10,"method":"tools/call","params":{"name":"spec_resolve","arguments":{"scope":"demo","id":"auth-v2","qid":"Q1","answer":"7일"}}}`,
		`{"jsonrpc":"2.0","id":11,"method":"tools/call","params":{"name":"task_add","arguments":{"scope":"demo","title":"세션 미들웨어 추가","spec":"auth-v2","covers":["R1"],"done_when":["미들웨어 테스트 통과"],"next":"핸들러 작성"}}}`,
		`{"jsonrpc":"2.0","id":12,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"auth-ref.md","type":"concept","title":"인증 스펙 참조","description":"auth-v2 스펙 링크","body":"상세는 [인증 v2](../../../specs/demo/auth-v2/spec.md) 참고."}}}`,
		`{"jsonrpc":"2.0","id":13,"method":"tools/call","params":{"name":"read","arguments":{"path":"specs/demo/auth-v2/spec.md"}}}`,
	}
	var out bytes.Buffer
	if err := Serve(context.Background(), h, strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 13 {
		t.Fatalf("got %d responses, want 13", len(lines))
	}
	if !strings.Contains(lines[0], `"protocolVersion"`) {
		t.Fatalf("initialize: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"search"`) || !strings.Contains(lines[1], `"spec_add"`) || !strings.Contains(lines[1], `"task_check"`) {
		t.Fatalf("tools/list: %s", lines[1])
	}
	if !strings.Contains(lines[3], `knowledge/workspaces/demo/auth.md`) || !strings.Contains(lines[3], `\"total\": 1`) || !strings.Contains(lines[3], `\"parsed\"`) {
		t.Fatalf("search: %s", lines[3])
	}
	if !strings.Contains(lines[5], `human-reviewed`) {
		t.Fatalf("read after verify: %s", lines[5])
	}
	if !strings.Contains(lines[6], `ctm:///knowledge/index.md`) {
		t.Fatalf("resources/list: %s", lines[6])
	}
	if !strings.Contains(lines[7], `okf_version`) {
		t.Fatalf("resources/read index.md: %s", lines[7])
	}
	if !strings.Contains(lines[8], `auth-v2`) {
		t.Fatalf("spec_add: %s", lines[8])
	}
	if !strings.Contains(lines[10], `세션 미들웨어 추가`) {
		t.Fatalf("task_add: %s", lines[10])
	}
	if !strings.Contains(lines[12], `knowledge/workspaces/demo/auth-ref.md`) {
		t.Fatalf("mcp read on spec should include backlinks: %s", lines[12])
	}
}

func TestMCPStructuredEditVerifyAndCheckText(t *testing.T) {
	h := testHome(t)
	firstBatch := []string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"res.md","type":"concept","title":"리소스 문서","resource":"https://example.com/r","description":"요약","body":"본문","by":"human:reviewer","verify":true}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"write","arguments":{"scope":"demo","path":"res.md","description":"","resource":""}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"spec_add","arguments":{"scope":"demo","id":"sp1","title":"검증 스펙","by":"human:reviewer","verify":true}}}`,
	}
	var out1 bytes.Buffer
	if err := Serve(context.Background(), h, strings.NewReader(strings.Join(firstBatch, "\n")+"\n"), &out1); err != nil {
		t.Fatal(err)
	}
	lines1 := strings.Split(strings.TrimSpace(out1.String()), "\n")
	if len(lines1) != len(firstBatch) {
		t.Fatalf("got %d responses, want %d", len(lines1), len(firstBatch))
	}
	if !strings.Contains(lines1[0], `human-reviewed`) || !strings.Contains(lines1[0], `https://example.com/r`) {
		t.Fatalf("write with resource+verify: %s", lines1[0])
	}
	if strings.Contains(lines1[1], `https://example.com/r`) || strings.Contains(lines1[1], `"description"`) {
		t.Fatalf("write clearing fields: %s", lines1[1])
	}
	if !strings.Contains(lines1[2], `human-reviewed`) {
		t.Fatalf("spec_add with verify: %s", lines1[2])
	}

	time.Sleep(1100 * time.Millisecond)

	secondBatch := []string{
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"spec_update","arguments":{"scope":"demo","id":"sp1","description":"바뀐 설명"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"spec_update","arguments":{"scope":"demo","id":"sp1","by":"human:reviewer","verify":true}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"task_add","arguments":{"scope":"demo","id":"tk1","title":"체크 작업","done_when":["첫 조건","둘째 조건"]}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"task_check","arguments":{"scope":"demo","id":"tk1","indices":[1,2],"texts":["첫 조건"]}}}`,
		`{"jsonrpc":"2.0","id":8,"method":"tools/call","params":{"name":"task_check","arguments":{"scope":"demo","id":"tk1","indices":[1],"texts":["다른 조건"]}}}`,
		`{"jsonrpc":"2.0","id":9,"method":"tools/call","params":{"name":"task_check","arguments":{"scope":"demo","id":"tk1","indices":[1,2],"texts":["첫 조건","둘째 조건"]}}}`,
	}
	var out2 bytes.Buffer
	if err := Serve(context.Background(), h, strings.NewReader(strings.Join(secondBatch, "\n")+"\n"), &out2); err != nil {
		t.Fatal(err)
	}
	lines2 := strings.Split(strings.TrimSpace(out2.String()), "\n")
	if len(lines2) != len(secondBatch) {
		t.Fatalf("got %d responses, want %d", len(lines2), len(secondBatch))
	}
	if !strings.Contains(lines2[0], `\"demoted\": true`) {
		t.Fatalf("spec_update demote: %s", lines2[0])
	}
	if !strings.Contains(lines2[1], `human-reviewed`) || strings.Contains(lines2[1], `\"demoted\": true`) {
		t.Fatalf("spec_update verify-only: %s", lines2[1])
	}
	if !strings.Contains(lines2[3], `"isError":true`) || !strings.Contains(lines2[3], `texts`) {
		t.Fatalf("task_check mismatched texts length: %s", lines2[3])
	}
	if !strings.Contains(lines2[4], `"isError":true`) || !strings.Contains(lines2[4], `완료 조건`) {
		t.Fatalf("task_check text mismatch conflict: %s", lines2[4])
	}
	if strings.Contains(lines2[5], `"isError":true`) || !strings.Contains(lines2[5], `\"check_done\": 2`) {
		t.Fatalf("task_check matching texts: %s", lines2[5])
	}
}

func TestMCPAuthoringGuides(t *testing.T) {
	h := testHome(t)
	requests := []string{
		`{"jsonrpc":"2.0","id":1,"method":"resources/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"resources/read","params":{"uri":"ctm:///guides/spec.md"}}`,
		`{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ctm:///guides/task.md"}}`,
		`{"jsonrpc":"2.0","id":4,"method":"resources/read","params":{"uri":"ctm:///guides/unknown.md"}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/list"}`,
	}
	var out bytes.Buffer
	if err := Serve(context.Background(), h, strings.NewReader(strings.Join(requests, "\n")+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != len(requests) {
		t.Fatalf("got %d responses, want %d", len(lines), len(requests))
	}
	if !strings.Contains(lines[0], `ctm:///guides/spec.md`) || !strings.Contains(lines[0], `ctm:///guides/task.md`) {
		t.Fatalf("resources/list missing guides: %s", lines[0])
	}

	var specRead, taskRead struct {
		Result struct {
			Contents []struct {
				URI      string `json:"uri"`
				MimeType string `json:"mimeType"`
				Text     string `json:"text"`
			} `json:"contents"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &specRead); err != nil {
		t.Fatal(err)
	}
	if len(specRead.Result.Contents) != 1 || specRead.Result.Contents[0].MimeType != "text/markdown" || specRead.Result.Contents[0].Text != core.Guide("spec-guide", "") {
		t.Fatalf("spec guide read mismatch: %+v", specRead.Result.Contents)
	}
	if err := json.Unmarshal([]byte(lines[2]), &taskRead); err != nil {
		t.Fatal(err)
	}
	if len(taskRead.Result.Contents) != 1 || taskRead.Result.Contents[0].MimeType != "text/markdown" || taskRead.Result.Contents[0].Text != core.Guide("task-guide", "") {
		t.Fatalf("task guide read mismatch: %+v", taskRead.Result.Contents)
	}
	if !strings.Contains(lines[3], `"code":-32002`) {
		t.Fatalf("unknown guide should return -32002: %s", lines[3])
	}

	var toolsResp struct {
		Result struct {
			Tools []mcpTool `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(lines[4]), &toolsResp); err != nil {
		t.Fatal(err)
	}
	byName := map[string]mcpTool{}
	for _, tool := range toolsResp.Result.Tools {
		byName[tool.Name] = tool
	}
	for _, name := range []string{"spec_add", "spec_update"} {
		tool := byName[name]
		if !strings.Contains(tool.Description, "ctm:///guides/spec.md") {
			t.Fatalf("%s description missing spec guide URI: %s", name, tool.Description)
		}
		props := tool.InputSchema["properties"].(map[string]any)
		for _, field := range []string{"requirements", "decisions", "verification"} {
			desc := props[field].(map[string]any)["description"].(string)
			if !strings.Contains(desc, "ctm:///guides/spec.md") {
				t.Fatalf("%s.%s missing spec guide URI: %s", name, field, desc)
			}
		}
	}
	for _, name := range []string{"task_add", "task_update"} {
		tool := byName[name]
		if !strings.Contains(tool.Description, "ctm:///guides/task.md") {
			t.Fatalf("%s description missing task guide URI: %s", name, tool.Description)
		}
		props := tool.InputSchema["properties"].(map[string]any)
		for _, field := range []string{"goal", "done_when", "next"} {
			desc := props[field].(map[string]any)["description"].(string)
			if !strings.Contains(desc, "ctm:///guides/task.md") {
				t.Fatalf("%s.%s missing task guide URI: %s", name, field, desc)
			}
		}
	}
}
