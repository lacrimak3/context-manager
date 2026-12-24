package client

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ctm/internal/protocol"
)

type DeployedSkillState struct {
	HostID    string            `json:"host_id"`
	SkillID   string            `json:"skill_id"`
	SkillName string            `json:"skill_name"`
	Files     map[string]string `json:"files"`
}

type SkillSyncResult struct {
	Added     []string `json:"added"`
	Updated   []string `json:"updated"`
	Removed   []string `json:"removed"`
	Unchanged []string `json:"unchanged"`
	Conflicts []string `json:"conflicts"`
}

func skillsStatePath() (string, error) {
	file := strings.TrimSpace(os.Getenv("CTM_SKILLS_STATE"))
	if file == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		file = filepath.Join(user, ".ctm", "skills-state.json")
	}
	return expandAbsPath(file)
}

func SkillTargets() ([]string, error) {
	if value, ok := os.LookupEnv("CTM_SKILL_TARGETS"); ok {
		parts := filepath.SplitList(value)
		out := make([]string, 0, len(parts))
		for _, p := range parts {
			if strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
		}
		return out, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return []string{
		filepath.Join(user, ".agents", "skills"),
		filepath.Join(user, ".claude", "skills"),
		filepath.Join(user, ".gemini", "config", "skills"),
	}, nil
}

func loadSkillsState() (string, map[string]DeployedSkillState, error) {
	file, err := skillsStatePath()
	if err != nil {
		return "", nil, err
	}
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return file, map[string]DeployedSkillState{}, nil
	}
	if err != nil {
		return "", nil, err
	}
	var m map[string]DeployedSkillState
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", nil, fmt.Errorf("스킬 상태 파일을 읽을 수 없습니다 (%s): %w", file, err)
	}
	if m == nil {
		m = map[string]DeployedSkillState{}
	}
	return file, m, nil
}

func hashLocalDir(dir string) (map[string]string, error) {
	hashes := map[string]string{}
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return hashes, nil
	}
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p != dir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		hashes[filepath.ToSlash(rel)] = hex.EncodeToString(sum[:])
		return nil
	})
	return hashes, err
}

func hashMapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

func backupSkillPath(stateFile, target, name string) (string, error) {
	parent := filepath.Dir(filepath.Clean(target))
	tag := filepath.Base(parent)
	if grand := filepath.Base(filepath.Dir(parent)); strings.HasPrefix(grand, ".") {
		tag = grand + "-" + tag
	}
	aside := filepath.Join(filepath.Dir(stateFile), "replaced", time.Now().Format("20060102-150405")+"-"+tag+"-"+name)
	if err := os.MkdirAll(filepath.Dir(aside), 0755); err != nil {
		return "", err
	}
	return aside, os.Rename(filepath.Join(target, name), aside)
}

