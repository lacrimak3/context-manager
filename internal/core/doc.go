package core

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"ctm/internal/okf"
	"ctm/internal/store"
	"go.yaml.in/yaml/v3"
)

type Doc struct {
	store.Doc
	okf.Fields
	Warnings []ValidationIssue `json:"warnings,omitempty"`
}

func (d *Doc) NeedsAttention() bool {
	if d.IsIndex {
		return false
	}
	return okf.NeedsAttention(d.Fields)
}

func wrapDoc(sd store.Doc, now time.Time) *Doc {
	return &Doc{
		Doc:    sd,
		Fields: okf.ParseFields(sd.Meta, now),
	}
}

func (h Home) parseDoc(rel, source string) *Doc {
	return wrapDoc(store.ParseDoc(rel, source), time.Now().UTC())
}

func (h Home) Load(scope Scope) ([]*Doc, error) {
	rawDocs, err := h.Store().Load(scope)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	out := make([]*Doc, 0, len(rawDocs))
	for _, sd := range rawDocs {
		out = append(out, wrapDoc(sd, now))
	}
	return out, nil
}

func (h Home) Read(target, space string) (*Doc, error) {
	sd, err := h.Store().Read(target, space)
	if err != nil {
		return nil, err
	}
	return wrapDoc(sd, time.Now().UTC()), nil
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

type DocDetail struct {
	Doc              *Doc            `json:"doc"`
	Space            string          `json:"space"`
	SupersededTarget string          `json:"superseded_target,omitempty"`
	Outgoing         []Neighbor      `json:"outgoing"`
	Backlinks        []Neighbor      `json:"backlinks"`
	Inspect          []InspectResult `json:"inspect,omitempty"`
	Editable         bool            `json:"editable"`
	EditReason       string          `json:"edit_reason,omitempty"`
}

func (d *Doc) ExtractSection(heading string) (string, bool) {
	want := strings.TrimSpace(heading)
	if d == nil || want == "" {
		return "", false
	}
	lines := strings.Split(strings.ReplaceAll(d.Body, "\r\n", "\n"), "\n")
	fenced := false
	foundLevel := 0
	var out []string
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		}
		if !fenced && strings.HasPrefix(trimmed, "#") {
			hashes := 0
			for hashes < len(trimmed) && trimmed[hashes] == '#' {
				hashes++
			}
			if hashes >= 1 && hashes <= 6 && hashes < len(trimmed) && trimmed[hashes] == ' ' {
				title := strings.TrimSpace(trimmed[hashes+1:])
				if foundLevel > 0 {
					if hashes <= foundLevel {
						break
					}
				} else if strings.EqualFold(title, want) {
					foundLevel = hashes
					out = append(out, line)
					continue
				}
			}
		}
		if foundLevel > 0 {
			out = append(out, line)
		}
	}
	if foundLevel == 0 {
		return "", false
	}
	return strings.TrimSpace(strings.Join(out, "\n")), true
}

func (d *DocDetail) BacklinkPaths() []string {
	out := make([]string, 0, len(d.Backlinks))
	for _, b := range d.Backlinks {
		out = append(out, b.Path)
	}
	return out
}

func neighborsIn(all []*Doc, doc *Doc) (outgoing, backlinks []Neighbor) {
	byPath := make(map[string]*Doc, len(all))
	for _, d := range all {
		byPath[d.Path] = d
	}
	outgoing = []Neighbor{}
	for _, link := range doc.Links {
		if target := byPath[link]; target != nil {
			outgoing = append(outgoing, Neighbor{target.Path, target.Title, target.Type, target.Trust, target.Description})
		} else {
			outgoing = append(outgoing, Neighbor{Path: link, Title: path.Base(link)})
		}
	}
	backlinks = []Neighbor{}
	for _, other := range all {
		if other.Path == doc.Path {
			continue
		}
		if contains(other.Links, doc.Path) {
			backlinks = append(backlinks, Neighbor{other.Path, other.Title, other.Type, other.Trust, other.Description})
		}
	}
	return outgoing, backlinks
}

func (h Home) ReadDetail(target, space string) (*DocDetail, error) {
	doc, err := h.Read(target, space)
	if err != nil {
		return nil, err
	}
	detail := &DocDetail{
		Doc:       doc,
		Space:     SpaceName(doc.Space),
		Outgoing:  []Neighbor{},
		Backlinks: []Neighbor{},
	}
	if doc.SupersededBy != "" {
		if resolved, ok := store.ResolveMarkdownTarget(path.Dir(doc.Path), doc.SupersededBy); ok {
			detail.SupersededTarget = resolved
		}
	}
	if !doc.IsIndex {
		if all, err := h.Load(Scope{All: true}); err == nil {
			detail.Outgoing, detail.Backlinks = neighborsIn(all, doc)
			detail.Inspect = h.Plugins.Inspect(doc, all)
		}
	}
	detail.Editable, detail.EditReason = docEditability(doc)
	return detail, nil
}

