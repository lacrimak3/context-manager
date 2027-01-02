package core

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDevicesOneTimeMigrationFromLegacyEnabled(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("alpha", "알파 스킬")
	check(t, err)
	_, err = h.SkillNew("beta", "베타 스킬")
	check(t, err)

	legacy := `{"sources":{},"enabled":["own/alpha","own/deleted-old","own/broken"]}` + "\n"
	check(t, os.MkdirAll(h.path("skills/own/broken"), 0o755))
	check(t, os.WriteFile(h.path("skills/own/broken/SKILL.md"), []byte("---\nname: broken\n---\nno desc\n"), 0o644))
	check(t, os.WriteFile(h.path("skills/skills.json"), []byte(legacy), 0o644))
	_ = os.Remove(h.path("devices.json"))

	df, err := h.Devices()
	check(t, err)
	equal(t, len(df.Devices), 1)
	hostDev, ok := df.Devices[HostDeviceID]
	equal(t, ok, true)
	equal(t, len(hostDev.Skills.Selected), 1)
	equal(t, hostDev.Skills.Selected[0], "own/alpha")

	if _, err := h.SaveDeviceSkills(HostDeviceID, hostDev.Name, DeviceSkillsConfig{Selected: []string{"own/broken"}}, nil); err == nil {
		t.Fatal("expected error when enabling a skill with Problem")
	}

	_, err = h.SaveDeviceSkills(HostDeviceID, hostDev.Name, DeviceSkillsConfig{Selected: []string{}}, nil)
	check(t, err)
	df2, err := h.Devices()
	check(t, err)
	equal(t, len(df2.Devices[HostDeviceID].Skills.Selected), 0)
}

func TestDevicesPerTargetConflictAndMissingSkill(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("dup", "내 중복 스킬")
	check(t, err)
	origin := gitRepo(t, map[string]string{
		"skills/dup/SKILL.md": skillFile("dup", "외부 중복 스킬"),
	})
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)

	_, err = h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{"own/does-not-exist"},
	}, nil)
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound for missing skill, got %v", err)
	}

	_, err = h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{"own/dup", "pack/dup"},
	}, nil)
	if !errors.Is(err, ErrSkillConflict) {
		t.Fatalf("expected ErrSkillConflict when same-name skills share a target, got %v", err)
	}

	saved, err := h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{},
		Targets: map[string]SkillTargetOverride{
			"agents": {Include: []string{"own/dup"}},
			"claude": {Include: []string{"pack/dup"}},
		},
	}, nil)
	check(t, err)
	equal(t, len(saved.Skills.Targets), 2)
	equal(t, EffectiveTargetSkills(saved.Skills, "agents")[0], "own/dup")
	equal(t, EffectiveTargetSkills(saved.Skills, "claude")[0], "pack/dup")
	equal(t, len(EffectiveTargetSkills(saved.Skills, "gemini")), 0)

	_, err = h.SaveDeviceSkills("peer_1", "desktop", DeviceSkillsConfig{
		Selected: []string{"pack/dup"},
	}, nil)
	check(t, err)

	hostAfter, _, err := h.DeviceConfig(HostDeviceID)
	check(t, err)
	equal(t, len(hostAfter.Skills.Selected), 0)
	equal(t, EffectiveTargetSkills(hostAfter.Skills, "agents")[0], "own/dup")
	peerAfter, _, err := h.DeviceConfig("peer_1")
	check(t, err)
	equal(t, len(peerAfter.Skills.Selected), 1)
	equal(t, peerAfter.Skills.Selected[0], "pack/dup")

	check(t, h.SkillRemove("pack"))
	peerPruned, _, err := h.DeviceConfig("peer_1")
	check(t, err)
	equal(t, len(peerPruned.Skills.Selected), 0)
	hostPruned, _, err := h.DeviceConfig(HostDeviceID)
	check(t, err)
	equal(t, len(hostPruned.Skills.Targets["claude"].Include), 0)
	equal(t, EffectiveTargetSkills(hostPruned.Skills, "agents")[0], "own/dup")

	check(t, h.RemoveDevice("peer_1"))
	dfFinal, err := h.Devices()
	check(t, err)
	if _, exists := dfFinal.Devices["peer_1"]; exists {
		t.Fatal("RemoveDevice must delete peer entry")
	}
}