func writeSkillBundle(dest string, files map[string][]byte) error {
	parent := filepath.Dir(dest)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmpDir, err := os.MkdirTemp(parent, ".ctm-skill-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)
	for rel, data := range files {
		clean := filepath.Clean(filepath.FromSlash(rel))
		if filepath.IsAbs(clean) || strings.HasPrefix(clean, "..") {
			continue
		}
		full := filepath.Join(tmpDir, clean)
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(full, data, 0644); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(dest); err != nil {
		return err
	}
	return os.Rename(tmpDir, dest)
}

func SyncSkills(ctx context.Context, hostID string, backend protocol.Backend, replace bool) (*SkillSyncResult, error) {
	if hostID == "" {
		hostID = LocalHostID
	}
	manifest, err := backend.SkillManifest(ctx)
	if err != nil {
		return nil, err
	}
	targets, err := SkillTargets()
	if err != nil {
		return nil, err
	}
	stateFile, state, err := loadSkillsState()
	if err != nil {
		return nil, err
	}

	wantedByName := make(map[string]protocol.SkillManifestEntry, len(manifest))
	for _, m := range manifest {
		wantedByName[m.Name] = m
	}

	res := &SkillSyncResult{
		Added:     []string{},
		Updated:   []string{},
		Removed:   []string{},
		Unchanged: []string{},
		Conflicts: []string{},
	}

	needFetch := map[string]bool{}
	type pendingWrite struct {
		target string
		dest   string
		entry  protocol.SkillManifestEntry
		isNew  bool
	}
	pendingWrites := []pendingWrite{}
	addedSet := map[string]bool{}
	updatedSet := map[string]bool{}
	removedSet := map[string]bool{}
	unchangedSet := map[string]bool{}
	conflictSet := map[string]bool{}

	for _, target := range targets {
		if err := os.MkdirAll(target, 0755); err != nil {
			return nil, err
		}
		cleanTarget := filepath.Clean(target)
		prefix := cleanTarget + string(filepath.Separator)

		for dest, st := range state {
			if st.HostID != hostID || !strings.HasPrefix(filepath.Clean(dest), prefix) {
				continue
			}
			if _, stillWanted := wantedByName[st.SkillName]; stillWanted {
				continue
			}
			localHashes, err := hashLocalDir(dest)
			if err != nil {
				if os.IsNotExist(err) {
					delete(state, dest)
					continue
				}
				return nil, err
			}
			if !hashMapsEqual(localHashes, st.Files) && !replace {
				conflictSet[dest] = true
				continue
			}
			if !hashMapsEqual(localHashes, st.Files) && replace {
				if _, err := backupSkillPath(stateFile, target, filepath.Base(dest)); err != nil {
					return nil, err
				}
			} else {
				if err := os.RemoveAll(dest); err != nil {
					return nil, err
				}
			}
			delete(state, dest)
			removedSet[st.SkillID] = true
		}

		for _, entry := range manifest {
			dest := filepath.Join(cleanTarget, entry.Name)
			st, managed := state[dest]
			_, statErr := os.Lstat(dest)
			exists := statErr == nil

			if !exists {
				needFetch[entry.ID] = true
				pendingWrites = append(pendingWrites, pendingWrite{target: target, dest: dest, entry: entry, isNew: true})
				continue
			}

			if !managed || st.HostID != hostID || st.SkillID != entry.ID {
				if !replace {
					conflictSet[dest] = true
					continue
				}
				needFetch[entry.ID] = true
				pendingWrites = append(pendingWrites, pendingWrite{target: target, dest: dest, entry: entry, isNew: true})
				continue
			}

			localHashes, err := hashLocalDir(dest)
			if err != nil {
				return nil, err
			}
			if hashMapsEqual(localHashes, entry.Files) {
				st.Files = entry.Files
				state[dest] = st
				unchangedSet[entry.ID] = true
				continue
			}
			if !hashMapsEqual(localHashes, st.Files) && !replace {
				conflictSet[dest] = true
				continue
			}
			needFetch[entry.ID] = true
			pendingWrites = append(pendingWrites, pendingWrite{target: target, dest: dest, entry: entry, isNew: false})
		}
	}

	if len(needFetch) > 0 {
		ids := make([]string, 0, len(needFetch))
		for id := range needFetch {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		bundles, err := backend.SkillBundle(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID := make(map[string]protocol.SkillBundleItem, len(bundles))
		for _, b := range bundles {
			byID[b.ID] = b
		}
		for _, pw := range pendingWrites {
			b, ok := byID[pw.entry.ID]
			if !ok {
				continue
			}
			if _, statErr := os.Lstat(pw.dest); statErr == nil {
				st, managed := state[pw.dest]
				if (!managed || st.HostID != hostID || st.SkillID != pw.entry.ID) && replace {
					if _, err := backupSkillPath(stateFile, pw.target, pw.entry.Name); err != nil {
						return nil, err
					}
				} else if managed && st.HostID == hostID && replace {
					localHashes, err := hashLocalDir(pw.dest)
					if err == nil && !hashMapsEqual(localHashes, st.Files) {
						if _, err := backupSkillPath(stateFile, pw.target, pw.entry.Name); err != nil {
							return nil, err
						}
					}
				}
			}
			if err := writeSkillBundle(pw.dest, b.Files); err != nil {
				return nil, err
			}
			state[pw.dest] = DeployedSkillState{
				HostID:    hostID,
				SkillID:   pw.entry.ID,
				SkillName: pw.entry.Name,
				Files:     pw.entry.Files,
			}
			if pw.isNew {
				addedSet[pw.entry.ID] = true
			} else {
				updatedSet[pw.entry.ID] = true
			}
		}
	}

	if err := writeJSONFile(stateFile, state, 0644); err != nil {
		return nil, err
	}
	res.Added = sortedKeys(addedSet)
	res.Updated = sortedKeys(updatedSet)
	res.Removed = sortedKeys(removedSet)
	res.Unchanged = sortedKeys(unchangedSet)
	res.Conflicts = sortedKeys(conflictSet)
	return res, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
