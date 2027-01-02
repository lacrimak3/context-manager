package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const (
	libraryRoot         = "skills"
	ownRoot             = "skills/own"
	skillDepth          = 6
	skillFileSize       = 1 << 20
	skillBundleMaxTotal = 8 << 20
)

type SkillEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Skill   *Skill `json:"skill,omitempty"`
	Skills  int    `json:"skills"`
	Enabled int    `json:"enabled"`
	Size    int64  `json:"size,omitempty"`
	URL     string `json:"url,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Update  string `json:"update,omitempty"`
}

type SkillFolder struct {
	Path    string       `json:"path"`
	Source  string       `json:"source,omitempty"`
	Own     bool         `json:"own"`
	URL     string       `json:"url,omitempty"`
	Missing bool         `json:"missing,omitempty"`
	Skill   *Skill       `json:"skill,omitempty"`
	Update  *SkillUpdate `json:"update,omitempty"`
	Entries []SkillEntry `json:"entries"`
	Skills  []Skill      `json:"skills"`
}

type SkillFile struct {
	Path     string         `json:"path"`
	Name     string         `json:"name"`
	Source   string         `json:"source"`
	Content  string         `json:"content,omitempty"`
	Binary   bool           `json:"binary,omitempty"`
	Markdown bool           `json:"markdown,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
	Body     string         `json:"body,omitempty"`
}

func skillLocation(rel string) (source string, ok bool) {
	if !cleanRelative(rel) {
		return "", false
	}
	if rel == ownRoot || strings.HasPrefix(rel, ownRoot+"/") {
		return "own", true
	}
	parts := strings.SplitN(rel, "/", 4)
	if len(parts) >= 3 && parts[0] == libraryRoot && parts[1] == "vendor" && sourceName.MatchString(parts[2]) {
		return parts[2], true
	}
	return "", false
}

func sourceRoot(source string) string {
	if source == "own" {
		return ownRoot
	}
	return "skills/vendor/" + source
}

func (h Home) skillTarget(rel string) (string, string, error) {
	source, ok := skillLocation(rel)
	if !ok {
		return "", "", ErrInvalidPath
	}
	target := h.path(rel)
	if source != "own" {
		root, err := filepath.EvalSymlinks(h.path(sourceRoot(source)))
		if err != nil {
			return "", "", ErrNotFound
		}
		real, err := filepath.EvalSymlinks(target)
		if err != nil {
			return "", "", ErrNotFound
		}
		if inside, err := filepath.Rel(root, real); err != nil || inside == ".." || strings.HasPrefix(inside, ".."+string(filepath.Separator)) {
			return "", "", ErrInvalidPath
		}
	}
	return target, source, nil
}

func hiddenEntry(name string) bool { return strings.HasPrefix(name, ".") || name == "node_modules" }

func below(skillPath, folder string) bool {
	return skillPath == folder || strings.HasPrefix(skillPath, folder+"/")
}

func (h Home) SkillBrowse(rel string) (*SkillFolder, error) {
	return h.SkillBrowseForDevice(rel, HostDeviceID)
}

