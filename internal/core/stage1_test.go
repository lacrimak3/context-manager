package core

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestBuiltinGuidesAndFormatStartParity(t *testing.T) {
	h := testHome(t)
	bg := h.BuiltinGuides("demo")
	if bg.Setup != Setup() || bg.SetupGlobal != SetupGlobal() || bg.SetupWorkspace != SetupWorkspace() {
		t.Fatalf("setup guides mismatch: %+v", bg)
	}
	if bg.StartGuide != Guide("start", "demo") || bg.CorrectGuide != CorrectGuide("demo") || bg.DistillGuide != DistillGuide("demo") || bg.CurateGuide != CurateGuide("demo") {
		t.Fatalf("workspace guides mismatch: %+v", bg)
	}
	_, err := h.WriteDoc("demo", "start.md", DocInput{
		Type:  Some("concept"),
		Title: Some("Start"),
		Body:  Some("진입 본문"),
		By:    "agent:test",
	})
	check(t, err)
	sum, err := h.Start("demo")
	check(t, err)
	var alias StartSummary = *sum
	got := FormatStart(&alias, bg.StartGuide)
	want := "워크스페이스: demo (--scope demo)\n\n" + strings.TrimSpace(bg.StartGuide) + "\n\n진입 본문\n"
	equal(t, got, want)

	page := HelpPage{Command: "ctm start", Title: "시작", Guide: "start", Content: "help"}
	equal(t, page.Command, "ctm start")
}

func TestSkillUploadManifestBundleAndDeviceSync(t *testing.T) {
	h := testHome(t)

	for _, badName := range []string{"", "Upper", "-leading", "bad/name", strings.Repeat("a", 65)} {
		_, err := h.SkillUpload(SkillUploadRequest{
			Name: badName,
			Files: map[string][]byte{
				"SKILL.md": []byte("---\ndescription: d\n---\nbody\n"),
			},
		})
		if err == nil {
			t.Fatalf("expected error for invalid skill name %q", badName)
		}
	}

	for _, badPath := range []string{"../evil.txt", ".hidden", "sub/.secret", "node_modules/pkg/index.js", "/abs.txt"} {
		_, err := h.SkillUpload(SkillUploadRequest{
			Name: "valid-skill",
			Files: map[string][]byte{
				"SKILL.md": []byte("---\ndescription: d\n---\nbody\n"),
				badPath:    []byte("x"),
			},
		})
		if !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("expected ErrInvalidPath for %q, got %v", badPath, err)
		}
	}

	if _, err := h.SkillUpload(SkillUploadRequest{
		Name:  "no-desc",
		Files: map[string][]byte{"SKILL.md": []byte("---\nname: no-desc\n---\nbody\n")},
	}); err == nil {
		t.Fatal("expected error when SKILL.md lacks description")
	}

	if _, err := h.SkillUpload(SkillUploadRequest{
		Name:  "mismatch",
		Files: map[string][]byte{"SKILL.md": []byte("---\nname: other\ndescription: d\n---\nbody\n")},
	}); err == nil {
		t.Fatal("expected error when frontmatter name mismatches req.Name")
	}

	uploaded, err := h.SkillUpload(SkillUploadRequest{
		Name: "custom-tool",
		Files: map[string][]byte{
			"SKILL.md":          []byte("---\nname: custom-tool\ndescription: 커스텀 도구 스킬\n---\n\n# V1\n"),
			"scripts/helper.sh": []byte("#!/bin/sh\necho v1\n"),
		},
	})
	check(t, err)
	equal(t, uploaded.ID, "own/custom-tool")
	equal(t, uploaded.Description, "커스텀 도구 스킬")

	_, err = h.SkillUpload(SkillUploadRequest{
		Name: "custom-tool",
		Files: map[string][]byte{
			"SKILL.md": []byte("---\nname: custom-tool\ndescription: V2\n---\n\n# V2\n"),
		},
		Replace: false,
	})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict without Replace, got %v", err)
	}

	replaced, err := h.SkillUpload(SkillUploadRequest{
		Name: "custom-tool",
		Files: map[string][]byte{
			"SKILL.md": []byte("---\nname: custom-tool\ndescription: V2 설명\n---\n\n# V2\n"),
		},
		Replace: true,
	})
	check(t, err)
	equal(t, replaced.Description, "V2 설명")
	if _, err := os.Stat(h.path("skills/own/custom-tool/scripts/helper.sh")); !os.IsNotExist(err) {
		t.Fatalf("expected stale file to be removed on Replace, got err=%v", err)
	}

	manifest, err := h.SkillManifest()
	check(t, err)
	equal(t, len(manifest), 1)
	equal(t, manifest[0].ID, "own/custom-tool")
	if len(manifest[0].Files) != 1 || manifest[0].Files["SKILL.md"] == "" {
		t.Fatalf("unexpected manifest files: %+v", manifest[0].Files)
	}

	bundle, err := h.SkillBundle([]string{"own/custom-tool"})
	check(t, err)
	equal(t, len(bundle), 1)
	if !bytes.Contains(bundle[0].Files["SKILL.md"], []byte("# V2")) {
		t.Fatalf("unexpected bundle SKILL.md: %s", string(bundle[0].Files["SKILL.md"]))
	}

	syncAt := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
	check(t, h.MarkDeviceSynced("dev-peer1", syncAt))
	devCfg, exists, err := h.DeviceConfig("dev-peer1")
	check(t, err)
	if !exists || devCfg.LastSyncedAt != "2026-05-01T12:30:00Z" {
		t.Fatalf("unexpected LastSyncedAt: exists=%v cfg=%+v", exists, devCfg)
	}

	updatedCfg, matched, err := h.ToggleDeviceSkills("dev-peer1", "Laptop", []string{"custom-tool"}, "claude", true)
	check(t, err)
	equal(t, len(matched), 1)
	equal(t, updatedCfg.LastSyncedAt, "2026-05-01T12:30:00Z")
	equal(t, updatedCfg.Name, "Laptop")

	origin := gitRepo(t, map[string]string{
		"skills/tdd/SKILL.md": skillFile("tdd", "테스트 주도"),
	})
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
	if !contains(eff, "own/tdd") || contains(eff, "pack/tdd") {
		t.Fatalf("expected pack/tdd to swap to own/tdd on dev-peer1, got %+v", afterFork.Skills)
	}
	equal(t, afterFork.LastSyncedAt, "2026-05-01T12:30:00Z")
}
