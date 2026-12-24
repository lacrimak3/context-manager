package client

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"ctm/internal/protocol"
)

type Binding struct {
	Host      string `json:"host"`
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

func readAllBindings(file string) (map[string]map[string]string, error) {
	raw, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return map[string]map[string]string{}, nil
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
	out := map[string]map[string]string{}
	for k, v := range generic {
		trimmed := strings.TrimSpace(string(v))
		if strings.HasPrefix(trimmed, `"`) {
			var ws string
			if err := json.Unmarshal(v, &ws); err != nil {
				return nil, fmt.Errorf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
			}
			if out[LocalHostID] == nil {
				out[LocalHostID] = map[string]string{}
			}
			out[LocalHostID][k] = ws
			continue
		}
		var nested map[string]string
		if err := json.Unmarshal(v, &nested); err != nil {
			return nil, fmt.Errorf("바인딩 파일 형식이 올바르지 않습니다: %s", file)
		}
		if nested == nil {
			nested = map[string]string{}
		}
		out[k] = nested
	}
	return out, nil
}

func writeAllBindings(file string, m map[string]map[string]string) error {
	for h, entries := range m {
		if len(entries) == 0 {
			delete(m, h)
		}
	}
	return writeJSONFile(file, m, 0644)
}

func lookupInMap(hostID, target string, m map[string]string) (Binding, bool) {
	var best Binding
	found := false
	for p, ws := range m {
		normP := filepath.Clean(p)
		if isPathWithin(target, normP) && (!found || len(normP) > len(best.Path)) {
			best = Binding{Host: hostID, Path: normP, Workspace: ws}
			found = true
		}
	}
	if found {
		best.Exists = isExistingDir(best.Path)
	}
	return best, found
}

func BindingLookupForHost(hostID, dir string) (Binding, bool, error) {
	if hostID == "" {
		hostID = LocalHostID
	}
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
	b, ok := lookupInMap(hostID, target, all[hostID])
	return b, ok, nil
}

func BindingLookup(dir string) (Binding, bool, error) {
	hf, err := LoadHosts()
	if err != nil {
		return Binding{}, false, err
	}
	return BindingLookupForHost(hf.Default, dir)
}

func ResolveHostAndBinding(explicitHost, dir string) (hostID string, binding Binding, found bool, err error) {
	hf, err := LoadHosts()
	if err != nil {
		return "", Binding{}, false, err
	}
	explicitHost = strings.TrimSpace(explicitHost)
	if explicitHost != "" {
		if _, ok := hf.Find(explicitHost); !ok {
			return "", Binding{}, false, fmt.Errorf("등록되지 않은 홈입니다: %s", explicitHost)
		}
		b, ok, err := BindingLookupForHost(explicitHost, dir)
		return explicitHost, b, ok, err
	}

	target, err := normalizeBindingPath(dir)
	if err != nil {
		return "", Binding{}, false, err
	}
	file, err := bindingsPath()
	if err != nil {
		return "", Binding{}, false, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return "", Binding{}, false, err
	}

	if b, ok := lookupInMap(hf.Default, target, all[hf.Default]); ok {
		return hf.Default, b, true, nil
	}

	matches := []Binding{}
	for _, h := range hf.Hosts {
		if h.ID == hf.Default {
			continue
		}
		if b, ok := lookupInMap(h.ID, target, all[h.ID]); ok {
			matches = append(matches, b)
		}
	}
	if len(matches) == 1 {
		return matches[0].Host, matches[0], true, nil
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.Host
		}
		sort.Strings(names)
		return "", Binding{}, false, fmt.Errorf("현재 폴더가 여러 홈에 동시에 바인딩되어 있습니다 (%s). -S <홈>으로 대상을 지정하세요", strings.Join(names, ", "))
	}
	return hf.Default, Binding{}, false, nil
}

func BindingList(hostFilter string) ([]Binding, error) {
	file, err := bindingsPath()
	if err != nil {
		return nil, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return nil, err
	}
	items := []Binding{}
	for h, entries := range all {
		if hostFilter != "" && h != hostFilter {
			continue
		}
		for p, ws := range entries {
			items = append(items, Binding{
				Host:      h,
				Path:      p,
				Workspace: ws,
				Exists:    isExistingDir(p),
			})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Host != items[j].Host {
			return items[i].Host < items[j].Host
		}
		return items[i].Path < items[j].Path
	})
	return items, nil
}

func BindingSet(hostID, workspace, dir string) (Binding, error) {
	if hostID == "" {
		hf, err := LoadHosts()
		if err != nil {
			return Binding{}, err
		}
		hostID = hf.Default
	}
	workspace = strings.TrimSpace(workspace)
	if err := protocol.ValidateWorkspace(workspace); err != nil {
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
	if all[hostID] == nil {
		all[hostID] = map[string]string{}
	}
	all[hostID][norm] = workspace
	if err := writeAllBindings(file, all); err != nil {
		return Binding{}, err
	}
	return Binding{
		Host:      hostID,
		Path:      norm,
		Workspace: workspace,
		Exists:    true,
	}, nil
}

func BindingRemove(hostID, dir string) (Binding, error) {
	if hostID == "" {
		hf, err := LoadHosts()
		if err != nil {
			return Binding{}, err
		}
		hostID = hf.Default
	}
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
	ws, ok := all[hostID][norm]
	if !ok {
		return Binding{}, fmt.Errorf("등록된 바인딩이 없습니다 (%s): %s", hostID, norm)
	}
	delete(all[hostID], norm)
	if err := writeAllBindings(file, all); err != nil {
		return Binding{}, err
	}
	return Binding{
		Host:      hostID,
		Path:      norm,
		Workspace: ws,
		Exists:    isExistingDir(norm),
	}, nil
}

func BindingPrune(hostFilter string, dryRun bool) ([]Binding, error) {
	file, err := bindingsPath()
	if err != nil {
		return nil, err
	}
	all, err := readAllBindings(file)
	if err != nil {
		return nil, err
	}
	removed := []Binding{}
	for h, entries := range all {
		if hostFilter != "" && h != hostFilter {
			continue
		}
		for p, ws := range entries {
			if !isExistingDir(p) {
				removed = append(removed, Binding{
					Host:      h,
					Path:      p,
					Workspace: ws,
					Exists:    false,
				})
			}
		}
	}
	sort.Slice(removed, func(i, j int) bool {
		if removed[i].Host != removed[j].Host {
			return removed[i].Host < removed[j].Host
		}
		return removed[i].Path < removed[j].Path
	})
	if dryRun || len(removed) == 0 {
		return removed, nil
	}
	for _, b := range removed {
		delete(all[b.Host], b.Path)
	}
	if err := writeAllBindings(file, all); err != nil {
		return nil, err
	}
	return removed, nil
}