func TestDevicesToggleTransitionsAndStaleSkillUnbricking(t *testing.T) {
	h := testHome(t)
	_, err := h.SkillNew("alpha", "알파 스킬")
	check(t, err)
	_, err = h.SkillNew("beta", "베타 스킬")
	check(t, err)

	cfg := DeviceSkillsConfig{}
	cfg = ApplySkillToggle(cfg, []string{"own/alpha"}, "", true)
	cfg = ApplySkillToggle(cfg, []string{"own/alpha"}, "claude", false)
	cfg = ApplySkillToggle(cfg, []string{"own/beta"}, "agents", true)
	equal(t, len(cfg.Selected), 1)
	equal(t, len(cfg.Targets["claude"].Exclude), 1)
	equal(t, len(cfg.Targets["agents"].Include), 1)

	cfg = ApplySkillToggle(cfg, []string{"own/alpha"}, "claude", true)
	equal(t, len(cfg.Targets["claude"].Exclude), 0)
	cfg = ApplySkillToggle(cfg, []string{"own/beta"}, "", false)
	equal(t, len(cfg.Targets["agents"].Include), 0)

	_, err = h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{"own/alpha"},
	}, nil)
	check(t, err)

	check(t, os.RemoveAll(h.path("skills/own/alpha")))

	updated, err := h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{"own/alpha", "own/beta"},
	}, nil)
	check(t, err)
	equal(t, len(updated.Skills.Selected), 2)

	cleaned, err := h.SaveDeviceSkills(HostDeviceID, "srv", DeviceSkillsConfig{
		Selected: []string{"own/beta"},
	}, nil)
	check(t, err)
	equal(t, len(cleaned.Skills.Selected), 1)
	equal(t, cleaned.Skills.Selected[0], "own/beta")
}

func TestSkillUploadManifestBundleSyncAndFork(t *testing.T) {
	h := testHome(t)

	for _, badName := range []string{"", "Upper", "-leading", "bad/name", strings.Repeat("a", 65)} {
		if _, err := h.SkillUpload(SkillUploadRequest{
			Name:  badName,
			Files: map[string][]byte{"SKILL.md": []byte("---\ndescription: d\n---\nbody\n")},
		}); err == nil {
			t.Fatalf("expected error for invalid skill name %q", badName)
		}
	}
	for _, badPath := range []string{"../evil.txt", ".hidden", "sub/.secret", "node_modules/pkg/index.js", "/abs.txt"} {
		if _, err := h.SkillUpload(SkillUploadRequest{
			Name:  "valid-skill",
			Files: map[string][]byte{"SKILL.md": []byte("---\ndescription: d\n---\nbody\n"), badPath: []byte("x")},
		}); !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("expected ErrInvalidPath for %q, got %v", badPath, err)
		}
	}
	if _, err := h.SkillUpload(SkillUploadRequest{Name: "no-desc", Files: map[string][]byte{"SKILL.md": []byte("---\nname: no-desc\n---\nbody\n")}}); err == nil {
		t.Fatal("expected error when SKILL.md lacks description")
	}
	if _, err := h.SkillUpload(SkillUploadRequest{Name: "mismatch", Files: map[string][]byte{"SKILL.md": []byte("---\nname: other\ndescription: d\n---\nbody\n")}}); err == nil {
		t.Fatal("expected error when frontmatter name mismatches req.Name")
	}

	uploaded, err := h.SkillUpload(SkillUploadRequest{
		Name: "custom-tool",
		Files: map[string][]byte{
			"SKILL.md":          []byte("---\nname: custom-tool\ndescription: V1\n---\n# V1\n"),
			"scripts/helper.sh": []byte("#!/bin/sh\necho v1\n"),
		},
	})
	check(t, err)
	equal(t, uploaded.ID, "own/custom-tool")

	if _, err := h.SkillUpload(SkillUploadRequest{
		Name:  "custom-tool",
		Files: map[string][]byte{"SKILL.md": []byte("---\nname: custom-tool\ndescription: V2\n---\n# V2\n")},
	}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict without Replace, got %v", err)
	}

	replaced, err := h.SkillUpload(SkillUploadRequest{
		Name:    "custom-tool",
		Files:   map[string][]byte{"SKILL.md": []byte("---\nname: custom-tool\ndescription: V2\n---\n# V2\n")},
		Replace: true,
	})
	check(t, err)
	equal(t, replaced.Description, "V2")
	if _, err := os.Stat(h.path("skills/own/custom-tool/scripts/helper.sh")); !os.IsNotExist(err) {
		t.Fatalf("expected stale file removed on Replace, err=%v", err)
	}

	manifest, err := h.SkillManifest()
	check(t, err)
	equal(t, len(manifest), 1)
	bundle, err := h.SkillBundle([]string{"own/custom-tool"})
	check(t, err)
	if len(bundle) != 1 || !bytes.Contains(bundle[0].Files["SKILL.md"], []byte("# V2")) {
		t.Fatalf("unexpected bundle: %+v", bundle)
	}

	syncAt := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
	check(t, h.MarkDeviceSynced("dev-peer1", syncAt))
	origin := gitRepo(t, map[string]string{"skills/tdd/SKILL.md": skillFile("tdd", "테스트 주도")})
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)
	_, _, err = h.ToggleDeviceSkills("dev-peer1", "Laptop", []string{"pack/tdd"}, "agents", true)
	check(t, err)

	forkRes, err := h.SkillForkForDevice("dev-peer1", "pack/tdd")
	check(t, err)
	equal(t, forkRes.Path, "skills/own/tdd")
	afterFork, _, err := h.DeviceConfig("dev-peer1")
	check(t, err)
	eff := EffectiveTargetSkills(afterFork.Skills, "agents")
	if !contains(eff, "own/tdd") || contains(eff, "pack/tdd") || afterFork.LastSyncedAt != "2026-05-01T12:30:00Z" {
		t.Fatalf("unexpected device config after fork: %+v", afterFork)
	}
}
