package ctm

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

type HandoffRequest struct {
	Workspace string          `json:"workspace"`
	Target    string          `json:"target,omitempty"`
	From      *string         `json:"from,omitempty"`
	Data      json.RawMessage `json:"data,omitempty"`
}

type HandoffResult struct {
	Path   string `json:"path"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Next   string `json:"next"`
}

type handoffCapture struct {
	Title      string   `json:"title"`
	Request    string   `json:"request"`
	Current    string   `json:"current"`
	Decisions  []string `json:"decisions"`
	Blockers   []string `json:"blockers"`
	Remaining  []string `json:"remaining"`
	Next       string   `json:"next"`
	References []string `json:"references"`
}

type handoffMetadata struct {
	Kind   string `yaml:"kind"`
	Title  string `yaml:"title"`
	Status string `yaml:"status"`
}

func decodeHandoffData(raw json.RawMessage) (handoffCapture, error) {
	var data handoffCapture
	if !utf8.Valid(raw) {
		return data, errf("넘길 내용을 UTF-8 형식의 JSON으로 작성하세요")
	}
	// Check exact field names and duplicates before decoding the typed values.
	decoder := json.NewDecoder(bytes.NewReader(raw))
	start, err := decoder.Token()
	if err != nil || start != json.Delim('{') {
		return data, errf("넘길 내용을 JSON 객체로 작성하세요")
	}
	fields := map[string]bool{}
	allowed := []string{"title", "request", "current", "decisions", "blockers", "remaining", "next", "references"}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return data, errf("JSON을 읽을 수 없습니다: %w", err)
		}
		name, ok := key.(string)
		if !ok || !contains(allowed, name) || fields[name] {
			return data, errf("사용할 수 없거나 중복된 항목이 있습니다: %v", key)
		}
		fields[name] = true
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return data, errf("%s 항목을 읽을 수 없습니다: %w", name, err)
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return data, errf("null을 사용할 수 없습니다. %s에 값을 지정하세요", name)
		}
	}
	if _, err := decoder.Token(); err != nil {
		return data, errf("JSON을 읽을 수 없습니다: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return data, errf("--data에는 JSON 객체 하나만 지정하세요")
	}
	for _, name := range allowed {
		if !fields[name] {
			return data, errf("필수 항목을 작성하세요: %s", name)
		}
	}
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&data); err != nil {
		return data, errf("각 항목을 정해진 자료형으로 작성하세요: %w", err)
	}
	for _, field := range []struct{ name, value string }{{"title", data.Title}, {"request", data.Request}, {"current", data.Current}, {"next", data.Next}} {
		if strings.TrimSpace(field.value) == "" {
			return data, errf("%s에 내용을 작성하세요. 빈 문자열이나 공백만 적을 수는 없습니다", field.name)
		}
	}
	if utf8.RuneCountInString(data.Title) > 200 || strings.IndexFunc(data.Title, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }) >= 0 {
		return data, errf("인계 제목은 줄바꿈 없이 1자부터 200자까지 작성하세요")
	}
	for _, field := range []struct {
		name   string
		values []string
	}{{"decisions", data.Decisions}, {"blockers", data.Blockers}, {"remaining", data.Remaining}, {"references", data.References}} {
		for _, value := range field.values {
			if strings.TrimSpace(value) == "" {
				return data, errf("%s 목록에 빈 항목이 있습니다. 내용을 적거나 해당 항목을 빼세요", field.name)
			}
		}
	}
	return data, nil
}

func handoffMarkdown(data handoffCapture) (string, error) {
	metadata, err := yaml.Marshal(handoffMetadata{"handoff", data.Title, "active"})
	if err != nil {
		return "", err
	}
	var out strings.Builder
	out.WriteString("---\n")
	out.Write(metadata)
	out.WriteString("---\n\n# " + handoffIndexText(data.Title) + "\n")
	section := func(title, value string) {
		out.WriteString("\n## " + title + "\n\n" + value + "\n")
	}
	list := func(values []string) string {
		if len(values) == 0 {
			return "기록된 내용 없음."
		}
		items := make([]string, len(values))
		for i, value := range values {
			items[i] = "- " + strings.ReplaceAll(value, "\n", "\n  ")
		}
		return strings.Join(items, "\n")
	}
	section("사용자 요청과 제약", data.Request)
	section("현재 상태", data.Current)
	section("결정과 이유", list(data.Decisions))
	section("막힌 점", list(data.Blockers))
	section("남은 일", list(data.Remaining))
	section("다음 행동", data.Next)
	section("관련 자료", list(data.References))
	return out.String(), nil
}

// Index text is plain, single-line Markdown, never caller-controlled syntax.
func handoffIndexText(value string) string {
	value = strings.Join(strings.Fields(value), " ")
	var out strings.Builder
	for _, r := range value {
		if strings.ContainsRune("\\`*_{}[]<>()#+-.!|~&", r) {
			out.WriteByte('\\')
		}
		out.WriteRune(r)
	}
	return out.String()
}

