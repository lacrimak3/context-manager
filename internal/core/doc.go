package core

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"
)

const (
	TrustUnverified       = "unverified"
	TrustMachineConfirmed = "machine-confirmed"
	TrustHumanReviewed    = "human-reviewed"
)

type ActorTime struct {
	By string `yaml:"by" json:"by"`
	At string `yaml:"at" json:"at"`
}

type SourceRef struct {
	ID           string `yaml:"id,omitempty" json:"id,omitempty"`
	Title        string `yaml:"title,omitempty" json:"title,omitempty"`
	Resource     string `yaml:"resource,omitempty" json:"resource,omitempty"`
	LastModified string `yaml:"last_modified,omitempty" json:"last_modified,omitempty"`
	Author       string `yaml:"author,omitempty" json:"author,omitempty"`
}

type Doc struct {
	Path         string         `json:"path"`
	Absolute     string         `json:"absolute_path"`
	Space        string         `json:"space"`
	Layer        string         `json:"layer"`
	Type         string         `json:"type,omitempty"`
	Title        string         `json:"title"`
	Description  string         `json:"description,omitempty"`
	Tags         []string       `json:"tags,omitempty"`
	Resource     string         `json:"resource,omitempty"`
	Status       string         `json:"status,omitempty"`
	StaleAfter   string         `json:"stale_after,omitempty"`
	SupersededBy string         `json:"superseded_by,omitempty"`
	Generated    *ActorTime     `json:"generated,omitempty"`
	Verified     []ActorTime    `json:"verified,omitempty"`
	Sources      []SourceRef    `json:"sources,omitempty"`
	Trust        string         `json:"trust,omitempty"`
	Demoted      bool           `json:"demoted,omitempty"`
	Stale        bool           `json:"stale,omitempty"`
	Links        []string       `json:"links,omitempty"`
	Meta         map[string]any `json:"meta"`
	Lines        int            `json:"lines"`
	Base         string         `json:"base,omitempty"`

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

func normalizeValue(value any) any {
	switch typed := value.(type) {
	case time.Time:
		if typed.Hour() == 0 && typed.Minute() == 0 && typed.Second() == 0 && typed.Nanosecond() == 0 {
			return typed.Format("2006-01-02")
		}
		return typed.Format(time.RFC3339)
	case map[string]any:
		out := make(map[string]any, len(typed))
		for k, v := range typed {
			out[k] = normalizeValue(v)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, v := range typed {
			out[i] = normalizeValue(v)
		}
		return out
	default:
		return value
	}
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
		meta[key] = normalizeValue(value)
	}
	return meta, nil
}

func metaText(meta map[string]any, key string) string {
	text, _ := meta[key].(string)
	return strings.TrimSpace(text)
}

func metaStrings(meta map[string]any, key string) []string {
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
	case string:
		if text := strings.TrimSpace(list); text != "" {
			return []string{text}
		}
	}
	return nil
}

func parseActorTime(raw any) *ActorTime {
	switch value := raw.(type) {
	case map[string]any:
		at := &ActorTime{By: metaText(value, "by"), At: metaText(value, "at")}
		if at.By == "" && at.At == "" {
			return nil
		}
		return at
	case string:
		if text := strings.TrimSpace(value); text != "" {
			return &ActorTime{At: text}
		}
	}
	return nil
}

func parseVerified(meta map[string]any) []ActorTime {
	raw, ok := meta["verified"]
	if !ok || raw == nil {
		return nil
	}
	out := []ActorTime{}
	switch value := raw.(type) {
	case []any:
		for _, item := range value {
			if entry := parseActorTime(item); entry != nil {
				out = append(out, *entry)
			}
		}
	case map[string]any:
		if entry := parseActorTime(value); entry != nil {
			out = append(out, *entry)
		}
	case string:
		if text := strings.TrimSpace(value); text != "" {
			out = append(out, ActorTime{By: "process:legacy", At: text})
		}
	}
	return out
}