func docEditability(doc *Doc) (bool, string) {
	if doc.IsIndex {
		return false, "목차는 자동으로 관리되므로 직접 편집할 수 없습니다"
	}
	if doc.MetaErr != "" {
		return false, "문서 속성이 손상되어 편집할 수 없습니다: " + doc.MetaErr
	}
	return true, ""
}

func (h Home) Neighbors(target, space string) (*NeighborsResult, error) {
	doc, err := h.Read(target, space)
	if err != nil {
		return nil, err
	}
	all, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	outgoing, backlinks := neighborsIn(all, doc)
	return &NeighborsResult{Path: doc.Path, Outgoing: outgoing, Backlinks: backlinks}, nil
}

type DocInput struct {
	Type        Optional[string]      `json:"type"`
	Title       Optional[string]      `json:"title"`
	Description Optional[string]      `json:"description"`
	Body        Optional[string]      `json:"body"`
	Tags        Optional[[]string]    `json:"tags"`
	Resource    Optional[string]      `json:"resource"`
	Status      Optional[string]      `json:"status"`
	StaleAfter  Optional[string]      `json:"stale_after"`
	Sources     Optional[[]SourceRef] `json:"sources"`
	Meta        map[string]any        `json:"meta,omitempty"`
	UnsetMeta   []string              `json:"unset_meta,omitempty"`
	By          string                `json:"by"`
	Verify      bool                  `json:"verify"`
	Base        string                `json:"base"`
	Force       bool                  `json:"force,omitempty"`
}

func (in DocInput) hasContent() bool {
	return in.Type.Set || in.Title.Set || in.Description.Set || in.Body.Set ||
		in.Tags.Set || in.Resource.Set || in.StaleAfter.Set || in.Sources.Set ||
		len(in.Meta) > 0 || len(in.UnsetMeta) > 0
}

func (in DocInput) hasChanges() bool {
	return in.hasContent() || in.Status.Set || in.Verify
}

var reservedOKFKeys = map[string]bool{
	"type":          true,
	"title":         true,
	"description":   true,
	"tags":          true,
	"resource":      true,
	"status":        true,
	"stale_after":   true,
	"superseded_by": true,
	"generated":     true,
	"verified":      true,
	"sources":       true,
	"source":        true,
}

func (in *DocInput) validate() error {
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
	}
	if in.StaleAfter.Set {
		in.StaleAfter.Value = strings.TrimSpace(in.StaleAfter.Value)
		if in.StaleAfter.Value != "" {
			if _, ok := okf.ParseTimestamp(in.StaleAfter.Value); !ok {
				return errf("stale_after는 ISO 8601 날짜 또는 시각이어야 합니다: %s", in.StaleAfter.Value)
			}
		}
	}
	if by := strings.TrimSpace(in.By); by != "" && !okf.ValidActor(by) {
		return errf("작성자(by)는 human, agent:<이름>, process:<이름> 형식이어야 합니다")
	}
	for k := range in.Meta {
		if reservedOKFKeys[strings.ToLower(strings.TrimSpace(k))] {
			return errf("예약된 OKF 필드는 --meta로 지정할 수 없습니다: %s", k)
		}
	}
	for _, k := range in.UnsetMeta {
		if reservedOKFKeys[strings.ToLower(strings.TrimSpace(k))] {
			return errf("예약된 OKF 필드는 --meta로 제거할 수 없습니다: %s", k)
		}
	}
	return nil
}

func (h Home) buildIndexes() (map[string]string, error) {
	all, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	workspaces, err := h.Workspaces()
	if err != nil {
		return nil, err
	}
	entries := make([]okf.IndexEntry, 0, len(all))
	for _, doc := range all {
		if doc.Type == "" {
			continue
		}
		entries = append(entries, okf.IndexEntry{
			Path:        doc.Path,
			Space:       doc.Space,
			Title:       doc.Title,
			Description: doc.Description,
			Status:      doc.Status,
		})
	}
	desired := okf.BuildIndexes(KnowledgeRoot, workspaces, entries)
	for _, sp := range append([]string{""}, workspaces...) {
		rootRel := SpaceRoot(sp)
		rootAbs := h.path(rootRel)
		_ = filepath.WalkDir(rootAbs, func(p string, d os.DirEntry, err error) error {
			if err != nil || !d.IsDir() || p == rootAbs {
				return nil
			}
			if strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			rel, relErr := filepath.Rel(h.Dir, p)
			if relErr != nil {
				return nil
			}
			rel = filepath.ToSlash(rel)
			idxRel := rel + "/index.md"
			if _, ok := desired[idxRel]; !ok {
				if _, statErr := os.Stat(h.path(idxRel)); statErr == nil {
					desired[idxRel] = okf.RenderDirIndex(path.Base(rel), nil, nil)
				}
			}
			return nil
		})
	}
	return desired, nil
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
	base := h.path(KnowledgeRoot)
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
	return h.syncIndexesUnlocked()
}

