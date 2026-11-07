package ctm

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type Object = map[string]any

var fmtInt = strconv.Itoa

func decodeJSON(data []byte, destination any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	return decoder.Decode(destination)
}

func fmtInt64(v int64) string { return strconv.FormatInt(v, 10) }
func str(v any) string        { s, _ := v.(string); return s }
func integer(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case uint64:
		return int(x)
	case json.Number:
		v, _ := x.Int64()
		return int(v)
	}
	return 0
}
func ptr[T any](v T) *T { return &v }
func optional(s string) any {
	if s == "" {
		return nil
	}
	return s
}

type Document struct {
	Path         string    `json:"path"`
	AbsolutePath string    `json:"absolute_path"`
	Space        string    `json:"space"`
	Workspace    *string   `json:"workspace"`
	Title        string    `json:"title"`
	Aliases      []string  `json:"aliases"`
	Metadata     Object    `json:"metadata"`
	Headings     []Heading `json:"headings"`
	Source       string    `json:"-"`
	Plain        string    `json:"-"`
	Body         string    `json:"-"`
	Wiki         string    `json:"-"`
	links        []Link
	listItems    map[int]int
	metadataErr  error
	appendSafe   bool
}
type Diagnostic struct {
	Kind       string   `json:"kind"`
	Path       string   `json:"path"`
	Line       int      `json:"line"`
	Message    string   `json:"message"`
	Candidates []string `json:"candidates"`
}
type Link struct {
	Source   string
	Target   string
	Fragment *string
	Label    *string
	Line     int
	Kind     string
	Context  string
}
type Catalog struct {
	Documents   []*Document
	Links       []Link
	Diagnostics []Diagnostic
}