func (h Home) SkillBrowseForDevice(rel, deviceID string) (*SkillFolder, error) {
	if strings.TrimSpace(rel) == "" {
		rel = libraryRoot
	}
	sources, err := h.SkillsForDevice(deviceID)
	if err != nil {
		return nil, err
	}
	var devCfg DeviceSkillsConfig
	hasDevCfg := false
	if strings.TrimSpace(deviceID) != "" {
		if dev, _, derr := h.DeviceConfig(deviceID); derr == nil {
			devCfg = dev.Skills
			hasDevCfg = true
		}
	}
	updates, err := h.SkillUpdates()
	if err != nil {
		return nil, err
	}
	all := []Skill{}
	for _, source := range sources {
		all = append(all, source.Skills...)
	}
	count := func(folder string) (total, enabled int, skills []Skill) {
		skills = []Skill{}
		for _, skill := range all {
			if below(skill.Path, folder) {
				total++
				active := skill.Enabled
				if hasDevCfg {
					active = IsSkillActiveOnDevice(devCfg, skill.ID)
				}
				if active {
					enabled++
				}
				skills = append(skills, skill)
			}
		}
		return total, enabled, skills
	}
	folder := &SkillFolder{Path: rel, Entries: []SkillEntry{}}
	if rel == libraryRoot {
		for _, source := range sources {
			entry := SkillEntry{Name: source.Name, Path: sourceRoot(source.Name), Kind: "source", URL: source.URL, Missing: source.Missing}
			entry.Skills, entry.Enabled, _ = count(entry.Path)
			for _, update := range updates {
				if update.Source == source.Name {
					entry.Update = update.Kind
				}
			}
			folder.Entries = append(folder.Entries, entry)
		}
		_, _, folder.Skills = count(libraryRoot)
		return folder, nil
	}
	sourceName, ok := skillLocation(rel)
	if !ok {
		return nil, ErrInvalidPath
	}
	missing := false
	for _, source := range sources {
		if source.Name == sourceName {
			folder.URL, missing = source.URL, source.Missing
		}
	}
	if missing && rel == sourceRoot(sourceName) {
		folder.Source, folder.Missing, folder.Skills = sourceName, true, []Skill{}
		return folder, nil
	}
	dir, _, err := h.skillTarget(rel)
	if err != nil {
		return nil, err
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, ErrNotFound
	}
	folder.Source, folder.Own = sourceName, sourceName == "own"
	for i := range updates {
		if updates[i].Source == sourceName {
			folder.Update = &updates[i]
		}
	}
	byPath := map[string]*Skill{}
	for i := range all {
		byPath[all[i].Path] = &all[i]
	}
	folder.Skill = byPath[rel]
	_, _, folder.Skills = count(rel)
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, item := range items {
		if hiddenEntry(item.Name()) {
			continue
		}
		entry := SkillEntry{Name: item.Name(), Path: rel + "/" + item.Name(), Kind: "file"}

		var info os.FileInfo
		if item.Type()&os.ModeSymlink != 0 {
			target, _, err := h.skillTarget(entry.Path)
			if err != nil {
				continue
			}
			if info, err = os.Stat(target); err != nil {
				continue
			}
		} else if info, err = item.Info(); err != nil {
			continue
		}
		switch {
		case !info.IsDir():
			entry.Size = info.Size()
		case byPath[entry.Path] != nil:
			entry.Kind, entry.Skill = "skill", byPath[entry.Path]
		default:
			entry.Kind = "folder"
			entry.Skills, entry.Enabled, _ = count(entry.Path)
		}
		folder.Entries = append(folder.Entries, entry)
	}
	sort.SliceStable(folder.Entries, func(i, j int) bool {
		a, b := folder.Entries[i], folder.Entries[j]
		if (a.Kind == "file") != (b.Kind == "file") {
			return b.Kind == "file"
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return folder, nil
}

func (h Home) ReadSkillFile(rel string) (*SkillFile, error) {
	target, source, err := h.skillTarget(rel)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(target)
	if err != nil || info.IsDir() {
		return nil, ErrNotFound
	}
	file := &SkillFile{Path: rel, Name: path.Base(rel), Source: source}
	if info.Size() > skillFileSize {
		file.Binary = true
		return file, nil
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		return nil, err
	}
	if !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		file.Binary = true
		return file, nil
	}
	file.Content = string(raw)
	if isMarkdown(file.Name) {
		file.Markdown = true
		head, body := splitFrontmatter(file.Content)
		meta, _ := parseMeta(head)
		file.Meta = meta
		file.Body = body
	}
	return file, nil
}

func (h Home) insideSkill(rel string) bool {
	for p := rel; p != ownRoot && p != "."; p = path.Dir(p) {
		if _, err := os.Stat(h.path(p + "/SKILL.md")); err == nil {
			return true
		}
	}
	return false
}

func (h Home) SkillFolders() ([]string, error) {
	folders := []string{ownRoot}
	var walk func(rel string, level int)
	walk = func(rel string, level int) {
		if level >= skillDepth {
			return
		}
		items, _ := os.ReadDir(h.path(rel))
		for _, item := range items {
			child := rel + "/" + item.Name()
			if hiddenEntry(item.Name()) || !item.IsDir() || h.insideSkill(child) {
				continue
			}
			folders = append(folders, child)
			walk(child, level+1)
		}
	}
	walk(ownRoot, 0)
	sort.Strings(folders)
	return folders, nil
}

func (h Home) ownFolder(rel string) error {
	folders, err := h.SkillFolders()
	if err != nil {
		return err
	}
	if !contains(folders, rel) {
		return errf("내 스킬의 폴더를 지정하세요: %s", rel)
	}
	return nil
}

func validFolderName(name string) bool {
	return strings.TrimSpace(name) == name && name != "" && !strings.ContainsAny(name, `/\:*?"<>|`) && !hiddenEntry(name)
}

func (h Home) SkillMkdir(rel string) error {
	if !validFolderName(path.Base(rel)) {
		return errf("폴더 이름에는 '/', '\\', ':', '*', '?', '\"', '<', '>', '|'를 쓸 수 없고 '.'으로 시작할 수 없습니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := h.ownFolder(path.Dir(rel)); err != nil {
		return err
	}
	if err := os.Mkdir(h.path(rel), 0755); errors.Is(err, os.ErrExist) {
		return errf("같은 이름의 항목이 이미 있습니다: %s", path.Base(rel))
	} else if err != nil {
		return err
	}
	return nil
}

func (h Home) SkillRmdir(rel string) error {
	if rel == ownRoot {
		return errf("내 스킬 폴더 자체는 지울 수 없습니다")
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := h.ownFolder(rel); err != nil {
		return err
	}
	if items, err := os.ReadDir(h.path(rel)); err != nil {
		return err
	} else if len(items) > 0 {
		return errf("비어 있는 폴더만 지울 수 있습니다")
	}
	return os.Remove(h.path(rel))
}

func (h Home) SkillMove(from, to string) (string, error) {
	if source, ok := skillLocation(from); !ok || source != "own" || from == ownRoot {
		return "", errf("내 스킬이나 그 폴더만 옮길 수 있습니다: %s", from)
	}
	unlock, err := h.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if _, err := os.Lstat(h.path(from)); err != nil {
		return "", ErrNotFound
	}
	if h.insideSkill(path.Dir(from)) {
		return "", errf("스킬 안의 파일은 옮길 수 없습니다: %s", from)
	}
	if info, err := os.Stat(h.path(from)); err != nil || !info.IsDir() {
		return "", errf("스킬이나 폴더만 옮길 수 있습니다: %s", from)
	}
	if err := h.ownFolder(to); err != nil {
		return "", err
	}
	if below(to, from) {
		return "", errf("폴더를 그 안으로 옮길 수 없습니다")
	}
	if path.Dir(from) == to {
		return "", errf("이미 그 폴더에 있습니다")
	}
	destination := to + "/" + path.Base(from)
	if _, err := os.Lstat(h.path(destination)); err == nil {
		return "", errf("옮길 폴더에 같은 이름의 항목이 이미 있습니다: %s", path.Base(from))
	}
	pending, err := h.Pending()
	if err != nil {
		return "", err
	}
	for _, change := range pending {
		if below(change.Path, from) {
			return "", errf("%w. 검토를 기다리는 변경을 먼저 처리해 주세요", ErrConflict)
		}
	}
	tracked := h.Store().IsTracked(from)
	if err := os.Rename(h.path(from), h.path(destination)); err != nil {
		return "", err
	}
	if tracked {
		if err := h.commit("스킬 이동: "+from+" → "+destination, from, destination); err != nil {
			return "", err
		}
	}
	return destination, nil
}

func (h Home) ownSkillTaken(name string) bool {
	if _, err := os.Lstat(h.path(ownRoot + "/" + name)); err == nil {
		return true
	}
	for _, dir := range skillDirs(h.path(ownRoot), skillDepth) {
		if filepath.Base(dir) == name {
			return true
		}
	}
	return false
}

type SkillManifestEntry struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Files  map[string]string `json:"files"`
}

type SkillBundleItem struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Files  map[string][]byte `json:"files"`
}

type SkillUploadRequest struct {
	Name    string            `json:"name"`
	Files   map[string][]byte `json:"files"`
	Replace bool              `json:"replace,omitempty"`
}

func collectSkillDirFiles(root string, includeContents bool) (map[string]string, map[string][]byte, error) {
	hashes := map[string]string{}
	var contents map[string][]byte
	if includeContents {
		contents = map[string][]byte{}
	}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p != root && hiddenEntry(d.Name()) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		hashes[rel] = hex.EncodeToString(sum[:])
		if includeContents {
			contents[rel] = raw
		}
		return nil
	})
	return hashes, contents, err
}