func (h Home) checkWritePlugins(rel string, prev, next *Doc) ([]ValidationIssue, error) {
	if h.Plugins == nil {
		return nil, nil
	}
	hasChecker := false
	for _, p := range h.Plugins.Plugins() {
		if _, ok := p.(WriteChecker); ok && (p.Match(next) || (prev != nil && p.Match(prev))) {
			hasChecker = true
			break
		}
	}
	if !hasChecker {
		return nil, nil
	}
	all, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	replaced := false
	for i, d := range all {
		if d.Path == rel {
			all[i] = next
			replaced = true
			break
		}
	}
	if !replaced {
		all = append(all, next)
	}
	issues := h.Plugins.CheckWrite(prev, next, all)
	errs := []ValidationIssue{}
	warns := []ValidationIssue{}
	for _, iss := range issues {
		if iss.Path == "" {
			iss.Path = rel
		}
		if iss.Severity == "error" {
			errs = append(errs, iss)
		} else {
			warns = append(warns, iss)
		}
	}
	if len(errs) > 0 {
		return nil, &WriteBlockedError{Path: rel, Issues: errs}
	}
	return warns, nil
}

func (h Home) prepareBaseMerge(rel, base, curRaw string, verify bool) (baseDoc, curDoc *Doc, skip bool, err error) {
	base = strings.TrimSpace(base)
	if base == "" {
		return nil, nil, true, nil
	}
	baseRaw, found, err := h.Store().FileAt(base, rel)
	if err != nil {
		return nil, nil, false, err
	}
	if !found {
		return nil, nil, false, store.MissingBaseConflict()
	}
	if curRaw == baseRaw {
		return nil, nil, true, nil
	}
	if verify && store.ContentChangedBeyondKeys(baseRaw, curRaw, "verified", "generated") {
		return nil, nil, false, &ConflictError{
			Message:   "기준 이후 변경된 내용이 있어 바로 확인할 수 없습니다. 문서를 다시 읽은 뒤 저장하세요",
			Conflicts: []string{"확인"},
		}
	}
	baseDoc = h.parseDoc(rel, baseRaw)
	if baseDoc.MetaErr != "" {
		return nil, nil, false, store.MissingBaseConflict()
	}
	curDoc = h.parseDoc(rel, curRaw)
	if curDoc.MetaErr != "" {
		return nil, nil, false, errf("문서 속성이 손상되어 편집할 수 없습니다: %s", curDoc.MetaErr)
	}
	return baseDoc, curDoc, false, nil
}

func (h Home) mergeDocInput(rel, curRaw string, in DocInput) (DocInput, bool, error) {
	baseDoc, curDoc, skip, err := h.prepareBaseMerge(rel, in.Base, curRaw, in.Verify)
	if err != nil || skip {
		return in, false, err
	}
	conflicts := []string{}
	out := DocInput{By: in.By, Verify: in.Verify}
	out.Type = store.MergeComparable(in.Type, baseDoc.Type, curDoc.Type, "종류", &conflicts)
	out.Title = store.MergeComparable(in.Title, metaText(baseDoc.Meta, "title"), metaText(curDoc.Meta, "title"), "제목", &conflicts)
	out.Description = store.MergeComparable(store.TrimmedOpt(in.Description), baseDoc.Description, curDoc.Description, "설명", &conflicts)
	out.Tags = store.MergeSlice(in.Tags, baseDoc.Tags, curDoc.Tags, okf.CleanTags, "태그", &conflicts)
	out.Resource = store.MergeComparable(store.TrimmedOpt(in.Resource), baseDoc.Resource, curDoc.Resource, "리소스", &conflicts)
	out.Status = store.MergeComparable(in.Status, baseDoc.Status, curDoc.Status, "상태", &conflicts)
	out.StaleAfter = store.MergeComparable(in.StaleAfter, baseDoc.StaleAfter, curDoc.StaleAfter, "만료일", &conflicts)
	out.Sources = store.MergeSlice(in.Sources, baseDoc.Sources, curDoc.Sources, okf.CleanSources, "근거", &conflicts)
	out.Meta, out.UnsetMeta = store.MergeMetaMap(in.Meta, in.UnsetMeta, baseDoc.Meta, curDoc.Meta, &conflicts)
	out.Body, err = h.Store().MergeBodyField(in.Body, baseDoc.Body, curDoc.Body, &conflicts)
	if err != nil {
		return DocInput{}, false, err
	}
	if len(conflicts) > 0 {
		return DocInput{}, false, &ConflictError{Conflicts: conflicts}
	}
	return out, !out.hasChanges(), nil
}

