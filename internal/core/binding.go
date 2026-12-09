package core

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Binding struct {
	Path      string `json:"path"`
	Workspace string `json:"workspace"`
	Exists    bool   `json:"exists"`
}

func bindingsPath() (string, error) {
	file := strings.TrimSpace(os.Getenv("CTM_BINDINGS"))
	if file == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		file = filepath.Join(user, ".ctm", "bindings.json")
	}
	file, err := expandHome(file)
	if err != nil {
		return "", err
	}
	return filepath.Abs(file)
}

func absBindingPath(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir = cwd
	}
	dir, err := expandHome(dir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
}

func normalizeBindingPath(dir string) (string, error) {
	abs, err := absBindingPath(dir)
	if err != nil {
		return "", err
	}
	return resolveExistingAncestor(abs), nil
}

func resolveExistingAncestor(abs string) string {
	cur := abs
	var tail []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...))
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func isExistingDir(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func isPathWithin(target, prefix string) bool {
	if target == prefix {
		return true
	}
	sep := string(filepath.Separator)
	if strings.HasSuffix(prefix, sep) {
		return strings.HasPrefix(target, prefix)
	}
	return strings.HasPrefix(target, prefix+sep)
}

func loadBindings() (string, map[string]string, error) {
	file, err := bindingsPath()
	if err != nil {
		return "", nil, err
	}
	m, err := readBindings(file)
	if err != nil {
		return "", nil, err
	}
	return file, m, nil
}

func BindingLookup(dir string) (Binding, bool, error) {
	target, err := normalizeBindingPath(dir)
	if err != nil {
		return Binding{}, false, err
	}
	_, m, err := loadBindings()
	if err != nil {
		return Binding{}, false, err
	}
	var best Binding
	found := false
	for p, ws := range m {
		normP := filepath.Clean(p)
		if isPathWithin(target, normP) && (!found || len(normP) > len(best.Path)) {
			best = Binding{Path: normP, Workspace: ws}
			found = true
		}
	}
	if found {
		best.Exists = isExistingDir(best.Path)
	}
	return best, found, nil
}

func readBindings(file string) (map[string]string, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, err
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errf("바인딩 파일을 읽을 수 없습니다 (%s): %w", file, err)
	}
	if m == nil {
		return nil, errf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
	}
	return m, nil
}

func writeBindings(file string, m map[string]string) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return writeFile(file, string(data)+"\n")
}

func BindingList() ([]Binding, error) {
	_, m, err := loadBindings()
	if err != nil {
		return nil, err
	}
	items := make([]Binding, 0, len(m))
	for p, ws := range m {
		items = append(items, Binding{
			Path:      p,
			Workspace: ws,
			Exists:    isExistingDir(p),
		})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Path < items[j].Path })
	return items, nil
}

func BindingSet(workspace, dir string) (Binding, error) {
	workspace = strings.TrimSpace(workspace)
	if err := ValidateWorkspace(workspace); err != nil {
		return Binding{}, err
	}
	abs, err := absBindingPath(dir)
	if err != nil {
		return Binding{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return Binding{}, errf("경로가 존재하지 않습니다: %s", abs)
		}
		return Binding{}, err
	}
	if !info.IsDir() {
		return Binding{}, errf("디렉터리가 아닙니다: %s", abs)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Binding{}, err
	}
	norm := filepath.Clean(resolved)

	file, m, err := loadBindings()
	if err != nil {
		return Binding{}, err
	}
	m[norm] = workspace
	if err := writeBindings(file, m); err != nil {
		return Binding{}, err
	}
	return Binding{
		Path:      norm,
		Workspace: workspace,
		Exists:    true,
	}, nil
}

func BindingRemove(dir string) (Binding, error) {
	norm, err := normalizeBindingPath(dir)
	if err != nil {
		return Binding{}, err
	}
	file, m, err := loadBindings()
	if err != nil {
		return Binding{}, err
	}
	ws, ok := m[norm]
	if !ok {
		return Binding{}, errf("등록된 바인딩이 없습니다: %s", norm)
	}
	delete(m, norm)
	if err := writeBindings(file, m); err != nil {
		return Binding{}, err
	}
	return Binding{
		Path:      norm,
		Workspace: ws,
		Exists:    isExistingDir(norm),
	}, nil
}

func BindingPrune(dryRun bool) ([]Binding, error) {
	file, m, err := loadBindings()
	if err != nil {
		return nil, err
	}
	removed := make([]Binding, 0)
	for p, ws := range m {
		if !isExistingDir(p) {
			removed = append(removed, Binding{
				Path:      p,
				Workspace: ws,
				Exists:    false,
			})
		}
	}
	sort.Slice(removed, func(i, j int) bool { return removed[i].Path < removed[j].Path })
	if dryRun || len(removed) == 0 {
		return removed, nil
	}
	for _, b := range removed {
		delete(m, b.Path)
	}
	if err := writeBindings(file, m); err != nil {
		return nil, err
	}
	return removed, nil
}
