package contract

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"ctm/internal/cli"
	"ctm/internal/core"
	"ctm/internal/mcp"
	"ctm/internal/web"
)

type editFixture struct {
	home     core.Home
	docPath  string
	specID   string
	specPath string
	taskID   string
	taskPath string
}

func seedEditHome(t *testing.T) editFixture {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	doc, err := h.WriteConcept("demo", "guide.md", core.ConceptInput{
		Type:        core.Some("concept"),
		Title:       core.Some("초기 제목"),
		Description: core.Some("초기 설명"),
		Body:        core.Some("첫 문단\n\n둘째 문단\n\n셋째 문단"),
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := h.SpecAdd("demo", "sync-spec", "동기화 스펙", core.SpecInput{
		Description:  core.Some("초기 스펙 설명"),
		Intent:       core.Some("초기 의도"),
		Verification: core.Some("초기 검증"),
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := h.TaskAdd("demo", "동기화 작업", core.TaskInput{
		Spec:     core.Some(spec.ID),
		Goal:     core.Some("초기 목표"),
		Current:  core.Some("초기 현재"),
		Next:     core.Some("초기 다음"),
		DoneWhen: core.Some([]string{"조건 하나", "조건 둘"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	return editFixture{home: h, docPath: doc.Path, specID: spec.ID, specPath: spec.Path, taskID: task.ID, taskPath: task.Path}
}

func runCLI(t *testing.T, homeDir string, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), append([]string{"--home", homeDir}, args...), &out, &stderr)
	return code, out.String(), stderr.String()
}

func runCLIJSON(t *testing.T, homeDir string, args ...string) map[string]any {
	t.Helper()
	code, out, stderr := runCLI(t, homeDir, args...)
	if code != 0 {
		t.Fatalf("cli %v failed: %s", args, stderr)
	}
	res := map[string]any{}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("cli %v json decode: %v\n%s", args, err, out)
	}
	return res
}

func runMCPTool(t *testing.T, h core.Home, name string, arguments map[string]any) (bool, map[string]any, string) {
	t.Helper()
	reqBytes, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params":  map[string]any{"name": name, "arguments": arguments},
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
		return false, nil, text
	}
	payload := map[string]any{}
	_ = json.Unmarshal([]byte(text), &payload)
	return true, payload, text
}

func runWebReq(t *testing.T, h core.Home, method, target string, payload any) (int, map[string]any) {
	t.Helper()
	srv := &web.Web{Home: h}
	var raw []byte
	if payload != nil {
		raw, _ = json.Marshal(payload)
	}
	req := httptest.NewRequest(method, target, bytes.NewReader(raw))
	if method == http.MethodPost {
		req.Header.Set("X-CTM", "1")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func dirSnapshot(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			snap[rel+"/"] = "dir"
			return nil
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		snap[rel] = string(raw)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestReadBaseAndReadOnlyAcrossInterfaces(t *testing.T) {
	f := seedEditHome(t)
	before := dirSnapshot(t, f.home.Dir)

	doc, err := f.home.Read(f.docPath, "")
	if err != nil {
		t.Fatal(err)
	}
	wantBase := doc.Base
	if len(wantBase) != 40 {
		t.Fatalf("expected 40-char HEAD base, got %q", wantBase)
	}

	for _, cmd := range [][]string{
		{"read", f.docPath},
		{"spec", "show", f.specID},
		{"task", "show", f.taskID},
		{"task", "next"},
	} {
		code, out, stderr := runCLI(t, f.home.Dir, cmd...)
		if code != 0 || !strings.Contains(out, "base: "+wantBase) {
			t.Fatalf("cli %v text: code=%d out=%s stderr=%s", cmd, code, out, stderr)
		}
		jsonRes := runCLIJSON(t, f.home.Dir, append(cmd, "--json")...)
		if jsonRes["base"] != wantBase {
			t.Fatalf("cli %v json base=%v want %s", cmd, jsonRes["base"], wantBase)
		}
	}

	for _, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"read", map[string]any{"path": f.docPath}},
		{"spec_show", map[string]any{"scope": "demo", "id": f.specID}},
		{"task_show", map[string]any{"scope": "demo", "id": f.taskID}},
		{"task_next", map[string]any{"scope": "demo"}},
	} {
		ok, res, errText := runMCPTool(t, f.home, tc.tool, tc.args)
		if !ok || res["base"] != wantBase {
			t.Fatalf("mcp %s: ok=%v base=%v want=%s err=%s", tc.tool, ok, res["base"], wantBase, errText)
		}
	}

	for _, p := range []string{f.docPath, f.specPath, f.taskPath} {
		st, res := runWebReq(t, f.home, http.MethodGet, "/api/doc?path="+p, nil)
		if st != http.StatusOK || res["base"] != wantBase {
			t.Fatalf("web GET /api/doc %s: status=%d base=%v want=%s", p, st, res["base"], wantBase)
		}
	}

	after := dirSnapshot(t, f.home.Dir)
	if len(before) != len(after) {
		t.Fatalf("read commands wrote files: before=%d after=%d", len(before), len(after))
	}
	for k, v := range before {
		if after[k] != v {
			t.Fatalf("read commands modified %s", k)
		}
	}
}

type editAdapter struct {
	name string
	t    *testing.T
	f    editFixture
}

func (a editAdapter) readBase(kind string) string {
	switch a.name {
	case "cli":
		switch kind {
		case "concept":
			return runCLIJSON(a.t, a.f.home.Dir, "read", "--json", a.f.docPath)["base"].(string)
		case "spec":
			return runCLIJSON(a.t, a.f.home.Dir, "spec", "show", "--json", a.f.specID)["base"].(string)
		default:
			return runCLIJSON(a.t, a.f.home.Dir, "task", "show", "--json", a.f.taskID)["base"].(string)
		}
	case "mcp":
		var tool string
		var args map[string]any
		switch kind {
		case "concept":
			tool, args = "read", map[string]any{"path": a.f.docPath}
		case "spec":
			tool, args = "spec_show", map[string]any{"scope": "demo", "id": a.f.specID}
		default:
			tool, args = "task_show", map[string]any{"scope": "demo", "id": a.f.taskID}
		}
		ok, res, errText := runMCPTool(a.t, a.f.home, tool, args)
		if !ok {
			a.t.Fatalf("mcp %s: %s", tool, errText)
		}
		return res["base"].(string)
	default:
		p := map[string]string{"concept": a.f.docPath, "spec": a.f.specPath, "task": a.f.taskPath}[kind]
		st, res := runWebReq(a.t, a.f.home, http.MethodGet, "/api/doc?path="+p, nil)
		if st != http.StatusOK {
			a.t.Fatalf("web read %s: %d %+v", p, st, res)
		}
		return res["base"].(string)
	}
}

func (a editAdapter) webPost(op string, payload map[string]any) (bool, string) {
	st, res := runWebReq(a.t, a.f.home, http.MethodPost, "/api/"+op, payload)
	if st == http.StatusOK {
		return true, ""
	}
	if st != http.StatusConflict {
		a.t.Fatalf("web %s expected 409, got %d %+v", op, st, res)
	}
	msg, _ := res["error"].(string)
	return false, msg
}

func (a editAdapter) updateConcept(base, title, body string, verify bool) (bool, string) {
	switch a.name {
	case "cli":
		args := []string{"write", "--scope", "demo", "guide.md", "--base", base}
		if title != "" {
			args = append(args, "--title", title)
		}
		if body != "" {
			args = append(args, "--body", body)
		}
		if verify {
			args = append(args, "--by", "human", "--verify")
		}
		code, _, stderr := runCLI(a.t, a.f.home.Dir, args...)
		return code == 0, stderr
	case "mcp":
		args := map[string]any{"scope": "demo", "path": "guide.md", "base": base}
		if title != "" {
			args["title"] = title
		}
		if body != "" {
			args["body"] = body
		}
		if verify {
			args["by"] = "human"
			args["verify"] = true
		}
		ok, _, errText := runMCPTool(a.t, a.f.home, "write", args)
		return ok, errText
	default:
		payload := map[string]any{"path": a.f.docPath, "base": base}
		if title != "" {
			payload["title"] = title
		}
		if body != "" {
			payload["body"] = body
		}
		if verify {
			payload["verify"] = true
		}
		return a.webPost("concept-update", payload)
	}
}

func (a editAdapter) updateSpec(base, desc, title string) (bool, string) {
	switch a.name {
	case "cli":
		args := []string{"spec", "update", "--scope", "demo", a.f.specID, "--base", base}
		if desc != "" {
			args = append(args, "--description", desc)
		}
		if title != "" {
			args = append(args, "--title", title)
		}
		code, _, stderr := runCLI(a.t, a.f.home.Dir, args...)
		return code == 0, stderr
	case "mcp":
		args := map[string]any{"scope": "demo", "id": a.f.specID, "base": base}
		if desc != "" {
			args["description"] = desc
		}
		if title != "" {
			args["title"] = title
		}
		ok, _, errText := runMCPTool(a.t, a.f.home, "spec_update", args)
		return ok, errText
	default:
		payload := map[string]any{"path": a.f.specPath, "base": base}
		if desc != "" {
			payload["description"] = desc
		}
		if title != "" {
			payload["title"] = title
		}
		return a.webPost("spec-update", payload)
	}
}

func (a editAdapter) updateTask(base, current string, doneWhen []string) (bool, string) {
	switch a.name {
	case "cli":
		args := []string{"task", "update", "--scope", "demo", a.f.taskID, "--base", base}
		if current != "" {
			args = append(args, "--current", current)
		}
		for _, item := range doneWhen {
			args = append(args, "--done-when", item)
		}
		code, _, stderr := runCLI(a.t, a.f.home.Dir, args...)
		return code == 0, stderr
	case "mcp":
		args := map[string]any{"scope": "demo", "id": a.f.taskID, "base": base}
		if current != "" {
			args["current"] = current
		}
		if doneWhen != nil {
			args["done_when"] = doneWhen
		}
		ok, _, errText := runMCPTool(a.t, a.f.home, "task_update", args)
		return ok, errText
	default:
		payload := map[string]any{"path": a.f.taskPath, "base": base}
		if current != "" {
			payload["current"] = current
		}
		if doneWhen != nil {
			payload["done_when"] = doneWhen
		}
		return a.webPost("task-update", payload)
	}
}

func (a editAdapter) checkTask(idx int, text string) (bool, string) {
	switch a.name {
	case "cli":
		code, _, stderr := runCLI(a.t, a.f.home.Dir, "task", "check", "--scope", "demo", a.f.taskID, strconv.Itoa(idx), "--text", text)
		return code == 0, stderr
	case "mcp":
		ok, _, errText := runMCPTool(a.t, a.f.home, "task_check", map[string]any{
			"scope":   "demo",
			"id":      a.f.taskID,
			"indices": []int{idx},
			"texts":   []string{text},
		})
		return ok, errText
	default:
		return a.webPost("task-check", map[string]any{
			"path":  a.f.taskPath,
			"items": []map[string]any{{"index": idx, "text": text}},
		})
	}
}

func TestBaseMergeAndCheckConflictContractEquivalence(t *testing.T) {
	for _, iface := range []string{"cli", "mcp", "web"} {
		t.Run(iface, func(t *testing.T) {
			f := seedEditHome(t)
			a := editAdapter{name: iface, t: t, f: f}

			base1 := a.readBase("concept")
			if _, err := f.home.UpdateConcept(f.docPath, core.ConceptInput{
				Description: core.Some("세션B 설명"),
				Body:        core.Some("첫 문단(세션B)\n\n둘째 문단\n\n셋째 문단"),
			}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := a.updateConcept(base1, "세션A 제목", "첫 문단\n\n둘째 문단\n\n셋째 문단(세션A)", false); !ok {
				t.Fatalf("concept auto-merge failed: %s", msg)
			}
			merged, err := f.home.Read(f.docPath, "")
			if err != nil {
				t.Fatal(err)
			}
			if merged.Title != "세션A 제목" || merged.Description != "세션B 설명" || !strings.Contains(merged.Body, "첫 문단(세션B)") || !strings.Contains(merged.Body, "셋째 문단(세션A)") {
				t.Fatalf("unexpected merged doc: %+v", merged)
			}

			base2 := a.readBase("concept")
			if _, err := f.home.UpdateConcept(f.docPath, core.ConceptInput{Title: core.Some("충돌 제목 B")}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := a.updateConcept(base2, "충돌 제목 A", "", false); ok || !strings.Contains(msg, "제목") {
				t.Fatalf("concept conflict expected, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateConcept(base2, "충돌 제목 A", "", false); ok || !strings.Contains(msg, "제목") {
				t.Fatalf("concept stale re-save should stay blocked, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateConcept(a.readBase("concept"), "충돌 제목 A", "", false); !ok {
				t.Fatalf("concept save after re-read failed: %s", msg)
			}

			base3 := a.readBase("concept")
			if _, err := f.home.UpdateConcept(f.docPath, core.ConceptInput{Description: core.Some("미확인 변경")}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := a.updateConcept(base3, "확인 시도", "", true); ok || !strings.Contains(msg, "확인") {
				t.Fatalf("concept verify conflict expected, ok=%v msg=%q", ok, msg)
			}

			specBase := a.readBase("spec")
			if _, err := f.home.SpecUpdate("demo", f.specID, core.SpecInput{Title: core.Some("스펙 제목 B")}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := a.updateSpec(specBase, "스펙 설명 A", ""); !ok {
				t.Fatalf("spec auto-merge failed: %s", msg)
			}
			if ok, msg := a.updateSpec(specBase, "", "스펙 제목 A"); ok || !strings.Contains(msg, "제목") {
				t.Fatalf("spec conflict expected, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateSpec(specBase, "", "스펙 제목 A"); ok || !strings.Contains(msg, "제목") {
				t.Fatalf("spec stale re-save should stay blocked, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateSpec(a.readBase("spec"), "", "스펙 제목 A"); !ok {
				t.Fatalf("spec save after re-read failed: %s", msg)
			}

			taskBase := a.readBase("task")
			if _, err := f.home.TaskCheck("demo", f.taskID, []core.CheckItem{{Index: 1, Text: "조건 하나"}}, true, "human"); err != nil {
				t.Fatal(err)
			}
			if ok, msg := a.updateTask(taskBase, "현재 상황 A", nil); !ok {
				t.Fatalf("task auto-merge failed: %s", msg)
			}
			if ok, msg := a.updateTask(taskBase, "", []string{"조건 하나", "조건 둘", "조건 셋"}); ok || !strings.Contains(msg, "완료 조건") {
				t.Fatalf("task done_when vs check conflict expected, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateTask(taskBase, "", []string{"조건 하나", "조건 둘", "조건 셋"}); ok || !strings.Contains(msg, "완료 조건") {
				t.Fatalf("task stale re-save should stay blocked, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.updateTask(a.readBase("task"), "", []string{"조건 하나", "조건 둘", "조건 셋"}); !ok {
				t.Fatalf("task save after re-read failed: %s", msg)
			}

			if ok, msg := a.checkTask(1, "잘못된 텍스트"); ok || !strings.Contains(msg, "완료 조건") {
				t.Fatalf("check text mismatch conflict expected, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := a.checkTask(1, "조건 하나"); !ok {
				t.Fatalf("matching check text failed: %s", msg)
			}
		})
	}
}