func (h Home) checkDuplicateOnCreate(target, targetSpace, title string) error {
	query := strings.TrimSpace(title)
	if query == "" {
		query = strings.TrimSuffix(path.Base(target), path.Ext(target))
	}
	report, err := h.Store().CheckDuplicate(query, target, 5)
	if err != nil {
		return nil
	}
	if (report.CreateSafety != "exists" && report.CreateSafety != "probable") || len(report.Matches) == 0 {
		return nil
	}
	issues := make([]ValidationIssue, 0, len(report.Matches))
	for _, m := range report.Matches {
		spaceHint := ""
		if m.Space != targetSpace {
			if m.Space == "" {
				spaceHint = " (공용 shared에 이미 있음)"
			} else {
				spaceHint = " (다른 워크스페이스 " + m.Space + "에 있음 — shared 승격 검토)"
			}
		}
		msg := fmt.Sprintf("유사한 기존 문서가 있습니다: %s (%s, 유사도 %.2f, %s)%s — 기존 문서를 수정하거나 ctm dedup으로 병합하고, 새 문서가 맞으면 --force로 저장하세요",
			m.Path, m.Title, m.Similarity, m.Reason, spaceHint)
		issues = append(issues, ValidationIssue{
			Path:     m.Path,
			Code:     "duplicate_doc",
			Severity: "error",
			Message:  msg,
		})
	}
	return &WriteBlockedError{Path: target, Issues: issues}
}

func (h Home) writeDocUnlocked(target, baseSource string, existed bool, in DocInput) (*Doc, error) {
	by := strings.TrimSpace(in.By)
	if by == "" {
		return nil, errf("작성자(by)를 지정하세요 (예: agent:<이름>, process:<이름>)")
	}
	if !okf.ValidActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}
	now := time.Now().UTC()
	var prevDoc *Doc
	if existed {
		prevDoc = h.parseDoc(target, baseSource)
	}
	wf := okf.WriteFields{
		HasType:        in.Type.Set,
		Type:           in.Type.Value,
		HasTitle:       in.Title.Set,
		Title:          in.Title.Value,
		HasDescription: in.Description.Set,
		Description:    in.Description.Value,
		HasTags:        in.Tags.Set,
		Tags:           in.Tags.Value,
		HasResource:    in.Resource.Set,
		Resource:       in.Resource.Value,
		HasStatus:      in.Status.Set,
		Status:         in.Status.Value,
		HasStaleAfter:  in.StaleAfter.Set,
		StaleAfter:     in.StaleAfter.Value,
		HasSources:     in.Sources.Set,
		Sources:        in.Sources.Value,
		Extra:          in.Meta,
		UnsetExtra:     in.UnsetMeta,
		By:             by,
		Verify:         in.Verify,
		TouchGenerated: in.Body.Set,
		Existed:        existed,
		Now:            now,
	}
	updated, err := store.UpdateFrontmatter(baseSource, func(mapping *yaml.Node) error {
		okf.ApplyWriteFields(mapping, wf)
		return nil
	})
	if err != nil {
		return nil, err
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
	nextDoc := h.parseDoc(target, updated)
	warnings, err := h.checkWritePlugins(target, prevDoc, nextDoc)
	if err != nil {
		return nil, err
	}
	if !existed && !in.Force {
		if err := h.checkDuplicateOnCreate(target, nextDoc.Space, nextDoc.Title); err != nil {
			return nil, err
		}
	}
	if err := writeFile(h.path(target), updated); err != nil {
		return nil, err
	}
	synced, err := h.syncIndexesUnlocked()
	if err != nil {
		return nil, err
	}
	verb := "문서 추가"
	if existed {
		verb = "문서 수정"
	}
	paths := append([]string{target}, synced...)
	if err := h.commit(verb+": "+target, paths...); err != nil {
		return nil, err
	}
	if base, err := h.Store().HeadCommit(); err == nil {
		nextDoc.Base = base
	}
	nextDoc.Warnings = warnings
	return nextDoc, nil
}

func (h Home) resolveWriteTarget(space, relPath string) (string, error) {
	relPath = strings.TrimSpace(filepath.ToSlash(relPath))
	if relPath == "" {
		return "", errf("문서 경로를 지정하세요")
	}
	if !isMarkdown(relPath) {
		relPath += ".md"
	}
	target := relPath
	if !strings.HasPrefix(target, KnowledgeRoot+"/") {
		target = SpaceRoot(space) + "/" + strings.TrimPrefix(target, "/")
	}
	if !documentPath(target) {
		return "", errf("문서 경로를 확인하세요: %s", target)
	}
	return target, nil
}