func parseSources(meta map[string]any) []SourceRef {
	out := []SourceRef{}
	if raw, ok := meta["sources"]; ok && raw != nil {
		switch items := raw.(type) {
		case []any:
			for _, item := range items {
				switch entry := item.(type) {
				case map[string]any:
					ref := SourceRef{
						ID:           metaText(entry, "id"),
						Title:        metaText(entry, "title"),
						Resource:     metaText(entry, "resource"),
						LastModified: metaText(entry, "last_modified"),
						Author:       metaText(entry, "author"),
					}
					if ref.ID != "" || ref.Title != "" || ref.Resource != "" {
						out = append(out, ref)
					}
				case string:
					if text := strings.TrimSpace(entry); text != "" {
						out = append(out, SourceRef{Resource: text})
					}
				}
			}
		case string:
			if text := strings.TrimSpace(items); text != "" {
				out = append(out, SourceRef{Resource: text})
			}
		}
	}
	if len(out) == 0 {
		if legacy := metaText(meta, "source"); legacy != "" {
			out = append(out, SourceRef{Resource: legacy})
		}
	}
	return out
}

func parseTimestamp(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func computeTrust(generated *ActorTime, verified []ActorTime) (tier string, demoted bool) {
	if len(verified) == 0 {
		return TrustUnverified, false
	}
	var genTime time.Time
	hasGen := false
	if generated != nil {
		genTime, hasGen = parseTimestamp(generated.At)
	}
	tier = TrustUnverified
	validAny := false
	for _, entry := range verified {
		verTime, hasVer := parseTimestamp(entry.At)
		if hasGen {
			if !hasVer || verTime.Before(genTime) {
				continue
			}
		}
		validAny = true
		lowerBy := strings.ToLower(strings.TrimSpace(entry.By))
		if lowerBy == "human" || strings.HasPrefix(lowerBy, "human:") {
			tier = TrustHumanReviewed
		} else if tier != TrustHumanReviewed {
			tier = TrustMachineConfirmed
		}
	}
	if !validAny {
		return TrustUnverified, true
	}
	return tier, false
}

func (d *Doc) SourceSummary() string {
	parts := []string{}
	for _, src := range d.Sources {
		if src.Resource != "" {
			parts = append(parts, src.Resource)
		} else if src.Title != "" {
			parts = append(parts, src.Title)
		}
	}
	return strings.Join(parts, ", ")
}

func (d *Doc) LatestVerified() string {
	best := ""
	var bestTime time.Time
	for _, entry := range d.Verified {
		if t, ok := parseTimestamp(entry.At); ok {
			if best == "" || t.After(bestTime) {
				best, bestTime = entry.At, t
			}
		} else if best == "" && entry.At != "" {
			best = entry.At
		}
	}
	return best
}

func (d *Doc) LatestVerifiedBy() string {
	best := ""
	var bestTime time.Time
	for _, entry := range d.Verified {
		if t, ok := parseTimestamp(entry.At); ok {
			if best == "" || t.After(bestTime) {
				best, bestTime = entry.By, t
			}
		} else if best == "" && entry.By != "" {
			best = entry.By
		}
	}
	return best
}

func (d *Doc) NeedsAttention() bool {
	if d.Layer == LayerSpecs {
		if !isCanonicalSpec(d.Path) || strings.EqualFold(d.Status, "deprecated") || strings.EqualFold(d.Status, "done") {
			return false
		}
		return d.Trust == TrustUnverified || d.Demoted || d.Stale
	}
	if d.Layer != LayerKnowledge || strings.EqualFold(d.Status, "deprecated") || strings.EqualFold(d.Status, "draft") {
		return false
	}
	return d.Trust == TrustUnverified || d.Demoted || d.Stale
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

func (h Home) parseDoc(rel, source string) *Doc {
	space, layer, _, _ := locate(rel)
	header, body := splitFrontmatter(source)
	meta, err := parseMeta(header)
	doc := &Doc{
		Path:     rel,
		Absolute: h.path(rel),
		Space:    space,
		Layer:    layer,
		Meta:     meta,
		Lines:    lineCount(source),
		Source:   source,
		Body:     body,
	}
	if err != nil {
		doc.MetaErr = err.Error()
	}
	doc.Type = metaText(meta, "type")
	doc.Description = metaText(meta, "description")
	doc.Title = metaText(meta, "title")
	doc.Tags = metaStrings(meta, "tags")
	doc.Resource = metaText(meta, "resource")
	doc.Status = metaText(meta, "status")
	doc.StaleAfter = metaText(meta, "stale_after")
	doc.SupersededBy = metaText(meta, "superseded_by")
	doc.Generated = parseActorTime(meta["generated"])
	if doc.Generated == nil {
		if created := metaText(meta, "created"); created != "" {
			doc.Generated = &ActorTime{At: created}
		}
	}
	doc.Verified = parseVerified(meta)
	doc.Sources = parseSources(meta)
	if layer == LayerKnowledge || layer == LayerSpecs {
		doc.Trust, doc.Demoted = computeTrust(doc.Generated, doc.Verified)
		if staleAt, ok := parseTimestamp(doc.StaleAfter); ok && time.Now().After(staleAt) {
			doc.Stale = true
		}
		doc.Links = extractLinks(rel, body)
	}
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

func (h Home) walkDocs() ([]string, error) {
	paths := []string{}
	for _, root := range []string{knowledgeRoot, specsRoot, tasksRoot} {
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
	Docs []*Doc
}

func (h Home) Load(scope Scope) (*View, error) {
	paths, err := h.walkDocs()
	if err != nil {
		return nil, err
	}
	view := &View{Docs: []*Doc{}}
	for _, rel := range paths {
		space, layer, _, ok := locate(rel)
		if !ok || !scope.includes(space) {
			continue
		}
		raw, err := os.ReadFile(h.path(rel))
		if err != nil {
			return nil, err
		}
		source := string(raw)
		if !utf8.ValidString(source) {
			return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
		}
		doc := h.parseDoc(rel, source)
		if layer == LayerKnowledge && doc.Type == "" && doc.MetaErr == "" {
			continue
		}
		view.Docs = append(view.Docs, doc)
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

func (v *View) find(rel string) *Doc {
	for _, doc := range v.Docs {
		if doc.Path == rel {
			return doc
		}
	}
	return nil
}

func (v *View) Backlinks(target string) []*Doc {
	out := []*Doc{}
	for _, doc := range v.Docs {
		if doc.Path == target {
			continue
		}
		if contains(doc.Links, target) {
			out = append(out, doc)
		}
	}
	return out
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
	if readablePath(target) {
		return target, nil
	}
	candidates := []string{
		knowledgeSpaceRoot(space) + "/" + target,
		knowledgeRoot + "/" + target,
	}
	if space != "" {
		candidates = append(candidates,
			specDocPath(space, target),
			specSpaceRoot(space)+"/"+target,
			taskSpaceRoot(space)+"/"+target,
			taskSpaceRoot(space)+"/"+target+".md",
		)
	}
	fallback := ""
	for _, candidate := range candidates {
		if !readablePath(candidate) {
			continue
		}
		if fallback == "" {
			fallback = candidate
		}
		if _, err := os.Stat(h.path(candidate)); err == nil {
			return candidate, nil
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", errf("문서 경로를 확인하세요: %s", target)
}

func (h Home) Read(target, space string) (*Doc, error) {
	rel, err := h.resolvePath(target, space)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, errf("%w: %s", ErrNotFound, rel)
	}
	if err != nil {
		return nil, err
	}
	source := string(raw)
	if !utf8.ValidString(source) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
	}
	doc := h.parseDoc(rel, source)
	if isReservedOKF(rel) {
		doc.Layer = "okf"
	}
	if base, err := h.headCommit(); err == nil {
		doc.Base = base
	}
	return doc, nil
}

type SpaceStats struct {
	Concepts   int `json:"concepts"`
	Specs      int `json:"specs"`
	Tasks      int `json:"tasks"`
	Attention  int `json:"attention"`
	Unverified int `json:"unverified"`
	Demoted    int `json:"demoted"`
	Stale      int `json:"stale"`
}

func (h Home) Stats() (map[string]SpaceStats, error) {
	view, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	out := map[string]SpaceStats{}
	countTrust := func(stats *SpaceStats, doc *Doc) {
		if doc.Demoted {
			stats.Demoted++
		} else if doc.Trust == TrustUnverified {
			stats.Unverified++
		}
		if doc.Stale {
			stats.Stale++
		}
	}
	for _, doc := range view.Docs {
		stats := out[doc.Space]
		switch doc.Layer {
		case LayerTasks:
			if !strings.EqualFold(doc.Status, "done") {
				stats.Tasks++
			}
		case LayerSpecs:
			activeSpec := isCanonicalSpec(doc.Path) && !strings.EqualFold(doc.Status, "done") && !strings.EqualFold(doc.Status, "deprecated")
			if activeSpec {
				stats.Specs++
				countTrust(&stats, doc)
			}
			if doc.NeedsAttention() {
				stats.Attention++
			}
		case LayerKnowledge:
			if !strings.EqualFold(doc.Status, "deprecated") {
				stats.Concepts++
				if !strings.EqualFold(doc.Status, "draft") {
					countTrust(&stats, doc)
				}
			}
			if doc.NeedsAttention() {
				stats.Attention++
			}
		}
		out[doc.Space] = stats
	}
	return out, nil
}

type OverviewSpace struct {
	ID         string `json:"id"`
	Concepts   int    `json:"concepts"`
	Specs      int    `json:"specs"`
	Tasks      int    `json:"tasks"`
	Attention  int    `json:"attention"`
	Unverified int    `json:"unverified"`
	Demoted    int    `json:"demoted"`
	Stale      int    `json:"stale"`
}

type Overview struct {
	Home       string          `json:"home"`
	Version    string          `json:"version"`
	OKFVersion string          `json:"okf_version"`
	Attention  int             `json:"attention"`
	Spaces     []OverviewSpace `json:"spaces"`
}

func (h Home) Overview() (*Overview, error) {
	stats, err := h.Stats()
	if err != nil {
		return nil, err
	}
	updates, err := h.SkillUpdates()
	if err != nil {
		return nil, err
	}
	workspaces, err := h.Workspaces()
	if err != nil {
		return nil, err
	}
	spaces := []OverviewSpace{}
	totalAttention := len(updates)
	for _, space := range append([]string{""}, workspaces...) {
		s := stats[space]
		totalAttention += s.Attention
		spaces = append(spaces, OverviewSpace{
			ID:         spaceName(space),
			Concepts:   s.Concepts,
			Specs:      s.Specs,
			Tasks:      s.Tasks,
			Attention:  s.Attention,
			Unverified: s.Unverified,
			Demoted:    s.Demoted,
			Stale:      s.Stale,
		})
	}
	return &Overview{
		Home:       h.Dir,
		Version:    Version,
		OKFVersion: OKFVersion,
		Attention:  totalAttention,
		Spaces:     spaces,
	}, nil
}

type SpaceDoc struct {
	Path        string   `json:"path"`
	Type        string   `json:"type,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	Status      string   `json:"status,omitempty"`
	Demoted     bool     `json:"demoted,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
	StaleAfter  string   `json:"stale_after,omitempty"`
	Verified    string   `json:"verified,omitempty"`
	VerifiedBy  string   `json:"verified_by,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Lines       int      `json:"lines"`
}

type SpaceView struct {
	ID       string     `json:"id"`
	Concepts []SpaceDoc `json:"concepts"`
	Specs    []Spec     `json:"specs"`
	Tasks    []Task     `json:"tasks"`
}

func (h Home) SpaceView(space string) (*SpaceView, error) {
	if space != "" {
		if err := ValidateWorkspace(space); err != nil {
			return nil, err
		}
	}
	view, err := h.Load(Scope{Spaces: []string{space}})
	if err != nil {
		return nil, err
	}
	concepts := []SpaceDoc{}
	for _, doc := range view.layer(space, LayerKnowledge) {
		concepts = append(concepts, SpaceDoc{
			Path:        doc.Path,
			Type:        doc.Type,
			Title:       doc.Title,
			Description: doc.Description,
			Trust:       doc.Trust,
			Status:      doc.Status,
			Demoted:     doc.Demoted,
			Stale:       doc.Stale,
			StaleAfter:  doc.StaleAfter,
			Verified:    doc.LatestVerified(),
			VerifiedBy:  doc.LatestVerifiedBy(),
			Tags:        doc.Tags,
			Lines:       doc.Lines,
		})
	}
	return &SpaceView{
		ID:       spaceName(space),
		Concepts: concepts,
		Specs:    specsIn(view, space, true),
		Tasks:    tasksIn(view, space, "", true),
	}, nil
}

type TaskDepRef struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Path   string `json:"path,omitempty"`
}

type TaskSections struct {
	Goal    string `json:"goal"`
	Current string `json:"current"`
	Next    string `json:"next"`
}

type DocDetail struct {
	Doc              *Doc
	Space            string
	SupersededTarget string
	Outgoing         []Neighbor
	Backlinks        []Neighbor
	Spec             *Spec
	SpecTasks        []Task
	Task             *Task
	TaskSections     *TaskSections
	SpecPath         string
	DepTasks         []TaskDepRef
	Editable         bool
	EditReason       string
}

func (d *DocDetail) BacklinkPaths() []string {
	out := make([]string, 0, len(d.Backlinks))
	for _, b := range d.Backlinks {
		out = append(out, b.Path)
	}
	return out
}

func (h Home) ReadDetail(target, space string) (*DocDetail, error) {
	doc, err := h.Read(target, space)
	if err != nil {
		return nil, err
	}
	detail := &DocDetail{
		Doc:       doc,
		Space:     spaceName(doc.Space),
		Outgoing:  []Neighbor{},
		Backlinks: []Neighbor{},
	}
	if doc.SupersededBy != "" {
		if resolved, ok := resolveMarkdownTarget(path.Dir(doc.Path), doc.SupersededBy); ok {
			detail.SupersededTarget = resolved
		}
	}
	if doc.Layer == LayerKnowledge || doc.Layer == LayerSpecs {
		var allView *View
		if view, err := h.Load(Scope{All: true}); err == nil {
			allView = view
			detail.Outgoing, detail.Backlinks = neighborsIn(view, doc)
		}
		if doc.Layer == LayerSpecs && isCanonicalSpec(doc.Path) {
			specView := allView
			if specView == nil {
				if v, err := h.Load(Scope{Spaces: []string{doc.Space}}); err == nil {
					specView = v
				}
			}
			if specView != nil {
				slug := specSlugOf(doc.Path)
				for _, spec := range specsIn(specView, doc.Space, true) {
					if spec.ID == slug {
						copySpec := spec
						detail.Spec = &copySpec
						break
					}
				}
				detail.SpecTasks = tasksIn(specView, doc.Space, slug, true)
			}
		}
	}
	if doc.Layer == LayerTasks {
		detail.TaskSections = &TaskSections{
			Goal:    section(doc.Body, sectionGoal),
			Current: section(doc.Body, sectionCurrent),
			Next:    section(doc.Body, sectionNext),
		}
		if view, err := h.Load(Scope{Spaces: []string{doc.Space}}); err == nil {
			allTasks := tasksIn(view, doc.Space, "", true)
			byID := map[string]Task{}
			var current Task
			found := false
			for _, t := range allTasks {
				byID[t.ID] = t
				if t.Path == doc.Path {
					current = t
					found = true
				}
			}
			if found {
				detail.Task = &current
				if current.Spec != "" {
					if sp := specDocPath(doc.Space, current.Spec); documentPath(sp) {
						if _, err := os.Stat(h.path(sp)); err == nil {
							detail.SpecPath = sp
						}
					}
				}
				deps := []TaskDepRef{}
				for _, depID := range current.DependsOn {
					if depTask, ok := byID[depID]; ok {
						depStatus := depTask.Status
						if depTask.Blocked && depTask.Status == "todo" {
							depStatus = "blocked"
						}
						deps = append(deps, TaskDepRef{ID: depTask.ID, Title: depTask.Title, Status: depStatus, Path: depTask.Path})
					} else {
						deps = append(deps, TaskDepRef{ID: depID, Title: depID, Status: "missing"})
					}
				}
				detail.DepTasks = deps
			}
		}
	}
	detail.Editable, detail.EditReason = docEditability(detail)
	return detail, nil
}

func docEditability(detail *DocDetail) (bool, string) {
	doc := detail.Doc
	if doc.Layer == "okf" {
		return false, "목차와 변경 로그는 자동으로 관리되므로 직접 편집할 수 없습니다"
	}
	if doc.MetaErr != "" {
		return false, "문서 속성이 손상되어 편집할 수 없습니다: " + doc.MetaErr
	}
	switch doc.Layer {
	case LayerKnowledge:
		if doc.Type == "" {
			return false, "type 속성이 없는 지식 문서는 편집할 수 없습니다"
		}
		return true, ""
	case LayerSpecs:
		if !isCanonicalSpec(doc.Path) {
			return false, "스펙 보조 문서는 편집할 수 없습니다"
		}
		if detail.Spec == nil {
			return false, "스펙 정보를 읽을 수 없어 편집할 수 없습니다"
		}
		if detail.Spec.Problem != "" {
			return false, "스펙 문서에 문제가 있어 편집할 수 없습니다: " + detail.Spec.Problem
		}
		return true, ""
	case LayerTasks:
		if detail.Task == nil || detail.Task.ID == "" {
			return false, "작업 ID(x-id)가 없어 편집할 수 없습니다"
		}
		if detail.Task.Problem != "" {
			return false, "작업 문서에 문제가 있어 편집할 수 없습니다: " + detail.Task.Problem
		}
		return true, ""
	default:
		return false, "편집할 수 없는 문서입니다"
	}
}

type Resource struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (h Home) Resources() ([]Resource, error) {
	resources := []Resource{}
	for _, reserved := range []string{knowledgeRoot + "/index.md", knowledgeRoot + "/log.md"} {
		if _, err := os.Stat(h.path(reserved)); err == nil {
			resources = append(resources, Resource{
				Path: reserved,
				Name: reserved,
			})
		}
	}
	view, err := h.Load(Scope{All: true})
	if err != nil {
		return resources, err
	}
	for _, doc := range view.Docs {
		if doc.Layer != LayerKnowledge && doc.Layer != LayerSpecs {
			continue
		}
		resources = append(resources, Resource{
			Path:        doc.Path,
			Name:        doc.Title,
			Description: doc.Description,
		})
	}
	return resources, nil
}

func writeFile(target, content string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(target), ".ctm-save-")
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
	return os.Rename(temp.Name(), target)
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

func updateFrontmatter(source string, mutate func(mapping *yaml.Node) error) (string, error) {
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
	if err := mutate(root.Content[0]); err != nil {
		return "", err
	}
	encoded, err := yaml.Marshal(&root)
	if err != nil {
		return "", err
	}
	return "---\n" + string(encoded) + "---\n" + body, nil
}

func setMappingNode(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func findMappingNode(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func removeMappingKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func stringNode(value string) *yaml.Node {
	node := &yaml.Node{}
	node.SetString(value)
	return node
}

func setMeta(source string, fields map[string]string) (string, error) {
	return updateFrontmatter(source, func(mapping *yaml.Node) error {
		keys := make([]string, 0, len(fields))
		for key := range fields {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			setMappingNode(mapping, key, stringNode(fields[key]))
		}
		return nil
	})
}
