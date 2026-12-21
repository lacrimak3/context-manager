package store

import (
	"path"
	"regexp"
	"sort"
	"strings"
)

var mdLinkPattern = regexp.MustCompile(`(!?)\[[^\]]*\]\(([^)\s]+)(?:\s+"[^"]*")?\)`)

func ExtractLinks(docPath, body string) []string {
	dir := path.Dir(docPath)
	seen := map[string]bool{}
	fenced := false
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		cleaned := stripInlineCode(line)
		for _, match := range mdLinkPattern.FindAllStringSubmatch(cleaned, -1) {
			if match[1] == "!" {
				continue
			}
			if resolved, ok := ResolveMarkdownTarget(dir, match[2]); ok {
				seen[resolved] = true
			}
		}
	}
	out := make([]string, 0, len(seen))
	for target := range seen {
		out = append(out, target)
	}
	sort.Strings(out)
	return out
}

func stripInlineCode(line string) string {
	var out strings.Builder
	inCode := false
	for i := 0; i < len(line); i++ {
		if line[i] == '`' {
			inCode = !inCode
			continue
		}
		if !inCode {
			out.WriteByte(line[i])
		}
	}
	return out.String()
}

func ResolveMarkdownTarget(baseDir, raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || strings.HasPrefix(raw, "#") || strings.Contains(raw, "://") || strings.HasPrefix(strings.ToLower(raw), "mailto:") {
		return "", false
	}
	if idx := strings.IndexAny(raw, "#?"); idx >= 0 {
		raw = raw[:idx]
	}
	if raw == "" {
		return "", false
	}
	var joined string
	if strings.HasPrefix(raw, "/") {
		joined = path.Clean(strings.TrimPrefix(raw, "/"))
		if !CleanRelative(joined) {
			return "", false
		}
		if !strings.HasPrefix(joined, KnowledgeRoot+"/") {
			joined = path.Clean(KnowledgeRoot + "/" + joined)
		}
	} else {
		joined = path.Clean(baseDir + "/" + raw)
	}
	if !strings.HasPrefix(joined, KnowledgeRoot+"/") || !CleanRelative(joined) {
		return "", false
	}
	return joined, true
}
