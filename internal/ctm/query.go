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
	Filter     string
}
type Snapshot struct {
	Engine        *Engine
	home          string
	documentCount int
}

func BuildSnapshot(l Layout, a *Analyzer, previous *Snapshot) (s *Snapshot, err error) {
	e, err := OpenEngine(l)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			e.Close()
		}
	}()
	if err := e.exec(indexSchema); err != nil {
		return nil, err
	}
	c, err := LoadCatalog(l, e)
	if err != nil {
		return nil, err
	}
	s = &Snapshot{Engine: e, home: l.Home, documentCount: len(c.Documents)}
	if err := e.exec("BEGIN TRANSACTION"); err != nil {
		return nil, err
	}
	edges := make(map[string][]Edge)
	for i, link := range c.Links {
		d := c.Document(link.Source)
		r := Resolve(c, l, Scope{All: true}, link.Target, d, link.Kind, link.Fragment)
		if r.Status != "resolved" && r.Status != "external" && r.Status != "attachment" {
			target := link.Target
			if link.Fragment != nil {
				target += "#" + *link.Fragment
			}
			c.Diagnostics = append(c.Diagnostics, Diagnostic{r.Status, link.Source, link.Line, "연결할 수 없는 대상: " + target, r.Candidates})
		}
		edge := Edge{link.Source, d.AbsolutePath, link.Target, link.Label, link.Fragment, link.Line, link.Kind, link.Context, r}
		edges[d.Path] = append(edges[d.Path], edge)
		if err := e.indexLink(edge, i); err != nil {
			return nil, err
		}
	}
	for _, d := range c.Documents {
		html, err := buildView(e, d, edges[d.Path])
		if err != nil {
			return nil, err
		}
		if err := e.indexDocument(d, html); err != nil {
			return nil, err
		}
	}
	for _, diagnostic := range c.Diagnostics {
		if err := e.indexDiagnostic(diagnostic); err != nil {
			return nil, err
		}
	}
	if err := buildSearch(e, c.Documents, a, previous); err != nil {
		return nil, err
	}
	return s, e.exec("COMMIT")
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
	if q.Filter != "" && q.Kind != "Search" {
		return nil, errf("속성 필터는 search에서 지정하세요")
	}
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
	case "Ls":
		where, args := scopeFilter(scope)
		return s.documents(where, args...)
	case "Check":
		return s.check(scope)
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
		r, err := resolve(s, l, scope, argument, nil, "wiki", nil)
		if err != nil {
			return nil, err
		}
		if e := requireResolved(r); e != nil {
			return nil, e
		}
		from, err = s.document(*r.Path)
		if err != nil {
			return nil, err
		}
	}
	r, err := resolve(s, l, scope, q.Target, from, "wiki", nil)
	if err != nil {
		return nil, err
	}
	if q.Kind == "Resolve" {
		return r, nil
	}
	if e := requireResolved(r); e != nil {
		return nil, e
	}
	if q.Kind == "Links" || q.Kind == "Backlinks" {
		return s.Edges(*r.Path, q.Kind == "Backlinks", scope)
	}
	if q.Kind != "Read" {
		return nil, errf("실행할 명령이 없습니다")
	}
	d, err := s.document(*r.Path)
	if err != nil {
		return nil, err
	}
	links, err := s.Edges(d.Path, false, scope)
	if err != nil {
		return nil, err
	}
	backlinks, err := s.Edges(d.Path, true, scope)
	if err != nil {
		return nil, err
	}
	start, end := *r.Line, *r.EndLine
	content, view := d.Source, d.html
	if r.Fragment != nil && *r.Fragment != "" {
		lines := sourceLines(content)
		content = strings.Join(lines[min(start-1, len(lines)):min(end, len(lines))], "\n")
		view = sectionHTML(view, d.Headings, start, end)
	}
	return Object{"path": d.Path, "absolute_path": d.AbsolutePath, "title": d.Title, "space": d.Space, "workspace": d.Workspace, "line": start, "end_line": end, "content": content, "content_html": view, "metadata": d.Metadata, "headings": d.Headings, "version": d.version, "links": links, "backlinks": backlinks}, nil
}

func (s *Snapshot) check(scope Scope) (Object, error) {
	where, args := scopeFilter(scope)
	diagnostics, err := s.diagnostics(where, args...)
	if err != nil {
		return nil, err
	}
	duplicates, err := s.duplicateAliases(where, args...)
	if err != nil {
		return nil, err
	}
	diagnostics = append(diagnostics, duplicates...)
	count, workspaces, err := s.documentGroups(where, args...)
	if err != nil {
		return nil, err
	}
	for _, workspace := range workspaces {
		board, err := s.taskBoard(workspace)
		if err != nil {
			return nil, err
		}
		diagnostics = append(diagnostics, board.Diagnostics...)
	}
	sort.SliceStable(diagnostics, func(i, j int) bool {
		a, b := diagnostics[i], diagnostics[j]
		if a.Path != b.Path {
			return a.Path < b.Path
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		if a.Kind != b.Kind {
			return a.Kind < b.Kind
		}
		return a.Message < b.Message
	})
	return Object{"ok": len(diagnostics) == 0, "documents": count, "diagnostics": diagnostics}, nil
}
