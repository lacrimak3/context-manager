package core

import (
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var itoa = strconv.Itoa

var ErrSkillConflict = errors.New("같은 이름의 항목이 이미 있어 켜지 못했습니다")

type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Enabled     bool   `json:"enabled"`
	Problem     string `json:"problem,omitempty"`
}

type SkillSource struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	URL     string  `json:"url,omitempty"`
	Missing bool    `json:"missing,omitempty"`
	Skills  []Skill `json:"skills"`
}

type SkillUpdate struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Behind int    `json:"behind,omitempty"`
	Log    string `json:"log,omitempty"`
	Stat   string `json:"stat,omitempty"`
}

type sourceConfig struct {
	URL       string `json:"url"`
	Dismissed string `json:"dismissed,omitempty"`
}

type skillConfig struct {
	Sources map[string]sourceConfig `json:"sources"`
	Enabled []string                `json:"enabled"`
}

const skillConfigPath = "skills/skills.json"

func (h Home) skillConfig() (*skillConfig, error) {
	config := &skillConfig{Sources: map[string]sourceConfig{}, Enabled: []string{}}
	raw, err := os.ReadFile(h.path(skillConfigPath))
	if os.IsNotExist(err) {
		return config, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, config); err != nil {
		return nil, errf("스킬 설정을 읽을 수 없습니다: %v", err)
	}
	if config.Sources == nil {
		config.Sources = map[string]sourceConfig{}
	}
	return config, nil
}

func (h Home) saveSkillConfig(config *skillConfig) error {
	sort.Strings(config.Enabled)
	raw, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(h.path(skillConfigPath), string(raw)+"\n"); err != nil {
		return err
	}
	return h.commit("스킬 설정 변경", skillConfigPath)
}

func readSkill(dir string) (name, description, problem string) {
	raw, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return "", "", "SKILL.md를 읽을 수 없습니다"
	}
	head, _ := splitFrontmatter(string(raw))
	meta, err := parseMeta(head)
	if err != nil {
		if meta = plainMeta(head); metaText(meta, "name") == "" {
			return "", "", "SKILL.md 속성을 읽을 수 없습니다"
		}
	}
	name, description = metaText(meta, "name"), metaText(meta, "description")
	if description == "" {
		problem = "description이 없습니다"
	}
	return name, shorten(description, 300), problem
}

func plainMeta(head string) map[string]any {
	meta := map[string]any{}
	for _, line := range strings.Split(head, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || key == "" || strings.TrimLeft(key, " \t") != key || strings.ContainsAny(key, " \t") {
			continue
		}
		value = strings.TrimSpace(value)
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		meta[key] = value
	}
	return meta
}

func skillDirs(root string, depth int) []string {
	found := []string{}
	var walk func(dir string, level int)
	walk = func(dir string, level int) {
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if entry.Name() == "SKILL.md" && !entry.IsDir() {
				found = append(found, dir)
				return
			}
		}
		if level >= depth {
			return
		}
		for _, entry := range entries {
			name, path := entry.Name(), filepath.Join(dir, entry.Name())
			if hiddenEntry(name) {
				continue
			}
			isDir := entry.IsDir()

			if entry.Type()&os.ModeSymlink != 0 {
				info, err := os.Stat(path)
				isDir = err == nil && info.IsDir()
			}
			if isDir {
				walk(path, level+1)
			}
		}
	}
	walk(root, 0)
	sort.Strings(found)
	return found
}

