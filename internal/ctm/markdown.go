package ctm

import (
	"bufio"
	"bytes"
	"html"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	htmlrenderer "github.com/yuin/goldmark/renderer/html"
	"github.com/yuin/goldmark/text"
	"golang.org/x/text/unicode/norm"
)

type Heading struct {
	Title   string `json:"title"`
	Slug    string `json:"slug"`
	Level   int    `json:"level"`
	Line    int    `json:"line"`
	EndLine int    `json:"end_line"`
}
type Parsed struct {
	Headings []Heading
	Body     string
	Wiki     string
}

func sourceLines(s string) []string {
	if s == "" {
		return []string{}
	}
	xs := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	for i := range xs {
		xs[i] = strings.TrimSuffix(xs[i], "\r")
	}
	return xs
}
func frontmatterEnd(s string) int {
	offset := 0
	if strings.HasPrefix(s, "\ufeff") {
		offset = 3
	}
	ls := strings.SplitAfter(s[offset:], "\n")
	if len(ls) == 0 || strings.TrimRight(ls[0], "\r\n \t") != "---" {
		return 0
	}
	offset += len(ls[0])
	for _, l := range ls[1:] {
		offset += len(l)
		t := strings.TrimRight(l, "\r\n \t")
		if t == "---" || t == "..." {
			return offset
		}
	}
	return 0
}
func mask(b []byte, start, end int) {
	for i := max(0, start); i < min(len(b), end); i++ {
		if b[i] != '\n' && b[i] != '\r' {
			b[i] = ' '
		}
	}
}
func Slug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(norm.NFKC.String(s)) {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '_' || r == '-' {
			b.WriteRune(r)
		} else if unicode.IsSpace(r) {
			b.WriteByte('-')
		}
	}
	return b.String()
}
func headingParser() goldmark.Markdown {
	return goldmark.New(
		goldmark.WithExtensions(extension.GFM, extension.Footnote, extension.DefinitionList,
			extension.NewTypographer(extension.WithTypographicSubstitutions(map[extension.TypographicPunctuation][]byte{extension.LeftAngleQuote: nil, extension.RightAngleQuote: nil}))),
		goldmark.WithParserOptions(parser.WithAttribute()),
	)
}
func ParseMarkdown(s string) Parsed {
	b := []byte(s)
	mask(b, 0, frontmatterEnd(s))
	body := string(b)
	src := []byte(body)
	root := headingParser().Parser().Parse(text.NewReader(src))
	hs := []Heading{}
	counts := map[string]int{}
	_ = ast.Walk(root, func(n ast.Node, enter bool) (ast.WalkStatus, error) {
		if !enter {
			return ast.WalkContinue, nil
		}
		if h, ok := n.(*ast.Heading); ok {
			title := headingText(h, src)
			base := Slug(title)
			id := base
			if counts[base] > 0 {
				id = base + "-" + fmtInt(counts[base])
			}
			counts[base]++
			pos := 0
			if h.Lines().Len() > 0 {
				pos = h.Lines().At(0).Start
			}
			hs = append(hs, Heading{title, id, h.Level, strings.Count(body[:pos], "\n") + 1, max(1, len(sourceLines(s)))})
		}
		switch n.Kind() {
		case ast.KindFencedCodeBlock, ast.KindCodeBlock, ast.KindHTMLBlock:
			if fenced, ok := n.(*ast.FencedCodeBlock); ok && fenced.Info != nil {
				mask(b, fenced.Info.Segment.Start, fenced.Info.Segment.Stop)
			}
			for i := 0; i < n.Lines().Len(); i++ {
				seg := n.Lines().At(i)
				mask(b, seg.Start, seg.Stop)
			}
		case ast.KindCodeSpan:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					mask(b, t.Segment.Start, t.Segment.Stop)
				}
			}
		case ast.KindRawHTML:
			h := n.(*ast.RawHTML)
			for i := 0; i < h.Segments.Len(); i++ {
				seg := h.Segments.At(i)
				mask(b, seg.Start, seg.Stop)
			}
		}
		return ast.WalkContinue, nil
	})
	for i := range hs {
		for _, next := range hs[i+1:] {
			if next.Level <= hs[i].Level {
				hs[i].EndLine = next.Line - 1
				break
			}
		}
	}
	return Parsed{hs, body, string(b)}
}
func headingText(n ast.Node, src []byte) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, in bool) (ast.WalkStatus, error) {
		if in {
			if t, ok := c.(*ast.Text); ok {
				if c.Parent() != nil && c.Parent().Kind() == ast.KindCodeSpan {
					b.Write(t.Segment.Value(src))
				} else {
					var escaped bytes.Buffer
					writer := bufio.NewWriter(&escaped)
					htmlrenderer.DefaultWriter.Write(writer, t.Segment.Value(src))
					_ = writer.Flush()
					b.WriteString(html.UnescapeString(escaped.String()))
				}
				if t.SoftLineBreak() || t.HardLineBreak() {
					b.WriteByte(' ')
				}
			} else if t, ok := c.(*ast.String); ok {
				if t.IsCode() {
					b.Write(t.Value)
				} else {
					b.WriteString(html.UnescapeString(string(t.Value)))
				}
			}
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}
func excerpt(s string, line, radius int) string {
	ls := sourceLines(s)
	start := min(len(ls), max(0, line-radius-1))
	end := min(len(ls), start+radius*2+1)
	return strings.Join(ls[start:end], "\n")
}
