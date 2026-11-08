package ctm

import (
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

type Resolution struct {
	Anchor       *string  `json:"anchor"`
	Status       string   `json:"status"`
	Target       string   `json:"target"`
	Path         *string  `json:"path"`
	AbsolutePath *string  `json:"absolute_path"`
	Fragment     *string  `json:"fragment"`
	Line         *int     `json:"line"`
	EndLine      *int     `json:"end_line"`
	Candidates   []string `json:"candidates"`
}

func normalizeName(s string) string { return strings.ToLower(norm.NFKC.String(s)) }

var scheme = regexp.MustCompile("^[A-Za-z][A-Za-z0-9+.-]*:")

func percentDecode(s string) string {
	hex := func(c byte) (byte, bool) {
		switch {
		case c >= '0' && c <= '9':
			return c - '0', true
		case c >= 'a' && c <= 'f':
			return c - 'a' + 10, true
		case c >= 'A' && c <= 'F':
			return c - 'A' + 10, true
		}
		return 0, false
	}
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) {
			a, okA := hex(s[i+1])
			b, okB := hex(s[i+2])
			if okA && okB {
				out = append(out, a<<4|b)
				i += 2
				continue
			}
		}
		out = append(out, s[i])
	}
	return string(out)
}

type documentLookup interface {
	matchingPath(string) ([]*Document, error)
	matchingName(string) ([]*Document, error)
}

func (c *Catalog) matchingPath(target string) ([]*Document, error) {
	docs := []*Document{}
	for _, d := range c.Documents {
		if d.Path == target || (path.Ext(target) == "" && strings.TrimSuffix(d.Path, path.Ext(d.Path)) == target) {
			docs = append(docs, d)
		}
	}
	return docs, nil
}

func (c *Catalog) matchingName(string) ([]*Document, error) {
	return c.Documents, nil
}

func Resolve(c *Catalog, l Layout, s Scope, argument string, from *Document, kind string, fragment *string) Resolution {
	r, _ := resolve(c, l, s, argument, from, kind, fragment)
	return r
}

func resolve(documents documentLookup, l Layout, s Scope, argument string, from *Document, kind string, fragment *string) (Resolution, error) {
	t := strings.TrimSpace(argument)
	if strings.HasPrefix(t, "![[") {
		t = t[1:]
	}
	if strings.HasPrefix(t, "[[") && strings.HasSuffix(t, "]]") {
		t = strings.Split(strings.TrimSuffix(t[2:], "]]"), "|")[0]
	}
	target, inline := splitFragment(t)
	r := Resolution{Status: "missing", Target: argument, Candidates: []string{}}
	target = percentDecode(target)
	if !utf8.ValidString(target) {
		r.Status = "invalid_encoding"
		return r, nil
	}
	if fragment == nil {
		fragment = inline
	}
	if fragment != nil {
		f := strings.ToValidUTF8(percentDecode(strings.TrimLeft(*fragment, "#")), "\ufffd")
		r.Fragment = &f
	}
	if strings.HasPrefix(target, "//") || scheme.MatchString(target) {
		r.Status = "external"
		return r, nil
	}
	if target == "" {
		if from != nil {
			return finishResolution(from, r), nil
		}
		return r, nil
	}
	relative := strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../")
	if relative || strings.ContainsAny(target, "/\\") || kind == "markdown" {
		target = strings.ReplaceAll(target, "\\", "/")
		base := ""
		if !strings.HasPrefix(target, "/") && (relative || kind == "markdown") && from != nil {
			base = path.Dir(from.Path)
		}
		p := path.Clean(path.Join(base, strings.TrimLeft(target, "/")))
		if p == ".." || strings.HasPrefix(p, "../") {
			r.Status = "outside_data"
			return r, nil
		}
		docs, err := documents.matchingPath(p)
		if err != nil {
			return r, err
		}
		if len(docs) > 0 {
			return chooseResolution(docs, r), nil
		}
		if ext := path.Ext(p); ext != "" && ext != ".md" && ext != ".markdown" {
			r.Status = "missing_attachment"
			abs := filepath.Join(l.Home, filepath.FromSlash(p))
			if info, e := os.Stat(abs); e == nil && info.Mode().IsRegular() {
				r.Status = "attachment"
			}
			r.Path = &p
			r.AbsolutePath = &abs
		}
		return r, nil
	}
	candidates, err := documents.matchingName(target)
	if err != nil {
		return r, err
	}
	if from != nil {
		docs := []*Document{}
		for _, d := range candidates {
			if path.Dir(d.Path) == path.Dir(from.Path) {
				docs = append(docs, d)
			}
		}
		if x, ok := namedResolution(docs, target, r); ok {
			return x, nil
		}
	}
	docs := []*Document{}
	for _, d := range candidates {
		if d.Workspace != nil {
			if from != nil {
				if from.Workspace != nil && *d.Workspace == *from.Workspace {
					docs = append(docs, d)
				}
			} else if s.All || contains(s.Workspaces, *d.Workspace) {
				docs = append(docs, d)
			}
		}
	}
	if x, ok := namedResolution(docs, target, r); ok {
		return x, nil
	}
	docs = nil
	for _, d := range candidates {
		if d.Space == "shared" && (from != nil || s.Shared || s.All) {
			docs = append(docs, d)
		}
	}
	if x, ok := namedResolution(docs, target, r); ok {
		return x, nil
	}
	return r, nil
}
func namedResolution(docs []*Document, target string, r Resolution) (Resolution, bool) {
	key := normalizeName(target)
	files := []*Document{}
	for _, d := range docs {
		base := path.Base(d.Path)
		if normalizeName(base) == key || normalizeName(strings.TrimSuffix(base, path.Ext(base))) == key {
			files = append(files, d)
		}
	}
	if len(files) > 0 {
		return chooseResolution(files, r), true
	}
	for _, d := range docs {
		for _, a := range d.Aliases {
			if normalizeName(a) == key {
				files = append(files, d)
				break
			}
		}
	}
	if len(files) > 0 {
		return chooseResolution(files, r), true
	}
	return r, false
}
func chooseResolution(docs []*Document, r Resolution) Resolution {
	if len(docs) == 1 {
		return finishResolution(docs[0], r)
	}
	r.Status = "ambiguous"
	for _, d := range docs {
		r.Candidates = append(r.Candidates, d.Path)
	}
	sort.Strings(r.Candidates)
	return r
}
func finishResolution(d *Document, r Resolution) Resolution {
	r.Path = ptr(d.Path)
	r.AbsolutePath = ptr(d.AbsolutePath)
	r.Status = "resolved"
	r.Line = ptr(1)
	lines := d.lineCount
	if lines == 0 {
		lines = len(sourceLines(d.Source))
	}
	r.EndLine = ptr(max(1, lines))
	if r.Fragment != nil && *r.Fragment != "" {
		for _, h := range d.Headings {
			if h.Slug == *r.Fragment || h.Slug == Slug(*r.Fragment) {
				r.Anchor = ptr(h.Slug)
				r.Line = ptr(h.Line)
				r.EndLine = ptr(h.EndLine)
				return r
			}
		}
		r.Status = "missing_fragment"
		r.Line = nil
		r.EndLine = nil
	}
	return r
}
