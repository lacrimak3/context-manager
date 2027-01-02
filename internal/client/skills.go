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
	"sync"
	"time"

	"ctm/internal/api"
	"github.com/gofrs/flock"
)

var syncSkillsMu sync.Mutex

type DeployedSkillState struct {
	SkillID   string            `json:"skill_id"`
	SkillName string            `json:"skill_name"`
	Files     map[string]string `json:"files"`
}

type SkillSyncResult struct {
	Added          []string `json:"added"`
	Updated        []string `json:"updated"`
	Removed        []string `json:"removed"`
	Unchanged      []string `json:"unchanged,omitempty"`
	Conflicts      []string `json:"conflicts"`
	SkippedTargets []string `json:"skipped_targets,omitempty"`
}

type SkillTarget struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	Custom bool   `json:"custom,omitempty"`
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

func classifyTargetKey(absPath string, used map[string]bool) (string, bool) {
	slash := strings.ToLower(filepath.ToSlash(filepath.Clean(absPath)))
	switch {
	case strings.HasSuffix(slash, "/.agents/skills") && !used["agents"]:
		return "agents", false
	case strings.HasSuffix(slash, "/.claude/skills") && !used["claude"]:
		return "claude", false
	case strings.HasSuffix(slash, "/.gemini/config/skills") && !used["gemini"]:
		return "gemini", false
	default:
		return filepath.Clean(absPath), true
	}
}

func SkillTargetList() ([]SkillTarget, error) {
	if value, ok := os.LookupEnv("CTM_SKILL_TARGETS"); ok {
		parts := filepath.SplitList(value)
		out := make([]SkillTarget, 0, len(parts))
		used := map[string]bool{}
		for _, p := range parts {
			trimmed := strings.TrimSpace(p)
			if trimmed == "" {
				continue
			}
			abs, err := expandAbsPath(trimmed)
			if err != nil {
				return nil, err
			}
			key, custom := classifyTargetKey(abs, used)
			used[key] = true
			out = append(out, SkillTarget{Key: key, Path: abs, Custom: custom})
		}
		return out, nil
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return []SkillTarget{
		{Key: "agents", Path: filepath.Join(user, ".agents", "skills")},
		{Key: "claude", Path: filepath.Join(user, ".claude", "skills")},
		{Key: "gemini", Path: filepath.Join(user, ".gemini", "config", "skills")},
	}, nil
}

func SkillTargets() ([]string, error) {
	list, err := SkillTargetList()
	if err != nil {
		return nil, err
	}
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Path
	}
	return out, nil
}

