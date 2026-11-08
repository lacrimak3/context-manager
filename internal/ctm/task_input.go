package ctm

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

// JSON is an edit request; the task's Markdown remains the only stored record.
type taskInput struct {
	metadata map[string]string
	sections map[string]string
}

var taskSections = []struct {
	field, heading string
	list           bool
}{
	{"request", "목표", false},
	{"acceptance", "완료 조건", true},
	{"references", "관련 기억", true},
	{"current", "진행과 다음 행동", false},
	{"decisions", "결정과 이유", true},
	{"blockers", "막힌 점", true},
	{"remaining", "남은 일", true},
	{"next", "다음 행동", false},
	{"result", "결과", false},
}

func decodeTaskInput(raw json.RawMessage) (taskInput, error) {
	input := taskInput{metadata: map[string]string{}, sections: map[string]string{}}
	if !utf8.Valid(raw) {
		return input, errf("--data를 UTF-8 형식의 JSON으로 작성하세요")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return input, errf("--data에 JSON 객체 하나를 지정하세요")
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return input, err
		}
		name, ok := key.(string)
		if !ok || seen[name] {
			return input, errf("중복된 작업 항목입니다: %v", key)
		}
		seen[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return input, err
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return input, errf("%s에 null을 사용할 수 없습니다", name)
		}
		var allowed []string
		switch name {
		case "title":
		case "status":
			allowed = taskStatuses
		case "priority":
			allowed = taskPriorities
		case "execution":
			allowed = taskExecutions
		default:
			found := false
			for _, section := range taskSections {
				if section.field != name {
					continue
				}
				var text string
				if section.list {
					var items []string
					if err := json.Unmarshal(value, &items); err != nil {
						return input, errf("%s에 문자열 배열을 지정하세요", name)
					}
					for i, item := range items {
						if strings.TrimSpace(item) == "" {
							return input, errf("%s 목록에 빈 항목을 사용할 수 없습니다", name)
						}
						items[i] = "- " + strings.ReplaceAll(item, "\n", "\n  ")
					}
					text = strings.Join(items, "\n")
				} else if err := json.Unmarshal(value, &text); err != nil {
					return input, errf("%s에 문자열을 지정하세요", name)
				}
				input.sections[section.heading] = text
				found = true
				break
			}
			if !found {
				return input, errf("지원하지 않는 작업 항목입니다: %s", name)
			}
			continue
		}
		var text string
		if err := json.Unmarshal(value, &text); err != nil {
			return input, errf("%s에 문자열을 지정하세요", name)
		}
		if name == "title" {
			text = strings.TrimSpace(text)
			if err := validateTaskTitle(text); err != nil {
				return input, err
			}
		} else if !contains(allowed, text) {
			return input, errf("%s는 %s 중 하나여야 합니다", name, strings.Join(allowed, ", "))
		}
		input.metadata[name] = text
	}
	if _, err := decoder.Token(); err != nil {
		return input, err
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return input, errf("--data에 JSON 객체 하나만 지정하세요")
	}
	if len(seen) == 0 {
		return input, errf("--data에 바꿀 작업 항목을 지정하세요")
	}
	return input, nil
}

