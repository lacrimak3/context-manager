package spec

import (
	"encoding/json"
	"strings"
	"testing"

	"ctm/internal/core"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	reg := core.NewRegistry(New())
	h := core.Home{Dir: t.TempDir()}.WithPlugins(reg)
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	return h
}

func TestSpecMatchInspectValidateAndCheckWrite(t *testing.T) {
	p := New()
	h := testHome(t)
	if !p.Match(&core.Doc{Fields: core.Doc{}.Fields}) && p.Match(&core.Doc{}) {
		t.Fatal("empty doc should not match")
	}
	if g := p.Guide(); g.Name != "spec" || !strings.Contains(g.Content, "핵심 원칙") || !strings.Contains(g.Content, "작성 예시") {
		t.Fatalf("unexpected guide: %+v", g)
	}

	specBody := "# Auth Spec\n\n## 요구사항\n- **R1**: Login works\n- **R2**: Logout works\n\n## 설계 결정\n- **D1**: Use JWT\n\n## 미정 사항\n- [ ] **Q1**: Refresh token TTL?\n"
	specDoc, err := h.WriteDoc("demo", "specs/auth/spec.md", core.DocInput{
		Type:   core.Some("spec"),
		Title:  core.Some("Auth Spec"),
		Status: core.Some("active"),
		Body:   core.Some(specBody),
		By:     "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Match(specDoc) || IDOf(specDoc) != "auth" {
		t.Fatalf("match=%v id=%q", p.Match(specDoc), IDOf(specDoc))
	}

	_, err = h.WriteDoc("demo", "tasks/login.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("Login task"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-spec": "auth", "x-covers": []string{"R1"}},
		Body:   core.Some("# Login\n"),
		By:     "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}

	all, err := h.Load(core.Scope{Spaces: []string{"demo"}})
	if err != nil {
		t.Fatal(err)
	}
	res := p.Inspect(specDoc, all)
	data := res.Data.(InspectData)
	if len(data.OpenQuestions) != 1 || data.TasksTotal != 1 || data.TasksOpen != 1 || len(data.Uncovered) != 1 || data.Uncovered[0] != "R2" {
		t.Fatalf("inspect data: %+v", data)
	}
	if !strings.Contains(res.Summary, "R1: login") || !strings.Contains(res.Summary, "R2: 미배정") {
		t.Fatalf("summary: %s", res.Summary)
	}

	_, err = h.UpdateDoc(specDoc.Path, core.DocInput{Status: core.Some("done"), By: "agent:test"})
	if err == nil || !strings.Contains(err.Error(), "Q1") || !strings.Contains(err.Error(), "login") {
		t.Fatalf("expected CheckWrite block for Q1 and open task, got: %v", err)
	}

	_, err = p.HandleWeb(h, core.WebRequest{
		Method: "POST",
		Action: "resolve",
		Body:   []byte(`{"path":"` + specDoc.Path + `","qid":"Q1","answer":"7일","by":"human"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = h.WriteDoc("demo", "tasks/login.md", core.DocInput{Status: core.Some("done"), By: "agent:test"})
	if err != nil {
		t.Fatal(err)
	}
	doneSpec, err := h.UpdateDoc(specDoc.Path, core.DocInput{Status: core.Some("done"), By: "agent:test"})
	if err != nil || doneSpec.Status != "done" {
		t.Fatalf("expected done transition to succeed, doc=%+v err=%v", doneSpec, err)
	}

	rawBoard, err := p.HandleWeb(h, core.WebRequest{
		Method: "GET",
		Action: "board",
		Query:  func(k string) string { return "demo" },
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(rawBoard)
	if !strings.Contains(string(encoded), `"auth"`) {
		t.Fatalf("board: %s", encoded)
	}

	dupBody := "# Dup\n- **R1**: one\n- **R1**: two\n"
	_, err = h.WriteDoc("demo", "specs/dup/spec.md", core.DocInput{
		Type: core.Some("spec"),
		Body: core.Some(dupBody),
		By:   "agent:test",
	})
	if err == nil || !strings.Contains(err.Error(), "R1") {
		t.Fatalf("expected duplicate ID block, got: %v", err)
	}
}