func (h Home) WriteDoc(space, relPath string, in DocInput) (*Doc, error) {
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	target, err := h.resolveWriteTarget(space, relPath)
	if err != nil {
		return nil, err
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
		merged, noop, err := h.mergeDocInput(target, baseSource, in)
		if err != nil {
			return nil, err
		}
		if noop {
			doc := h.parseDoc(target, baseSource)
			if base, err := h.Store().HeadCommit(); err == nil {
				doc.Base = base
			}
			return doc, nil
		}
		in = merged
	} else if strings.TrimSpace(in.Base) != "" {
		return nil, store.MissingBaseConflict()
	}
	return h.writeDocUnlocked(target, baseSource, existed, in)
}

func (h Home) UpdateDoc(relPath string, in DocInput) (*Doc, error) {
	if !in.hasChanges() {
		return nil, errf("바꿀 항목을 하나 이상 지정하세요")
	}
	if err := in.validate(); err != nil {
		return nil, err
	}
	rel := strings.TrimSpace(filepath.ToSlash(relPath))
	if rel == "" || isReservedOKF(rel) || !documentPath(rel) {
		return nil, errf("편집할 수 있는 문서가 아닙니다: %s", relPath)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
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
	merged, noop, err := h.mergeDocInput(rel, source, in)
	if err != nil {
		return nil, err
	}
	if noop {
		if base, err := h.Store().HeadCommit(); err == nil {
			cur.Base = base
		}
		return cur, nil
	}
	return h.writeDocUnlocked(rel, source, true, merged)
}

func (h Home) SaveRawDoc(relPath, content, base, by string, verify bool) (*Doc, error) {
	return h.SaveRawDocWithForce(relPath, content, base, by, verify, false)
}

func (h Home) SaveRawDocWithForce(relPath, content, base, by string, verify, force bool) (*Doc, error) {
	rel := strings.TrimSpace(filepath.ToSlash(relPath))
	if rel == "" || isReservedOKF(rel) || !documentPath(rel) {
		return nil, errf("편집할 수 없는 문서입니다: %s", relPath)
	}
	if !utf8.ValidString(content) {
		return nil, errf("UTF-8 텍스트만 저장할 수 있습니다")
	}
	by = strings.TrimSpace(by)
	if by == "" {
		by = "human"
	}
	if !okf.ValidActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	curRawBytes, readErr := os.ReadFile(h.path(rel))
	existed := readErr == nil
	if readErr != nil && !os.IsNotExist(readErr) {
		return nil, readErr
	}
	var prevDoc *Doc
	curRaw := ""
	if existed {
		curRaw = string(curRawBytes)
		prevDoc = h.parseDoc(rel, curRaw)
	} else if strings.TrimSpace(base) != "" {
		return nil, store.MissingBaseConflict()
	}
	base = strings.TrimSpace(base)
	if existed && base != "" {
		baseRaw, exists, err := h.Store().FileAt(base, rel)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, store.MissingBaseConflict()
		}
		if curRaw != baseRaw {
			if verify && store.ContentChangedBeyondKeys(baseRaw, curRaw, "verified", "generated") {
				return nil, &ConflictError{
					Message:   "기준 이후 변경된 내용이 있어 바로 확인할 수 없습니다. 문서를 다시 읽은 뒤 저장하세요",
					Conflicts: []string{"확인"},
				}
			}
			merged, conflict, err := h.Store().MergeFile(curRaw, baseRaw, content)
			if err != nil {
				return nil, err
			}
			if conflict {
				return nil, &ConflictError{
					Message:   "다른 곳에서 문서가 수정되었습니다. 새로고침 후 다시 저장하세요",
					Conflicts: []string{rel},
				}
			}
			content = merged
		}
	}
	normalized := strings.ReplaceAll(content, "\r\n", "\n")
	if !strings.HasSuffix(normalized, "\n") {
		normalized += "\n"
	}
	now := time.Now().UTC()
	updated, err := store.UpdateFrontmatter(normalized, func(mapping *yaml.Node) error {
		store.SetMappingNode(mapping, "generated", okf.ActorTimeNode(ActorTime{By: by, At: now.Format(time.RFC3339)}))
		if verify {
			okf.ApplyVerify(mapping, by, now, "")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	nextDoc := h.parseDoc(rel, updated)
	if !existed && !force {
		if err := h.checkDuplicateOnCreate(rel, nextDoc.Space, nextDoc.Title); err != nil {
			return nil, err
		}
	}
	warnings, err := h.checkWritePlugins(rel, prevDoc, nextDoc)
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
	verb := "문서 추가"
	if existed {
		verb = "문서 수정"
	}
	paths := append([]string{rel}, synced...)
	if err := h.commit(verb+": "+path.Base(rel), paths...); err != nil {
		return nil, err
	}
	if head, err := h.Store().HeadCommit(); err == nil {
		nextDoc.Base = head
	}
	nextDoc.Warnings = warnings
	return nextDoc, nil
}

func (h Home) TransformRawDoc(relPath, base, by string, transform func(cur *Doc) (string, error)) (*Doc, error) {
	rel := strings.TrimSpace(filepath.ToSlash(relPath))
	if rel == "" || isReservedOKF(rel) || !documentPath(rel) {
		return nil, errf("편집할 수 없는 문서입니다: %s", relPath)
	}
	by = strings.TrimSpace(by)
	if by == "" {
		by = "human"
	}
	if !okf.ValidActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}
	unlock, err := h.Lock()
	if err != nil {
		return nil, err
	}
	defer unlock()
	curRawBytes, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return nil, errf("%w: %s", ErrNotFound, rel)
	}
	if err != nil {
		return nil, err
	}
	curRaw := string(curRawBytes)
	if !utf8.ValidString(curRaw) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
	}
	if base = strings.TrimSpace(base); base != "" {
		baseRaw, exists, err := h.Store().FileAt(base, rel)
		if err != nil {
			return nil, err
		}
		if !exists {
			return nil, store.MissingBaseConflict()
		}
		if curRaw != baseRaw {
			return nil, &ConflictError{
				Message:   "다른 곳에서 문서가 수정되었습니다. 새로고침 후 다시 시도하세요",
				Conflicts: []string{rel},
			}
		}
	}
	curDoc := h.parseDoc(rel, curRaw)
	transformed, err := transform(curDoc)
	if err != nil {
		return nil, err
	}
	normalized := strings.ReplaceAll(transformed, "\r\n", "\n")
	if !strings.HasSuffix(normalized, "\n") {
		normalized += "\n"
	}
	now := time.Now().UTC()
	updated, err := store.UpdateFrontmatter(normalized, func(mapping *yaml.Node) error {
		store.SetMappingNode(mapping, "generated", okf.ActorTimeNode(ActorTime{By: by, At: now.Format(time.RFC3339)}))
		return nil
	})
	if err != nil {
		return nil, err
	}
	nextDoc := h.parseDoc(rel, updated)
	warnings, err := h.checkWritePlugins(rel, curDoc, nextDoc)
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
	paths := append([]string{rel}, synced...)
	if err := h.commit("문서 수정: "+path.Base(rel), paths...); err != nil {
		return nil, err
	}
	if head, err := h.Store().HeadCommit(); err == nil {
		nextDoc.Base = head
	}
	nextDoc.Warnings = warnings
	return nextDoc, nil
}

