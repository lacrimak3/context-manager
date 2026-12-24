package client

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"ctm/internal/core"
	"ctm/internal/host"
	"ctm/internal/protocol"
)

func TestTwoTierHostAndBindingResolution(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("CTM_HOSTS", filepath.Join(tmp, "hosts.json"))
	t.Setenv("CTM_BINDINGS", filepath.Join(tmp, "bindings.json"))

	projA := filepath.Join(tmp, "projA")
	projB := filepath.Join(tmp, "projB")
	projConflict := filepath.Join(tmp, "projConflict")
	for _, d := range []string{projA, projB, projConflict} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}

	if err := os.WriteFile(filepath.Join(tmp, "bindings.json"), []byte(`{"`+filepath.ToSlash(projA)+`":"alpha"}`), 0644); err != nil {
		t.Fatal(err)
	}
	hID, b, ok, err := ResolveHostAndBinding("", projA)
	if err != nil || !ok || hID != "local" || b.Workspace != "alpha" {
		t.Fatalf("legacy flat binding failed: host=%s b=%+v ok=%v err=%v", hID, b, ok, err)
	}

	hf, err := LoadHosts()
	if err != nil {
		t.Fatal(err)
	}
	hf = hf.Upsert(HostConfig{ID: "nas", Name: "nas", Kind: "ssh", SSHHost: "user@nas"})
	hf = hf.Upsert(HostConfig{ID: "devbox", Name: "devbox", Kind: "tailcat", Addr: "tc123"})
	if err := SaveHosts(hf); err != nil {
		t.Fatal(err)
	}

	if _, err := BindingSet("nas", "nas-ws", projB); err != nil {
		t.Fatal(err)
	}
	hID, b, ok, err = ResolveHostAndBinding("", projB)
	if err != nil || !ok || hID != "nas" || b.Workspace != "nas-ws" {
		t.Fatalf("unique non-default binding failed: host=%s b=%+v ok=%v err=%v", hID, b, ok, err)
	}

	if _, err := BindingSet("nas", "ws1", projConflict); err != nil {
		t.Fatal(err)
	}
	if _, err := BindingSet("devbox", "ws2", projConflict); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := ResolveHostAndBinding("", projConflict); err == nil {
		t.Fatal("expected conflict error when bound to two non-default hosts")
	}

	hID, b, ok, err = ResolveHostAndBinding("devbox", projConflict)
	if err != nil || !ok || hID != "devbox" || b.Workspace != "ws2" {
		t.Fatalf("explicit host override failed: host=%s b=%+v ok=%v err=%v", hID, b, ok, err)
	}
}

func TestSkillCopySyncIsolationAndConflictProtection(t *testing.T) {
	tmp := t.TempDir()
	target := filepath.Join(tmp, "agent-skills")
	t.Setenv("CTM_SKILL_TARGETS", target)
	t.Setenv("CTM_SKILLS_STATE", filepath.Join(tmp, "skills-state.json"))

	newSvc := func(name string) *host.Service {
		reg := core.NewRegistry()
		h := core.Home{Dir: filepath.Join(tmp, name)}.WithPlugins(reg)
		if err := h.Open(); err != nil {
			t.Fatal(err)
		}
		return host.NewService(h)
	}
	svcA := newSvc("homeA")
	svcB := newSvc("homeB")
	ctx := context.Background()

	if _, err := svcA.SkillNew(ctx, "alpha", "Alpha skill"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcA.SkillSet(ctx, []string{"alpha"}, true, false); err != nil {
		t.Fatal(err)
	}
	if _, err := svcB.SkillNew(ctx, "beta", "Beta skill"); err != nil {
		t.Fatal(err)
	}
	if _, err := svcB.SkillSet(ctx, []string{"beta"}, true, false); err != nil {
		t.Fatal(err)
	}

	resA, err := SyncSkills(ctx, "homeA", svcA, false)
	if err != nil || len(resA.Added) != 1 || resA.Added[0] != "own/alpha" {
		t.Fatalf("sync A: %+v err=%v", resA, err)
	}
	resB, err := SyncSkills(ctx, "homeB", svcB, false)
	if err != nil || len(resB.Added) != 1 || resB.Added[0] != "own/beta" {
		t.Fatalf("sync B: %+v err=%v", resB, err)
	}

	if _, err := os.Stat(filepath.Join(target, "alpha", "SKILL.md")); err != nil {
		t.Fatalf("alpha skill not copied: %v", err)
	}
	if _, err := os.Stat(filepath.Join(target, "beta", "SKILL.md")); err != nil {
		t.Fatalf("beta skill not copied: %v", err)
	}
	if entries, _ := os.ReadDir(filepath.Join(target, "alpha")); len(entries) != 1 || entries[0].Name() != "SKILL.md" {
		t.Fatalf("alpha dir must have no marker files: %+v", entries)
	}

	localSkillMD := filepath.Join(target, "alpha", "SKILL.md")
	if err := os.WriteFile(localSkillMD, []byte("user edit"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := svcA.SkillSet(ctx, []string{"alpha"}, false, false); err != nil {
		t.Fatal(err)
	}
	resConflict, err := SyncSkills(ctx, "homeA", svcA, false)
	if err != nil || len(resConflict.Conflicts) != 1 {
		t.Fatalf("expected conflict on locally modified skill removal: %+v err=%v", resConflict, err)
	}
	if _, err := os.Stat(localSkillMD); err != nil {
		t.Fatal("locally modified skill must not be deleted without replace")
	}

	resReplace, err := SyncSkills(ctx, "homeA", svcA, true)
	if err != nil || len(resReplace.Removed) != 1 {
		t.Fatalf("expected removal with replace: %+v err=%v", resReplace, err)
	}
	if _, err := os.Stat(filepath.Join(target, "beta", "SKILL.md")); err != nil {
		t.Fatal("syncing homeA must not remove homeB skill")
	}
	_ = protocol.ErrConflict
}
