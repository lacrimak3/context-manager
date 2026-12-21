package store

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/gofrs/flock"
)

const (
	KnowledgeRoot = "knowledge"
	ignoreRules   = "/.ctm/\n/skills/vendor/\n"
)

type Store struct {
	Dir string
}

func Discover(explicit string) (Store, error) {
	dir := explicit
	if dir == "" {
		dir = os.Getenv("CTM_HOME")
	}
	if dir == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return Store{}, err
		}
		dir = filepath.Join(user, ".ctm", "home")
	}
	dir, err := ExpandHome(dir)
	if err != nil {
		return Store{}, err
	}
	dir, err = filepath.Abs(dir)
	return Store{Dir: dir}, err
}

func (s Store) Path(rel string) string {
	return filepath.Join(s.Dir, filepath.FromSlash(rel))
}

func (s Store) State(name string) string {
	return filepath.Join(s.Dir, ".ctm", filepath.FromSlash(name))
}

func (s Store) Open(initFiles func(Store) error) error {
	for _, dir := range []string{
		KnowledgeRoot + "/shared",
		KnowledgeRoot + "/workspaces",
		"skills/own",
		"skills/vendor",
		".ctm",
	} {
		if err := os.MkdirAll(s.Path(dir), 0755); err != nil {
			return err
		}
	}
	ignore := s.Path(".gitignore")
	current, err := os.ReadFile(ignore)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	missing := ""
	for _, rule := range strings.Split(strings.TrimSpace(ignoreRules), "\n") {
		if !strings.Contains("\n"+string(current)+"\n", "\n"+rule+"\n") {
			missing += rule + "\n"
		}
	}
	if missing != "" {
		if len(current) > 0 && !strings.HasSuffix(string(current), "\n") {
			missing = "\n" + missing
		}
		if err := os.WriteFile(ignore, append(current, missing...), 0644); err != nil {
			return err
		}
	}
	if _, err := os.Stat(s.Path(".git")); err == nil && missing != "" {
		unlock, err := s.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		return s.Commit("ctm 설정", ".gitignore")
	} else if os.IsNotExist(err) {
		unlock, err := s.Lock()
		if err != nil {
			return err
		}
		defer unlock()
		if _, err := os.Stat(s.Path(".git")); os.IsNotExist(err) {
			if initFiles != nil {
				if err := initFiles(s); err != nil {
					return err
				}
			}
			if _, err := s.Git(nil, "init", "-q", "-b", "main"); err != nil {
				return err
			}
			if _, err := s.Git(nil, "add", "-A"); err != nil {
				return err
			}
			if _, err := s.Git(nil, "commit", "-q", "--allow-empty", "-m", "ctm 시작"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s Store) Lock() (func(), error) {
	if err := os.MkdirAll(s.State(""), 0755); err != nil {
		return nil, err
	}
	lock := flock.New(s.State("lock"))
	if err := lock.Lock(); err != nil {
		return nil, err
	}
	return func() { _ = lock.Unlock() }, nil
}

func ValidateWorkspace(name string) error {
	valid := name != "" && name != "." && name != ".." && name != "shared" && name != "all"
	for _, r := range name {
		valid = valid && (unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '_')
	}
	if !valid {
		return errf("워크스페이스 이름에는 문자, 숫자, '-'와 '_'를 사용하세요: %s", name)
	}
	return nil
}

func SpaceRoot(space string) string {
	if space == "" {
		return KnowledgeRoot + "/shared"
	}
	return KnowledgeRoot + "/workspaces/" + space
}

func SpaceName(space string) string {
	if space == "" {
		return "shared"
	}
	return space
}

func (s Store) EnsureSpace(space string) error {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return err
		}
	}
	return os.MkdirAll(s.Path(SpaceRoot(space)), 0755)
}

func (s Store) Workspaces() ([]string, error) {
	seen := map[string]bool{}
	entries, err := os.ReadDir(s.Path(KnowledgeRoot + "/workspaces"))
	if err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	for _, entry := range entries {
		if entry.IsDir() && ValidateWorkspace(entry.Name()) == nil {
			seen[entry.Name()] = true
		}
	}
	out := make([]string, 0, len(seen))
	for name := range seen {
		out = append(out, name)
	}
	sort.Strings(out)
	return out, nil
}

type Scope struct {
	All    bool
	Spaces []string
}

func (sc Scope) Includes(space string) bool {
	return sc.All || contains(sc.Spaces, space)
}

func ParseScope(text string) (Scope, error) {
	scope := Scope{}
	for _, value := range strings.Split(text, ",") {
		value = strings.TrimSpace(value)
		switch value {
		case "all":
			scope.All = true
		case "shared":
			scope.Spaces = appendUnique(scope.Spaces, "")
		case "":
			return scope, errf("범위(scope)에 워크스페이스 이름, shared 또는 all을 지정하세요")
		default:
			if err := ValidateWorkspace(value); err != nil {
				return scope, err
			}
			scope.Spaces = appendUnique(scope.Spaces, value)
		}
	}
	if len(scope.Spaces) == 1 && scope.Spaces[0] != "" {
		scope.Spaces = append(scope.Spaces, "")
	}
	return scope, nil
}

func ParseSpace(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "shared" {
		return "", nil
	}
	if text == "" || text == "all" || strings.Contains(text, ",") {
		return "", errf("범위(scope)에 워크스페이스 하나 또는 shared를 지정하세요")
	}
	return text, ValidateWorkspace(text)
}

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func appendUnique(items []string, value string) []string {
	if contains(items, value) {
		return items
	}
	return append(items, value)
}

func IsReservedIndex(rel string) bool {
	if !strings.HasPrefix(rel, KnowledgeRoot+"/") {
		return false
	}
	return path.Base(rel) == "index.md"
}

func spaceOfPath(rel string) string {
	parts := strings.Split(rel, "/")
	if len(parts) >= 4 && parts[0] == KnowledgeRoot && parts[1] == "workspaces" && ValidateWorkspace(parts[2]) == nil {
		return parts[2]
	}
	return ""
}

func Locate(rel string) (space, rest string, ok bool) {
	parts := strings.Split(rel, "/")
	switch {
	case len(parts) >= 3 && parts[0] == KnowledgeRoot && parts[1] == "shared":
		if IsReservedIndex(rel) {
			return "", "", false
		}
		return "", strings.Join(parts[2:], "/"), true
	case len(parts) >= 4 && parts[0] == KnowledgeRoot && parts[1] == "workspaces" && ValidateWorkspace(parts[2]) == nil:
		if IsReservedIndex(rel) {
			return "", "", false
		}
		return parts[2], strings.Join(parts[3:], "/"), true
	}
	return "", "", false
}

func CleanRelative(rel string) bool {
	if rel == "" || strings.Contains(rel, "\\") || filepath.IsAbs(rel) {
		return false
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "" || part == ".." || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}

func IsMarkdown(rel string) bool {
	ext := strings.ToLower(path.Ext(rel))
	return ext == ".md" || ext == ".markdown"
}

func DocumentPath(rel string) bool {
	_, rest, ok := Locate(rel)
	return ok && rest != "" && CleanRelative(rel) && IsMarkdown(rel)
}

func ReadablePath(rel string) bool {
	return DocumentPath(rel) || (CleanRelative(rel) && IsReservedIndex(rel))
}

type Doc struct {
	Path    string         `json:"path"`
	Space   string         `json:"space"`
	IsIndex bool           `json:"is_index,omitempty"`
	Title   string         `json:"title"`
	Links   []string       `json:"links,omitempty"`
	Meta    map[string]any `json:"meta"`
	Lines   int            `json:"lines"`
	Base    string         `json:"base,omitempty"`
	MetaErr string         `json:"meta_error,omitempty"`

	Source string `json:"-"`
	Body   string `json:"-"`
}

func LineCount(source string) int {
	if source == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(source, "\n"), "\n") + 1
}

func Shorten(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

func ParseDoc(rel, source string) Doc {
	space := spaceOfPath(rel)
	header, body := SplitFrontmatter(source)
	meta, err := ParseMeta(header)
	doc := Doc{
		Path:    rel,
		Space:   space,
		IsIndex: IsReservedIndex(rel),
		Meta:    meta,
		Lines:   LineCount(source),
		Source:  source,
		Body:    body,
		Links:   ExtractLinks(rel, body),
	}
	if err != nil {
		doc.MetaErr = err.Error()
	}
	doc.Title = MetaText(meta, "title")
	if doc.Title == "" {
		fenced := false
		for _, line := range strings.Split(body, "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
				fenced = !fenced
			}
			if fenced || trimmed == "" {
				continue
			}
			if strings.HasPrefix(trimmed, "# ") {
				doc.Title = strings.TrimSpace(trimmed[2:])
				break
			}
		}
	}
	if doc.Title == "" {
		doc.Title = strings.TrimSuffix(path.Base(rel), path.Ext(rel))
	}
	return doc
}

func (s Store) WalkDocs() ([]string, error) {
	paths := []string{}
	base := s.Path(KnowledgeRoot)
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) && p == base {
				return filepath.SkipAll
			}
			return err
		}
		if p != base && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(s.Dir, p)
		if err != nil {
			return err
		}
		if rel = filepath.ToSlash(rel); DocumentPath(rel) {
			paths = append(paths, rel)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(paths)
	return paths, nil
}

