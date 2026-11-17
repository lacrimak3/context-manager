package ctm

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

// The library is browsed like a file tree. Received sources stay exactly as
// they were received; only the user's own skills can be rearranged.

const (
	libraryRoot   = "skills"
	ownRoot       = "skills/own"
	skillDepth    = 6
	skillFileSize = 1 << 20
)

// SkillEntry is one item in a folder of the library.
type SkillEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Kind    string `json:"kind"` // source, folder, skill, file
	Skill   *Skill `json:"skill,omitempty"`
	Skills  int    `json:"skills"`
	Enabled int    `json:"enabled"`
	Size    int64  `json:"size,omitempty"`
	URL     string `json:"url,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Update  string `json:"update,omitempty"` // update, modified
}

// SkillFolder is what a folder of the library holds. A folder that is a
// skill carries the skill; every folder lists the skills below it.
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

// SkillFile is one file of the library.
type SkillFile struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Source  string `json:"source"`
	Content string `json:"content,omitempty"`
	Binary  bool   `json:"binary,omitempty"`
}

// skillLocation tells which source a library path belongs to.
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

// skillTarget resolves a library path. A received repository may contain
// links, so what they point to must stay inside that source.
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

// SkillBrowse lists one folder of the library. The library itself lists its
// sources.
func (h Home) SkillBrowse(rel string) (*SkillFolder, error) {
	sources, err := h.Skills()
	if err != nil {
		return nil, err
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
				if skill.Enabled {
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
		target, _, err := h.skillTarget(entry.Path)
		if err != nil {
			continue
		}
		info, err := os.Stat(target)
		if err != nil {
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

// ReadSkillFile returns one file of the library for reading.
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
	return file, nil
}

// insideSkill reports whether an own path is a skill or lies within one.
func (h Home) insideSkill(rel string) bool {
	for p := rel; p != ownRoot && p != "."; p = path.Dir(p) {
		if _, err := os.Stat(h.path(p + "/SKILL.md")); err == nil {
			return true
		}
	}
	return false
}

// SkillFolders lists the folders of the user's own skills that can hold
// skills: not a skill, not inside one, and not a link to elsewhere.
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

// SkillMkdir makes a folder for grouping the user's own skills. An empty
// folder holds no memory, so nothing is recorded until something is in it.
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

// SkillRmdir removes an empty folder from the user's own skills.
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

// SkillMove moves one of the user's own skills, or a folder of them, into
// another folder. The move is recorded at once because a person made it.
// Skills keep their names, so whatever was on stays on.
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
	tracked, err := h.git(nil, "--literal-pathspecs", "ls-files", "--", from)
	if err != nil {
		return "", err
	}
	if err := os.Rename(h.path(from), h.path(destination)); err != nil {
		return "", err
	}
	if strings.TrimSpace(tracked) != "" {
		if err := h.commit("스킬 이동: "+from+" → "+destination, from, destination); err != nil {
			return "", err
		}
	}
	_, err = h.SkillSync(false)
	return destination, err
}

// ownSkillTaken reports whether a new own skill of this name would clash.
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