func (h Home) WriteRawDoc(space, relPath, content, base, by string, verify bool) (*Doc, error) {
	return h.WriteRawDocWithForce(space, relPath, content, base, by, verify, false)
}

func (h Home) WriteRawDocWithForce(space, relPath, content, base, by string, verify, force bool) (*Doc, error) {
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	target, err := h.resolveWriteTarget(space, relPath)
	if err != nil {
		return nil, err
	}
	return h.SaveRawDocWithForce(target, content, base, by, verify, force)
}

func (h Home) CreateDoc(space, relPath, docType, title, status, body, by string, meta map[string]any) (*Doc, error) {
	return h.CreateDocWithForce(space, relPath, docType, title, status, body, by, meta, false)
}

func (h Home) CreateDocWithForce(space, relPath, docType, title, status, body, by string, meta map[string]any, force bool) (*Doc, error) {
	by = strings.TrimSpace(by)
	if by == "" {
		by = "human"
	}
	title = strings.TrimSpace(title)
	docType = strings.TrimSpace(docType)
	if docType == "" {
		docType = "concept"
	}
	p := strings.TrimSpace(filepath.ToSlash(relPath))
	if p == "" && title != "" {
		p = slugify(title) + ".md"
	}
	if p == "" {
		return nil, errf("파일 경로 또는 제목을 입력하세요")
	}
	if !isMarkdown(p) {
		p += ".md"
	}
	if title == "" {
		title = strings.TrimSuffix(path.Base(p), path.Ext(p))
	}
	docBody := strings.TrimSpace(body)
	if docBody == "" {
		docBody = "# " + title + "\n"
	}
	in := DocInput{
		Type:  Some(docType),
		Title: Some(title),
		Body:  Some(docBody),
		By:    by,
		Meta:  meta,
		Force: force,
	}
	if strings.TrimSpace(status) != "" {
		in.Status = Some(strings.TrimSpace(status))
	}
	return h.WriteDoc(space, p, in)
}

func slugify(title string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.TrimSpace(title) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r >= 'A' && r <= 'Z':
			b.WriteRune(r + ('a' - 'A'))
			prevDash = false
		case r > 127 && !strings.ContainsRune(" \t\r\n/\\.,:;!?()[]{}", r):
			b.WriteRune(r)
			prevDash = false
		default:
			if b.Len() > 0 && !prevDash {
				b.WriteByte('-')
				prevDash = true
			}
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" || slug == "." || slug == ".." {
		return "doc"
	}
	return slug
}