// Match a parsed reference at the list item's parsed content position, not a
// secondary reference elsewhere in that entry.
func handoffLeadingLink(line string, column int, link Link) bool {
	target := link.Target
	if link.Fragment != nil {
		target += "#" + *link.Fragment
	}
	if link.Kind == "wiki" {
		ref := "[[" + target
		if link.Label != nil && *link.Label != "" {
			ref += "|" + *link.Label
		}
		return strings.HasPrefix(line[column:], ref+"]]")
	}
	if link.Label == nil {
		return false
	}
	return strings.HasPrefix(line[column:], "["+*link.Label+"]("+target+")") ||
		strings.HasPrefix(line[column:], "["+handoffIndexText(*link.Label)+"]("+target+")")
}

// Index edits preserve existing source, including incomplete Markdown examples.
func (m *MemoryService) editHandoffIndex(source, contextPath string, result HandoffResult, close bool) (string, error) {
	m.mu.RLock()
	doc, err := m.snapshot.Catalog.documentForSource(m.layout, m.snapshot.Engine, contextPath, source)
	if err != nil {
		m.mu.RUnlock()
		return "", err
	}
	lines := strings.SplitAfter(doc.Source, "\n")
	selected := map[int]bool{}
	for _, link := range doc.links {
		column, listed := doc.listItems[link.Line]
		if !listed || link.Line < 1 || link.Line > len(lines) || !handoffLeadingLink(lines[link.Line-1], column, link) {
			continue
		}
		resolved := Resolve(m.snapshot.Catalog, m.layout, Scope{All: true}, link.Target, doc, link.Kind, link.Fragment)
		if resolved.Status == "resolved" && resolved.Path != nil && *resolved.Path == result.Path {
			selected[link.Line] = true
		}
	}
	m.mu.RUnlock()
	eol := "\n"
	if strings.Contains(source, "\r\n") {
		eol = "\r\n"
	}
	relative, err := filepath.Rel(filepath.Dir(filepath.FromSlash(contextPath)), filepath.FromSlash(result.Path))
	if err != nil {
		return "", err
	}
	target := (&url.URL{Path: "./" + filepath.ToSlash(relative)}).EscapedPath()
	// Parentheses are legal URL path bytes but delimit Markdown destinations.
	target = strings.NewReplacer("(", "%28", ")", "%29").Replace(target)
	entry := "- [" + handoffIndexText(result.Title) + "](" + target + ") — " + handoffIndexText(result.Next) + eol
	var sections []Heading
	for _, heading := range doc.Headings {
		if heading.Level == 2 && heading.Title == "이어갈 일" {
			sections = append(sections, heading)
		}
	}
	insertLine := 0
	if len(sections) > 0 {
		insertLine = sections[0].syntaxEndLine
	}
	var out strings.Builder
	insertAt := -1
	found := false
	for i, line := range lines {
		inSection := false
		for _, section := range sections {
			if i+1 > section.Line && i+1 <= section.EndLine {
				inSection = true
				break
			}
		}
		owned := inSection && selected[i+1]
		if owned {
			if !close && !found {
				out.WriteString(entry)
			}
			found = true
		} else {
			out.WriteString(line)
		}
		if i+1 == insertLine {
			insertAt = out.Len()
		}
	}
	current := out.String()
	if close || found {
		return current, nil
	}
	if insertAt >= 0 {
		// Immediately after a parsed heading is outside its following blocks.
		prefix := current[:insertAt]
		if !strings.HasSuffix(prefix, "\n") {
			prefix += eol
		}
		return prefix + eol + entry + eol + current[insertAt:], nil
	}
	addition := eol + "## 이어갈 일" + eol + eol + entry
	if doc.appendSafe {
		prefix := source
		if prefix != "" && !strings.HasSuffix(prefix, "\n") {
			prefix += eol
		}
		return prefix + addition, nil
	}
	// A parsed heading is a safe insertion point even when a later unfinished
	// example would absorb text appended at the end of the document.
	gap := frontmatterEnd(source)
	for _, heading := range doc.Headings {
		if heading.Level == 1 && heading.Title == "Context" {
			gap = 0
			for _, line := range lines[:heading.syntaxEndLine] {
				gap += len(line)
			}
			break
		}
	}
	preamble := contextTemplate
	if eol == "\r\n" {
		preamble = strings.ReplaceAll(preamble, "\n", eol)
	}
	if strings.HasPrefix(source, preamble) {
		gap = len(preamble)
	}
	prefix := source[:gap]
	if prefix != "" && !strings.HasSuffix(prefix, "\n") {
		prefix += eol
	}
	return prefix + addition + eol + source[gap:], nil
}

