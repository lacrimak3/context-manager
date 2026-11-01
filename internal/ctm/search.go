package ctm

import (
	"context"
	"regexp"
	"strings"
	"sync"
	"unicode"

	kiwi "github.com/codingpot/kiwigo"
	"golang.org/x/text/unicode/norm"
)

var technical = regexp.MustCompile("[A-Za-z0-9]+(?:[._/\\\\:-][A-Za-z0-9]+)*(?:\\+\\+|#)?")

type Analyzer struct {
	mu   sync.Mutex
	kiwi *kiwi.Kiwi
}

func NewAnalyzer(l Layout) (*Analyzer, error) {
	p, e := modelPath(l)
	if e != nil {
		return nil, e
	}
	k, e := kiwi.New(p, kiwi.WithNumThread(1))
	if e != nil {
		return nil, e
	}
	return &Analyzer{kiwi: k}, nil
}
func (a *Analyzer) Close() { a.mu.Lock(); defer a.mu.Unlock(); a.kiwi.Close() }
func hangul(s string) bool {
	for _, r := range s {
		if (r >= 0x1100 && r <= 0x11ff) || (r >= 0x3130 && r <= 0x318f) || (r >= 0xac00 && r <= 0xd7af) {
			return true
		}
	}
	return false
}
func camel(s string) []string {
	b := []byte(s)
	cuts := []int{0}
	lower := func(c byte) bool { return c >= 'a' && c <= 'z' }
	upper := func(c byte) bool { return c >= 'A' && c <= 'Z' }
	digit := func(c byte) bool { return c >= '0' && c <= '9' }
	for i := 1; i < len(b); i++ {
		p, c := b[i-1], b[i]
		if lower(p) && upper(c) || upper(p) && upper(c) && i+1 < len(b) && lower(b[i+1]) || digit(p) != digit(c) {
			cuts = append(cuts, i)
		}
	}
	out := []string{}
	if len(cuts) > 1 {
		cuts = append(cuts, len(s))
		for i := 0; i < len(cuts)-1; i++ {
			out = append(out, strings.ToLower(s[cuts[i]:cuts[i+1]]))
		}
	}
	return out
}
func (a *Analyzer) Analyze(s string) ([]string, error) {
	s = norm.NFKC.String(s)
	out := []string{}
	for _, term := range technical.FindAllString(s, -1) {
		out = append(out, strings.ToLower(term))
		if strings.ContainsAny(term, "_-./\\:") {
			for _, part := range strings.FieldsFunc(term, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) }) {
				if strings.ToLower(part) != strings.ToLower(term) {
					out = append(out, strings.ToLower(part))
				}
				out = append(out, camel(part)...)
			}
		} else {
			out = append(out, camel(term)...)
		}
	}
	if hangul(s) {
		a.mu.Lock()
		res, err := a.kiwi.Analyze(s, kiwi.WithTopN(1))
		a.mu.Unlock()
		if err != nil {
			return nil, err
		}
		if len(res) > 0 {
			for _, t := range res[0].Tokens {
				tag := string(t.Tag)
				if hangul(t.Form) && (strings.HasPrefix(tag, "N") || strings.HasPrefix(tag, "V") || tag == "XR" || tag == "MAG" || tag == "MAJ") {
					out = append(out, strings.ToLower(t.Form))
				}
			}
		}
	}
	return out, nil
}

type AnalyzedDocument struct {
	Source string
	Tokens string
	Lines  []map[string]bool
}
type AnalysisCache map[string]*AnalyzedDocument
type Hit struct {
	Path         string  `json:"path"`
	AbsolutePath string  `json:"absolute_path"`
	Title        string  `json:"title"`
	Space        string  `json:"space"`
	Workspace    *string `json:"workspace"`
	Score        float64 `json:"score"`
	Line         *int    `json:"line,omitempty"`
	Content      *string `json:"content,omitempty"`
}

func buildSearch(e *Engine, c *Catalog, a *Analyzer, cache AnalysisCache) (AnalysisCache, error) {
	if err := e.exec("CREATE TABLE search_documents(path VARCHAR PRIMARY KEY, space VARCHAR, workspace VARCHAR, tokens VARCHAR); CREATE INDEX search_workspace ON search_documents(workspace)"); err != nil {
		return nil, err
	}
	out := AnalysisCache{}
	for _, d := range c.Documents {
		x := cache[d.Path]
		if x == nil || x.Source != d.Source {
			tokens, err := a.Analyze(d.Title + "\n" + strings.Join(d.Aliases, " ") + "\n" + d.Plain)
			if err != nil {
				return nil, err
			}
			x = &AnalyzedDocument{Source: d.Source, Tokens: strings.Join(tokens, " ")}
			for _, line := range sourceLines(d.Source) {
				ts, err := a.Analyze(line)
				if err != nil {
					return nil, err
				}
				m := map[string]bool{}
				for _, t := range ts {
					m[t] = true
				}
				x.Lines = append(x.Lines, m)
			}
		}
		out[d.Path] = x
		if err := e.exec("INSERT INTO search_documents VALUES (?,?,?,?)", d.Path, d.Space, d.Workspace, x.Tokens); err != nil {
			return nil, err
		}
	}
	if len(out) > 0 {
		if err := e.exec("PRAGMA create_fts_index('search_documents','path','tokens',stemmer='none',stopwords='none',ignore='\\s+',strip_accents=false,lower=false)"); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Snapshot) Search(q Query, scope Scope, a *Analyzer) ([]Hit, error) {
	tokens, err := a.Analyze(q.Text)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, errf("검색할 수 있는 단어가 없습니다")
	}
	hits := []Hit{}
	if len(s.Analyzed) == 0 {
		return hits, nil
	}
	conditions := []string{"false"}
	if scope.All {
		conditions = append(conditions, "true")
	}
	if scope.Shared {
		conditions = append(conditions, "space='shared'")
	}
	for _, w := range scope.Workspaces {
		conditions = append(conditions, "workspace='"+quote(w)+"'")
	}
	rows, err := s.Engine.conn.QueryContext(context.Background(), "SELECT path, score FROM (SELECT path, fts_main_search_documents.match_bm25(path, ?, conjunctive := ?) AS score FROM search_documents WHERE ("+strings.Join(conditions, " OR ")+") AND starts_with(path, ?)) WHERE score IS NOT NULL ORDER BY score DESC, path LIMIT ?", strings.Join(tokens, " "), q.AllTerms, q.PathPrefix, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var score float64
		if err := rows.Scan(&p, &score); err != nil {
			return nil, err
		}
		d := s.Catalog.Document(p)
		hit := Hit{Path: p, AbsolutePath: d.AbsolutePath, Title: d.Title, Space: d.Space, Workspace: d.Workspace, Score: score}
		if q.Content {
			line := 1
			found := false
			for i, terms := range s.Analyzed[p].Lines {
				for _, t := range tokens {
					if terms[t] {
						line = i + 1
						found = true
						break
					}
				}
				if found {
					break
				}
			}
			hit.Line = &line
			hit.Content = ptr(excerpt(d.Source, line, 3))
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}