func (h Home) mutateDocFrontmatter(target, space, action string, mutate func(*Doc, *yaml.Node) error) (*Doc, error) {
	rel, err := h.Store().ResolvePath(target, space)
	if err != nil {
		return nil, err
	}
	if !documentPath(rel) {
		return nil, errf("편집할 수 없는 문서입니다: %s", rel)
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
	if !utf8.ValidString(string(raw)) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
	}
	cur := h.parseDoc(rel, string(raw))
	updated, err := store.UpdateFrontmatter(string(raw), func(mapping *yaml.Node) error {
		return mutate(cur, mapping)
	})
	if err != nil {
		return nil, err
	}
	nextDoc := h.parseDoc(rel, updated)
	warnings, err := h.checkWritePlugins(rel, cur, nextDoc)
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
	paths := append([]string{rel}, synced...)
	if err := h.commit(action, paths...); err != nil {
		return nil, err
	}
	if head, err := h.Store().HeadCommit(); err == nil {
		nextDoc.Base = head
	}
	nextDoc.Warnings = warnings
	return nextDoc, nil
}

func commitMessage(verb, rel, reason string) string {
	msg := verb + ": " + rel
	if reason = strings.TrimSpace(reason); reason != "" {
		msg += "\n\n" + reason
	}
	return msg
}

func (h Home) VerifyDoc(target, space, by, staleAfter, reason string) (*Doc, error) {
	by = strings.TrimSpace(by)
	if !okf.ValidActor(by) {
		return nil, errf("확인자(by)를 지정하세요 (예: human, agent:이름, process:이름)")
	}
	if staleAfter = strings.TrimSpace(staleAfter); staleAfter != "" {
		if _, ok := okf.ParseTimestamp(staleAfter); !ok {
			return nil, errf("stale_after는 ISO 8601 날짜 또는 시각이어야 합니다: %s", staleAfter)
		}
	}
	rel, err := h.Store().ResolvePath(target, space)
	if err != nil {
		return nil, err
	}
	return h.mutateDocFrontmatter(rel, space, commitMessage("문서 검증", rel, reason), func(_ *Doc, m *yaml.Node) error {
		okf.ApplyVerify(m, by, time.Now().UTC(), staleAfter)
		return nil
	})
}

func (h Home) UnverifyDoc(target, space, reason string) (*Doc, error) {
	rel, err := h.Store().ResolvePath(target, space)
	if err != nil {
		return nil, err
	}
	return h.mutateDocFrontmatter(rel, space, commitMessage("문서 확인 해제", rel, reason), func(cur *Doc, m *yaml.Node) error {
		if len(cur.Verified) == 0 {
			return errf("확인 기록이 없는 문서입니다: %s", rel)
		}
		okf.ApplyUnverify(m)
		return nil
	})
}

func (h Home) DeprecateDoc(target, space, supersededBy, reason string) (*Doc, error) {
	rel, err := h.Store().ResolvePath(target, space)
	if err != nil {
		return nil, err
	}
	docSpace, _, _ := locate(rel)
	var supRel string
	if supersededBy = strings.TrimSpace(supersededBy); supersededBy != "" {
		resolveSpace := space
		if resolveSpace == "" {
			resolveSpace = docSpace
		}
		resolved, err := h.Store().ResolvePath(supersededBy, resolveSpace)
		if err != nil {
			return nil, err
		}
		r, err := filepath.Rel(filepath.Dir(h.path(rel)), h.path(resolved))
		if err != nil {
			return nil, err
		}
		supRel = filepath.ToSlash(r)
	}
	return h.mutateDocFrontmatter(rel, space, commitMessage("문서 폐기", rel, reason), func(_ *Doc, m *yaml.Node) error {
		okf.ApplyDeprecate(m, supRel)
		return nil
	})
}

func (h Home) RestoreDoc(target, space, reason string) (*Doc, error) {
	rel, err := h.Store().ResolvePath(target, space)
	if err != nil {
		return nil, err
	}
	return h.mutateDocFrontmatter(rel, space, commitMessage("문서 복구", rel, reason), func(cur *Doc, m *yaml.Node) error {
		if !strings.EqualFold(cur.Status, "deprecated") {
			return errf("폐기된 문서만 복구할 수 있습니다: %s", rel)
		}
		okf.ApplyRestore(m)
		return nil
	})
}

func (h Home) DeleteDoc(target, space, _ string) (string, error) {
	return h.Store().DeleteDoc(target, space, h.syncIndexesUnlocked)
}

func (h Home) CreateFolder(space, relDir string) (string, error) {
	return h.Store().CreateFolder(space, relDir, h.syncIndexesUnlocked)
}

func (h Home) DeleteFolder(target, space, _ string) (string, error) {
	return h.Store().DeleteFolder(target, space, h.syncIndexesUnlocked)
}

