package core

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	descriptionMaxRunes = 200
	indexLimit          = 60
)

var mdLinkPattern = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

func extractLinks(docPath, body string) []string {
	dir := path.Dir(docPath)
	seen := map[string]bool{}
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		cleaned := stripInlineCode(line)
		for _, match := range mdLinkPattern.FindAllStringSubmatch(cleaned, -1) {
			if match[1] == "!" {
				continue
			}
			resolved, ok := resolveMarkdownTarget(dir, match[2])
			if ok {
				seen[resolved] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for target := range seen {
		out = append(out, target)
	}
	sort.Strings(out)
	return out
}

func stripInlineCode(line string) string {
	var out strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		if line[i] == '`' {
			inCode = !inCode
			continue
		}
		if !inCode {
			out.WriteByte(line[i])
		}
	}
	return out.String()
}

func resolveMarkdownTarget(baseDir, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") || strings.Contains(raw, "://") || strings.HasPrefix(strings.ToLower(raw), "mailto:") {
		return "", false
	}
	if idx := strings.IndexAny(raw, "#?"); idx >= 0 {
		raw = raw[:idx]
	}
	if raw == "" {
		return "", false
	}
	var joined string
	if strings.HasPrefix(raw, "/") {
		joined = path.Clean(strings.TrimPrefix(raw, "/"))
		if !strings.HasPrefix(joined, knowledgeRoot+"/") {
			joined = path.Clean(knowledgeRoot + "/" + joined)
		}
	} else {
		joined = path.Clean(baseDir + "/" + raw)
	}
	if (!strings.HasPrefix(joined, knowledgeRoot+"/") && !strings.HasPrefix(joined, specsRoot+"/")) || !cleanRelative(joined) {
		return "", false
	}
	return joined, true
}

func actorTimeNode(entry ActorTime) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	if entry.By != "" {
		setMappingNode(node, "by", stringNode(entry.By))
	}
	if entry.At != "" {
		setMappingNode(node, "at", stringNode(entry.At))
	}
	return node
}

func sourcesNode(sources []SourceRef) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, src := range sources {
		item := &yaml.Node{Kind: yaml.MappingNode}
		if src.ID != "" {
			setMappingNode(item, "id", stringNode(src.ID))
		}
		if src.Title != "" {
			setMappingNode(item, "title", stringNode(src.Title))
		}
		if src.Resource != "" {
			setMappingNode(item, "resource", stringNode(src.Resource))
		}
		if src.LastModified != "" {
			setMappingNode(item, "last_modified", stringNode(src.LastModified))
		}
		if src.Author != "" {
			setMappingNode(item, "author", stringNode(src.Author))
		}
		seq.Content = append(seq.Content, item)
	}
	return seq
}

func stringsNode(items []string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		seq.Content = append(seq.Content, stringNode(item))
	}
	return seq
}

func appendVerified(source, by string, at time.Time, staleAfter string) (string, error) {
	return updateFrontmatter(source, func(mapping *yaml.Node) error {
		entry := actorTimeNode(ActorTime{By: by, At: at.UTC().Format(time.RFC3339)})
		existing := findMappingNode(mapping, "verified")
		var seq *yaml.Node
		switch {
		case existing != nil && existing.Kind == yaml.SequenceNode:
			seq = existing
		case existing != nil && existing.Kind == yaml.MappingNode:
			seq = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{existing}}
		case existing != nil && existing.Kind == yaml.ScalarNode && strings.TrimSpace(existing.Value) != "":
			seq = &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{actorTimeNode(ActorTime{By: "process:legacy", At: strings.TrimSpace(existing.Value)})}}
		default:
			seq = &yaml.Node{Kind: yaml.SequenceNode}
		}
		seq.Content = append(seq.Content, entry)
		setMappingNode(mapping, "verified", seq)
		if staleAfter != "" {
			setMappingNode(mapping, "stale_after", stringNode(staleAfter))
		}
		return nil
	})
}

func renderRootIndex(workspaces []string) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("okf_version: \"" + OKFVersion + "\"\n")
	b.WriteString("title: CTM Knowledge\n")
	b.WriteString("description: Workspace and shared knowledge bundle managed by ctm.\n")
	b.WriteString("---\n\n")
	b.WriteString("# Knowledge\n\n")
	b.WriteString("## Shared\n")
	b.WriteString("- [Shared](./shared/index.md)\n")
	if len(workspaces) > 0 {
		b.WriteString("\n## Workspaces\n")
		for _, ws := range workspaces {
			b.WriteString("- [" + ws + "](./workspaces/" + ws + "/index.md)\n")
		}
	}
	return b.String()
}