func ResolveTargetKey(input string) (string, error) {
	trimmed := strings.TrimSpace(input)
	if trimmed == "" {
		return "", nil
	}
	list, err := SkillTargetList()
	if err != nil {
		return "", err
	}
	for _, t := range list {
		if t.Key == trimmed {
			return t.Key, nil
		}
	}
	if abs, err := expandAbsPath(trimmed); err == nil {
		clean := filepath.Clean(abs)
		for _, t := range list {
			if filepath.Clean(t.Path) == clean {
				return t.Key, nil
			}
		}
	}
	return "", fmt.Errorf("등록되지 않은 스킬 설치 위치입니다: %s", trimmed)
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

func SyncSkills(ctx context.Context, c *api.Client, replace bool) (*SkillSyncResult, error) {
	dev, err := c.DeviceSkills(ctx, "")
	if err != nil {
		return nil, err
	}
	return SyncSkillsWithConfig(ctx, c, dev.ID, dev.Skills, nil, replace, false)
}

func SyncSkillsWithConfig(
	ctx context.Context,
	c *api.Client,
	devID string,
	cfg api.DeviceSkillsConfig,
	manifest []api.SkillManifestEntry,
	replace bool,
	strictConflicts bool,
) (*SkillSyncResult, error) {
	syncSkillsMu.Lock()
	defer syncSkillsMu.Unlock()

	stateFile, err := skillsStatePath()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(stateFile), 0700); err != nil {
		return nil, err
	}
	fileLock := flock.New(filepath.Join(filepath.Dir(stateFile), "skills-sync.lock"))
	if err := fileLock.Lock(); err != nil {
		return nil, err
	}
	defer func() { _ = fileLock.Unlock() }()

	if manifest == nil {
		manifest, err = c.SkillManifest(ctx)
		if err != nil {
			return nil, err
		}
	}
	targets, err := SkillTargetList()
	if err != nil {
		return nil, err
	}
	stateFile, state, err := loadSkillsState()
	if err != nil {
		return nil, err
	}

	normCfg := api.NormalizeDeviceSkillsConfig(cfg)
	catalogByID := make(map[string]api.SkillManifestEntry, len(manifest))
	for _, entry := range manifest {
		catalogByID[entry.ID] = entry
	}

	targetKeys := make(map[string]bool, len(targets))
	for _, t := range targets {
		targetKeys[t.Key] = true
	}
	skippedSet := map[string]bool{}
	for k := range normCfg.Targets {
		if !targetKeys[k] {
			skippedSet[k] = true
		}
	}

	wantedByTarget := make(map[string][]api.SkillManifestEntry, len(targets))
	wantedNameByTarget := make(map[string]map[string]api.SkillManifestEntry, len(targets))
	for _, t := range targets {
		effIDs := api.EffectiveTargetSkills(normCfg, t.Key)
		entries := make([]api.SkillManifestEntry, 0, len(effIDs))
		byName := make(map[string]api.SkillManifestEntry, len(effIDs))
		for _, id := range effIDs {
			entry, ok := catalogByID[id]
			if !ok {
				continue
			}
			if other, dup := byName[entry.Name]; dup && other.ID != entry.ID {
				return nil, &api.Error{
					Code:    api.CodeSkillConflict,
					Message: fmt.Sprintf("같은 위치(%s)에 같은 이름의 스킬이 둘 켜져 있습니다: %s (%s, %s)", t.Key, entry.Name, other.ID, entry.ID),
				}
			}
			byName[entry.Name] = entry
			entries = append(entries, entry)
		}
		wantedByTarget[t.Key] = entries
		wantedNameByTarget[t.Key] = byName
	}

	res := &SkillSyncResult{
		Added:          []string{},
		Updated:        []string{},
		Removed:        []string{},
		Unchanged:      []string{},
		Conflicts:      []string{},
		SkippedTargets: sortedKeys(skippedSet),
	}

	type pendingRemoval struct {
		target  string
		dest    string
		skillID string
		backup  bool
		missing bool
	}
	type pendingWrite struct {
		target string
		dest   string
		entry  api.SkillManifestEntry
		isNew  bool
		backup bool
	}

	needFetch := map[string]bool{}
	pendingRemovals := []pendingRemoval{}
	pendingWrites := []pendingWrite{}
	unchangedStates := map[string]DeployedSkillState{}

	addedSet := map[string]bool{}
	updatedSet := map[string]bool{}
	removedSet := map[string]bool{}
	unchangedSet := map[string]bool{}
	conflictSet := map[string]bool{}

	for _, t := range targets {
		cleanTarget := filepath.Clean(t.Path)
		prefix := cleanTarget + string(filepath.Separator)
		wantedByName := wantedNameByTarget[t.Key]

		for dest, st := range state {
			if !strings.HasPrefix(filepath.Clean(dest), prefix) {
				continue
			}
			if _, stillWanted := wantedByName[st.SkillName]; stillWanted {
				continue
			}
			localHashes, err := hashLocalDir(dest)
			if err != nil {
				if os.IsNotExist(err) {
					pendingRemovals = append(pendingRemovals, pendingRemoval{target: cleanTarget, dest: dest, skillID: st.SkillID, missing: true})
					continue
				}
				return nil, err
			}
			modified := !hashMapsEqual(localHashes, st.Files)
			if modified && !replace {
				conflictSet[dest] = true
				continue
			}
			pendingRemovals = append(pendingRemovals, pendingRemoval{
				target:  cleanTarget,
				dest:    dest,
				skillID: st.SkillID,
				backup:  modified && replace,
			})
		}

		for _, entry := range wantedByTarget[t.Key] {
			dest := filepath.Join(cleanTarget, entry.Name)
			st, managed := state[dest]
			_, statErr := os.Lstat(dest)
			exists := statErr == nil

			if !exists {
				needFetch[entry.ID] = true
				pendingWrites = append(pendingWrites, pendingWrite{target: cleanTarget, dest: dest, entry: entry, isNew: true})
				continue
			}

			if !managed {
				if !replace {
					conflictSet[dest] = true
					continue
				}
				needFetch[entry.ID] = true
				pendingWrites = append(pendingWrites, pendingWrite{target: cleanTarget, dest: dest, entry: entry, isNew: true, backup: true})
				continue
			}

			localHashes, err := hashLocalDir(dest)
			if err != nil {
				return nil, err
			}
			if st.SkillID == entry.ID && hashMapsEqual(localHashes, entry.Files) {
				st.Files = entry.Files
				unchangedStates[dest] = st
				unchangedSet[entry.ID] = true
				continue
			}
			modified := !hashMapsEqual(localHashes, st.Files)
			if modified && !replace {
				conflictSet[dest] = true
				continue
			}
			needFetch[entry.ID] = true
			pendingWrites = append(pendingWrites, pendingWrite{
				target: cleanTarget,
				dest:   dest,
				entry:  entry,
				isNew:  st.SkillID != entry.ID,
				backup: modified && replace,
			})
		}
	}

	if strictConflicts && !replace && len(conflictSet) > 0 {
		res.Conflicts = sortedKeys(conflictSet)
		return res, &api.Error{
			Code:      api.CodeConflict,
			Message:   "로컬에 수정되었거나 관리되지 않는 스킬이 있어 반영할 수 없습니다",
			Conflicts: res.Conflicts,
		}
	}

	var byID map[string]api.SkillBundleItem
	if len(needFetch) > 0 {
		ids := sortedKeys(needFetch)
		bundles, err := c.SkillBundle(ctx, ids)
		if err != nil {
			return nil, err
		}
		byID = make(map[string]api.SkillBundleItem, len(bundles))
		for _, b := range bundles {
			byID[b.ID] = b
		}
	}

	for dest, st := range unchangedStates {
		state[dest] = st
	}

	for _, pr := range pendingRemovals {
		if pr.missing {
			delete(state, pr.dest)
			continue
		}
		if pr.backup {
			if _, err := backupSkillPath(stateFile, pr.target, filepath.Base(pr.dest)); err != nil {
				return nil, err
			}
		} else {
			if err := os.RemoveAll(pr.dest); err != nil {
				return nil, err
			}
		}
		delete(state, pr.dest)
		removedSet[pr.skillID] = true
	}

	for _, pw := range pendingWrites {
		b, ok := byID[pw.entry.ID]
		if !ok {
			continue
		}
		if pw.backup {
			if _, statErr := os.Lstat(pw.dest); statErr == nil {
				if _, err := backupSkillPath(stateFile, pw.target, pw.entry.Name); err != nil {
					return nil, err
				}
			}
		}
		if err := writeSkillBundle(pw.dest, b.Files); err != nil {
			return nil, err
		}
		state[pw.dest] = DeployedSkillState{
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

	if len(pendingRemovals) > 0 || len(pendingWrites) > 0 || len(unchangedStates) > 0 {
		if err := writeJSONFile(stateFile, state, 0644); err != nil {
			return nil, err
		}
	}
	res.Added = sortedKeys(addedSet)
	res.Updated = sortedKeys(updatedSet)
	res.Removed = sortedKeys(removedSet)
	res.Unchanged = sortedKeys(unchangedSet)
	res.Conflicts = sortedKeys(conflictSet)
	if len(res.Conflicts) == 0 {
		_, _ = c.MarkDeviceSynced(ctx, devID, time.Now().UTC())
	}
	return res, nil
}

func SkillSyncStatus(cfg api.DeviceSkillsConfig, manifest []api.SkillManifestEntry) (map[string]bool, error) {
	targets, err := SkillTargetList()
	if err != nil {
		return nil, err
	}
	_, state, err := loadSkillsState()
	if err != nil {
		return nil, err
	}
	norm := api.NormalizeDeviceSkillsConfig(cfg)
	synced := make(map[string]bool, len(manifest))
	for _, entry := range manifest {
		inSync := true
		for _, t := range targets {
			eff := api.EffectiveTargetSkills(norm, t.Key)
			wantHere := false
			for _, id := range eff {
				if id == entry.ID {
					wantHere = true
					break
				}
			}
			dest := filepath.Join(filepath.Clean(t.Path), entry.Name)
			st, managed := state[dest]
			if wantHere {
				if !managed || st.SkillID != entry.ID {
					inSync = false
					break
				}
				localHashes, err := hashLocalDir(dest)
				if err != nil || !hashMapsEqual(localHashes, entry.Files) {
					inSync = false
					break
				}
			} else if managed && st.SkillID == entry.ID {
				if _, err := os.Lstat(dest); err == nil {
					inSync = false
					break
				}
			}
		}
		synced[entry.ID] = inSync
	}
	return synced, nil
}

func PushSkill(ctx context.Context, c *api.Client, dir, explicitName string, replace bool) (*api.Skill, error) {
	absDir, err := absBindingPath(dir)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(absDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("경로가 존재하지 않습니다: %s", absDir)
		}
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("디렉터리가 아닙니다: %s", absDir)
	}
	skillMD := filepath.Join(absDir, "SKILL.md")
	mdInfo, err := os.Stat(skillMD)
	if err != nil || mdInfo.IsDir() {
		return nil, fmt.Errorf("SKILL.md를 찾을 수 없습니다: %s", absDir)
	}
	files := map[string][]byte{}
	err = filepath.WalkDir(absDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p != absDir && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(absDir, p)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = raw
		return nil
	})
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(explicitName)
	if name == "" {
		name = filepath.Base(absDir)
	}
	sk, err := c.SkillUpload(ctx, api.SkillUploadRequest{
		Name:    name,
		Files:   files,
		Replace: replace,
	})
	if err != nil {
		return nil, err
	}
	return &sk, nil
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
