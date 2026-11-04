package ctm

import (
	"path/filepath"
	"sort"
	"strings"
)

type Query struct {
	Kind       string
	Target     string
	From       *string
	Text       string
	PathPrefix string
	Content    bool
	Limit      int
	AllTerms   bool
}
type Snapshot struct {
	Engine        *Engine
	Catalog       *Catalog
	Analyzed      AnalysisCache
	Diagnostics   []Diagnostic
	Relationships []Edge
	Views         map[string]string
}

func BuildSnapshot(l Layout, a *Analyzer, cache AnalysisCache) (s *Snapshot, err error) {
	e, err := OpenEngine(l)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			e.Close()
		}
	}()
	c, err := LoadCatalog(l, e)
	if err != nil {
		return nil, err
	}
	s = &Snapshot{Engine: e, Catalog: c, Diagnostics: append([]Diagnostic{}, c.Diagnostics...), Relationships: []Edge{}, Views: map[string]string{}}
	for _, link := range c.Links {
		d := c.Document(link.Source)
		r := Resolve(c, l, Scope{All: true}, link.Target, d, link.Kind, link.Fragment)
		if r.Status != "resolved" && r.Status != "external" && r.Status != "attachment" {
			target := link.Target
			if link.Fragment != nil {
				target += "#" + *link.Fragment
			}
			s.Diagnostics = append(s.Diagnostics, Diagnostic{r.Status, link.Source, link.Line, "연결할 수 없는 대상: " + target, r.Candidates})
		}
		s.Relationships = append(s.Relationships, Edge{link.Source, d.AbsolutePath, link.Target, link.Label, link.Fragment, link.Line, link.Kind, link.Context, r})
	}
	for _, d := range c.Documents {
		edges := s.Edges(d.Path, false, Scope{All: true})
		v, err := buildView(e, d, edges)
		if err != nil {
			return nil, err
		}
		s.Views[d.Path] = v
	}
	s.Analyzed, err = buildSearch(e, c, a, cache)
	return s, err
}
func (s *Snapshot) Edges(p string, back bool, scope Scope) []Edge {
	out := []Edge{}
	for _, e := range s.Relationships {
		if !back && e.Source == p || back && e.Resolution.Path != nil && *e.Resolution.Path == p && scope.Includes(s.Catalog.Document(e.Source)) {
			out = append(out, e)
		}
	}
	return out
}
func requireResolved(r Resolution) error {
	if r.Status == "resolved" {
		return nil
	}
	if r.Status == "ambiguous" {
		return errf("문서 이름이 모호합니다: %s\n후보: %s", r.Target, strings.Join(r.Candidates, ", "))
	}
	return errf("문서를 읽을 수 없습니다: %s (%s)", r.Target, r.Status)
}
func (s *Snapshot) Execute(l Layout, q Query, scope Scope, a *Analyzer) (any, error) {
	switch q.Kind {
	case "TaskList", "TaskShow", "TaskNext":
		return s.taskQuery(l, q, scope)
	case "Tokens":
		ts, e := a.Analyze(q.Text)
		return Object{"tokens": ts}, e
	case "Search":
		if q.Limit < 1 || q.Limit > 1000 {
			return nil, errf("결과 수는 1부터 1000까지 지정하세요")
		}
		return s.Search(q, scope, a)
	case "List":
		return s.Catalog.Selected(scope), nil
	case "Check":
		ds := []Diagnostic{}
		for _, d := range s.Diagnostics {
			doc := s.Catalog.Document(d.Path)
			if doc != nil && scope.Includes(doc) {
				ds = append(ds, d)
			}
		}
		ds = append(ds, s.Catalog.DuplicateAliases(scope)...)
		workspaces := map[string]bool{}
		for _, doc := range s.Catalog.Selected(scope) {
			if doc.Workspace != nil {
				workspaces[*doc.Workspace] = true
			}
		}
		for workspace := range workspaces {
			ds = append(ds, s.Catalog.Tasks(workspace).Diagnostics...)
		}
		sort.SliceStable(ds, func(i, j int) bool {
			a, b := ds[i], ds[j]
			if a.Path != b.Path {
				return a.Path < b.Path
			}
			if a.Line != b.Line {
				return a.Line < b.Line
			}
			return a.Kind < b.Kind
		})
		return Object{"ok": len(ds) == 0, "documents": len(s.Catalog.Selected(scope)), "diagnostics": ds}, nil
	}
	var from *Document
	if q.From != nil {
		argument := *q.From
		if filepath.IsAbs(argument) {
			p, e := filepath.Rel(l.Home, argument)
			if e != nil || p == ".." || strings.HasPrefix(p, ".."+string(filepath.Separator)) {
				return nil, errf("출발 문서는 ctm 데이터 영역 안에 있어야 합니다")
			}
			argument = filepath.ToSlash(p)
		}
		r := Resolve(s.Catalog, l, scope, argument, nil, "wiki", nil)
		if e := requireResolved(r); e != nil {
			return nil, e
		}
		from = s.Catalog.Document(*r.Path)
	}
	r := Resolve(s.Catalog, l, scope, q.Target, from, "wiki", nil)
	if q.Kind == "Resolve" {
		return r, nil
	}
	if e := requireResolved(r); e != nil {
		return nil, e
	}
	d := s.Catalog.Document(*r.Path)
	if q.Kind == "Links" || q.Kind == "Backlinks" {
		return s.Edges(d.Path, q.Kind == "Backlinks", scope), nil
	}
	if q.Kind != "Read" {
		return nil, errf("실행할 명령이 없습니다")
	}
	start, end := *r.Line, *r.EndLine
	content, view := d.Source, s.Views[d.Path]
	if r.Fragment != nil && *r.Fragment != "" {
		lines := sourceLines(content)
		content = strings.Join(lines[min(start-1, len(lines)):min(end, len(lines))], "\n")
		view = sectionHTML(view, d.Headings, start, end)
	}
	return Object{"path": d.Path, "absolute_path": d.AbsolutePath, "title": d.Title, "space": d.Space, "workspace": d.Workspace, "line": start, "end_line": end, "content": content, "content_html": view, "metadata": d.Metadata, "headings": d.Headings, "version": FileVersion(d.Source), "links": s.Edges(d.Path, false, scope), "backlinks": s.Edges(d.Path, true, scope)}, nil
}