type OverviewSpace struct {
	ID         string         `json:"id"`
	Docs       int            `json:"docs"`
	ByType     map[string]int `json:"by_type,omitempty"`
	Attention  int            `json:"attention"`
	Unverified int            `json:"unverified"`
	Demoted    int            `json:"demoted"`
	Stale      int            `json:"stale"`
}

type Overview struct {
	Home       string          `json:"home"`
	Version    string          `json:"version"`
	OKFVersion string          `json:"okf_version"`
	Attention  int             `json:"attention"`
	Spaces     []OverviewSpace `json:"spaces"`
}

func (h Home) Overview() (*Overview, error) {
	all, err := h.Load(Scope{All: true})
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
	stats := map[string]*OverviewSpace{}
	getSpace := func(space string) *OverviewSpace {
		id := SpaceName(space)
		s := stats[id]
		if s == nil {
			s = &OverviewSpace{ID: id, ByType: map[string]int{}}
			stats[id] = s
		}
		return s
	}
	for _, doc := range all {
		s := getSpace(doc.Space)
		st := strings.ToLower(strings.TrimSpace(doc.Status))
		if st != "deprecated" {
			s.Docs++
			docType := doc.Type
			if docType == "" {
				docType = "untyped"
			}
			s.ByType[docType]++
			if st != "draft" && st != "done" {
				if doc.Demoted {
					s.Demoted++
				} else if doc.Trust == TrustUnverified && (st == "" || st == "active") {
					s.Unverified++
				}
				if doc.Stale {
					s.Stale++
				}
			}
		}
		if doc.NeedsAttention() {
			s.Attention++
		}
	}
	spaces := []OverviewSpace{}
	totalAttention := len(updates)
	for _, space := range append([]string{""}, workspaces...) {
		s := getSpace(space)
		totalAttention += s.Attention
		spaces = append(spaces, *s)
	}
	return &Overview{
		Home:       h.Dir,
		Version:    Version,
		OKFVersion: OKFVersion,
		Attention:  totalAttention,
		Spaces:     spaces,
	}, nil
}

type WorkspaceTree struct {
	ID    string      `json:"id"`
	Nodes []*TreeNode `json:"nodes"`
}

func (h Home) WorkspaceTree(space string) (*WorkspaceTree, error) {
	now := time.Now().UTC()
	nodes, err := h.Store().BuildTree(space, func(sd store.Doc, node *TreeNode) {
		f := okf.ParseFields(sd.Meta, now)
		node.Trust = f.Trust
		node.Demoted = f.Demoted
	})
	if err != nil {
		return nil, err
	}
	return &WorkspaceTree{
		ID:    SpaceName(space),
		Nodes: nodes,
	}, nil
}

type Resource struct {
	Path        string `json:"path"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

func (h Home) Resources() ([]Resource, error) {
	resources := []Resource{}
	rootIndex := KnowledgeRoot + "/index.md"
	if _, err := os.Stat(h.path(rootIndex)); err == nil {
		resources = append(resources, Resource{Path: rootIndex, Name: rootIndex})
	}
	all, err := h.Load(Scope{All: true})
	if err != nil {
		return resources, err
	}
	for _, doc := range all {
		resources = append(resources, Resource{Path: doc.Path, Name: doc.Title, Description: doc.Description})
	}
	return resources, nil
}

type EntryDoc struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Summary struct {
	Workspace       string    `json:"workspace"`
	Home            string    `json:"home"`
	IndexPath       string    `json:"index_path"`
	SharedIndexPath string    `json:"shared_index_path"`
	Entry           *EntryDoc `json:"entry,omitempty"`
}

type StartSummary = Summary

func (h Home) Start(space string) (*Summary, error) {
	if space == "" {
		return nil, errf("워크스페이스를 지정하세요")
	}
	if err := h.ensureSpace(space); err != nil {
		return nil, err
	}
	summary := &Summary{
		Workspace:       space,
		Home:            h.Dir,
		IndexPath:       SpaceRoot(space) + "/index.md",
		SharedIndexPath: KnowledgeRoot + "/shared/index.md",
	}
	entryRel := SpaceRoot(space) + "/start.md"
	raw, err := os.ReadFile(h.path(entryRel))
	if err != nil {
		if os.IsNotExist(err) {
			return summary, nil
		}
		return nil, err
	}
	source := string(raw)
	if !utf8.ValidString(source) {
		return nil, errf("UTF-8 문서가 아닙니다: %s", entryRel)
	}
	doc := h.parseDoc(entryRel, source)
	if doc.MetaErr != "" {
		return nil, errf("진입 문서 속성이 손상되었습니다 (%s): %s", entryRel, doc.MetaErr)
	}
	if !strings.EqualFold(doc.Status, "deprecated") {
		summary.Entry = &EntryDoc{
			Path:  doc.Path,
			Title: doc.Title,
			Body:  strings.TrimSpace(strings.ReplaceAll(doc.Body, "\r\n", "\n")),
		}
	}
	return summary, nil
}