// handoffSource uses the same confinement checks as every CTM document write.
func (m *MemoryService) handoffSource(path string) (string, bool, error) {
	p, err := m.files.document(path)
	if err != nil {
		return "", false, err
	}
	info, err := os.Stat(p)
	if os.IsNotExist(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	if !info.Mode().IsRegular() {
		return "", false, ErrInvalidPath
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return "", false, err
	}
	if !utf8.Valid(data) {
		return "", false, errf("UTF-8이 아닌 문서는 수정할 수 없습니다: %s", path)
	}
	return string(data), true, nil
}

func (m *MemoryService) existingHandoff(path string) (HandoffResult, string, error) {
	result := HandoffResult{Path: path}
	source, exists, err := m.handoffSource(path)
	if err != nil {
		return result, "", err
	}
	if !exists {
		return result, "", fmt.Errorf("인계 문서 %s: %w", path, ErrNotFound)
	}
	m.mu.RLock()
	doc, err := m.snapshot.Catalog.documentForSource(m.layout, m.snapshot.Engine, path, source)
	m.mu.RUnlock()
	if err != nil {
		return result, "", err
	}
	if doc.metadataErr != nil {
		return result, "", doc.metadataErr
	}
	metadata := doc.Metadata
	if metadata["kind"] != "handoff" || (metadata["status"] != "active" && metadata["status"] != "closed") || strings.TrimSpace(str(metadata["title"])) == "" {
		return result, "", errf("인계 문서의 속성을 확인하세요: %s", path)
	}
	result.Title, result.Status = str(metadata["title"]), str(metadata["status"])
	lines := strings.SplitAfter(source, "\n")
	for _, heading := range doc.Headings {
		if heading.Level == 2 && heading.Title == "다음 행동" {
			result.Next = strings.TrimSpace(strings.Join(lines[heading.Line:min(heading.EndLine, len(lines))], ""))
			break
		}
	}
	return result, source, nil
}

func (m *MemoryService) SaveHandoff(r HandoffRequest) (HandoffResult, error) {
	if err := ValidateWorkspace(r.Workspace); err != nil {
		return HandoffResult{}, err
	}
	data, err := decodeHandoffData(r.Data)
	if err != nil {
		return HandoffResult{}, err
	}
	path := ""
	if r.Target == "" {
		if r.From != nil {
			return HandoffResult{}, errf("--from과 함께 갱신할 문서를 지정하세요")
		}
		var random [12]byte
		if _, err := rand.Read(random[:]); err != nil {
			return HandoffResult{}, err
		}
		path = "workspaces/" + r.Workspace + "/handoffs/h-" + hex.EncodeToString(random[:]) + ".md"
	}
	result := HandoffResult{Path: path, Title: data.Title, Status: "active", Next: data.Next}
	content, err := handoffMarkdown(data)
	if err != nil {
		return result, err
	}
	return m.persistHandoff(r, result, content, false)
}

func (m *MemoryService) CloseHandoff(r HandoffRequest) (HandoffResult, error) {
	if err := ValidateWorkspace(r.Workspace); err != nil {
		return HandoffResult{}, err
	}
	if strings.TrimSpace(r.Target) == "" {
		return HandoffResult{}, errf("종료할 문서를 지정하세요")
	}
	if len(r.Data) > 0 {
		return HandoffResult{}, errf("handoff close에는 data를 전달하지 않습니다")
	}
	return m.persistHandoff(r, HandoffResult{}, "", true)
}

// Keep the shared file lock from the latest-source reads through both writes.
// Refresh runs after releasing it: history recording also takes this lock.
func (m *MemoryService) persistHandoff(r HandoffRequest, result HandoffResult, content string, close bool) (HandoffResult, error) {
	m.files.mu.Lock()
	persisted, err := m.persistHandoffLocked(r, &result, content, close)
	m.files.mu.Unlock()
	if err != nil {
		return result, err
	}
	if _, err := m.Refresh(); err != nil {
		return result, fmt.Errorf("문서 %s와 %s의 링크는 저장됐지만 조회 결과를 갱신하지 못했습니다: %w; ctm refresh를 실행하세요", result.Path, persisted, err)
	}
	return result, nil
}

func (m *MemoryService) persistHandoffLocked(r HandoffRequest, result *HandoffResult, content string, close bool) (string, error) {
	var original string
	create := true
	if r.Target != "" {
		m.mu.RLock()
		value, err := m.snapshot.Execute(m.layout, Query{Kind: "Resolve", Target: r.Target, From: r.From}, Scope{Workspaces: []string{r.Workspace}}, m.analyzer)
		m.mu.RUnlock()
		if err != nil {
			return "", err
		}
		resolved := value.(Resolution)
		if err := requireResolved(resolved); err != nil {
			return "", err
		}
		_, workspace := ownership(*resolved.Path)
		if workspace == nil || *workspace != r.Workspace {
			return "", errf("선택한 워크스페이스의 문서만 수정할 수 있습니다: %s", *resolved.Path)
		}
		result.Path = *resolved.Path
		existing, source, err := m.existingHandoff(result.Path)
		if err != nil {
			return "", err
		}
		original, create = source, false
		if close {
			*result = existing
			result.Status = "closed"
			content = source
			if existing.Status != "closed" {
				content, err = updateHandoffMetadata(source, source, map[string]string{"status": "closed"})
				if err != nil {
					return "", err
				}
			}
		} else if existing.Status == "closed" {
			return "", errf("종료된 인계는 갱신할 수 없습니다: %s", result.Path)
		}
		if !close {
			content, err = updateHandoffMetadata(source, content, map[string]string{"title": result.Title, "status": "active"})
			if err != nil {
				return "", err
			}
		}
	}
	contextPath := "workspaces/" + r.Workspace + "/context.md"
	context, exists, err := m.handoffSource(contextPath)
	if err != nil {
		return "", err
	}
	if !exists && !close {
		context = contextTemplate
	}
	updated, err := m.editHandoffIndex(context, contextPath, *result, close)
	if err != nil {
		return "", err
	}
	// Validate both destination paths before the first mutation.
	if _, err := m.files.document(result.Path); err != nil {
		return "", err
	}
	if content != original || create {
		version := FileVersion(original)
		if err := m.files.writeLocked(result.Path, content, &version, create); err != nil {
			// Exclusive creation may have left a short file after an I/O failure.
			if create && !errors.Is(err, ErrExists) {
				if p, pathErr := m.files.document(result.Path); pathErr == nil {
					if _, statErr := os.Stat(p); statErr == nil {
						return "", fmt.Errorf("인계 문서 %s 저장에 실패해 일부 내용만 남았을 수 있습니다: %w; context.md는 변경하지 않았습니다", result.Path, err)
					}
				}
			}
			return "", err
		}
	}
	if updated != context || (!exists && !close) {
		version := FileVersion(context)
		if err := m.files.writeLocked(contextPath, updated, &version, !exists); err != nil {
			return "", fmt.Errorf("문서 %s는 %s 상태로 저장됐지만 %s의 링크를 갱신하지 못했습니다: %w; 저장된 문서를 직접 읽어 확인하세요", result.Path, result.Status, contextPath, err)
		}
	}
	return contextPath, nil
}

// Keep user metadata (including aliases) while replacing only owned values/body.
func updateHandoffMetadata(source, content string, values map[string]string) (string, error) {
	end := frontmatterEnd(source)
	var metadata yaml.Node
	if err := yaml.Unmarshal([]byte(source[:end]), &metadata); err != nil {
		return "", err
	}
	if len(metadata.Content) != 1 || metadata.Content[0].Kind != yaml.MappingNode {
		return "", errf("인계 문서의 속성을 읽을 수 없습니다")
	}
	mapping := metadata.Content[0]
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if value, ok := values[mapping.Content[i].Value]; ok {
			mapping.Content[i+1].SetString(value)
		}
	}
	encoded, err := yaml.Marshal(&metadata)
	if err != nil {
		return "", err
	}
	return "---\n" + string(encoded) + "---\n" + content[frontmatterEnd(content):], nil
}