// Use the catalog's Markdown analysis, including source positions, rather than
// treating headings inside code examples as editable task sections.
func editTaskSource(doc *Document, input taskInput) (string, error) {
	type edit struct {
		start, end int
		text       string
	}
	source := doc.Source
	lines := strings.SplitAfter(source, "\n")
	offsets := make([]int, len(lines)+1)
	for i, line := range lines {
		offsets[i+1] = offsets[i] + len(line)
	}
	eol := "\n"
	if strings.Contains(source, "\r\n") {
		eol = "\r\n"
	}
	var edits []edit
	found := map[string]bool{}
	titleUpdated := false
	for i, heading := range doc.Headings {
		if !heading.topLevel {
			continue
		}
		if title, ok := input.metadata["title"]; ok && heading.Level == 1 && !titleUpdated {
			edits = append(edits, edit{offsets[heading.Line-1], offsets[heading.syntaxEndLine], "# " + title + eol})
			titleUpdated = true
		}
		text, requested := input.sections[heading.Title]
		if heading.Level != 2 || !requested {
			continue
		}
		if found[heading.Title] {
			return "", errf("%s 절이 여러 개입니다. 문서에서 하나로 정리한 뒤 갱신하세요", heading.Title)
		}
		found[heading.Title] = true
		end := len(source)
		for _, next := range doc.Headings[i+1:] {
			if next.topLevel && next.Level <= 2 {
				end = offsets[next.Line-1]
				break
			}
		}
		edits = append(edits, edit{offsets[heading.syntaxEndLine], end, eol + taskSectionText(text, eol) + eol + eol})
	}
	var addition strings.Builder
	for _, section := range taskSections {
		if text, ok := input.sections[section.heading]; ok && !found[section.heading] {
			addition.WriteString(eol + "## " + section.heading + eol + eol + taskSectionText(text, eol) + eol)
		}
	}
	if addition.Len() > 0 {
		if !doc.appendSafe {
			return "", errf("문서 끝의 코드·HTML 블록을 닫거나 추가할 절을 본문에 만든 뒤 갱신하세요")
		}
		prefix := ""
		if !strings.HasSuffix(source, "\n") {
			prefix = eol
		}
		edits = append(edits, edit{len(source), len(source), prefix + addition.String()})
	}
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	var out strings.Builder
	out.Grow(len(source) + addition.Len())
	offset := 0
	for _, edit := range edits {
		out.WriteString(source[offset:edit.start])
		out.WriteString(edit.text)
		offset = edit.end
	}
	out.WriteString(source[offset:])
	source = out.String()
	if len(input.metadata) == 0 {
		return source, nil
	}
	end := frontmatterEnd(source)
	var metadata yaml.Node
	if err := yaml.Unmarshal([]byte(source[:end]), &metadata); err != nil {
		return "", err
	}
	if len(metadata.Content) != 1 || metadata.Content[0].Kind != yaml.MappingNode {
		return "", errf("작업 문서의 속성을 읽을 수 없습니다")
	}
	mapping := metadata.Content[0]
	for key, value := range input.metadata {
		var target *yaml.Node
		for i := 0; i+1 < len(mapping.Content); i += 2 {
			if mapping.Content[i].Value == key {
				target = mapping.Content[i+1]
				break
			}
		}
		if target == nil {
			target = &yaml.Node{}
			mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, target)
		}
		target.SetString(value)
	}
	encoded, err := yaml.Marshal(&metadata)
	if err != nil {
		return "", err
	}
	return "---" + eol + strings.ReplaceAll(string(encoded), "\n", eol) + "---" + eol + source[end:], nil
}

func taskSectionText(text, eol string) string {
	return strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\n", eol)
}

func (m *MemoryService) UpdateTask(workspace, target string, raw json.RawMessage) (any, error) {
	if err := ValidateWorkspace(workspace); err != nil {
		return nil, err
	}
	if strings.TrimSpace(target) == "" {
		return nil, errf("갱신할 작업 ID 또는 경로를 지정하세요")
	}
	input, err := decodeTaskInput(raw)
	if err != nil {
		return nil, err
	}
	m.files.mu.Lock()
	path, err := m.updateTaskLocked(workspace, target, input)
	m.files.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if _, err := m.Refresh(); err != nil {
		return nil, fmt.Errorf("작업 %s는 저장됐지만 조회 결과를 갱신하지 못했습니다: %w; ctm refresh를 실행하세요", path, err)
	}
	return m.Execute(Query{Kind: "Read", Target: path}, Scope{Workspaces: []string{workspace}})
}

func (m *MemoryService) updateTaskLocked(workspace, target string, input taskInput) (string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	board, err := m.snapshot.taskBoard(workspace)
	if err != nil {
		return "", err
	}
	selected, err := findTask(board.Items, target)
	if err != nil {
		return "", err
	}
	path := selected.Path
	absolute, err := m.files.document(path)
	if err != nil {
		return "", err
	}
	original, err := os.ReadFile(absolute)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(original) {
		return "", errf("UTF-8 문서를 읽을 수 없습니다: %s", path)
	}
	doc, err := m.snapshot.document(path)
	if err != nil {
		return "", err
	}
	if doc.Source != string(original) {
		properties, err := m.snapshot.Engine.sourceProperties(string(original))
		if err != nil {
			return "", err
		}
		if properties.kind != "task" || properties.id != selected.ID {
			return "", errf("작업 식별자가 바뀌었습니다. ctm refresh 후 다시 갱신하세요")
		}
		doc, _, err = parseDocument(m.layout, m.snapshot.Engine, path, string(original), properties)
		if err != nil {
			return "", err
		}
	}
	if doc.metadataErr != nil {
		return "", doc.metadataErr
	}
	content, err := editTaskSource(doc, input)
	if err != nil {
		return "", err
	}
	version := FileVersion(string(original))
	return path, m.files.writeLocked(path, content, &version, false)
}
