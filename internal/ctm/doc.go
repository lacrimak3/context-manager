package ctm

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type Doc struct {
	Path        string         `json:"path"`
	Absolute    string         `json:"absolute_path"`
	Space       string         `json:"space"`
	Layer       string         `json:"layer"`
	Title       string         `json:"title"`
	Description string         `json:"description,omitempty"`
	Meta        map[string]any `json:"meta"`
	Lines       int            `json:"lines"`

	Pending string `json:"pending,omitempty"`
	Source  string `json:"-"`
	Body    string `json:"-"`
	MetaErr string `json:"meta_error,omitempty"`
}

func splitFrontmatter(source string) (header, body string) {
	text := strings.TrimPrefix(source, "\xef\xbb\xbf")
	lines := strings.SplitAfter(text, "\n")
	if len(lines) == 0 || strings.TrimRight(lines[0], "\r\n \t") != "---" {
		return "", text
	}
	offset := len(lines[0])
	for _, line := range lines[1:] {
		offset += len(line)
		if trimmed := strings.TrimRight(line, "\r\n \t"); trimmed == "---" || trimmed == "..." {
			return text[len(lines[0]) : offset-len(line)], text[offset:]
		}
	}
	return "", text
}

func parseMeta(header string) (map[string]any, error) {
	meta := map[string]any{}
	if strings.TrimSpace(header) == "" {
		return meta, nil
	}
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil {
		return map[string]any{}, errf("문서 속성을 읽을 수 없습니다: %v", err)
	}
	for key, value := range meta {
		if t, ok := value.(time.Time); ok {
			if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 {
				meta[key] = t.Format("2006-01-02")
			} else {
				meta[key] = t.Format(time.RFC3339)
			}
		}
	}
	return meta, nil
}

func metaText(meta map[string]any, key string) string {
	text, _ := meta[key].(string)
	return strings.TrimSpace(text)
}

func lineCount(source string) int {
	if source == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(source, "\n"), "\n") + 1
}

func shorten(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

func (h Home) parseDoc(path, source string) *Doc {
	space, layer, _, _ := locate(path)
	header, body := splitFrontmatter(source)
	meta, err := parseMeta(header)
	doc := &Doc{Path: path, Absolute: h.path(path), Space: space, Layer: layer, Meta: meta, Lines: lineCount(source), Source: source, Body: body}
	if err != nil {
		doc.MetaErr = err.Error()
	}
	doc.Description = metaText(meta, "description")
	doc.Title = metaText(meta, "title")
	if doc.Title == "" {
		fenced := false
		first := ""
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
			if first == "" {
				first = trimmed
			}
		}
		if doc.Title == "" && layer == LayerMemos {
			doc.Title = shorten(first, 80)
		}
	}
	if doc.Title == "" {
		doc.Title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return doc
}

func (h Home) walkDocs() ([]string, error) {
	paths := []string{}
	for _, root := range []string{"shared", "workspaces"} {
		base := h.path(root)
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
			rel, err := filepath.Rel(h.Dir, p)
			if err != nil {
				return err
			}
			if rel = filepath.ToSlash(rel); documentPath(rel) {
				paths = append(paths, rel)
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Strings(paths)
	return paths, nil
}

type View struct {
	Docs    []*Doc
	Pending []Change
}

func (h Home) Load(scope Scope) (*View, error) {
	pending, err := h.Pending()
	if err != nil {
		return nil, err
	}
	kinds := map[string]string{}
	for _, change := range pending {
		kinds[change.Path] = change.Kind
	}
	paths, err := h.walkDocs()
	if err != nil {
		return nil, err
	}

	waiting := []string{}
	for _, change := range pending {
		space, _, _, _ := locate(change.Path)
		if change.Kind != "added" && documentPath(change.Path) && scope.includes(space) {
			waiting = append(waiting, change.Path)
		}
	}
	approved, err := h.approvedAll(waiting)
	if err != nil {
		return nil, err
	}
	view := &View{Docs: []*Doc{}, Pending: pending}
	add := func(path string) error {
		space, _, _, _ := locate(path)
		if !scope.includes(space) {
			return nil
		}
		kind := kinds[path]
		if kind == "added" {
			return nil
		}
		var source string
		if kind == "" {
			raw, err := os.ReadFile(h.path(path))
			if err != nil {
				return err
			}
			source = string(raw)
		} else {
			committed, ok := approved[path]
			if !ok {
				return nil
			}
			source = committed
		}
		if !utf8.ValidString(source) {
			return errf("UTF-8 문서가 아닙니다: %s", path)
		}
		doc := h.parseDoc(path, source)
		doc.Pending = kind
		view.Docs = append(view.Docs, doc)
		return nil
	}
	for _, path := range paths {
		if err := add(path); err != nil {
			return nil, err
		}
	}
	for _, change := range pending {
		if change.Kind == "deleted" && documentPath(change.Path) {
			if err := add(change.Path); err != nil {
				return nil, err
			}
		}
	}
	sort.Slice(view.Docs, func(i, j int) bool { return view.Docs[i].Path < view.Docs[j].Path })
	return view, nil
}

func (v *View) layer(space, layer string) []*Doc {
	out := []*Doc{}
	for _, doc := range v.Docs {
		if doc.Space == space && doc.Layer == layer {
			out = append(out, doc)
		}
	}
	return out
}

func (v *View) find(path string) *Doc {
	for _, doc := range v.Docs {
		if doc.Path == path {
			return doc
		}
	}
	return nil
}

func (h Home) resolvePath(target, space string) (string, error) {
	target = filepath.ToSlash(strings.TrimSpace(target))
	if filepath.IsAbs(target) {
		rel, err := filepath.Rel(h.Dir, target)
		if err != nil || strings.HasPrefix(rel, "..") {
			return "", errf("기억 폴더 안의 문서를 지정하세요: %s", target)
		}
		target = filepath.ToSlash(rel)
	}
	if documentPath(target) {
		return target, nil
	}
	if candidate := spaceRoot(space) + "/" + target; documentPath(candidate) {
		return candidate, nil
	}
	return "", errf("문서 경로를 확인하세요: %s", target)
}

func (h Home) Read(target, space string) (*Doc, error) {
	path, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}

	pending, err := h.Pending(path)
	if err != nil {
		return nil, err
	}
	kind, source, found := "", "", false
	if len(pending) > 0 {
		kind = pending[0].Kind
		source, found, err = h.approved(path)
	} else {
		var raw []byte
		raw, err = os.ReadFile(h.path(path))
		source, found = string(raw), err == nil
		if os.IsNotExist(err) {
			err = nil
		}
	}
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, errf("문서를 찾을 수 없습니다: %s", path)
	}
	if !utf8.ValidString(source) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", path)
	}
	doc := h.parseDoc(path, source)
	doc.Pending = kind
	return doc, nil
}