func renderDirIndex(heading string, subdirs []string, docs []*Doc) string {
	var b strings.Builder
	b.WriteString("# " + heading + "\n")
	if len(subdirs) > 0 {
		b.WriteString("\n## Sections\n")
		for _, sub := range subdirs {
			b.WriteString("- [" + sub + "](./" + sub + "/index.md)\n")
		}
	}
	active := []*Doc{}
	deprecated := []*Doc{}
	for _, doc := range docs {
		if strings.EqualFold(doc.Status, "deprecated") {
			deprecated = append(deprecated, doc)
		} else {
			active = append(active, doc)
		}
	}
	if len(active) > 0 {
		b.WriteString("\n## Concepts\n")
		for _, doc := range active {
			b.WriteString(indexDocLine(doc))
		}
	}
	if len(deprecated) > 0 {
		b.WriteString("\n## Deprecated\n")
		for _, doc := range deprecated {
			b.WriteString(indexDocLine(doc))
		}
	}
	return b.String()
}

func indexDocLine(doc *Doc) string {
	base := path.Base(doc.Path)
	line := "- [" + doc.Title + "](./" + base + ")"
	if doc.Description != "" {
		line += " — " + shorten(doc.Description, 140)
	}
	return line + "\n"
}

func (h Home) buildIndexes() (map[string]string, error) {
	view, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	workspaces, err := h.Workspaces()
	if err != nil {
		return nil, err
	}
	knowledgeSpaces := []string{}
	for _, ws := range workspaces {
		if _, err := os.Stat(h.path(knowledgeSpaceRoot(ws))); err == nil {
			knowledgeSpaces = append(knowledgeSpaces, ws)
		}
	}
	sort.Strings(knowledgeSpaces)

	dirDocs := map[string][]*Doc{}
	dirSubs := map[string]map[string]bool{}
	dirHeading := map[string]string{
		knowledgeRoot + "/shared": "Shared",
	}
	for _, ws := range knowledgeSpaces {
		dirHeading[knowledgeSpaceRoot(ws)] = ws
	}
	ensureDir := func(dir string) {
		if _, ok := dirHeading[dir]; !ok {
			dirHeading[dir] = path.Base(dir)
		}
	}
	for _, doc := range view.Docs {
		if doc.Layer != LayerKnowledge {
			continue
		}
		dir := path.Dir(doc.Path)
		dirDocs[dir] = append(dirDocs[dir], doc)
		ensureDir(dir)
		root := knowledgeSpaceRoot(doc.Space)
		for cur := dir; cur != root && strings.HasPrefix(cur, root+"/"); cur = path.Dir(cur) {
			parent := path.Dir(cur)
			ensureDir(parent)
			if dirSubs[parent] == nil {
				dirSubs[parent] = map[string]bool{}
			}
			dirSubs[parent][path.Base(cur)] = true
		}
	}
	files := map[string]string{
		knowledgeRoot + "/index.md": renderRootIndex(knowledgeSpaces),
	}
	dirs := make([]string, 0, len(dirHeading))
	for dir := range dirHeading {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		subs := make([]string, 0, len(dirSubs[dir]))
		for sub := range dirSubs[dir] {
			subs = append(subs, sub)
		}
		sort.Strings(subs)
		docs := dirDocs[dir]
		sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
		files[dir+"/index.md"] = renderDirIndex(dirHeading[dir], subs, docs)
	}
	return files, nil
}

func (h Home) syncIndexesUnlocked() ([]string, error) {
	desired, err := h.buildIndexes()
	if err != nil {
		return nil, err
	}
	touched := []string{}
	for rel, content := range desired {
		existing, readErr := os.ReadFile(h.path(rel))
		if readErr != nil || string(existing) != content {
			if err := writeFile(h.path(rel), content); err != nil {
				return nil, err
			}
			touched = append(touched, rel)
		}
	}
	base := h.path(knowledgeRoot)
	_ = filepath.WalkDir(base, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != "index.md" {
			return nil
		}
		rel, err := filepath.Rel(h.Dir, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if _, ok := desired[rel]; !ok {
			if os.Remove(p) == nil {
				touched = append(touched, rel)
			}
		}
		return nil
	})
	sort.Strings(touched)
	return touched, nil
}

func (h Home) SyncIndexes() ([]string, error) {
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	touched, err := h.syncIndexesUnlocked()
	if err != nil || len(touched) == 0 {
		return touched, err
	}
	return touched, h.commit("목차 동기화", touched...)
}

