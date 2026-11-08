package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"ctm/internal/ctm"
)

type cliFixture struct {
	binary, directory string
	env               []string
}

func environment(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !strings.HasPrefix(entry, key+"=") {
			out = append(out, entry)
		}
	}
	return append(out, key+"="+value)
}
func (f cliFixture) command(t *testing.T, expectedExit int, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, f.binary, args...)
	cmd.Dir = f.directory
	cmd.Env = f.env
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.Output()
	code := 0
	if err != nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			t.Fatal(err)
		}
		code = exit.ExitCode()
	}
	if code != expectedExit {
		t.Fatalf("%v: exit %d, expected %d\nstdout: %s\nstderr: %s", args, code, expectedExit, stdout, stderr.String())
	}
	return string(stdout) + func() string {
		if expectedExit != 0 {
			return stderr.String()
		}
		return ""
	}()
}
func decode(t *testing.T, reader io.Reader) any {
	t.Helper()
	var value any
	decoder := json.NewDecoder(reader)
	decoder.UseNumber()
	if err := decoder.Decode(&value); err != nil {
		t.Fatal(err)
	}
	return value
}
func (f cliFixture) json(t *testing.T, args ...string) any {
	t.Helper()
	return decode(t, strings.NewReader(f.command(t, 0, append(args, "--json")...)))
}
func object(t *testing.T, value any) map[string]any {
	t.Helper()
	v, ok := value.(map[string]any)
	if !ok {
		t.Fatalf("expected object, got %#v", value)
	}
	return v
}
func list(t *testing.T, value any) []any {
	t.Helper()
	v, ok := value.([]any)
	if !ok {
		t.Fatalf("expected array, got %#v", value)
	}
	return v
}
func writeFixture(t *testing.T, root, name, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func (f cliFixture) start(t *testing.T, memory string) (string, int, func()) {
	t.Helper()
	stdout, err := os.CreateTemp(t.TempDir(), "stdout-")
	if err != nil {
		t.Fatal(err)
	}
	stderr, err := os.CreateTemp(t.TempDir(), "stderr-")
	if err != nil {
		stdout.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(f.binary, "web", "--home", memory, "--host", "0.0.0.0", "--port", "0")
	cmd.Dir = f.directory
	cmd.Env = f.env
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	err = cmd.Start()
	stdout.Close()
	stderr.Close()
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait(); close(done) }()
	var once sync.Once
	stop := func() {
		once.Do(func() {
			_ = cmd.Process.Signal(os.Interrupt)
			select {
			case <-done:
			case <-time.After(15 * time.Second):
				_ = cmd.Process.Kill()
				<-done
			}
		})
	}
	t.Cleanup(stop)
	timer := time.NewTimer(90 * time.Second)
	defer timer.Stop()
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		data, _ := os.ReadFile(stdout.Name())
		if end := bytes.IndexByte(data, '\n'); end >= 0 {
			address, err := url.Parse(strings.TrimSpace(string(data[:end])))
			if err != nil {
				t.Fatal(err)
			}
			if address.Scheme != "http" || address.Hostname() != "0.0.0.0" {
				t.Fatalf("unexpected listen address: %s", address)
			}
			address.Host = net.JoinHostPort("127.0.0.1", address.Port())
			return address.String(), cmd.Process.Pid, stop
		}
		select {
		case err := <-done:
			log, _ := os.ReadFile(stderr.Name())
			t.Fatalf("startup failed: %v\n%s", err, log)
		case <-timer.C:
			log, _ := os.ReadFile(stderr.Name())
			t.Fatalf("startup timed out\n%s", log)
		case <-ticker.C:
		}
	}
}

