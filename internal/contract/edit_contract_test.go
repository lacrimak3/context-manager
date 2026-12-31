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
	"strings"
	"testing"

	"ctm/internal/cli"
	"ctm/internal/client"
	"ctm/internal/core"
	"ctm/internal/host"
	"ctm/internal/plugins/defaults"
	"ctm/internal/protocol"
	"ctm/internal/server"
	"ctm/internal/web"
)

func testCLIConfig(t *testing.T) cli.Config {
	t.Helper()
	reg := defaults.Registry()
	entries := make([]cli.PluginEntry, 0, len(reg.Plugins()))
	for _, p := range reg.Plugins() {
		g := p.Guide()
		e := cli.PluginEntry{
			Name:  p.Name(),
			Guide: protocol.GuideDoc{Name: g.Name, Title: g.Title, Description: g.Description, Content: g.Content},
		}
		if cp, ok := p.(cli.CommandPlugin); ok {
			e.Command = cp
		}
		entries = append(entries, e)
	}
	return cli.Config{
		Plugins: entries,
		StartServer: func(homeDir string) error {
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			t.Cleanup(func() {
				cancel()
				<-done
			})
			go func() {
				defer close(done)
				_ = server.Run(ctx, server.Options{
					HomeDir:   homeDir,
					WebHost:   "127.0.0.1",
					WebPort:   0,
					Autostart: true,
					Registry:  reg,
				})
			}()
			return nil
		},
	}
}

func testManager(h core.Home) *client.Manager {
	return client.NewManager(h.Dir, func(homeDir string) (protocol.Backend, error) {
		hh := core.Home{Dir: homeDir}.WithPlugins(h.Plugins)
		if err := hh.Open(); err != nil {
			return nil, err
		}
		return host.NewService(hh), nil
	})
}

type editFixture struct {
	home     core.Home
	docPath  string
	specPath string
	taskPath string
}