func (h Home) Skills() ([]SkillSource, error) {
	config, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	sources := []SkillSource{{Name: "own", Kind: "own"}}
	vendors, _ := os.ReadDir(h.path("skills/vendor"))
	seen := map[string]bool{}
	for _, entry := range vendors {
		if entry.IsDir() && !strings.HasPrefix(entry.Name(), ".") {
			seen[entry.Name()] = true
			sources = append(sources, SkillSource{Name: entry.Name(), Kind: "vendor", URL: config.Sources[entry.Name()].URL})
		}
	}
	for name, source := range config.Sources {
		if !seen[name] {
			sources = append(sources, SkillSource{Name: name, Kind: "vendor", URL: source.URL, Missing: true})
		}
	}
	sort.SliceStable(sources[1:], func(i, j int) bool { return sources[1+i].Name < sources[1+j].Name })
	for i := range sources {
		source := &sources[i]
		source.Skills = []Skill{}
		root, depth := h.path("skills/vendor/"+source.Name), skillDepth
		if source.Kind == "own" {
			root, depth = h.path(ownRoot), skillDepth
		}
		names := map[string]bool{}
		for _, dir := range skillDirs(root, depth) {
			if dir == root {
				continue
			}
			rel, _ := filepath.Rel(h.Dir, dir)
			skill := Skill{Name: filepath.Base(dir), Source: source.Name, Path: filepath.ToSlash(rel)}
			skill.ID = source.Name + "/" + skill.Name
			_, skill.Description, skill.Problem = readSkill(dir)
			if names[skill.Name] {
				skill.Problem = "같은 이름의 스킬이 이 묶음에 또 있습니다"
			}
			names[skill.Name] = true
			skill.Enabled = contains(config.Enabled, skill.ID)
			source.Skills = append(source.Skills, skill)
		}
	}
	return sources, nil
}

