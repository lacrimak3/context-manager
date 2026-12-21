package okf

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"unicode/utf8"
)

type IndexEntry struct {
	Path        string
	Space       string
	Title       string
	Description string
	Status      string
}

type IndexSubdir struct {
	Name    string
	Summary string
}

func shorten(text string, limit int) string {
	text = strings.Join(strings.Fields(text), " ")
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit-1]) + "…"
}

func FormatSubdirSummary(docs []IndexEntry) string {
	active := make([]IndexEntry, 0, len(docs))
	for _, doc := range docs {
		if !strings.EqualFold(doc.Status, "deprecated") {
			active = append(active, doc)
		}
	}
	if len(active) == 0 {
		return ""
	}
	sort.Slice(active, func(i, j int) bool { return active[i].Path < active[j].Path })
	const maxTitles = 3
	limit := len(active)
	if limit > maxTitles {
		limit = maxTitles
	}
	titles := make([]string, 0, limit)
	for _, doc := range active[:limit] {
		title := strings.TrimSpace(doc.Title)
		if title == "" {
			title = strings.TrimSuffix(path.Base(doc.Path), ".md")
		}
		titles = append(titles, shorten(title, 40))
	}
	summary := fmt.Sprintf("(문서 %d건) — %s", len(active), strings.Join(titles, ", "))
	if len(active) > maxTitles {
		summary += fmt.Sprintf(" 외 %d건", len(active)-maxTitles)
	}
	return summary
}

func RenderRootIndex(sharedSummary string, workspaces []IndexSubdir) string {
	var b strings.Builder
	b.WriteString("---\n")
	b.WriteString("okf_version: \"" + Version + "\"\n")
	b.WriteString("title: CTM Knowledge\n")
	b.WriteString("description: Workspace and shared knowledge bundle managed by ctm.\n")
	b.WriteString("---\n\n")
	b.WriteString("# Knowledge\n\n")
	b.WriteString("## 공용\n")
	if sharedSummary != "" {
		b.WriteString("- [공용](./shared/index.md) " + sharedSummary + "\n")
	} else {
		b.WriteString("- [공용](./shared/index.md)\n")
	}
	if len(workspaces) > 0 {
		b.WriteString("\n## 워크스페이스\n")
		for _, ws := range workspaces {
			if ws.Summary != "" {
				b.WriteString("- [" + ws.Name + "](./workspaces/" + ws.Name + "/index.md) " + ws.Summary + "\n")
			} else {
				b.WriteString("- [" + ws.Name + "](./workspaces/" + ws.Name + "/index.md)\n")
			}
		}
	}
	return b.String()
}

func RenderDirIndex(heading string, subdirs []IndexSubdir, docs []IndexEntry) string {
	var b strings.Builder
	b.WriteString("# " + heading + "\n")
	if len(subdirs) > 0 {
		b.WriteString("\n## 폴더\n")
		for _, sub := range subdirs {
			if sub.Summary != "" {
				b.WriteString("- [" + sub.Name + "](./" + sub.Name + "/index.md) " + sub.Summary + "\n")
			} else {
				b.WriteString("- [" + sub.Name + "](./" + sub.Name + "/index.md)\n")
			}
		}
	}
	active := []IndexEntry{}
	deprecated := []IndexEntry{}
	for _, doc := range docs {
		if strings.EqualFold(doc.Status, "deprecated") {
			deprecated = append(deprecated, doc)
		} else {
			active = append(active, doc)
		}
	}
	if len(active) > 0 {
		b.WriteString("\n## 문서\n")
		for _, doc := range active {
			b.WriteString(indexDocLine(doc))
		}
	}
	if len(deprecated) > 0 {
		b.WriteString("\n## 폐기\n")
		for _, doc := range deprecated {
			b.WriteString(indexDocLine(doc))
		}
	}
	return b.String()
}

func indexDocLine(doc IndexEntry) string {
	base := path.Base(doc.Path)
	line := "- [" + doc.Title + "](./" + base + ")"
	if doc.Description != "" {
		line += " — " + shorten(doc.Description, 140)
	}
	return line + "\n"
}

func spaceRoot(root, space string) string {
	if space == "" {
		return root + "/shared"
	}
	return root + "/workspaces/" + space
}

func BuildIndexes(root string, workspaces []string, entries []IndexEntry) map[string]string {
	sortedWS := append([]string{}, workspaces...)
	sort.Strings(sortedWS)

	dirDocs := map[string][]IndexEntry{}
	dirSubtreeDocs := map[string][]IndexEntry{}
	dirSubs := map[string]map[string]bool{}
	dirHeading := map[string]string{
		root + "/shared": "Shared",
	}
	for _, ws := range sortedWS {
		dirHeading[spaceRoot(root, ws)] = ws
	}
	ensureDir := func(dir string) {
		if _, ok := dirHeading[dir]; !ok {
			dirHeading[dir] = path.Base(dir)
		}
	}
	for _, doc := range entries {
		dir := path.Dir(doc.Path)
		dirDocs[dir] = append(dirDocs[dir], doc)
		ensureDir(dir)
		spRoot := spaceRoot(root, doc.Space)
		for cur := dir; ; cur = path.Dir(cur) {
			dirSubtreeDocs[cur] = append(dirSubtreeDocs[cur], doc)
			if cur == spRoot || !strings.HasPrefix(cur, spRoot+"/") {
				break
			}
			parent := path.Dir(cur)
			ensureDir(parent)
			if dirSubs[parent] == nil {
				dirSubs[parent] = map[string]bool{}
			}
			dirSubs[parent][path.Base(cur)] = true
		}
	}
	wsSubdirs := make([]IndexSubdir, 0, len(sortedWS))
	for _, ws := range sortedWS {
		wsSubdirs = append(wsSubdirs, IndexSubdir{
			Name:    ws,
			Summary: FormatSubdirSummary(dirSubtreeDocs[spaceRoot(root, ws)]),
		})
	}
	files := map[string]string{
		root + "/index.md": RenderRootIndex(FormatSubdirSummary(dirSubtreeDocs[root+"/shared"]), wsSubdirs),
	}
	dirs := make([]string, 0, len(dirHeading))
	for dir := range dirHeading {
		dirs = append(dirs, dir)
	}
	sort.Strings(dirs)
	for _, dir := range dirs {
		subNames := make([]string, 0, len(dirSubs[dir]))
		for sub := range dirSubs[dir] {
			subNames = append(subNames, sub)
		}
		sort.Strings(subNames)
		subs := make([]IndexSubdir, 0, len(subNames))
		for _, sub := range subNames {
			subs = append(subs, IndexSubdir{
				Name:    sub,
				Summary: FormatSubdirSummary(dirSubtreeDocs[dir+"/"+sub]),
			})
		}
		docs := dirDocs[dir]
		sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
		files[dir+"/index.md"] = RenderDirIndex(dirHeading[dir], subs, docs)
	}
	return files
}
