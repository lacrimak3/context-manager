package core

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func testHome(t *testing.T) Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	h := Home{Dir: filepath.Join(root, "home")}
	check(t, h.Open())
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func fails(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("expected error containing %q, got %v", part, err)
	}
}

func write(t *testing.T, h Home, rel, content string) {
	t.Helper()
	check(t, writeFile(h.path(rel), content))
}

func exists(h Home, rel string) bool {
	_, err := os.Stat(h.path(rel))
	return err == nil
}

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin")
	for rel, content := range files {
		check(t, writeFile(filepath.Join(dir, filepath.FromSlash(rel)), content))
	}
	repo, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	check(t, err)
	wt, err := repo.Worktree()
	check(t, err)
	_, err = wt.Add(".")
	check(t, err)
	_, err = wt.Commit("init", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@t", When: time.Now()},
	})
	check(t, err)
	return dir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n본문\n"
}

func TestScopesAndOKFPaths(t *testing.T) {
	scope, err := ParseScope("alpha")
	check(t, err)
	equal(t, len(scope.Spaces), 2)
	equal(t, scope.Includes("alpha"), true)
	equal(t, scope.Includes(""), true)
	equal(t, scope.Includes("beta"), false)
	for _, bad := range []string{"", "a/b", "../x", "shared", "all"} {
		if ValidateWorkspace(bad) == nil {
			t.Fatalf("ValidateWorkspace(%q) should fail", bad)
		}
	}
	h := testHome(t)
	if !exists(h, "knowledge/index.md") || !exists(h, "knowledge/shared/index.md") {
		t.Fatal("initial OKF index files missing")
	}
	info := h.Info()
	if _, hasSpecs := info["specs"]; hasSpecs {
		t.Fatal("Info must not include removed specs path")
	}
	if _, hasTasks := info["tasks"]; hasTasks {
		t.Fatal("Info must not include removed tasks path")
	}
}

func TestOKFLifecycleTrustDemotionAndLinks(t *testing.T) {
	h := testHome(t)
	docA, err := h.WriteDoc("demo", "arch/a.md", DocInput{
		Type:        Some("decision"),
		Title:       Some("아키텍처 A"),
		Description: Some("첫 번째 결정"),
		Tags:        Some([]string{"arch"}),
		Status:      Some("active"),
		Body:        Some("참고: [문서 B](/workspaces/demo/arch/b.md)"),
		By:          "agent:claude",
	})
	check(t, err)
	equal(t, docA.Trust, TrustUnverified)

	_, err = h.WriteDoc("demo", "arch/b.md", DocInput{
		Type:   Some("concept"),
		Title:  Some("문서 B"),
		Status: Some("active"),
		Body:   Some("세부 설명"),
		By:     "human:reviewer",
		Verify: true,
	})
	check(t, err)

	nb, err := h.Neighbors(docA.Path, "")
	check(t, err)
	equal(t, len(nb.Outgoing), 1)
	equal(t, nb.Outgoing[0].Path, "knowledge/workspaces/demo/arch/b.md")

	nbB, err := h.Neighbors("arch/b.md", "demo")
	check(t, err)
	equal(t, len(nbB.Backlinks), 1)
	equal(t, nbB.Backlinks[0].Path, docA.Path)

	verified, err := h.VerifyDoc(docA.Path, "", "human:lee", "2099-01-01", "검토 완료")
	check(t, err)
	equal(t, verified.Trust, TrustHumanReviewed)
	equal(t, verified.Demoted, false)

	time.Sleep(1100 * time.Millisecond)
	edited, err := h.UpdateDoc(docA.Path, DocInput{Body: Some("수정된 본문"), By: "agent:test"})
	check(t, err)
	equal(t, edited.Demoted, true)
	equal(t, edited.Trust, TrustUnverified)

	unv, err := h.UnverifyDoc(verified.Path, "", "해제")
	check(t, err)
	equal(t, len(unv.Verified), 0)

	dep, err := h.DeprecateDoc(docA.Path, "", "arch/b.md", "대체됨")
	check(t, err)
	equal(t, dep.Status, "deprecated")
	equal(t, dep.SupersededBy, "b.md")

	res, err := h.RestoreDoc(docA.Path, "", "복구")
	check(t, err)
	equal(t, res.Status, "active")
	equal(t, res.SupersededBy, "")
}