func (h Home) appendLog(entry string) (string, error) {
	logPath := knowledgeRoot + "/log.md"
	dayHeading := "## " + time.Now().Format("2006-01-02")
	bullet := "- " + strings.Join(strings.Fields(entry), " ")
	raw, err := os.ReadFile(h.path(logPath))
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	text := strings.ReplaceAll(string(raw), "\r\n", "\n")
	if strings.TrimSpace(text) == "" {
		text = "# Log\n\n" + dayHeading + "\n" + bullet + "\n"
		return logPath, writeFile(h.path(logPath), text)
	}
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := make([]string, 0, len(lines)+3)
	inserted := false
	for _, line := range lines {
		out = append(out, line)
		if !inserted && strings.TrimSpace(line) == dayHeading {
			out = append(out, bullet)
			inserted = true
		}
	}
	if !inserted {
		out = make([]string, 0, len(lines)+4)
		placed := false
		for _, line := range lines {
			if !placed && strings.HasPrefix(line, "## ") {
				out = append(out, dayHeading, bullet, "")
				placed = true
			}
			out = append(out, line)
		}
		if !placed {
			out = append(out, "", dayHeading, bullet)
		}
	}
	return logPath, writeFile(h.path(logPath), strings.Join(out, "\n")+"\n")
}

var conceptStatuses = []string{"active", "draft", "deprecated"}

type ConceptInput struct {
	Type        Optional[string]      `json:"type"`
	Title       Optional[string]      `json:"title"`
	Description Optional[string]      `json:"description"`
	Body        Optional[string]      `json:"body"`
	Tags        Optional[[]string]    `json:"tags"`
	Resource    Optional[string]      `json:"resource"`
	Status      Optional[string]      `json:"status"`
	StaleAfter  Optional[string]      `json:"stale_after"`
	Sources     Optional[[]SourceRef] `json:"sources"`
	By          string                `json:"by"`
	Verify      bool                  `json:"verify"`
	Base        string                `json:"base"`
}

func (in ConceptInput) hasContent() bool {
	return in.Type.Set || in.Title.Set || in.Description.Set || in.Body.Set ||
		in.Tags.Set || in.Resource.Set || in.StaleAfter.Set || in.Sources.Set
}

func (in ConceptInput) hasChanges() bool {
	return in.hasContent() || in.Status.Set || in.Verify
}