func (h Home) SkillManifest() ([]SkillManifestEntry, error) {
	sources, err := h.CatalogSkills()
	if err != nil {
		return nil, err
	}
	out := []SkillManifestEntry{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			if sk.Problem != "" {
				continue
			}
			hashes, _, err := collectSkillDirFiles(h.path(sk.Path), false)
			if err != nil {
				return nil, err
			}
			out = append(out, SkillManifestEntry{
				ID:     sk.ID,
				Name:   sk.Name,
				Source: sk.Source,
				Files:  hashes,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (h Home) SkillBundle(ids []string) ([]SkillBundleItem, error) {
	sources, err := h.CatalogSkills()
	if err != nil {
		return nil, err
	}
	want := make(map[string]bool, len(ids))
	for _, id := range ids {
		want[id] = true
	}
	out := []SkillBundleItem{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			if !want[sk.ID] {
				continue
			}
			_, contents, err := collectSkillDirFiles(h.path(sk.Path), true)
			if err != nil {
				return nil, err
			}
			out = append(out, SkillBundleItem{
				ID:     sk.ID,
				Name:   sk.Name,
				Source: sk.Source,
				Files:  contents,
			})
		}
	}
	return out, nil
}

func validSkillUploadPath(rel string) bool {
	if !cleanRelative(rel) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if hiddenEntry(part) {
			return false
		}
	}
	return true
}

func (h Home) SkillUpload(req SkillUploadRequest) (Skill, error) {
	name := strings.TrimSpace(req.Name)
	if !skillName.MatchString(name) || len(name) > 64 {
		return Skill{}, errf("스킬 이름에는 영문 소문자, 숫자, '-'를 사용하세요: %s", req.Name)
	}
	if len(req.Files) == 0 {
		return Skill{}, errf("업로드할 스킬 파일이 없습니다")
	}
	skillRaw, hasSkillMD := req.Files["SKILL.md"]
	if !hasSkillMD {
		return Skill{}, errf("SKILL.md 파일이 필요합니다")
	}
	totalBytes := 0
	paths := make([]string, 0, len(req.Files))
	for rel, data := range req.Files {
		if !validSkillUploadPath(rel) {
			return Skill{}, errf("%w: 올바르지 않은 스킬 파일 경로입니다: %s", ErrInvalidPath, rel)
		}
		if len(data) > skillFileSize {
			return Skill{}, errf("스킬 파일 크기는 1MiB를 넘을 수 없습니다: %s", rel)
		}
		totalBytes += len(data)
		if totalBytes > skillBundleMaxTotal {
			return Skill{}, errf("스킬 전체 크기는 8MiB를 넘을 수 없습니다")
		}
		paths = append(paths, rel)
	}
	sort.Strings(paths)

	if !utf8.Valid(skillRaw) || strings.ContainsRune(string(skillRaw), 0) {
		return Skill{}, errf("SKILL.md는 UTF-8 텍스트여야 합니다")
	}
	head, _ := splitFrontmatter(string(skillRaw))
	if strings.TrimSpace(head) == "" {
		return Skill{}, errf("SKILL.md 프론트매터가 없습니다")
	}
	meta, err := parseMeta(head)
	if err != nil {
		return Skill{}, errf("SKILL.md 속성을 읽을 수 없습니다: %v", err)
	}
	if metaText(meta, "description") == "" {
		return Skill{}, errf("SKILL.md에 description 속성이 필요합니다")
	}
	if fmName := metaText(meta, "name"); fmName != "" && fmName != name {
		return Skill{}, errf("SKILL.md의 name(%s)이 스킬 이름(%s)과 다릅니다", fmName, name)
	}

	unlock, err := h.Lock()
	if err != nil {
		return Skill{}, err
	}
	defer unlock()

	destRel := ownRoot + "/" + name
	existingRels := []string{}
	if _, err := os.Lstat(h.path(destRel)); err == nil {
		existingRels = append(existingRels, destRel)
	}
	for _, dir := range skillDirs(h.path(ownRoot), skillDepth) {
		if filepath.Base(dir) == name {
			if rel, rerr := filepath.Rel(h.Dir, dir); rerr == nil {
				existingRels = appendUnique(existingRels, filepath.ToSlash(rel))
			}
		}
	}
	if len(existingRels) > 0 && !req.Replace {
		return Skill{}, errf("%w: 같은 이름의 내 스킬이 이미 있습니다: own/%s", ErrConflict, name)
	}

	if err := os.MkdirAll(h.state(""), 0755); err != nil {
		return Skill{}, err
	}
	stageDir, err := os.MkdirTemp(h.state(""), "skill-upload-*")
	if err != nil {
		return Skill{}, err
	}
	defer os.RemoveAll(stageDir)

	for _, rel := range paths {
		full := filepath.Join(stageDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
			return Skill{}, err
		}
		if err := os.WriteFile(full, req.Files[rel], 0644); err != nil {
			return Skill{}, err
		}
	}
	if err := os.MkdirAll(h.path(ownRoot), 0755); err != nil {
		return Skill{}, err
	}
	for _, rel := range existingRels {
		if err := os.RemoveAll(h.path(rel)); err != nil {
			return Skill{}, err
		}
	}
	if err := os.Rename(stageDir, h.path(destRel)); err != nil {
		return Skill{}, err
	}
	commitPaths := append([]string{destRel}, existingRels...)
	commitPaths = uniqueSortedStrings(commitPaths)
	if err := h.commit("스킬 업로드: own/"+name, commitPaths...); err != nil {
		return Skill{}, err
	}

	sources, err := h.CatalogSkills()
	if err != nil {
		return Skill{}, err
	}
	wantID := "own/" + name
	for _, src := range sources {
		for _, sk := range src.Skills {
			if sk.ID == wantID {
				return sk, nil
			}
		}
	}
	return Skill{ID: wantID, Name: name, Source: "own", Path: destRel}, nil
}
