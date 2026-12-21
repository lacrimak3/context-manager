package okf

import (
	"strings"
	"testing"
	"time"

	"go.yaml.in/yaml/v3"
)

func TestComputeTrustAndNeedsAttention(t *testing.T) {
	gen := &ActorTime{By: "agent:a", At: "2026-01-02T00:00:00Z"}
	tier, demoted := ComputeTrust(gen, nil)
	if tier != TrustUnverified || demoted {
		t.Fatalf("nil verified: got %s %v", tier, demoted)
	}
	tier, demoted = ComputeTrust(gen, []ActorTime{{By: "human:lee", At: "2026-01-01T00:00:00Z"}})
	if tier != TrustUnverified || !demoted {
		t.Fatalf("demoted: got %s %v", tier, demoted)
	}
	tier, demoted = ComputeTrust(gen, []ActorTime{{By: "agent:b", At: "2026-01-02T00:00:00Z"}})
	if tier != TrustMachineConfirmed || demoted {
		t.Fatalf("machine: got %s %v", tier, demoted)
	}
	tier, demoted = ComputeTrust(gen, []ActorTime{{By: "human", At: "2026-01-03T00:00:00Z"}})
	if tier != TrustHumanReviewed || demoted {
		t.Fatalf("human: got %s %v", tier, demoted)
	}

	if !NeedsAttention(Fields{Type: "concept", Status: "active", Trust: TrustUnverified}) {
		t.Fatal("active unverified concept should need attention")
	}
	if NeedsAttention(Fields{Type: "task", Status: "todo", Trust: TrustUnverified}) {
		t.Fatal("todo task without demotion/stale should not need attention")
	}
	if !NeedsAttention(Fields{Type: "task", Status: "todo", Trust: TrustUnverified, Demoted: true}) {
		t.Fatal("demoted task should need attention")
	}
	if NeedsAttention(Fields{Type: "spec", Status: "done", Trust: TrustUnverified, Demoted: true}) {
		t.Fatal("done spec should not need attention")
	}
	if NeedsAttention(Fields{Type: "concept", Status: "draft", Trust: TrustUnverified}) {
		t.Fatal("draft should not need attention")
	}
}

func TestApplyWriteFieldsPreservesUnknownKeysAndFreeStatus(t *testing.T) {
	var root yaml.Node
	if err := yaml.Unmarshal([]byte("type: task\nx-custom: keep\nstatus: todo\n"), &root); err != nil {
		t.Fatal(err)
	}
	ApplyWriteFields(root.Content[0], WriteFields{
		HasStatus: true,
		Status:    "review",
		Extra:     map[string]any{"x-spec": "auth", "x-covers": []string{"R1", "R2"}},
		By:        "agent:tester",
		Existed:   true,
		Now:       time.Date(2026, 2, 1, 10, 0, 0, 0, time.UTC),
	})
	raw, err := yaml.Marshal(&root)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, want := range []string{"x-custom: keep", "status: review", "x-spec: auth", "x-covers:", "- R1", "- R2", "generated:"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
}

func TestBuildIndexesAndValidateDoc(t *testing.T) {
	files := BuildIndexes("knowledge", []string{"demo"}, []IndexEntry{
		{Path: "knowledge/workspaces/demo/arch/a.md", Space: "demo", Title: "Alpha", Description: "desc", Status: "active"},
		{Path: "knowledge/workspaces/demo/old.md", Space: "demo", Title: "Old", Status: "deprecated"},
	})
	if !strings.Contains(files["knowledge/index.md"], `okf_version: "0.3"`) {
		t.Fatalf("root index:\n%s", files["knowledge/index.md"])
	}
	if !strings.Contains(files["knowledge/workspaces/demo/index.md"], "## 폴더") || !strings.Contains(files["knowledge/workspaces/demo/index.md"], "## 폐기") {
		t.Fatalf("demo index:\n%s", files["knowledge/workspaces/demo/index.md"])
	}
	now := time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC)
	f := ParseFields(map[string]any{
		"type":        "concept",
		"status":      "active",
		"stale_after": "2026-04-01",
		"generated":   map[string]any{"by": "agent:a", "at": "2026-03-02T00:00:00Z"},
		"verified":    []any{map[string]any{"by": "human", "at": "2026-03-01T00:00:00Z"}},
	}, now)
	issues := ValidateDoc("knowledge/shared/a.md", f, "", true)
	codes := map[string]bool{}
	for _, iss := range issues {
		codes[iss.Code] = true
	}
	if !codes["trust_demoted"] || !codes["stale"] {
		t.Fatalf("expected trust_demoted and stale, got %+v", issues)
	}
}