func (h Home) Counts() (map[string]map[string]int, []Change, error) {
	pending, err := h.Pending()
	if err != nil {
		return nil, nil, err
	}
	paths, err := h.walkDocs()
	if err != nil {
		return nil, nil, err
	}
	kinds := map[string]string{}
	for _, change := range pending {
		kinds[change.Path] = change.Kind
		if change.Kind == "deleted" && documentPath(change.Path) {
			paths = append(paths, change.Path)
		}
	}
	counts := map[string]map[string]int{}
	for _, path := range paths {
		space, layer, _, _ := locate(path)
		if kinds[path] == "added" {
			continue
		}
		if counts[space] == nil {
			counts[space] = map[string]int{}
		}
		counts[space][layer]++
	}
	return counts, pending, nil
}

func writeFile(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), ".ctm-save-")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	if err = temp.Chmod(0644); err == nil {
		_, err = temp.WriteString(content)
	}
	if closeErr := temp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(temp.Name(), path)
}

func header(fields ...[2]string) string {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, field := range fields {
		value := &yaml.Node{}
		value.SetString(field[1])
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: field[0]}, value)
	}
	encoded, _ := yaml.Marshal(node)
	return "---\n" + string(encoded) + "---\n"
}

func setMeta(source string, fields map[string]string) (string, error) {
	head, body := splitFrontmatter(source)
	var root yaml.Node
	if strings.TrimSpace(head) != "" {
		if err := yaml.Unmarshal([]byte(head), &root); err != nil {
			return "", errf("문서 속성을 읽을 수 없습니다: %v", err)
		}
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		root = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	mapping := root.Content[0]
	keys := make([]string, 0, len(fields))
	for key := range fields {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		var target *yaml.Node
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == key {
				target = mapping.Content[i+1]
			}
		}
		if target == nil {
			target = &yaml.Node{}
			mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, target)
		}
		target.SetString(fields[key])
	}
	encoded, err := yaml.Marshal(&root)
	if err != nil {
		return "", err
	}
	return "---\n" + string(encoded) + "---\n" + body, nil
}