func TestCLIProcessesAndEmbeddedAssets(t *testing.T) {
	root := t.TempDir()
	name := "ctm"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	built := filepath.Join(t.TempDir(), name)
	build := exec.Command("go", "build", "-trimpath", "-o", built, ".")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, output)
	}
	isolated := filepath.Join(root, "isolated")
	if err := os.MkdirAll(isolated, 0755); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(isolated, name)
	source, err := os.Open(built)
	if err != nil {
		t.Fatal(err)
	}
	destination, err := os.OpenFile(binary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
	if err != nil {
		source.Close()
		t.Fatal(err)
	}
	_, copyErr := io.Copy(destination, source)
	source.Close()
	closeErr := destination.Close()
	if copyErr != nil {
		t.Fatal(copyErr)
	}
	if closeErr != nil {
		t.Fatal(closeErr)
	}
	home := filepath.Join(root, "empty home")
	private := filepath.Join(home, ".ctm")
	memory := filepath.Join(root, "chosen memory")
	env := os.Environ()
	for _, key := range []string{"LD_LIBRARY_PATH", "LD_PRELOAD", "KIWI_LIBRARY_PATH", "KIWI_MODEL_PATH", "KIWI_RS_CACHE_DIR", "CTM_SCOPE"} {
		filtered := []string{}
		for _, entry := range env {
			if !strings.HasPrefix(entry, key+"=") {
				filtered = append(filtered, entry)
			}
		}
		env = filtered
	}
	for key, value := range map[string]string{"HOME": home, "CTM_HOME": private, "XDG_CACHE_HOME": filepath.Join(home, ".cache"), "CTM_SCOPE": "alpha,shared"} {
		env = environment(env, key, value)
	}
	f := cliFixture{binary, isolated, env}
	help := f.command(t, 0, "--help")
	if !strings.Contains(help, "  ls ") || strings.Contains(help, "  list ") {
		t.Fatal(help)
	}
	f.command(t, 2, "list")
	f.command(t, 2, "ls", "--filter", "status=todo")
	f.command(t, 2, "search")
	for _, topic := range []string{"links", "setup"} {
		guide := object(t, f.json(t, "guide", topic))
		if content, ok := guide["content"].(string); !ok || content == "" {
			t.Fatal(guide)
		}
	}
	for _, args := range [][]string{{}, {"web", "--json"}, {"read", "note", "--home", "x"}} {
		f.command(t, 2, args...)
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatalf("standalone commands created home: %v", err)
	}
	entries, err := os.ReadDir(isolated)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != name {
		t.Fatalf("extracted adjacent files: %v", entries)
	}

	// Reuse an installed model when available; all memory and connection state stays isolated.
	model := os.Getenv("KIWI_MODEL_PATH")
	if model == "" {
		if installed, err := ctm.AppHome(); err == nil {
			candidate := filepath.Join(installed, "system", "kiwi", ctm.KiwiVersion, "model")
			if _, err := os.Stat(filepath.Join(candidate, "default.dict")); err == nil {
				model = candidate
			}
		}
	}
	if model != "" {
		f.env = environment(f.env, "KIWI_MODEL_PATH", model)
	}
	writeFixture(t, memory, "shared/preferences.md", "---\naliases: [선호]\n---\n# Preferences\n공용 기억을 참고한다.\n")
	writeFixture(t, memory, "workspaces/alpha/design.md", "---\naliases: [설계, Architecture]\nstatus: todo\nowner: {name: agent}\ntags: [go, ctm]\n---\n# Design\n## 검색 규칙\n기억을 검색한다. node.js C++ HTTPServer\n## Other\n끝\n")
	writeFixture(t, memory, "workspaces/alpha/overview.md", "# Overview\n[[설계#검색 규칙|검색 기준]]\n[공용](../../shared/preferences.md)\n")
	writeFixture(t, memory, "workspaces/beta/design.md", "# Beta\nexclusiveBeta\n")
	writeFixture(t, memory, "system/private.md", "# Private\ninternalsentinel\n")
	address, pid, stop := f.start(t, memory)
	status := object(t, f.json(t, "status"))
	if status["pid"] != json.Number(strconv.Itoa(pid)) {
		t.Fatal(status)
	}
	if got := object(t, f.json(t, "info"))["home"]; got != memory {
		t.Fatalf("memory home: %v", got)
	}
	if got := object(t, f.json(t, "setup"))["shared_path"]; got != filepath.Join(memory, "shared") {
		t.Fatalf("setup home: %v", got)
	}
	for scope, count := range map[string]int{"alpha,shared": 3, "alpha": 2, "shared": 1, "all": 4} {
		if got := len(list(t, f.json(t, "ls", "--scope", scope))); got != count {
			t.Fatalf("scope %s: %d", scope, got)
		}
	}
	read := object(t, f.json(t, "read", "설계#검색 규칙"))
	if strings.Contains(read["content"].(string), "## Other") {
		t.Fatal(read)
	}
	resolved := object(t, f.json(t, "resolve", "./design.md#검색 규칙", "--from", "workspaces/alpha/overview.md"))
	if resolved["path"] != read["path"] || resolved["line"] != read["line"] {
		t.Fatal(resolved)
	}
	if len(list(t, f.json(t, "links", "overview"))) != 2 || len(list(t, f.json(t, "backlinks", "설계"))) != 1 {
		t.Fatal("relationship mismatch")
	}
	for _, query := range []string{"기억을", "node.js", "C++"} {
		if len(list(t, f.json(t, "search", query, "--content"))) == 0 {
			t.Fatalf("no results: %s", query)
		}
	}
	for _, args := range [][]string{
		{"search", "--filter", "status=todo & /owner/name=agent"},
		{"search", "--filter", `tags=["ctm","go"]`},
		{"search", "--filter", "status=todo", "--content", "--limit", "1"},
		{"search", "C++", "--filter", `status=todo & tags=["go"]`, "--content", "--limit", "1"},
		{"search", "C++", "--filter", "status=done | status=todo", "--limit", "1"},
	} {
		rows := list(t, f.json(t, args...))
		if len(rows) != 1 || object(t, rows[0])["path"] != "workspaces/alpha/design.md" {
			t.Fatalf("filtered CLI query %v: %#v", args, rows)
		}
		if args[1] == "--filter" {
			if _, exists := object(t, rows[0])["score"]; exists {
				t.Fatal("filter-only query returned a relevance score")
			}
		}
	}
	if len(list(t, f.json(t, "search", "--filter", "absent=null"))) != 0 {
		t.Fatal("missing property matched null")
	}
	if rows := list(t, f.json(t, "search", "--scope", "alpha", "--filter", "status=done | status=todo")); len(rows) != 1 || object(t, rows[0])["path"] != "workspaces/alpha/design.md" {
		t.Fatalf("OR filter crossed scope or lost matches: %#v", rows)
	}
	if message := f.command(t, 2, "search", "--filter", `status=todo | status=done & tags=["go"]`); !strings.Contains(message, "한 종류만") {
		t.Fatal(message)
	}
	if len(list(t, f.json(t, "search", "exclusiveBeta"))) != 0 || len(list(t, f.json(t, "search", "exclusiveBeta", "--scope", "all"))) != 1 || len(list(t, f.json(t, "search", "internalsentinel", "--scope", "all"))) != 0 {
		t.Fatal("scope isolation failed")
	}
	if object(t, f.json(t, "check"))["ok"] != true {
		t.Fatal("check failed")
	}
	if object(t, f.json(t, "status"))["generation"] != status["generation"] {
		t.Fatal("query commands rebuilt the index")
	}
	if output := f.command(t, 1, "web", "--port", "0"); !strings.Contains(output, "이미 실행 중") {
		t.Fatal(output)
	}
	invalid := f
	invalid.env = environment(f.env, "CTM_SCOPE", "../invalid")
	for _, command := range []string{"guide", "info", "setup", "refresh"} {
		invalid.json(t, command)
	}

	client := &http.Client{Timeout: 30 * time.Second, Transport: &http.Transport{Proxy: nil}}
	defer client.CloseIdleConnections()
	api := func(operation string, params url.Values) any {
		t.Helper()
		response, err := client.Get(address + "/api/viewer/" + operation + "?" + params.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			t.Fatalf("HTTP %d", response.StatusCode)
		}
		return decode(t, response.Body)
	}
	cliRead := f.json(t, "read", "overview")
	if webRead := api("read", url.Values{"path": {"workspaces/alpha/overview.md"}}); !reflect.DeepEqual(webRead, cliRead) {
		t.Fatal("CLI and HTTP reads differ")
	}
	cliGuides := object(t, f.json(t, "guide"))
	if !reflect.DeepEqual(cliGuides, api("guide", nil)) {
		t.Fatal("CLI and viewer guide indexes differ")
	}
	topics := []string{"setup", "links", "ignore"}
	if _, exists := cliGuides["content"]; exists || len(list(t, cliGuides["topics"])) != len(topics) {
		t.Fatal("guide should list the optional reference documents", cliGuides)
	}
	index := f.command(t, 0, "guide")
	for _, topic := range topics {
		if !strings.Contains(index, "ctm guide "+topic) {
			t.Fatal(index)
		}
		cliContent := object(t, f.json(t, "guide", topic))["content"]
		webContent := object(t, api("guide", url.Values{"topic": {topic}}))["content"]
		if cliContent != webContent {
			t.Fatalf("CLI and web guide differ: %s", topic)
		}
	}
	historyPath := "workspaces/alpha/overview.md"
	history := object(t, f.json(t, "history", historyPath))
	if web := api("history", url.Values{"path": {historyPath}}); !reflect.DeepEqual(web, history) {
		t.Fatal("CLI and HTTP history differ")
	}
	first := object(t, list(t, history["items"])[0])["revision"].(string)
	if got := f.command(t, 0, "history", "show", historyPath, first); got != object(t, cliRead)["content"] {
		t.Fatalf("historical source: %q", got)
	}
	if got := f.command(t, 0, "history", historyPath); !strings.Contains(got, first[:10]) {
		t.Fatal(got)
	}
	pages := list(t, object(t, api("help", nil))["commands"])
	for _, page := range pages {
		command := page.(string)
		args := append(strings.Fields(command)[1:], "-h")
		content := object(t, api("help", url.Values{"command": {command}}))["content"]
		if content != f.command(t, 0, args...) {
			t.Fatalf("help differs: %s", command)
		}
	}
	created := object(t, f.json(t, "create", "gamma"))
	if created["workspace"] != "gamma" || created["context_path"] != filepath.Join(memory, "workspaces", "gamma", "context.md") {
		t.Fatalf("create: %v", created)
	}
	if got := f.command(t, 0, "read", "workspaces/gamma/context.md", "--scope", "gamma"); !strings.Contains(got, "# Context") {
		t.Fatalf("created context not readable: %s", got)
	}
	if got := f.command(t, 1, "create", "gamma"); !strings.Contains(got, "이름 중복") {
		t.Fatalf("existing context replaced: %s", got)
	}
	for _, scope := range []string{"all", "shared", "alpha,shared", "alpha,beta"} {
		f.command(t, 2, "task", "next", "--scope", scope)
	}
	createdTask := object(t, f.json(t, "task", "add", "검증할 작업", "--scope", "gamma", "--data", `{"request":"동점 순서만 수정한다. 배포는 승인되지 않았다.","acceptance":["동점 순서를 유지한다."],"current":"수정할 함수를 확인했다.","next":"정렬 조건을 반영한다.","references":["[개요](../../alpha/overview.md)"]}`))
	taskPath, taskContent := createdTask["path"].(string), createdTask["content"].(string)
	taskList := object(t, f.json(t, "task", "list", "--scope", "gamma"))
	taskID := object(t, list(t, taskList["items"])[0])["id"].(string)
	if got := f.command(t, 0, "task", "show", taskID, "--scope", "gamma"); got != taskContent {
		t.Fatalf("task source differs: %s", got)
	}
	if got := object(t, f.json(t, "task", "next", "--scope", "gamma"))["state"]; got != "none" {
		t.Fatalf("new manual task selected automatically: %v", got)
	}
	updatedTask := object(t, f.json(t, "task", "update", taskID, "--scope", "gamma", "--data", `{"status":"doing","execution":"auto","current":"정렬 조건을 반영했다.","next":"동점 경계 조건을 검증한다."}`))
	if updatedTask["path"] != taskPath || !strings.Contains(updatedTask["content"].(string), "배포는 승인되지 않았다.") || !strings.Contains(updatedTask["content"].(string), "동점 경계 조건을 검증한다.") {
		t.Fatalf("checkpoint lost task identity or context: %v", updatedTask)
	}
	if got := object(t, f.json(t, "task", "next", "--scope", "gamma"))["state"]; got != "resume" {
		t.Fatalf("task not resumed: %v", got)
	}
	if web := api("tasks", url.Values{"workspace": {"gamma"}}); !reflect.DeepEqual(web, f.json(t, "task", "list", "--scope", "gamma")) {
		t.Fatal("CLI and viewer task boards differ")
	}
	writeFixture(t, memory, "shared/added.md", "# Added\nrebuildsentinel\n")
	f.json(t, "refresh")
	hits := list(t, f.json(t, "search", "rebuildsentinel"))
	if len(hits) != 1 || object(t, hits[0])["path"] != "shared/added.md" {
		t.Fatal(hits)
	}
	stop()
	writeFixture(t, memory, historyPath, "# Changed after restart\n")
	address, _, stop = f.start(t, memory)
	resumed := object(t, f.json(t, "task", "next", "--scope", "gamma"))
	if resumed["state"] != "resume" || !strings.Contains(object(t, resumed["document"])["content"].(string), "동점 경계 조건을 검증한다.") {
		t.Fatalf("task checkpoint lost after restart: %v", resumed)
	}
	history = object(t, f.json(t, "history", historyPath))
	versions := list(t, history["items"])
	if len(versions) != 2 {
		t.Fatal(history)
	}
	latest := object(t, versions[0])["revision"].(string)
	older := object(t, f.json(t, "history", historyPath, "--limit", "1", "--offset", "1"))
	if object(t, list(t, older["items"])[0])["revision"] != first {
		t.Fatal(older)
	}
	cliDiff := f.json(t, "history", "diff", historyPath, first, latest)
	webDiff := api("history-diff", url.Values{"path": {historyPath}, "before": {first}, "after": {latest}})
	if !reflect.DeepEqual(cliDiff, webDiff) || !strings.Contains(object(t, cliDiff)["diff"].(string), "+# Changed after restart") {
		t.Fatal("CLI and HTTP differences disagree", cliDiff, webDiff)
	}
	restored := object(t, f.json(t, "history", "restore", historyPath, first))
	if restored["changed"] != true {
		t.Fatal(restored)
	}
	backup := object(t, f.json(t, "history", "show", historyPath, restored["before_revision"].(string)))
	if backup["content"] != "# Changed after restart\n" {
		t.Fatal(backup)
	}
	if got := object(t, f.json(t, "read", historyPath))["content"]; got != object(t, cliRead)["content"] {
		t.Fatal(got)
	}
	stop()
	if output := f.command(t, 1, "search", "기억", "--json"); !strings.Contains(output, "ctm web") {
		t.Fatal(output)
	}
}
