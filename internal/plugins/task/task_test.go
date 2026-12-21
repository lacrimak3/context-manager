package task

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

func TestTaskInspectCheckWriteNextAndWeb(t *testing.T) {
	p := New()
	h := testHome(t)
	if g := p.Guide(); g.Name != "task" || !strings.Contains(g.Content, "분할 전 점검") || !strings.Contains(g.Content, "작성 예시") {
		t.Fatalf("unexpected guide: %+v", g)
	}

	_, err := h.WriteDoc("demo", "specs/auth/spec.md", core.DocInput{
		Type:  core.Some("spec"),
		Title: core.Some("Auth"),
		Body:  core.Some("# Auth\n- **R1**: login\n"),
	})
	if err != nil {
		t.Fatal(err)
	}

	t1, err := h.WriteDoc("demo", "tasks/t1.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("Task 1"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "t1", "x-spec": "auth", "x-covers": []string{"R1"}, "x-priority": "high"},
		Body:   core.Some("# Task 1\n\n## 목표\nBuild t1\n\n## 완료 조건\n- [ ] unit tests pass\n- [ ] lint passes\n\n## 다음 행동\nStart\n"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(t1.Warnings) != 0 {
		t.Fatalf("unexpected warnings for valid refs: %+v", t1.Warnings)
	}

	t2, err := h.WriteDoc("demo", "tasks/t2.md", core.DocInput{
		Type:   core.Some("task"),
		Title:  core.Some("Task 2"),
		Status: core.Some("todo"),
		Meta:   map[string]any{"x-id": "t2", "x-spec": "auth", "x-depends-on": []string{"t1"}},
		Body:   core.Some("# Task 2\n\n## 완료 조건\n- [ ] done\n"),
	})
	if err != nil {
		t.Fatal(err)
	}

	all, err := h.Load(core.Scope{Spaces: []string{"demo"}})
	if err != nil {
		t.Fatal(err)
	}
	choice := Next(all, "demo", "")
	if choice.Task == nil || choice.Task.ID != "t1" {
		t.Fatalf("expected frontier t1, got %+v", choice)
	}
	t2Inspect := p.Inspect(t2, all).Data.(InspectData)
	if !t2Inspect.Blocked || t2Inspect.Frontier || t2Inspect.SpecPath == "" {
		t.Fatalf("t2 inspect: %+v", t2Inspect)
	}

	_, err = h.UpdateDoc(t1.Path, core.DocInput{Status: core.Some("done")})
	if err == nil || !strings.Contains(err.Error(), "unit tests pass") {
		t.Fatalf("expected unchecked item block, got %v", err)
	}

	_, err = p.HandleWeb(h, core.WebRequest{
		Method: "POST",
		Action: "check",
		Body:   []byte(`{"path":"` + t1.Path + `","items":[{"index":1},{"index":2}],"checked":true,"by":"human"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.UpdateDoc(t1.Path, core.DocInput{Status: core.Some("done")}); err != nil {
		t.Fatalf("expected t1 done after checking all items, got %v", err)
	}

	all, err = h.Load(core.Scope{Spaces: []string{"demo"}})
	if err != nil {
		t.Fatal(err)
	}
	choice = Next(all, "demo", "")
	if choice.Task == nil || choice.Task.ID != "t2" {
		t.Fatalf("expected t2 unlocked after t1 done, got %+v", choice)
	}

	rawNext, err := p.HandleWeb(h, core.WebRequest{
		Method: "GET",
		Action: "next",
		Query: func(k string) string {
			if k == "space" {
				return "demo"
			}
			return ""
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(rawNext)
	if !strings.Contains(string(encoded), `"t2"`) {
		t.Fatalf("web next: %s", encoded)
	}

	badRef, err := h.WriteDoc("demo", "tasks/t3.md", core.DocInput{
		Type: core.Some("task"),
		Meta: map[string]any{"x-spec": "missing-spec"},
		Body: core.Some("# Draft\n"),
	})
	if err != nil {
		t.Fatalf("draft with missing spec should warn, not block: %v", err)
	}
	if len(badRef.Warnings) == 0 {
		t.Fatal("expected warning for missing spec on write")
	}

	issues, err := h.Validate(core.Scope{Spaces: []string{"demo"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	foundBroken := false
	for _, iss := range issues {
		if iss.Code == "broken_spec_ref" && iss.Severity == "error" {
			foundBroken = true
		}
	}
	if !foundBroken {
		t.Fatalf("expected broken_spec_ref error in validate, got %+v", issues)
	}

	_, err = h.WriteDoc("demo", "tasks/t4.md", core.DocInput{
		Type: core.Some("task"),
		Meta: map[string]any{"x-id": "t4", "x-depends-on": []string{"t4"}},
	})
	if err == nil || !strings.Contains(err.Error(), "자기 자신") {
		t.Fatalf("expected self dependency block, got %v", err)
	}
}