func (s Store) Load(scope Scope) ([]Doc, error) {
	paths, err := s.WalkDocs()
	if err != nil {
		return nil, err
	}
	docs := []Doc{}
	for _, rel := range paths {
		space, _, ok := Locate(rel)
		if !ok || !scope.Includes(space) {
			continue
		}
		raw, err := os.ReadFile(s.Path(rel))
		if err != nil {
			return nil, err
		}
		source := string(raw)
		if !utf8.ValidString(source) {
			return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
		}
		docs = append(docs, ParseDoc(rel, source))
	}
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	return docs, nil
}

func (s Store) ResolvePath(target, space string) (string, error) {
	target = filepath.ToSlash(strings.TrimSpace(target))
	if filepath.IsAbs(target) {
		rel, err := filepath.Rel(s.Dir, target)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return "", errf("기억 폴더 안의 문서를 지정하세요: %s", target)
		}
		target = filepath.ToSlash(rel)
	}
	target = strings.TrimPrefix(target, "./")
	if ReadablePath(target) {
		return target, nil
	}
	candidates := []string{
		SpaceRoot(space) + "/" + target,
		SpaceRoot(space) + "/" + target + ".md",
		KnowledgeRoot + "/" + target,
		KnowledgeRoot + "/" + target + ".md",
	}
	fallback := ""
	for _, candidate := range candidates {
		if !ReadablePath(candidate) {
			continue
		}
		if fallback == "" {
			fallback = candidate
		}
		if _, err := os.Stat(s.Path(candidate)); err == nil {
			return candidate, nil
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", errf("문서 경로를 확인하세요: %s", target)
}

func (s Store) Read(target, space string) (Doc, error) {
	rel, err := s.ResolvePath(target, space)
	if err != nil {
		return Doc{}, err
	}
	raw, err := os.ReadFile(s.Path(rel))
	if os.IsNotExist(err) {
		return Doc{}, errf("%w: %s", ErrNotFound, rel)
	}
	if err != nil {
		return Doc{}, err
	}
	source := string(raw)
	if !utf8.ValidString(source) {
		return Doc{}, errf("UTF-8 문서가 아닙니다: %s", rel)
	}
	doc := ParseDoc(rel, source)
	if base, err := s.HeadCommit(); err == nil {
		doc.Base = base
	}
	return doc, nil
}

func Backlinks(docs []Doc, target string) []Doc {
	out := []Doc{}
	for _, doc := range docs {
		if doc.Path == target {
			continue
		}
		if contains(doc.Links, target) {
			out = append(out, doc)
		}
	}
	return out
}

type TreeNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Kind     string      `json:"kind"`
	Title    string      `json:"title,omitempty"`
	Type     string      `json:"type,omitempty"`
	Status   string      `json:"status,omitempty"`
	Trust    string      `json:"trust,omitempty"`
	Demoted  bool        `json:"demoted,omitempty"`
	DocCount int         `json:"doc_count,omitempty"`
	Children []*TreeNode `json:"children,omitempty"`
}

