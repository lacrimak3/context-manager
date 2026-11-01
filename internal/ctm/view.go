package ctm

import (
	"html"
	"net/url"
	"regexp"
	"sort"
	"strings"
)

type Edge struct {
	Source             string     `json:"source"`
	SourceAbsolutePath string     `json:"source_absolute_path"`
	Target             string     `json:"target"`
	Label              *string    `json:"label"`
	Fragment           *string    `json:"fragment"`
	Line               int        `json:"line"`
	Kind               string     `json:"kind"`
	Context            string     `json:"context"`
	Resolution         Resolution `json:"resolution"`
}

func destination(edge Edge) string {
	r := edge.Resolution
	if r.Status == "external" {
		return r.Target
	}
	if r.Status == "resolved" {
		p := "/?file=" + url.QueryEscape(*r.Path)
		if r.Anchor != nil {
			p += "&anchor=" + url.QueryEscape(*r.Anchor)
		}
		return p
	}
	if r.Status == "attachment" {
		return "/api/viewer/asset?path=" + url.QueryEscape(*r.Path)
	}
	t := edge.Target
	if edge.Fragment != nil {
		t += "#" + *edge.Fragment
	}
	return "/?target=" + url.QueryEscape(t) + "&from=" + url.QueryEscape(edge.Source)
}

var hrefPattern = regexp.MustCompile("href=\"([^\"]*)\"")

func buildView(e *Engine, d *Document, edges []Edge) (string, error) {
	type replacement struct {
		start, end int
		text       string
	}
	rs := map[int]replacement{}
	for _, edge := range edges {
		if edge.Kind != "wiki" {
			continue
		}
		ref := "[[" + edge.Target
		if edge.Fragment != nil && *edge.Fragment != "" {
			ref += "#" + *edge.Fragment
		}
		if edge.Label != nil && *edge.Label != "" {
			ref += "|" + *edge.Label
		}
		ref += "]]"
		ls := strings.SplitAfter(d.Wiki, "\n")
		if edge.Line < 1 || edge.Line > len(ls) {
			continue
		}
		offset := 0
		for _, line := range ls[:edge.Line-1] {
			offset += len(line)
		}
		line := ls[edge.Line-1]
		label := edge.Target
		if edge.Label != nil {
			label = *edge.Label
		}
		label = strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(label)
		for begin := 0; begin < len(line); {
			i := strings.Index(line[begin:], ref)
			if i < 0 {
				break
			}
			start := offset + begin + i
			end := start + len(ref)
			if start > 0 && d.Body[start-1] == '!' {
				start--
			}
			rs[start] = replacement{start, end, "[" + label + "](" + destination(edge) + ")"}
			begin += i + len(ref)
		}
	}
	keys := []int{}
	for k := range rs {
		keys = append(keys, k)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(keys)))
	source := d.Body
	for _, k := range keys {
		r := rs[k]
		source = source[:r.start] + r.text + source[r.end:]
	}
	out, err := e.HTML(source)
	if err != nil {
		return "", err
	}
	out = hrefPattern.ReplaceAllStringFunc(out, func(attr string) string {
		raw := html.UnescapeString(hrefPattern.FindStringSubmatch(attr)[1])
		decoded := percentDecode(raw)
		for _, edge := range edges {
			if edge.Kind != "markdown" || edge.Resolution.Status == "external" {
				continue
			}
			original := edge.Target
			if edge.Fragment != nil && *edge.Fragment != "" {
				original += "#" + *edge.Fragment
			}
			compare := percentDecode(original)
			if decoded == compare {
				return "href=\"" + html.EscapeString(destination(edge)) + "\""
			}
		}
		return attr
	})
	cursor := 0
	for _, h := range d.Headings {
		marker := "<h" + fmtInt(h.Level) + ">"
		if i := strings.Index(out[cursor:], marker); i >= 0 {
			start := cursor + i
			r := "<h" + fmtInt(h.Level) + " id=\"" + html.EscapeString(h.Slug) + "\">"
			out = out[:start] + r + out[start+len(marker):]
			cursor = start + len(r)
		}
	}
	return out, nil
}
func sectionHTML(content string, hs []Heading, start, end int) string {
	begin, finish := 0, len(content)
	for _, h := range hs {
		marker := "<h" + fmtInt(h.Level) + " id=\"" + html.EscapeString(h.Slug) + "\">"
		if h.Line == start {
			if i := strings.Index(content, marker); i >= 0 {
				begin = i
			}
		}
		if h.Line > end {
			if i := strings.Index(content, marker); i >= 0 {
				finish = i
			}
			break
		}
	}
	return content[begin:max(begin, finish)]
}
