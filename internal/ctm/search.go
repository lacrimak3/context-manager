package ctm

import (
	"context"
	"encoding/json"
	"path/filepath"
	"regexp"
	"slices"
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

type Hit struct {
	Path         string   `json:"path"`
	AbsolutePath string   `json:"absolute_path"`
	Title        string   `json:"title"`
	Space        string   `json:"space"`
	Workspace    *string  `json:"workspace"`
	Score        *float64 `json:"score,omitempty"`
	Line         *int     `json:"line,omitempty"`
	Content      *string  `json:"content,omitempty"`
}

func buildSearch(e *Engine, documents []*Document, a *Analyzer, previous *Snapshot) error {
	for _, d := range documents {
		tokens, lines, err := previous.previousTerms(d.Path, d.Source)
		if err != nil {
			return err
		}
		if lines == "" {
			terms, err := a.Analyze(d.Title + "\n" + strings.Join(d.Aliases, " ") + "\n" + d.Plain)
			if err != nil {
				return err
			}
			tokens = strings.Join(terms, " ")
			lineTerms := [][]string{}
			for _, line := range sourceLines(d.Source) {
				terms, err := a.Analyze(line)
				if err != nil {
					return err
				}
				slices.Sort(terms)
				lineTerms = append(lineTerms, slices.Compact(terms))
			}
			data, err := json.Marshal(lineTerms)
			if err != nil {
				return err
			}
			lines = string(data)
		}
		if err := e.exec("INSERT INTO search_documents VALUES (?, ?, CAST(?::JSON AS VARCHAR[][]))", d.Path, tokens, lines); err != nil {
			return err
		}
	}
	if len(documents) > 0 {
		return e.exec("PRAGMA create_fts_index('search_documents','path','tokens',stemmer='none',stopwords='none',ignore='\\s+',strip_accents=false,lower=false)")
	}
	return nil
}

func (s *Snapshot) Search(q Query, scope Scope, a *Analyzer) ([]Hit, error) {
	where, scopeArgs, err := documentFilter(scope, q.Filter)
	if err != nil {
		return nil, err
	}
	hasText := strings.TrimSpace(q.Text) != ""
	if !hasText && strings.TrimSpace(q.Filter) == "" {
		return nil, errf("검색어 또는 --filter 조건을 입력하세요")
	}
	var tokens []string
	score, match, order, resultOrder := "NULL::DOUBLE", "true", "path", "r.path"
	args := []any{}
	if hasText {
		tokens, err = a.Analyze(q.Text)
		if err != nil {
			return nil, err
		}
		if len(tokens) == 0 {
			return nil, errf("검색할 수 있는 단어가 없습니다")
		}
		score = "fts_main_search_documents.match_bm25(d.path, ?, conjunctive := ?)"
		match, order, resultOrder = "score IS NOT NULL", "score DESC, path", "r.score DESC, r.path"
		args = append(args, strings.Join(tokens, " "), q.AllTerms)
	}
	hits := []Hit{}
	if s.documentCount == 0 {
		return hits, nil
	}
	args = append(args, scopeArgs...)
	args = append(args, q.PathPrefix, q.Limit)
	query := `
        WITH matches AS (
            SELECT d.path, d.title, d.space, d.workspace, ` + score + ` AS score
            FROM documents d WHERE ` + where + ` AND starts_with(d.path, ?)
        ), ranked AS (
            SELECT * FROM matches WHERE ` + match + ` ORDER BY ` + order + ` LIMIT ?
        )
        SELECT r.path, r.title, r.space, r.workspace, r.score`
	if q.Content && !hasText {
		query += ", 1, d.source FROM ranked r JOIN documents d USING (path)"
	} else if q.Content {
		terms, err := json.Marshal(tokens)
		if err != nil {
			return nil, err
		}
		query += `,
			coalesce(list_position(list_transform(f.line_terms,
				lambda terms: list_has_any(terms, CAST(?::JSON AS VARCHAR[]))), true), 1),
			d.source
			FROM ranked r JOIN search_documents f USING (path) JOIN documents d USING (path)`
		args = append(args, string(terms))
	} else {
		query += " FROM ranked r"
	}
	rows, err := s.Engine.conn.QueryContext(context.Background(), query+" ORDER BY "+resultOrder, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hit Hit
		var source string
		var line int
		fields := []any{&hit.Path, &hit.Title, &hit.Space, &hit.Workspace, &hit.Score}
		if q.Content {
			fields = append(fields, &line, &source)
		}
		if err := rows.Scan(fields...); err != nil {
			return nil, err
		}
		hit.AbsolutePath = filepath.Join(s.home, filepath.FromSlash(hit.Path))
		if q.Content {
			hit.Line = ptr(line)
			hit.Content = ptr(excerpt(source, line, 3))
		}
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}