func cleanTags(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func cleanSources(items []SourceRef) []SourceRef {
	out := make([]SourceRef, 0, len(items))
	for _, src := range items {
		cleaned := SourceRef{
			ID:           strings.TrimSpace(src.ID),
			Title:        strings.TrimSpace(src.Title),
			Resource:     strings.TrimSpace(src.Resource),
			LastModified: strings.TrimSpace(src.LastModified),
			Author:       strings.TrimSpace(src.Author),
		}
		if cleaned.ID != "" || cleaned.Title != "" || cleaned.Resource != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func (in *ConceptInput) validate() error {
	if in.Type.Set {
		in.Type.Value = strings.TrimSpace(in.Type.Value)
		if in.Type.Value == "" {
			return errf("문서 종류(type)는 비워둘 수 없습니다")
		}
	}
	if in.Title.Set {
		in.Title.Value = strings.TrimSpace(in.Title.Value)
		if in.Title.Value == "" {
			return errf("문서 제목(title)은 비워둘 수 없습니다")
		}
	}
	if in.Status.Set {
		in.Status.Value = strings.TrimSpace(in.Status.Value)
		if in.Status.Value == "" || !contains(conceptStatuses, in.Status.Value) {
			return errf("status는 %s 중 하나여야 합니다", strings.Join(conceptStatuses, ", "))
		}
	}
	if in.StaleAfter.Set {
		in.StaleAfter.Value = strings.TrimSpace(in.StaleAfter.Value)
		if in.StaleAfter.Value != "" {
			if _, ok := parseTimestamp(in.StaleAfter.Value); !ok {
				return errf("stale_after는 ISO 8601 날짜 또는 시각이어야 합니다: %s", in.StaleAfter.Value)
			}
		}
	}
	by := strings.TrimSpace(in.By)
	if by != "" && !validActor(by) {
		return errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	return nil
}

func (h Home) writeConceptUnlocked(target, baseSource string, existed bool, in ConceptInput) (*Doc, error) {
	by := strings.TrimSpace(in.By)
	if by == "" {
		by = "agent:ctm"
	}
	now := time.Now().UTC()
	updated, err := updateFrontmatter(baseSource, func(mapping *yaml.Node) error {
		if in.Type.Set {
			setMappingNode(mapping, "type", stringNode(in.Type.Value))
		} else if findMappingNode(mapping, "type") == nil {
			setMappingNode(mapping, "type", stringNode("concept"))
		}
		if in.Title.Set {
			setMappingNode(mapping, "title", stringNode(in.Title.Value))
		}
		if in.Description.Set {
			if desc := strings.TrimSpace(in.Description.Value); desc != "" {
				setMappingNode(mapping, "description", stringNode(desc))
			} else {
				removeMappingKey(mapping, "description")
			}
		}
		if in.Tags.Set {
			if tags := cleanTags(in.Tags.Value); len(tags) > 0 {
				setMappingNode(mapping, "tags", stringsNode(tags))
			} else {
				removeMappingKey(mapping, "tags")
			}
		}
		if in.Resource.Set {
			if res := strings.TrimSpace(in.Resource.Value); res != "" {
				setMappingNode(mapping, "resource", stringNode(res))
			} else {
				removeMappingKey(mapping, "resource")
			}
		}
		if in.Status.Set {
			setMappingNode(mapping, "status", stringNode(in.Status.Value))
			if in.Status.Value != "deprecated" {
				removeMappingKey(mapping, "superseded_by")
			}
		} else if findMappingNode(mapping, "status") == nil {
			setMappingNode(mapping, "status", stringNode("active"))
		}
		if in.StaleAfter.Set {
			if in.StaleAfter.Value != "" {
				setMappingNode(mapping, "stale_after", stringNode(in.StaleAfter.Value))
			} else {
				removeMappingKey(mapping, "stale_after")
			}
		}
		if in.Sources.Set {
			removeMappingKey(mapping, "source")
			if sources := cleanSources(in.Sources.Value); len(sources) > 0 {
				setMappingNode(mapping, "sources", sourcesNode(sources))
			} else {
				removeMappingKey(mapping, "sources")
			}
		}
		if !existed || in.hasContent() {
			setMappingNode(mapping, "generated", actorTimeNode(ActorTime{By: by, At: now.Format(time.RFC3339)}))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if in.Verify {
		updated, err = appendVerified(updated, by, now, "")
		if err != nil {
			return nil, err
		}
	}
	if in.Body.Set {
		head, _ := splitFrontmatter(updated)
		body := strings.TrimSpace(strings.ReplaceAll(in.Body.Value, "\r\n", "\n"))
		if body == "" {
			updated = "---\n" + head + "---\n"
		} else {
			updated = "---\n" + head + "---\n\n" + body + "\n"
		}
	}
	if err := writeFile(h.path(target), updated); err != nil {
		return nil, err
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	action, verb := "Created", "지식 추가"
	if existed {
		action, verb = "Updated", "지식 수정"
	}
	logPath, err := h.appendLog(action + " `" + target + "` (" + by + ")")
	if err != nil {
		return nil, err
	}
	paths := append([]string{target, logPath}, synced...)
	if err := h.commit(verb+": "+target, paths...); err != nil {
		return nil, err
	}
	return h.parseDoc(target, updated), nil
}

func (h Home) WriteConcept(space, relPath string, in ConceptInput) (*Doc, error) {
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	relPath = strings.TrimSpace(filepath.ToSlash(relPath))
	if relPath == "" {
		return nil, errf("문서 경로를 지정하세요")
	}
	if !isMarkdown(relPath) {
		relPath += ".md"
	}
	target := relPath
	if !strings.HasPrefix(target, knowledgeRoot+"/") {
		target = knowledgeSpaceRoot(space) + "/" + strings.TrimPrefix(target, "/")
	}
	if _, layer, _, ok := locate(target); !ok || layer != LayerKnowledge || !documentPath(target) {
		return nil, errf("지식 문서 경로를 확인하세요: %s", target)
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()

	existingRaw, readErr := os.ReadFile(h.path(target))
	existed := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return nil, readErr
	}
	baseSource := "---\n---\n"
	if existed {
		if !in.hasChanges() {
			return nil, errf("바꿀 항목을 하나 이상 지정하세요")
		}
		baseSource = string(existingRaw)
		merged, noop, err := h.mergeConceptInput(target, baseSource, in)
		if err != nil {
			return nil, err
		}
		if noop {
			return h.parseDoc(target, baseSource), nil
		}
		in = merged
	} else if strings.TrimSpace(in.Base) != "" {
		return nil, missingBaseConflict()
	}
	return h.writeConceptUnlocked(target, baseSource, existed, in)
}

func (h Home) UpdateConcept(relPath string, in ConceptInput) (*Doc, error) {
	if !in.hasChanges() {
		return nil, errf("바꿀 항목을 하나 이상 지정하세요")
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	rel := strings.TrimSpace(filepath.ToSlash(relPath))
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()

	if rel == "" || isReservedOKF(rel) {
		return nil, errf("편집할 수 있는 지식 문서가 아닙니다: %s", relPath)
	}
	if _, layer, _, ok := locate(rel); !ok || layer != LayerKnowledge || !documentPath(rel) {
		return nil, errf("편집할 수 있는 지식 문서가 아닙니다: %s", relPath)
	}
	existingRaw, readErr := os.ReadFile(h.path(rel))
	if os.IsNotExist(readErr) {
		return nil, errf("%w: %s", ErrNotFound, rel)
	}
	if readErr != nil {
		return nil, readErr
	}
	source := string(existingRaw)
	if !utf8.ValidString(source) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
	}
	cur := h.parseDoc(rel, source)
	if cur.MetaErr != "" {
		return nil, errf("문서 속성이 손상되어 편집할 수 없습니다: %s", cur.MetaErr)
	}
	if cur.Type == "" {
		return nil, errf("type 속성이 없는 지식 문서는 편집할 수 없습니다: %s", rel)
	}
	merged, noop, err := h.mergeConceptInput(rel, source, in)
	if err != nil {
		return nil, err
	}
	if noop {
		return cur, nil
	}
	return h.writeConceptUnlocked(rel, source, true, merged)
}

func validActor(by string) bool {
	by = strings.ToLower(strings.TrimSpace(by))
	switch by {
	case "human", "agent", "process":
		return true
	}
	prefix, rest, ok := strings.Cut(by, ":")
	if !ok || strings.TrimSpace(rest) == "" {
		return false
	}
	switch prefix {
	case "human", "agent", "process":
		return true
	}
	return false
}

func (h Home) VerifyDoc(target, space, by, staleAfter, reason string) (*Doc, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}
	_, layer, _, ok := locate(rel)
	if !ok || (layer != LayerKnowledge && layer != LayerSpecs) {
		return nil, errf("지식 또는 스펙 문서만 검증할 수 있습니다: %s", rel)
	}
	by = strings.TrimSpace(by)
	if !validActor(by) {
		return nil, errf("--by에 확인자를 지정하세요 (예: human, agent:이름, process:이름)")
	}
	if staleAfter = strings.TrimSpace(staleAfter); staleAfter != "" {
		if _, ok := parseTimestamp(staleAfter); !ok {
			return nil, errf("stale_after는 ISO 8601 날짜 또는 시각이어야 합니다: %s", staleAfter)
		}
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	updated, err := appendVerified(string(raw), by, time.Now().UTC(), staleAfter)
	if err != nil {
		return nil, err
	}
	if err := writeFile(h.path(rel), updated); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if layer == LayerSpecs {
		message := "스펙 확인: " + rel
		if reason != "" {
			message += "\n\n" + reason
		}
		if err := h.commit(message, rel); err != nil {
			return nil, err
		}
		return h.parseDoc(rel, updated), nil
	}
	entry := "Verified `" + rel + "` (" + by + ")"
	if reason != "" {
		entry += ": " + reason
	}
	logPath, err := h.appendLog(entry)
	if err != nil {
		return nil, err
	}
	message := "지식 검증: " + rel
	if reason != "" {
		message += "\n\n" + reason
	}
	if err := h.commit(message, rel, logPath); err != nil {
		return nil, err
	}
	return h.parseDoc(rel, updated), nil
}

func (h Home) UnverifyDoc(target, space, reason string) (*Doc, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}
	_, layer, _, ok := locate(rel)
	if !ok || (layer != LayerKnowledge && layer != LayerSpecs) {
		return nil, errf("지식 또는 스펙 문서만 확인을 해제할 수 있습니다: %s", rel)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cur := h.parseDoc(rel, string(raw))
	if len(cur.Verified) == 0 {
		return nil, errf("확인 기록이 없는 문서입니다: %s", rel)
	}
	updated, err := updateFrontmatter(string(raw), func(mapping *yaml.Node) error {
		removeMappingKey(mapping, "verified")
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := writeFile(h.path(rel), updated); err != nil {
		return nil, err
	}
	reason = strings.TrimSpace(reason)
	if layer == LayerSpecs {
		message := "스펙 확인 해제: " + rel
		if reason != "" {
			message += "\n\n" + reason
		}
		if err := h.commit(message, rel); err != nil {
			return nil, err
		}
		return h.parseDoc(rel, updated), nil
	}
	entry := "Unverified `" + rel + "`"
	if reason != "" {
		entry += ": " + reason
	}
	logPath, err := h.appendLog(entry)
	if err != nil {
		return nil, err
	}
	message := "지식 확인 해제: " + rel
	if reason != "" {
		message += "\n\n" + reason
	}
	if err := h.commit(message, rel, logPath); err != nil {
		return nil, err
	}
	return h.parseDoc(rel, updated), nil
}

func (h Home) DeprecateDoc(target, space, supersededBy, reason string) (*Doc, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}
	docSpace, layer, _, ok := locate(rel)
	if !ok || layer != LayerKnowledge {
		return nil, errf("지식 문서만 폐기할 수 있습니다: %s", rel)
	}
	var supRel string
	if supersededBy = strings.TrimSpace(supersededBy); supersededBy != "" {
		resolveSpace := space
		if resolveSpace == "" {
			resolveSpace = docSpace
		}
		resolved, err := h.resolvePath(supersededBy, resolveSpace)
		if err != nil {
			return nil, err
		}
		r, err := filepath.Rel(filepath.Dir(h.path(rel)), h.path(resolved))
		if err != nil {
			return nil, err
		}
		supRel = filepath.ToSlash(r)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	updated, err := updateFrontmatter(string(raw), func(mapping *yaml.Node) error {
		setMappingNode(mapping, "status", stringNode("deprecated"))
		if supRel != "" {
			setMappingNode(mapping, "superseded_by", stringNode(supRel))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := writeFile(h.path(rel), updated); err != nil {
		return nil, err
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	entry := "Deprecated `" + rel + "`"
	if supRel != "" {
		entry += " (superseded by `" + supRel + "`)"
	}
	if reason = strings.TrimSpace(reason); reason != "" {
		entry += ": " + reason
	}
	logPath, err := h.appendLog(entry)
	if err != nil {
		return nil, err
	}
	paths := append([]string{rel, logPath}, synced...)
	message := "지식 폐기: " + rel
	if reason != "" {
		message += "\n\n" + reason
	}
	if err := h.commit(message, paths...); err != nil {
		return nil, err
	}
	return h.parseDoc(rel, updated), nil
}

func (h Home) RestoreDoc(target, space, reason string) (*Doc, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}
	_, layer, _, ok := locate(rel)
	if !ok || layer != LayerKnowledge {
		return nil, errf("지식 문서만 복구할 수 있습니다: %s", rel)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	raw, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	cur := h.parseDoc(rel, string(raw))
	if !strings.EqualFold(cur.Status, "deprecated") {
		return nil, errf("폐기된 지식 문서만 복구할 수 있습니다: %s", rel)
	}
	updated, err := updateFrontmatter(string(raw), func(mapping *yaml.Node) error {
		setMappingNode(mapping, "status", stringNode("active"))
		removeMappingKey(mapping, "superseded_by")
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err := writeFile(h.path(rel), updated); err != nil {
		return nil, err
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	entry := "Restored `" + rel + "`"
	if reason = strings.TrimSpace(reason); reason != "" {
		entry += ": " + reason
	}
	logPath, err := h.appendLog(entry)
	if err != nil {
		return nil, err
	}
	paths := append([]string{rel, logPath}, synced...)
	message := "지식 복구: " + rel
	if reason != "" {
		message += "\n\n" + reason
	}
	if err := h.commit(message, paths...); err != nil {
		return nil, err
	}
	return h.parseDoc(rel, updated), nil
}

func (h Home) DeleteDoc(target, space, reason string) (string, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return "", err
	}
	if !documentPath(rel) {
		return "", ErrInvalidPath
	}
	docSpace, layer, _, _ := locate(rel)
	if layer == LayerSpecs && isCanonicalSpec(rel) {
		if _, err := h.SpecRemove(docSpace, specSlugOf(rel), reason); err != nil {
			return "", err
		}
		return rel, nil
	}
	unlock, err := h.Lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	if layer == LayerTasks {
		view, err := h.Load(Scope{Spaces: []string{docSpace}})
		if err != nil {
			return "", err
		}
		allTasks := tasksIn(view, docSpace, "", true)
		var targetID string
		for _, t := range allTasks {
			if t.Path == rel {
				targetID = t.ID
				break
			}
		}
		if targetID != "" {
			blockedByMe := []string{}
			for _, t := range allTasks {
				if t.Path != rel && contains(t.DependsOn, targetID) {
					blockedByMe = append(blockedByMe, t.ID)
				}
			}
			if len(blockedByMe) > 0 {
				return "", errf("다른 작업이 선행 작업으로 참조하고 있어 삭제할 수 없습니다: %s", strings.Join(blockedByMe, ", "))
			}
		}
	}
	if err := os.Remove(h.path(rel)); os.IsNotExist(err) {
		return "", ErrNotFound
	} else if err != nil {
		return "", err
	}
	paths := []string{rel}
	if layer == LayerKnowledge {
		synced, err := h.syncIndexesUnlocked()
		if err != nil {
			return "", err
		}
		entry := "Deleted `" + rel + "`"
		if reason = strings.TrimSpace(reason); reason != "" {
			entry += ": " + reason
		}
		logPath, err := h.appendLog(entry)
		if err != nil {
			return "", err
		}
		paths = append(paths, logPath)
		paths = append(paths, synced...)
	}
	return rel, h.commit("문서 삭제: "+rel, paths...)
}

func (h Home) Edit(rel, content, base string) error {
	if !documentPath(rel) {
		return ErrInvalidPath
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	current, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if string(current) != base {
		return errf("%w. 문서를 다시 열어 주세요", ErrConflict)
	}
	if err := writeFile(h.path(rel), content); err != nil {
		return err
	}
	paths := []string{rel}
	if _, layer, _, _ := locate(rel); layer == LayerKnowledge {
		synced, err := h.syncIndexesUnlocked()
		if err != nil {
			return err
		}
		logPath, err := h.appendLog("Edited `" + rel + "` (human)")
		if err != nil {
			return err
		}
		paths = append(paths, logPath)
		paths = append(paths, synced...)
	}
	return h.commit("직접 수정: "+rel, paths...)
}

type Neighbor struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Type        string `json:"type,omitempty"`
	Trust       string `json:"trust,omitempty"`
	Description string `json:"description,omitempty"`
}

type NeighborsResult struct {
	Path      string     `json:"path"`
	Outgoing  []Neighbor `json:"outgoing"`
	Backlinks []Neighbor `json:"backlinks"`
}

func neighborsIn(view *View, doc *Doc) (outgoing, backlinks []Neighbor) {
	outgoing = []Neighbor{}
	backlinks = []Neighbor{}
	for _, link := range doc.Links {
		if targetDoc := view.find(link); targetDoc != nil {
			outgoing = append(outgoing, Neighbor{targetDoc.Path, targetDoc.Title, targetDoc.Type, targetDoc.Trust, targetDoc.Description})
		} else {
			outgoing = append(outgoing, Neighbor{Path: link, Title: path.Base(link)})
		}
	}
	for _, back := range view.Backlinks(doc.Path) {
		backlinks = append(backlinks, Neighbor{back.Path, back.Title, back.Type, back.Trust, back.Description})
	}
	return outgoing, backlinks
}

func (h Home) Neighbors(target, space string) (*NeighborsResult, error) {
	doc, err := h.Read(target, space)
	if err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	outgoing, backlinks := neighborsIn(view, doc)
	return &NeighborsResult{Path: doc.Path, Outgoing: outgoing, Backlinks: backlinks}, nil
}

type ConceptLine struct {
	Path        string `json:"path"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Trust       string `json:"trust"`
	Status      string `json:"status,omitempty"`
	Demoted     bool   `json:"demoted,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
}

type Summary struct {
	Workspace  string        `json:"workspace"`
	Home       string        `json:"home"`
	IndexPath  string        `json:"index_path"`
	Specs      []Spec        `json:"specs"`
	Tasks      []Task        `json:"tasks"`
	Concepts   []ConceptLine `json:"concepts"`
	More       int           `json:"concepts_more"`
	Shared     []ConceptLine `json:"shared"`
	SharedMore int           `json:"shared_more"`
	Unverified int           `json:"unverified"`
	Demoted    int           `json:"demoted"`
	Stale      int           `json:"stale"`
}

func conceptLines(docs []*Doc) ([]ConceptLine, int) {
	lines := []ConceptLine{}
	for _, doc := range docs {
		if strings.EqualFold(doc.Status, "deprecated") {
			continue
		}
		desc := doc.Description
		if desc == "" {
			desc = doc.Title
		}
		lines = append(lines, ConceptLine{
			Path:        doc.Path,
			Type:        doc.Type,
			Title:       doc.Title,
			Description: shorten(desc, descriptionMaxRunes),
			Trust:       doc.Trust,
			Status:      doc.Status,
			Demoted:     doc.Demoted,
			Stale:       doc.Stale,
		})
	}
	if len(lines) > indexLimit {
		return lines[:indexLimit], len(lines) - indexLimit
	}
	return lines, 0
}

func (h Home) Start(space string) (*Summary, error) {
	if space == "" {
		return nil, errf("--scope에 워크스페이스를 지정하세요")
	}
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	view, err := h.Load(Scope{Spaces: []string{space, ""}})
	if err != nil {
		return nil, err
	}
	wsDocs := view.layer(space, LayerKnowledge)
	sharedDocs := view.layer("", LayerKnowledge)
	summary := &Summary{
		Workspace: space,
		Home:      h.Dir,
		IndexPath: knowledgeSpaceRoot(space) + "/index.md",
		Specs:     specsIn(view, space, false),
		Tasks:     tasksIn(view, space, "", false),
	}
	summary.Concepts, summary.More = conceptLines(wsDocs)
	summary.Shared, summary.SharedMore = conceptLines(sharedDocs)
	for _, spec := range summary.Specs {
		if spec.Demoted {
			summary.Demoted++
		}
		if spec.Stale {
			summary.Stale++
		}
	}
	for _, doc := range append(append([]*Doc{}, wsDocs...), sharedDocs...) {
		if strings.EqualFold(doc.Status, "deprecated") {
			continue
		}
		if doc.Demoted {
			summary.Demoted++
		} else if doc.Trust == TrustUnverified {
			summary.Unverified++
		}
		if doc.Stale {
			summary.Stale++
		}
	}
	return summary, nil
}

func TrustBadge(trust string, demoted, stale bool) string {
	parts := []string{}
	if trust != "" {
		parts = append(parts, trust)
	}
	if demoted {
		parts = append(parts, "demoted")
	}
	if stale {
		parts = append(parts, "stale")
	}
	return strings.Join(parts, "·")
}

func FormatSpecLine(spec Spec) string {
	parts := []string{spec.Status, TrustBadge(spec.Trust, spec.Demoted, spec.Stale)}
	if spec.TasksTotal > 0 {
		parts = append(parts, fmt.Sprintf("작업 %d/%d", spec.TasksDone, spec.TasksTotal))
	}
	if len(spec.OpenQuestions) > 0 {
		parts = append(parts, fmt.Sprintf("미정 %d", len(spec.OpenQuestions)))
	}
	line := fmt.Sprintf("- %s [%s] %s", spec.ID, strings.Join(parts, " · "), spec.Title)
	if spec.Description != "" {
		line += " — " + spec.Description
	}
	if spec.Problem != "" {
		line += fmt.Sprintf("\n  문제: %s (%s)", spec.Problem, spec.Path)
	}
	return line
}

func FormatTaskLine(task Task) string {
	state := task.Status
	if task.Frontier {
		state = "ready"
	} else if task.Blocked && task.Status == "todo" {
		state = "blocked:" + strings.Join(task.OpenDeps, ",")
	}
	meta := []string{state + "·" + task.Priority}
	if task.CheckTotal > 0 {
		meta = append(meta, fmt.Sprintf("%d/%d", task.CheckDone, task.CheckTotal))
	}
	if task.Spec != "" {
		tag := "spec:" + task.Spec
		if len(task.Covers) > 0 {
			tag += "(" + strings.Join(task.Covers, ",") + ")"
		}
		meta = append(meta, tag)
	}
	owner := ""
	if task.Owner != "" {
		owner = " @" + task.Owner
	}
	line := fmt.Sprintf("- %s [%s]%s %s", task.ID, strings.Join(meta, " · "), owner, task.Title)
	if task.Next != "" {
		line += "\n  다음: " + task.Next
	}
	if task.Problem != "" {
		line += fmt.Sprintf("\n  문제: %s (%s)", task.Problem, task.Path)
	}
	return line
}

func FormatStart(s *Summary, guide string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "워크스페이스: %s\n", s.Workspace)
	if len(s.Specs) > 0 {
		b.WriteString("\n스펙\n")
		for _, spec := range s.Specs {
			b.WriteString(FormatSpecLine(spec) + "\n")
		}
	}
	b.WriteString("\n작업\n")
	for _, task := range s.Tasks {
		b.WriteString(FormatTaskLine(task) + "\n")
	}
	if len(s.Tasks) == 0 {
		b.WriteString("- 없음\n")
	}
	index := func(title string, items []ConceptLine, more int) {
		if len(items) == 0 {
			return
		}
		fmt.Fprintf(&b, "\n%s\n", title)
		for _, item := range items {
			fmt.Fprintf(&b, "- %s [%s · %s] — %s\n", item.Path, item.Type, TrustBadge(item.Trust, item.Demoted, item.Stale), item.Description)
		}
		if more > 0 {
			fmt.Fprintf(&b, "- 외 %d개는 ctm search 또는 %s로 찾습니다\n", more, s.IndexPath)
		}
	}
	index("지식. 필요한 것만 ctm read로 읽습니다.", s.Concepts, s.More)
	index("공용 지식", s.Shared, s.SharedMore)
	if len(s.Concepts) == 0 && len(s.Shared) == 0 {
		b.WriteString("\n지식 없음\n")
	}
	alerts := []string{}
	if s.Demoted > 0 {
		alerts = append(alerts, fmt.Sprintf("재확인 필요 %d", s.Demoted))
	}
	if s.Stale > 0 {
		alerts = append(alerts, fmt.Sprintf("만료됨 %d", s.Stale))
	}
	if len(alerts) > 0 {
		fmt.Fprintf(&b, "\n점검 필요: %s (ctm validate --drift --scope %s)\n", strings.Join(alerts, " · "), s.Workspace)
	}
	if trimmed := strings.TrimSpace(guide); trimmed != "" {
		b.WriteString("\n" + trimmed + "\n")
	}
	return b.String()
}