func seedEditHome(t *testing.T) editFixture {
	t.Helper()
	root := t.TempDir()
	homeDir := filepath.Join(root, "home")
	t.Setenv("CTM_HOME", homeDir)
	t.Setenv("CTM_SCOPE", "demo")
	t.Setenv("CTM_HOSTS", filepath.Join(root, "hosts.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(root, "bindings.json"))
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(root, "skills-state.json"))
	t.Setenv("CTM_SKILL_TARGETS", filepath.Join(root, "agents"))
	h := core.Home{Dir: homeDir}.WithPlugins(defaults.Registry())
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	doc, err := h.WriteDoc("demo", "guide.md", core.DocInput{
		Type:        core.Some("concept"),
		Title:       core.Some("초기 제목"),
		Description: core.Some("초기 설명"),
		Status:      core.Some("active"),
		Body:        core.Some("첫 문단\n\n둘째 문단\n\n셋째 문단"),
		By:          "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	spec, err := h.WriteDoc("demo", "specs/sync-spec/spec.md", core.DocInput{
		Type:        core.Some("spec"),
		Title:       core.Some("동기화 스펙"),
		Description: core.Some("초기 스펙 설명"),
		Status:      core.Some("draft"),
		Meta:        map[string]any{"x-id": "sync-spec"},
		Body:        core.Some("# 동기화 스펙\n"),
		By:          "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	task, err := h.WriteDoc("demo", "tasks/sync-task.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("동기화 작업"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "sync-task", "x-spec": "sync-spec"},
		Body:   core.Some("# 동기화 작업\n\n## 완료 조건\n- [ ] 조건 하나\n- [ ] 조건 둘\n"),
		Force:  true,
		By:     "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	return editFixture{home: h, docPath: doc.Path, specPath: spec.Path, taskPath: task.Path}
}

func runCLI(t *testing.T, homeDir string, args ...string) (int, string, string) {
	t.Helper()
	var out, stderr bytes.Buffer
	code := cli.Run(context.Background(), append([]string{"--home", homeDir}, args...), &out, &stderr, testCLIConfig(t))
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

func runWebReq(t *testing.T, h core.Home, method, target string, payload any) (int, map[string]any) {
	t.Helper()
	srv := &web.Web{Manager: testManager(h)}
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
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- server.Run(ctx, server.Options{
			HomeDir:   f.home.Dir,
			WebHost:   "127.0.0.1",
			WebPort:   0,
			Autostart: true,
			Registry:  defaults.Registry(),
			OnReady: func(client.ServerState, string) {
				close(ready)
			},
		})
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("server exited before ready: %v", err)
	}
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
		{"read", f.specPath},
		{"read", f.taskPath},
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

func TestBaseMergeContractEquivalence(t *testing.T) {
	for _, iface := range []string{"cli", "web"} {
		t.Run(iface, func(t *testing.T) {
			f := seedEditHome(t)
			readBase := func(p string) string {
				if iface == "cli" {
					return runCLIJSON(t, f.home.Dir, "read", "--json", p)["base"].(string)
				}
				st, res := runWebReq(t, f.home, http.MethodGet, "/api/doc?path="+p, nil)
				if st != http.StatusOK {
					t.Fatalf("web read %s: %d %+v", p, st, res)
				}
				return res["base"].(string)
			}
			updateDoc := func(p, base, title, body string, verify bool) (bool, string) {
				if iface == "cli" {
					args := []string{"write", "--scope", "demo", "--by", "agent:test", p, "--base", base}
					if title != "" {
						args = append(args, "--title", title)
					}
					if body != "" {
						args = append(args, "--body", body)
					}
					if verify {
						args = append(args, "--by", "human", "--verify")
					}
					code, _, stderr := runCLI(t, f.home.Dir, args...)
					return code == 0, stderr
				}
				payload := map[string]any{"path": p, "base": base}
				if title != "" {
					payload["title"] = title
				}
				if body != "" {
					payload["body"] = body
				}
				if verify {
					payload["verify"] = true
				}
				st, res := runWebReq(t, f.home, http.MethodPost, "/api/doc-update", payload)
				if st == http.StatusOK {
					return true, ""
				}
				if st != http.StatusConflict {
					t.Fatalf("web doc-update expected 409, got %d %+v", st, res)
				}
				msg, _ := res["error"].(string)
				return false, msg
			}

			base1 := readBase(f.docPath)
			if _, err := f.home.UpdateDoc(f.docPath, core.DocInput{
				Description: core.Some("세션B 설명"),
				Body:        core.Some("첫 문단(세션B)\n\n둘째 문단\n\n셋째 문단"),
				By:          "agent:test",
			}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := updateDoc(f.docPath, base1, "세션A 제목", "첫 문단\n\n둘째 문단\n\n셋째 문단(세션A)", false); !ok {
				t.Fatalf("auto-merge failed: %s", msg)
			}
			merged, err := f.home.Read(f.docPath, "")
			if err != nil {
				t.Fatal(err)
			}
			if merged.Title != "세션A 제목" || merged.Description != "세션B 설명" || !strings.Contains(merged.Body, "첫 문단(세션B)") || !strings.Contains(merged.Body, "셋째 문단(세션A)") {
				t.Fatalf("unexpected merged doc: %+v", merged)
			}

			base2 := readBase(f.docPath)
			if _, err := f.home.UpdateDoc(f.docPath, core.DocInput{Title: core.Some("충돌 제목 B"), By: "agent:test"}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := updateDoc(f.docPath, base2, "충돌 제목 A", "", false); ok || !strings.Contains(msg, "제목") {
				t.Fatalf("title conflict expected, ok=%v msg=%q", ok, msg)
			}
			if ok, msg := updateDoc(f.docPath, readBase(f.docPath), "충돌 제목 A", "", false); !ok {
				t.Fatalf("save after re-read failed: %s", msg)
			}

			base3 := readBase(f.docPath)
			if _, err := f.home.UpdateDoc(f.docPath, core.DocInput{Description: core.Some("미확인 변경"), By: "agent:test"}); err != nil {
				t.Fatal(err)
			}
			if ok, msg := updateDoc(f.docPath, base3, "확인 시도", "", true); ok || !strings.Contains(msg, "확인") {
				t.Fatalf("verify conflict expected, ok=%v msg=%q", ok, msg)
			}
		})
	}
}
