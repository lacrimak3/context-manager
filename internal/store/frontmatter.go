package store

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

func SplitFrontmatter(source string) (header, body string) {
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

func NormalizeValue(value any) any {
	switch typed := value.(type) {
	case time.Time:
		if typed.Hour() == 0 && typed.Minute() == 0 && typed.Second() == 0 && typed.Nanosecond() == 0 {
			return typed.Format("2006-01-02")
		}
		return typed.Format(time.RFC3339)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = NormalizeValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, v := range typed {
			out[i] = NormalizeValue(v)
		}
		return out
	default:
		return value
	}
}

func ParseMeta(header string) (map[string]any, error) {
	meta := map[string]any{}
	if strings.TrimSpace(header) == "" {
		return meta, nil
	}
	if err := yaml.Unmarshal([]byte(header), &meta); err != nil {
		return map[string]any{}, errf("문서 속성을 읽을 수 없습니다: %v", err)
	}
	for key, value := range meta {
		meta[key] = NormalizeValue(value)
	}
	return meta, nil
}

func MetaText(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	text, _ := meta[key].(string)
	return strings.TrimSpace(text)
}

func MetaStrings(meta map[string]any, key string) []string {
	if meta == nil {
		return nil
	}
	raw, ok := meta[key]
	if !ok {
		return nil
	}
	switch list := raw.(type) {
	case []any:
		out := []string{}
		for _, item := range list {
			if text, ok := item.(string); ok {
				if text = strings.TrimSpace(text); text != "" {
					out = append(out, text)
				}
			}
		}
		return out
	case []string:
		out := []string{}
		for _, item := range list {
			if text := strings.TrimSpace(item); text != "" {
				out = append(out, text)
			}
		}
		return out
	case string:
		if text := strings.TrimSpace(list); text != "" {
			return []string{text}
		}
	}
	return nil
}

func LookupMeta(meta map[string]any, key string) (any, bool) {
	if meta == nil || key == "" {
		return nil, false
	}
	if val, ok := meta[key]; ok {
		return val, true
	}
	if !strings.Contains(key, ".") {
		return nil, false
	}
	cur := any(meta)
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := m[part]
		if !exists {
			return nil, false
		}
		cur = next
	}
	return cur, true
}

func scalarString(raw any) (string, bool) {
	switch v := raw.(type) {
	case nil:
		return "", true
	case string:
		return strings.TrimSpace(v), true
	case bool:
		return strconv.FormatBool(v), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	default:
		return "", false
	}
}

func isEmptyMetaValue(raw any, exists bool) bool {
	if !exists || raw == nil {
		return true
	}
	switch v := raw.(type) {
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case []string:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	default:
		return false
	}
}

func MatchesMetaValue(raw any, exists bool, wants []string) bool {
	if len(wants) == 0 {
		return true
	}
	for _, w := range wants {
		trimmed := strings.TrimSpace(w)
		if trimmed == "" {
			if isEmptyMetaValue(raw, exists) {
				return true
			}
			continue
		}
		if !exists || raw == nil {
			continue
		}
		wf := fold(trimmed)
		switch typed := raw.(type) {
		case []any:
			for _, elem := range typed {
				if s, ok := scalarString(elem); ok && fold(s) == wf {
					return true
				}
			}
		case []string:
			for _, elem := range typed {
				if fold(strings.TrimSpace(elem)) == wf {
					return true
				}
			}
		default:
			if s, ok := scalarString(typed); ok && fold(s) == wf {
				return true
			}
		}
	}
	return false
}

func MatchesMetaFilters(meta map[string]any, filters map[string][]string) bool {
	for key, wants := range filters {
		if len(wants) == 0 {
			continue
		}
		val, exists := LookupMeta(meta, key)
		if !MatchesMetaValue(val, exists, wants) {
			return false
		}
	}
	return true
}

func MatchesMetaExists(meta map[string]any, keys []string) bool {
	for _, key := range keys {
		if _, exists := LookupMeta(meta, key); !exists {
			return false
		}
	}
	return true
}

func UpdateFrontmatter(source string, mutate func(mapping *yaml.Node) error) (string, error) {
	head, body := SplitFrontmatter(source)
	var root yaml.Node
	if strings.TrimSpace(head) != "" {
		if err := yaml.Unmarshal([]byte(head), &root); err != nil {
			return "", errf("문서 속성을 읽을 수 없습니다: %v", err)
		}
	}
	if len(root.Content) != 1 || root.Content[0].Kind != yaml.MappingNode {
		root = yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode}}}
	}
	if err := mutate(root.Content[0]); err != nil {
		return "", err
	}
	encoded, err := yaml.Marshal(&root)
	if err != nil {
		return "", err
	}
	return "---\n" + string(encoded) + "---\n" + body, nil
}

func SetMappingNode(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func FindMappingNode(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func RemoveMappingKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func StringNode(value string) *yaml.Node {
	node := &yaml.Node{}
	node.SetString(value)
	return node
}

func StringsNode(items []string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		seq.Content = append(seq.Content, StringNode(item))
	}
	return seq
}

func AnyToYAMLNode(value any) *yaml.Node {
	switch v := value.(type) {
	case nil:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
	case string:
		return StringNode(v)
	case bool:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)}
	case int:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)}
	case int64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.FormatInt(v, 10)}
	case float64:
		return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!float", Value: strconv.FormatFloat(v, 'f', -1, 64)}
	case []string:
		return StringsNode(v)
	case []any:
		seq := &yaml.Node{Kind: yaml.SequenceNode}
		for _, item := range v {
			seq.Content = append(seq.Content, AnyToYAMLNode(item))
		}
		return seq
	case map[string]any:
		m := &yaml.Node{Kind: yaml.MappingNode}
		keys := make([]string, 0, len(v))
		for k := range v {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			SetMappingNode(m, k, AnyToYAMLNode(v[k]))
		}
		return m
	default:
		var node yaml.Node
		if err := node.Encode(v); err == nil {
			return &node
		}
		return StringNode(fmt.Sprint(v))
	}
}
