package client

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ctm/internal/api"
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
	return expandAbsPath(file)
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
	abs, err := expandAbsPath(dir)
	if err != nil {
		return "", err
	}
	return filepath.Clean(abs), nil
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

func normalizeBindingPath(dir string) (string, error) {
	abs, err := absBindingPath(dir)
	if err != nil {
		return "", err
	}
	return resolveExistingAncestor(abs), nil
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

func readAllBindings(file string) (map[string]string, error) {
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var generic map[string]json.RawMessage
	if err := json.Unmarshal(raw, &generic); err != nil {
		return nil, fmt.Errorf("바인딩 파일을 읽을 수 없습니다 (%s): %w", file, err)
	}
	if generic == nil {
		return nil, fmt.Errorf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
	}
	out := map[string]string{}
	nestedHosts := make([]string, 0)
	nestedByHost := map[string]map[string]string{}
	for k, v := range generic {
		trimmed := strings.TrimSpace(string(v))
		if strings.HasPrefix(trimmed, `"`) {
			var ws string
			if err := json.Unmarshal(v, &ws); err != nil {
				return nil, fmt.Errorf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
			}
			out[k] = ws
			continue
		}
		var nested map[string]string
		if err := json.Unmarshal(v, &nested); err != nil {
			return nil, fmt.Errorf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
		}
		nestedHosts = append(nestedHosts, k)
		nestedByHost[k] = nested
	}
	sort.Strings(nestedHosts)
	for _, h := range nestedHosts {
		if h == "local" {
			continue
		}
		for p, ws := range nestedByHost[h] {
			if _, exists := out[p]; !exists {
				out[p] = ws
			}
		}
	}
	if localEntries, ok := nestedByHost["local"]; ok {
		for p, ws := range localEntries {
			out[p] = ws
		}
	}
	return out, nil
}

func writeAllBindings(file string, m map[string]string) error {
	return writeJSONFile(file, m, 0644)
}

func BindingLookup(dir string) (Binding, bool, error) {
	target, err := normalizeBindingPath(dir)
	if err != nil {
		return Binding{}, false, err
	}
	file, err := bindingsPath()
	if err != nil {
		return Binding{}, false, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return Binding{}, false, err
	}
	var best Binding
	found := false
	for p, ws := range all {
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

func BindingList() ([]Binding, error) {
	file, err := bindingsPath()
	if err != nil {
		return nil, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return nil, err
	}
	items := make([]Binding, 0, len(all))
	for p, ws := range all {
		items = append(items, Binding{
			Path:      p,
			Workspace: ws,
			Exists:    isExistingDir(p),
		})
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].Path < items[j].Path
	})
	return items, nil
}

func BindingSet(workspace, dir string) (Binding, error) {
	workspace = strings.TrimSpace(workspace)
	if err := api.ValidateWorkspace(workspace); err != nil {
		return Binding{}, err
	}
	abs, err := absBindingPath(dir)
	if err != nil {
		return Binding{}, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return Binding{}, fmt.Errorf("경로가 존재하지 않습니다: %s", abs)
		}
		return Binding{}, err
	}
	if !info.IsDir() {
		return Binding{}, fmt.Errorf("디렉터리가 아닙니다: %s", abs)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return Binding{}, err
	}
	norm := filepath.Clean(resolved)

	file, err := bindingsPath()
	if err != nil {
		return Binding{}, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return Binding{}, err
	}
	all[norm] = workspace
	if err := writeAllBindings(file, all); err != nil {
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
	file, err := bindingsPath()
	if err != nil {
		return Binding{}, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return Binding{}, err
	}
	ws, ok := all[norm]
	if !ok {
		return Binding{}, fmt.Errorf("등록된 바인딩이 없습니다: %s", norm)
	}
	delete(all, norm)
	if err := writeAllBindings(file, all); err != nil {
		return Binding{}, err
	}
	return Binding{
		Path:      norm,
		Workspace: ws,
		Exists:    isExistingDir(norm),
	}, nil
}

func BindingPrune(dryRun bool) ([]Binding, error) {
	file, err := bindingsPath()
	if err != nil {
		return nil, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return nil, err
	}
	removed := []Binding{}
	for p, ws := range all {
		if !isExistingDir(p) {
			removed = append(removed, Binding{
				Path:      p,
				Workspace: ws,
				Exists:    false,
			})
		}
	}
	sort.Slice(removed, func(i, j int) bool {
		return removed[i].Path < removed[j].Path
	})
	if dryRun || len(removed) == 0 {
		return removed, nil
	}
	for _, b := range removed {
		delete(all, b.Path)
	}
	if err := writeAllBindings(file, all); err != nil {
		return nil, err
	}
	return removed, nil
}
