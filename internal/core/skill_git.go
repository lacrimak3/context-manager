package core

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ctm/internal/store"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func vendorClone(url, destination string) error {
	_, err := git.PlainClone(destination, false, &git.CloneOptions{
		URL:          url,
		Depth:        1,
		SingleBranch: true,
	})
	if err != nil {
		_, err = git.PlainClone(destination, false, &git.CloneOptions{
			URL: url,
		})
	}
	return err
}

func vendorFetch(dir string) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	err = repo.Fetch(&git.FetchOptions{
		Force: true,
	})
	if err == git.NoErrAlreadyUpToDate {
		return nil
	}
	return err
}

func vendorUpstreamHash(repo *git.Repository) (plumbing.Hash, bool) {
	head, err := repo.Head()
	if err != nil {
		return plumbing.ZeroHash, false
	}
	if head.Name().IsBranch() {
		branch := head.Name().Short()
		if ref, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", branch), true); err == nil {
			return ref.Hash(), true
		}
		if cfg, err := repo.Config(); err == nil {
			if br, ok := cfg.Branches[branch]; ok && br.Remote != "" && br.Merge != "" {
				target := plumbing.NewRemoteReferenceName(br.Remote, br.Merge.Short())
				if ref, err := repo.Reference(target, true); err == nil {
					return ref.Hash(), true
				}
			}
		}
	}
	if ref, err := repo.Reference(plumbing.NewRemoteReferenceName("origin", "HEAD"), true); err == nil {
		return ref.Hash(), true
	}
	if ref, err := repo.Reference(plumbing.ReferenceName("FETCH_HEAD"), true); err == nil {
		return ref.Hash(), true
	}
	return plumbing.ZeroHash, false
}

func vendorWorktreeStatus(dir string) (dirty bool, short string, err error) {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return false, "", err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return false, "", err
	}
	st, err := wt.Status()
	if err != nil {
		return false, "", err
	}
	if st.IsClean() {
		return false, "", nil
	}
	return true, strings.TrimSpace(st.String()), nil
}

func vendorUpstreamRef(dir string) string {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return ""
	}
	h, ok := vendorUpstreamHash(repo)
	if !ok {
		return ""
	}
	return h.String()
}

func vendorUpdateInfo(dir string) (behind int, logText string, statText string, ok bool) {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return 0, "", "", false
	}
	head, err := repo.Head()
	if err != nil {
		return 0, "", "", false
	}
	upHash, hasUp := vendorUpstreamHash(repo)
	if !hasUp || head.Hash() == upHash {
		return 0, "", "", false
	}
	headCommit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return 0, "", "", false
	}
	upCommit, err := repo.CommitObject(upHash)
	if err != nil {
		return 0, "", "", false
	}
	subjects := []string{}
	iter, err := repo.Log(&git.LogOptions{From: upHash})
	if err == nil {
		_ = iter.ForEach(func(c *object.Commit) error {
			if c.Hash == head.Hash() {
				return fmt.Errorf("stop")
			}
			behind++
			if len(subjects) < 20 {
				sub, _, _ := strings.Cut(strings.TrimSpace(c.Message), "\n")
				subjects = append(subjects, sub)
			}
			return nil
		})
	}
	if behind == 0 {
		return 0, "", "", false
	}
	patch, err := headCommit.Patch(upCommit)
	if err == nil && patch != nil {
		statText = strings.TrimSpace(patch.Stats().String())
	}
	return behind, strings.Join(subjects, "\n"), statText, true
}

func vendorDiffText(dir string) (string, error) {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return "", err
	}
	head, err := repo.Head()
	if err != nil {
		return "", err
	}
	headCommit, err := repo.CommitObject(head.Hash())
	if err != nil {
		return "", err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	st, err := wt.Status()
	if err != nil {
		return "", err
	}
	if !st.IsClean() {
		headTree, err := headCommit.Tree()
		if err != nil {
			return "", err
		}
		paths := make([]string, 0, len(st))
		for p := range st {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		var b strings.Builder
		for _, rel := range paths {
			oldText := ""
			oldExists := false
			if f, err := headTree.File(rel); err == nil {
				if c, err := f.Contents(); err == nil {
					oldText = c
					oldExists = true
				}
			}
			raw, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
			newExists := err == nil
			b.WriteString(store.UnifiedDiff(rel, oldText, string(raw), oldExists, newExists))
		}
		return b.String(), nil
	}
	upHash, hasUp := vendorUpstreamHash(repo)
	if !hasUp || upHash == head.Hash() {
		return "", nil
	}
	upCommit, err := repo.CommitObject(upHash)
	if err != nil {
		return "", err
	}
	patch, err := headCommit.Patch(upCommit)
	if err != nil {
		return "", err
	}
	return patch.String(), nil
}

func vendorRestore(dir string) error {
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	if err := wt.Reset(&git.ResetOptions{Mode: git.HardReset}); err != nil {
		return err
	}
	return wt.Clean(&git.CleanOptions{Dir: true})
}

func vendorApply(dir string) error {
	dirty, _, err := vendorWorktreeStatus(dir)
	if err != nil {
		return err
	}
	if dirty {
		return errf("받아 온 스킬이 직접 수정돼 있습니다. 먼저 되돌리거나 내 스킬로 복사(fork)해 수정하세요")
	}
	repo, err := git.PlainOpen(dir)
	if err != nil {
		return err
	}
	upHash, hasUp := vendorUpstreamHash(repo)
	if !hasUp {
		return errf("원격 브랜치 정보를 찾을 수 없습니다")
	}
	wt, err := repo.Worktree()
	if err != nil {
		return err
	}
	return wt.Reset(&git.ResetOptions{
		Commit: upHash,
		Mode:   git.HardReset,
	})
}