func skillTargets() ([]string, error) {
	if value, ok := os.LookupEnv("CTM_SKILL_TARGETS"); ok {
		return filepath.SplitList(value), nil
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

func targetTag(target string) string {
	parent := filepath.Dir(filepath.Clean(target))
	name := filepath.Base(parent)
	if grand := filepath.Base(filepath.Dir(parent)); strings.HasPrefix(grand, ".") {
		return grand + "-" + name
	}
	return name
}

func (h Home) ownsLink(link string) bool {
	destination, err := os.Readlink(link)
	if err != nil {
		return false
	}
	if !filepath.IsAbs(destination) {
		destination = filepath.Join(filepath.Dir(link), destination)
	}
	rel, err := filepath.Rel(h.path("skills"), destination)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func (h Home) SkillSync(replace bool) ([]string, error) {
	sources, err := h.Skills()
	if err != nil {
		return nil, err
	}
	wanted := map[string]string{}
	for _, source := range sources {
		for _, skill := range source.Skills {
			if !skill.Enabled {
				continue
			}
			if other, ok := wanted[skill.Name]; ok {
				return nil, errf("같은 이름의 스킬이 둘 켜져 있습니다: %s (%s). 하나를 끄세요", skill.Name, other)
			}
			wanted[skill.Name] = h.path(skill.Path)
		}
	}
	targets, err := skillTargets()
	if err != nil {
		return nil, err
	}
	conflicts := []string{}
	for _, target := range targets {
		if err := os.MkdirAll(target, 0755); err != nil {
			return nil, err
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			link := filepath.Join(target, entry.Name())
			if entry.Type()&os.ModeSymlink == 0 || !h.ownsLink(link) {
				continue
			}
			if destination, _ := os.Readlink(link); wanted[entry.Name()] != destination {
				if err := os.Remove(link); err != nil {
					return nil, err
				}
			}
		}
		for name, destination := range wanted {
			link := filepath.Join(target, name)
			if _, err := os.Lstat(link); err == nil {
				if h.ownsLink(link) {
					continue
				}
				if !replace {
					conflicts = append(conflicts, link)
					continue
				}
				aside := h.state("replaced/" + time.Now().Format("20060102-150405") + "-" + targetTag(target) + "-" + name)
				if err := os.MkdirAll(filepath.Dir(aside), 0755); err != nil {
					return nil, err
				}
				if err := os.Rename(link, aside); err != nil {
					return nil, errf("기존 항목을 옮기지 못했습니다: %s: %v", link, err)
				}
			}
			if err := os.Symlink(destination, link); err != nil {
				return nil, err
			}
		}
	}
	sort.Strings(conflicts)
	return conflicts, nil
}

func matchSkills(sources []SkillSource, patterns []string) ([]Skill, error) {
	out := []Skill{}
	for _, pattern := range patterns {
		matched := []Skill{}
		for _, source := range sources {
			for _, skill := range source.Skills {
				if skill.ID == pattern || skill.Name == pattern || pattern == source.Name+"/*" {
					matched = append(matched, skill)
				}
			}
		}
		if len(matched) == 0 {
			return nil, errf("스킬을 찾을 수 없습니다: %s", pattern)
		}
		if len(matched) > 1 && !strings.HasSuffix(pattern, "/*") {
			ids := []string{}
			for _, skill := range matched {
				ids = append(ids, skill.ID)
			}
			return nil, errf("이름이 같은 스킬이 여러 개입니다. 묶음 이름을 붙여 지정하세요: %s", strings.Join(ids, ", "))
		}
		out = append(out, matched...)
	}
	return out, nil
}

func (h Home) SkillSet(patterns []string, on, replace bool) ([]Skill, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	sources, err := h.Skills()
	if err != nil {
		return nil, err
	}
	skills, err := matchSkills(sources, patterns)
	if err != nil {
		return nil, err
	}
	config, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	before := *config
	before.Enabled = append([]string{}, config.Enabled...)
	for _, skill := range skills {
		if on && skill.Problem != "" {
			return nil, errf("%s: %s", skill.ID, skill.Problem)
		}
		if on {
			config.Enabled = appendUnique(config.Enabled, skill.ID)
		} else {
			kept := []string{}
			for _, id := range config.Enabled {
				if id != skill.ID {
					kept = append(kept, id)
				}
			}
			config.Enabled = kept
		}
	}
	if err := h.saveSkillConfig(config); err != nil {
		return nil, err
	}
	conflicts, err := h.SkillSync(replace)
	if err == nil && len(conflicts) > 0 {
		err = errf("%w. 그 항목을 옮기고 켜려면 --replace를 붙이세요:\n  %s", ErrSkillConflict, strings.Join(conflicts, "\n  "))
	}
	if err != nil {
		_ = h.saveSkillConfig(&before)
		_, _ = h.SkillSync(false)
		return nil, err
	}
	return skills, nil
}

var sourceName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
var shorthand = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*/[A-Za-z0-9][A-Za-z0-9._-]*$`)
var skillName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

func (h Home) SkillAdd(url, name string) (*SkillSource, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return nil, errf("받아 올 저장소 주소를 지정하세요")
	}
	if _, err := os.Stat(url); err != nil && shorthand.MatchString(url) {
		if name == "" {
			name = strings.ReplaceAll(url, "/", "-")
		}
		url = "https://github.com/" + url + ".git"
	}
	if name == "" {
		name = strings.TrimSuffix(path.Base(strings.TrimRight(filepath.ToSlash(url), "/")), ".git")
	}
	if !sourceName.MatchString(name) || name == "own" {
		return nil, errf("묶음 이름에는 영문, 숫자, '.', '-', '_'를 사용하세요: %s", name)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	config, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	destination := h.path("skills/vendor/" + name)
	if _, err := os.Stat(destination); err == nil {
		return nil, errf("같은 이름의 묶음이 이미 있습니다: %s. --name으로 다른 이름을 지정하세요", name)
	}
	if _, _, err := runGit(h.path("skills/vendor"), nil, "clone", "-q", "--", url, name); err != nil {
		_ = os.RemoveAll(destination)
		return nil, errf("저장소를 받지 못했습니다: %v", err)
	}
	config.Sources[name] = sourceConfig{URL: url}
	if err := h.saveSkillConfig(config); err != nil {
		return nil, err
	}
	if _, err := h.CheckSkillUpdates(); err != nil {
		return nil, err
	}
	sources, err := h.Skills()
	if err != nil {
		return nil, err
	}
	for _, source := range sources {
		if source.Name == name {
			return &source, nil
		}
	}
	return nil, ErrNotFound
}

func (h Home) vendorDir(source string) (string, error) {
	if !sourceName.MatchString(source) {
		return "", errf("묶음 이름을 확인하세요: %s", source)
	}
	dir := h.path("skills/vendor/" + source)
	if _, err := os.Stat(dir); err != nil {
		return "", errf("받아 온 묶음이 아닙니다: %s", source)
	}
	return dir, nil
}

func (h Home) SkillRemove(source string) error {
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	config, err := h.skillConfig()
	if err != nil {
		return err
	}
	if _, known := config.Sources[source]; !known {
		if _, err := h.vendorDir(source); err != nil {
			return err
		}
	}
	kept := []string{}
	for _, id := range config.Enabled {
		if !strings.HasPrefix(id, source+"/") {
			kept = append(kept, id)
		}
	}
	config.Enabled = kept
	delete(config.Sources, source)
	if err := os.RemoveAll(h.path("skills/vendor/" + source)); err != nil {
		return err
	}
	if err := h.saveSkillConfig(config); err != nil {
		return err
	}
	if _, err := h.CheckSkillUpdates(); err != nil {
		return err
	}
	_, err = h.SkillSync(false)
	return err
}

func (h Home) SkillFetch(source string) ([]SkillUpdate, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	config, err := h.skillConfig()
	if err != nil {
		unlock()
		return nil, err
	}
	names := []string{source}
	if source == "" {
		names = names[:0]
		for name := range config.Sources {
			names = append(names, name)
		}
		sort.Strings(names)
	}
	for _, name := range names {
		dir := h.path("skills/vendor/" + name)
		if _, err := os.Stat(dir); os.IsNotExist(err) && config.Sources[name].URL != "" {
			_, _, err = runGit(h.path("skills/vendor"), nil, "clone", "-q", "--", config.Sources[name].URL, name)
			if err != nil {
				unlock()
				return nil, errf("%s: 저장소를 받지 못했습니다: %v", name, err)
			}
			continue
		}
		if _, err := h.vendorDir(name); err != nil {
			unlock()
			return nil, err
		}
		if _, _, err := runGit(dir, nil, "fetch", "-q"); err != nil {
			unlock()
			return nil, errf("%s: 새 버전을 확인하지 못했습니다: %v", name, err)
		}
	}
	unlock()
	if _, err := h.SkillSync(false); err != nil {
		return nil, err
	}
	return h.CheckSkillUpdates()
}

func gitText(dir string, args ...string) string {
	out, _, _ := runGit(dir, nil, args...)
	return strings.TrimSpace(out)
}

const skillUpdatesFile = "skill-updates.json"

func (h Home) SkillUpdates() ([]SkillUpdate, error) {
	raw, err := os.ReadFile(h.state(skillUpdatesFile))
	if os.IsNotExist(err) {
		return h.CheckSkillUpdates()
	}
	if err != nil {
		return nil, err
	}
	saved := []SkillUpdate{}
	if json.Unmarshal(raw, &saved) != nil {
		return h.CheckSkillUpdates()
	}
	updates := []SkillUpdate{}
	for _, update := range saved {
		if _, err := os.Stat(h.path("skills/vendor/" + update.Source)); err == nil {
			updates = append(updates, update)
		}
	}
	return updates, nil
}

func (h Home) CheckSkillUpdates() ([]SkillUpdate, error) {
	config, err := h.skillConfig()
	if err != nil {
		return nil, err
	}
	entries, _ := os.ReadDir(h.path("skills/vendor"))
	updates := []SkillUpdate{}
	for _, entry := range entries {
		dir := h.path("skills/vendor/" + entry.Name())
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
			continue
		}
		if gitText(dir, "status", "--porcelain") != "" {
			updates = append(updates, SkillUpdate{Source: entry.Name(), Kind: "modified", Stat: gitText(dir, "status", "--short")})
			continue
		}
		upstream := gitText(dir, "rev-parse", "-q", "--verify", "@{u}")
		behind, _ := strconv.Atoi(gitText(dir, "rev-list", "--count", "HEAD..@{u}"))
		if upstream == "" || behind == 0 || config.Sources[entry.Name()].Dismissed == upstream {
			continue
		}
		updates = append(updates, SkillUpdate{Source: entry.Name(), Kind: "update", Behind: behind,
			Log:  gitText(dir, "log", "--format=%s", "-n", "20", "HEAD..@{u}"),
			Stat: gitText(dir, "diff", "--stat", "HEAD", "@{u}")})
	}
	raw, err := json.Marshal(updates)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(h.state(""), 0755); err != nil {
		return nil, err
	}
	temp := h.state(skillUpdatesFile + ".tmp")
	if err := os.WriteFile(temp, raw, 0644); err != nil {
		return nil, err
	}
	return updates, os.Rename(temp, h.state(skillUpdatesFile))
}

func (h Home) SkillDiff(source string) (string, error) {
	dir, err := h.vendorDir(source)
	if err != nil {
		return "", err
	}
	if gitText(dir, "status", "--porcelain") != "" {
		out, _, err := runGit(dir, nil, "diff", "--no-color", "HEAD")
		return out, err
	}
	out, _, err := runGit(dir, nil, "diff", "--no-color", "HEAD", "@{u}")
	return out, err
}

func (h Home) SkillResolve(source, action string) error {
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	dir, err := h.vendorDir(source)
	if err != nil {
		return err
	}
	switch action {
	case "restore":
		if _, _, err := runGit(dir, nil, "checkout", "-q", "--", "."); err != nil {
			return err
		}
		_, _, err = runGit(dir, nil, "clean", "-qfd")
	case "apply":
		if gitText(dir, "status", "--porcelain") != "" {
			return errf("받아 온 스킬이 직접 수정돼 있습니다. 먼저 되돌리거나, 고쳐 쓸 스킬은 ctm skill fork로 복사하세요")
		}
		_, _, err = runGit(dir, nil, "merge", "-q", "--ff-only", "@{u}")
		if err != nil {
			_, _, err = runGit(dir, nil, "reset", "-q", "--hard", "@{u}")
		}
	case "dismiss":
		config, err := h.skillConfig()
		if err != nil {
			return err
		}
		entry := config.Sources[source]
		entry.Dismissed = gitText(dir, "rev-parse", "-q", "--verify", "@{u}")
		config.Sources[source] = entry
		if err := h.saveSkillConfig(config); err != nil {
			return err
		}
		_, err = h.CheckSkillUpdates()
		return err
	default:
		return errf("지원하지 않는 처리입니다: %s", action)
	}
	if err != nil {
		return err
	}
	if _, err := h.CheckSkillUpdates(); err != nil {
		return err
	}
	_, err = h.SkillSync(false)
	return err
}

func (h Home) SkillNew(name, description string) (string, error) {
	description = strings.Join(strings.Fields(description), " ")
	if !skillName.MatchString(name) || len(name) > 64 {
		return "", errf("스킬 이름에는 영문 소문자, 숫자, '-'를 사용하세요: %s", name)
	}
	if description == "" {
		return "", errf("--description에 무엇을 하는 스킬이고 언제 쓰는지 적으세요")
	}
	unlock, err := h.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	file := "skills/own/" + name + "/SKILL.md"
	if h.ownSkillTaken(name) {
		return "", errf("같은 이름의 스킬이 이미 있습니다: %s", name)
	}
	if err := writeFile(h.path(file), header([2]string{"name", name}, [2]string{"description", description})+"\n"); err != nil {
		return "", err
	}
	return h.path(file), h.commit("스킬 추가: "+name, file)
}

type SkillForkResult struct {
	Path     string `json:"path"`
	Absolute string `json:"absolute_path"`
}

func (h Home) SkillFork(pattern string) (SkillForkResult, error) {
	unlock, err := h.Lock()
	if err != nil {
		return SkillForkResult{}, err
	}
	sources, err := h.Skills()
	if err != nil {
		unlock()
		return SkillForkResult{}, err
	}
	skills, err := matchSkills(sources, []string{pattern})
	if err == nil && (len(skills) != 1 || skills[0].Source == "own") {
		err = errf("받아 온 스킬 하나를 지정하세요: %s", pattern)
	}
	if err != nil {
		unlock()
		return SkillForkResult{}, err
	}
	skill := skills[0]
	destination := "skills/own/" + skill.Name
	if h.ownSkillTaken(skill.Name) {
		unlock()
		return SkillForkResult{}, errf("같은 이름의 스킬이 이미 있습니다: own/%s", skill.Name)
	}
	if err := os.CopyFS(h.path(destination), os.DirFS(h.path(skill.Path))); err != nil {
		unlock()
		return SkillForkResult{}, err
	}
	err = h.commit("스킬 복사: "+skill.ID, destination)
	unlock()
	if err != nil {
		return SkillForkResult{}, err
	}
	if skill.Enabled {
		if _, err := h.SkillSet([]string{skill.ID}, false, false); err != nil {
			return SkillForkResult{}, err
		}
		if _, err := h.SkillSet([]string{"own/" + skill.Name}, true, false); err != nil {
			return SkillForkResult{}, err
		}
	}
	return SkillForkResult{Path: destination, Absolute: h.path(destination)}, nil
}