func TestValidateHistoryRevertAndSkills(t *testing.T) {
	h := testHome(t)
	doc, err := h.WriteDoc("demo", "note.md", DocInput{
		Type:   Some("concept"),
		Title:  Some("메모"),
		Status: Some("active"),
		Body:   Some("깨진 링크 [없음](/workspaces/demo/missing.md)"),
		By:     "agent:test",
	})
	check(t, err)
	issues, err := h.Validate(Scope{All: true}, true)
	check(t, err)
	foundBroken := false
	for _, iss := range issues {
		if iss.Code == "broken_link" {
			foundBroken = true
		}
	}
	equal(t, foundBroken, true)

	_, err = h.UpdateDoc(doc.Path, DocInput{Body: Some("고친 본문"), By: "agent:test"})
	check(t, err)
	hist, err := h.History("", doc.Path, 10)
	check(t, err)
	if len(hist) < 2 {
		t.Fatalf("expected >=2 commits, got %d", len(hist))
	}
	_, err = h.RevertCommit(hist[0].ID, false)
	check(t, err)
	reverted, err := h.Read(doc.Path, "")
	check(t, err)
	if !strings.Contains(reverted.Body, "깨진 링크") {
		t.Fatalf("revert did not restore previous body:\n%s", reverted.Body)
	}

	_, err = h.SkillNew("deploy", "배포 절차. 배포할 때 사용한다.")
	check(t, err)
	_, err = h.SkillSet([]string{"deploy"}, true, false)
	check(t, err)
	checkEnabled := func(id string, want bool) {
		t.Helper()
		sources, serr := h.Skills()
		check(t, serr)
		for _, src := range sources {
			for _, sk := range src.Skills {
				if sk.ID == id {
					equal(t, sk.Enabled, want)
					return
				}
			}
		}
		if want {
			t.Fatalf("skill %s not found", id)
		}
	}
	checkEnabled("own/deploy", true)

	origin := gitRepo(t, map[string]string{
		"skills/engineering/tdd/SKILL.md": skillFile("tdd", "테스트 먼저 작성한다."),
		"README.md":                       "readme\n",
	})
	source, err := h.SkillAdd(origin, "pack")
	check(t, err)
	equal(t, len(source.Skills), 1)
	_, err = h.SkillSet([]string{"pack/tdd"}, true, false)
	check(t, err)
	checkEnabled("pack/tdd", true)
	forked, err := h.SkillFork("pack/tdd")
	check(t, err)
	equal(t, forked.Path, "skills/own/tdd")
	equal(t, forked.Absolute, h.path("skills/own/tdd"))
	check(t, h.SkillRemove("pack"))
	if exists(h, "skills/vendor/pack") {
		t.Fatal("removing a source must delete vendor dir")
	}
	checkEnabled("own/tdd", true)
}

func TestDeleteFolderAndPluginRegistry(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "arch/auth.md", DocInput{
		Type: Some("concept"), Title: Some("인증"), Description: Some("인증 설명"), Body: Some("본문"),
		By: "agent:test",
	})
	check(t, err)
	for _, protected := range []string{"knowledge", "knowledge/shared", "knowledge/workspaces", "knowledge/workspaces/demo"} {
		if _, err := h.DeleteFolder(protected, "demo", ""); err == nil {
			t.Fatalf("protected folder %q must not be deletable", protected)
		}
	}
	if _, err := h.DeleteFolder("missing", "demo", ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing folder expected ErrNotFound, got %v", err)
	}
	rel, err := h.DeleteFolder("arch", "demo", "정리")
	check(t, err)
	equal(t, rel, "knowledge/workspaces/demo/arch")
	if exists(h, "knowledge/workspaces/demo/arch/auth.md") {
		t.Fatal("deleted folder contents should be removed")
	}
	hist, err := h.History("", "", 5)
	check(t, err)
	if len(hist) == 0 || !strings.Contains(hist[0].Subject, "폴더 삭제") {
		t.Fatalf("expected folder delete commit, got %+v", hist)
	}
}