func (s Store) BuildTree(space string, decorate func(Doc, *TreeNode)) ([]*TreeNode, error) {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return nil, err
		}
	}
	rootRel := SpaceRoot(space)
	rootAbs := s.Path(rootRel)
	if _, err := os.Stat(rootAbs); os.IsNotExist(err) {
		return []*TreeNode{}, nil
	}
	var walk func(absDir, relDir string) ([]*TreeNode, int, error)
	walk = func(absDir, relDir string) ([]*TreeNode, int, error) {
		entries, err := os.ReadDir(absDir)
		if err != nil {
			if os.IsNotExist(err) {
				return []*TreeNode{}, 0, nil
			}
			return nil, 0, err
		}
		folders := []*TreeNode{}
		files := []*TreeNode{}
		totalDocs := 0
		for _, entry := range entries {
			name := entry.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			childRel := relDir + "/" + name
			childAbs := filepath.Join(absDir, name)
			if entry.IsDir() {
				children, count, err := walk(childAbs, childRel)
				if err != nil {
					return nil, 0, err
				}
				folders = append(folders, &TreeNode{
					Name:     name,
					Path:     childRel,
					Kind:     "folder",
					DocCount: count,
					Children: children,
				})
				totalDocs += count
				continue
			}
			if !IsMarkdown(name) {
				continue
			}
			raw, err := os.ReadFile(childAbs)
			if err != nil {
				continue
			}
			doc := ParseDoc(childRel, string(raw))
			node := &TreeNode{
				Name:   name,
				Path:   childRel,
				Kind:   "doc",
				Title:  doc.Title,
				Type:   MetaText(doc.Meta, "type"),
				Status: MetaText(doc.Meta, "status"),
			}
			if decorate != nil {
				decorate(doc, node)
			}
			files = append(files, node)
			totalDocs++
		}
		sort.Slice(folders, func(i, j int) bool {
			return strings.ToLower(folders[i].Name) < strings.ToLower(folders[j].Name)
		})
		sort.Slice(files, func(i, j int) bool {
			ai := files[i].Name == "index.md" || files[i].Name == "start.md"
			aj := files[j].Name == "index.md" || files[j].Name == "start.md"
			if ai != aj {
				return ai
			}
			return strings.ToLower(files[i].Title) < strings.ToLower(files[j].Title)
		})
		return append(folders, files...), totalDocs, nil
	}
	nodes, _, err := walk(rootAbs, rootRel)
	return nodes, err
}