func ownership(p string) (string, *string) {
	ps := strings.Split(p, "/")
	if ps[0] == "shared" {
		return "shared", nil
	}
	if len(ps) >= 3 && ps[0] == "workspaces" {
		return "workspace", ptr(ps[1])
	}
	return "unknown", nil
}
func splitFragment(s string) (string, *string) {
	a, b, ok := strings.Cut(s, "#")
	if ok {
		return a, &b
	}
	return s, nil
}
func LoadCatalog(l Layout, e *Engine) (*Catalog, error) {
	c := &Catalog{Documents: []*Document{}, Links: []Link{}, Diagnostics: []Diagnostic{}}
	err := filepath.WalkDir(l.Home, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if p != l.Home && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := filepath.Ext(p)
		if ext != ".md" && ext != ".markdown" {
			return nil
		}
		rel, err := filepath.Rel(l.Home, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		space, _ := ownership(rel)
		if space == "unknown" {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			return errf("UTF-8 문서를 읽을 수 없습니다: %s", p)
		}
		doc, diagnostics, err := parseDocument(l, e, rel, string(b))
		if err != nil {
			return err
		}
		c.Diagnostics = append(c.Diagnostics, diagnostics...)
		c.Links = append(c.Links, doc.links...)
		c.Documents = append(c.Documents, doc)
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(c.Documents, func(i, j int) bool { return c.Documents[i].Path < c.Documents[j].Path })
	sort.SliceStable(c.Links, func(i, j int) bool {
		a, b := c.Links[i], c.Links[j]
		if a.Source != b.Source {
			return a.Source < b.Source
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Target < b.Target
	})
	return c, nil
}

// parseDocument is the shared analysis path for catalog loads and fresh sources.
func parseDocument(l Layout, e *Engine, path, source string) (*Document, []Diagnostic, error) {
	parsed := ParseMarkdown(source)
	diagnostics := []Diagnostic{}
	metadata, err := e.Metadata(source)
	metadataErr := err
	if err != nil {
		diagnostics = append(diagnostics, Diagnostic{"invalid_frontmatter", path, 1, err.Error(), []string{}})
		metadata = Object{}
	}
	title, ok := metadata["title"].(string)
	if !ok {
		if len(parsed.Headings) > 0 {
			title = parsed.Headings[0].Title
		} else {
			title = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		}
	}
	aliases := []string{}
	valid := true
	switch v := metadata["aliases"].(type) {
	case string:
		aliases = append(aliases, v)
	case []any:
		for _, a := range v {
			s, ok := a.(string)
			if !ok {
				valid = false
			}
			aliases = append(aliases, s)
		}
	case nil:
	default:
		valid = false
	}
	if !valid {
		aliases = []string{}
		diagnostics = append(diagnostics, Diagnostic{"invalid_aliases", path, 1, "aliases에는 문자열 또는 문자열 목록을 사용하세요", []string{}})
	}
	plain, err := e.Plain(source)
	if err != nil {
		return nil, nil, err
	}
	links, err := documentLinks(e, path, source, parsed)
	if err != nil {
		return nil, nil, err
	}
	space, workspace := ownership(path)
	return &Document{
		Path: path, AbsolutePath: filepath.Join(l.Home, filepath.FromSlash(path)),
		Space: space, Workspace: workspace, Title: title, Aliases: aliases,
		Metadata: metadata, Headings: parsed.Headings, Source: source,
		Plain: plain, Body: parsed.Body, Wiki: parsed.Wiki,
		links: links, listItems: parsed.listItems, metadataErr: metadataErr,
		appendSafe: parsed.appendSafe,
	}, diagnostics, nil
}

// documentForSource reuses analysis only when it describes the current source.
func (c *Catalog) documentForSource(l Layout, e *Engine, path, source string) (*Document, error) {
	if doc := c.Document(path); doc != nil && doc.Source == source {
		return doc, nil
	}
	doc, _, err := parseDocument(l, e, path, source)
	return doc, err
}

func documentLinks(e *Engine, path, source string, parsed Parsed) ([]Link, error) {
	links := []Link{}
	for _, wiki := range []bool{false, true} {
		input := parsed.Body
		if wiki {
			input = parsed.Wiki
		}
		values, err := e.Links(input, wiki)
		if err != nil {
			return nil, err
		}
		for _, v := range values {
			raw := str(v["url"])
			labelKey := "text"
			kind := "markdown"
			var fragment *string
			if wiki {
				raw = str(v["target"])
				labelKey = "alias"
				kind = "wiki"
				if f, ok := v["anchor"].(string); ok {
					fragment = ptr(strings.TrimPrefix(f, "#"))
				}
			} else {
				raw, fragment = splitFragment(raw)
			}
			line := integer(v["line_number"])
			if line == 0 {
				line = 1
			}
			var label *string
			if s, ok := v[labelKey].(string); ok {
				label = &s
			}
			links = append(links, Link{path, raw, fragment, label, line, kind, excerpt(source, line, 1)})
		}
	}
	return links, nil
}
func (c *Catalog) Document(path string) *Document {
	for _, d := range c.Documents {
		if d.Path == path {
			return d
		}
	}
	return nil
}
func (s Scope) Includes(d *Document) bool {
	return s.All || (s.Shared && d.Space == "shared") || (d.Workspace != nil && contains(s.Workspaces, *d.Workspace))
}
func (c *Catalog) Selected(s Scope) []*Document {
	out := []*Document{}
	for _, d := range c.Documents {
		if s.Includes(d) {
			out = append(out, d)
		}
	}
	return out
}
func (c *Catalog) DuplicateAliases(s Scope) []Diagnostic {
	names := map[string][]string{}
	for _, d := range c.Selected(s) {
		owner := "shared"
		if d.Workspace != nil {
			owner = *d.Workspace
		}
		for _, a := range d.Aliases {
			k := owner + "\x00" + normalizeName(a)
			if !contains(names[k], d.Path) {
				names[k] = append(names[k], d.Path)
			}
		}
	}
	out := []Diagnostic{}
	for k, ps := range names {
		if len(ps) > 1 {
			sort.Strings(ps)
			_, alias, _ := strings.Cut(k, "\x00")
			out = append(out, Diagnostic{"duplicate_alias", ps[0], 1, "중복 별칭: " + alias, ps})
		}
	}
	return out
}
