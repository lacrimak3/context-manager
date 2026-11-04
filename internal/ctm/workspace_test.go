package ctm

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateWorkspace(t *testing.T) {
	l := testLayout(t)
	m := openTest(t, l)

	created, err := m.CreateWorkspace("alpha")
	check(t, err)
	equal(t, created["workspace"], "alpha")
	contextPath := filepath.Join(l.Home, "workspaces", "alpha", "context.md")
	equal(t, created["context_path"], contextPath)
	content, err := os.ReadFile(contextPath)
	check(t, err)
	equal(t, string(content), "# Context\n\n이 문서는 워크스페이스의 시작점이자 핵심 기억을 찾아가기 위한 인덱스다.\n\n상세한 내용은 이 문서에 직접 작성하지 말고 별도 문서에 기록한 뒤 링크로 연결한다.\n\n모든 문서를 나열할 필요는 없다. 작업을 시작하거나 이어갈 때 알아야 할 중요한 맥락과 관련된 문서만 선별해 연결한다.\n\n---\n\n")
	if _, err := os.Stat(filepath.Join(l.Home, "workspaces", "alpha", "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("create should not write agent instructions: %v", err)
	}
	equal(t, len(execute(t, m, Query{Kind: "List"}, "alpha").([]*Document)), 1)

	custom := "# 사용자 컨텍스트\n"
	check(t, os.WriteFile(contextPath, []byte(custom), 0644))
	if _, err := m.CreateWorkspace("alpha"); !errors.Is(err, ErrExists) {
		t.Fatalf("existing context: %v", err)
	}
	content, err = os.ReadFile(contextPath)
	check(t, err)
	equal(t, string(content), custom)

	writeTest(t, l, "workspaces/beta/existing.md", "# Existing\n")
	_, err = m.CreateWorkspace("beta")
	check(t, err)
	content, err = os.ReadFile(filepath.Join(l.Home, "workspaces", "beta", "existing.md"))
	check(t, err)
	equal(t, string(content), "# Existing\n")

	for _, id := range []string{"", "../outside", "shared", "all", "bad/name"} {
		if _, err := m.CreateWorkspace(id); err == nil {
			t.Fatalf("accepted invalid workspace ID %q", id)
		}
	}
}

func TestCreateRequestAndSetupInstructions(t *testing.T) {
	req := AppRequest{Kind: "Create", Workspace: "my-workspace"}
	data, err := json.Marshal(requestWire(req))
	check(t, err)
	parsed, err := decodeRequest(data)
	check(t, err)
	equal(t, parsed.Kind, req.Kind)
	equal(t, parsed.Workspace, req.Workspace)

	setup, err := testLayout(t).Setup()
	check(t, err)
	instructions := setup["instructions"].(string)
	entry := setup["agent_instructions"].(string)
	for _, needle := range []string{"ctm create <WORKSPACE_ID>", "context.md", "짧은 인덱스"} {
		if !strings.Contains(instructions, needle) {
			t.Fatalf("setup missing %q", needle)
		}
	}
	for _, needle := range []string{"ctm read --scope <WORKSPACE_ID>", "ctm task next --scope <WORKSPACE_ID>", "-h", "# Context"} {
		if !strings.Contains(entry, needle) {
			t.Fatalf("agent instructions missing %q", needle)
		}
	}
	if strings.Contains(entry, "## 관련 문서") {
		t.Fatal("workspace reading instructions belong in context.md, not agent entry instructions")
	}
}