func (s Store) CreateFolder(space, relDir string, afterWrite func() ([]string, error)) (string, error) {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return "", err
		}
	}
	cleaned := strings.Trim(strings.TrimSpace(filepath.ToSlash(relDir)), "/")
	if cleaned == "" || !CleanRelative(cleaned) {
		return "", errf("폴더 경로를 확인하세요: %s", relDir)
	}
	if err := s.EnsureSpace(space); err != nil {
		return "", err
	}
	unlock, err := s.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	targetRel := SpaceRoot(space) + "/" + cleaned
	if err := os.MkdirAll(s.Path(targetRel), 0755); err != nil {
		return "", err
	}
	indexRel := targetRel + "/index.md"
	paths := []string{}
	if _, err := os.Stat(s.Path(indexRel)); os.IsNotExist(err) {
		if err := WriteFile(s.Path(indexRel), "# "+path.Base(cleaned)+"\n"); err != nil {
			return "", err
		}
		paths = append(paths, indexRel)
	}
	if afterWrite != nil {
		synced, err := afterWrite()
		if err != nil {
			return "", err
		}
		paths = append(paths, synced...)
	}
	if len(paths) > 0 {
		if err := s.Commit("폴더 생성: "+cleaned, paths...); err != nil {
			return "", err
		}
	}
	return targetRel, nil
}

func (s Store) DeleteFolder(target, space string, afterDelete func() ([]string, error)) (string, error) {
	cleaned := strings.Trim(strings.TrimSpace(filepath.ToSlash(target)), "/")
	if cleaned == "" {
		return "", errf("삭제할 폴더 경로를 지정하세요")
	}
	var rel string
	if strings.HasPrefix(cleaned, KnowledgeRoot+"/") {
		rel = cleaned
	} else {
		if space != "" {
			if err := ValidateWorkspace(space); err != nil {
				return "", err
			}
		}
		rel = SpaceRoot(space) + "/" + cleaned
	}
	if !CleanRelative(rel) {
		return "", errf("폴더 경로를 확인하세요: %s", target)
	}
	parts := strings.Split(rel, "/")
	protected := rel == KnowledgeRoot ||
		rel == KnowledgeRoot+"/shared" ||
		rel == KnowledgeRoot+"/workspaces" ||
		(len(parts) == 3 && parts[0] == KnowledgeRoot && parts[1] == "workspaces")
	if protected || !(strings.HasPrefix(rel, KnowledgeRoot+"/shared/") || (len(parts) >= 4 && parts[0] == KnowledgeRoot && parts[1] == "workspaces")) {
		return "", errf("최상위 폴더나 워크스페이스 루트는 삭제할 수 없습니다: %s", rel)
	}
	unlock, err := s.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	info, err := os.Stat(s.Path(rel))
	if os.IsNotExist(err) {
		return "", ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errf("폴더가 아닙니다: %s", rel)
	}
	if err := os.RemoveAll(s.Path(rel)); err != nil {
		return "", err
	}
	paths := []string{rel}
	if afterDelete != nil {
		synced, err := afterDelete()
		if err != nil {
			return "", err
		}
		paths = append(paths, synced...)
	}
	return rel, s.Commit("폴더 삭제: "+rel, paths...)
}

func (s Store) DeleteDoc(target, space string, afterDelete func() ([]string, error)) (string, error) {
	rel, err := s.ResolvePath(target, space)
	if err != nil {
		return "", err
	}
	if !DocumentPath(rel) {
		return "", ErrInvalidPath
	}
	unlock, err := s.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if err := os.Remove(s.Path(rel)); os.IsNotExist(err) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	paths := []string{rel}
	if afterDelete != nil {
		synced, err := afterDelete()
		if err != nil {
			return "", err
		}
		paths = append(paths, synced...)
	}
	return rel, s.Commit("문서 삭제: "+rel, paths...)
}
