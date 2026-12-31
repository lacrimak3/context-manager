package core

import (
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"ctm/internal/okf"
	"ctm/internal/store"
	"go.yaml.in/yaml/v3"
)

type DedupFileDiff struct {
	Path string `json:"path"`
	Diff string `json:"diff"`
}

type DedupPlan struct {
	Keep         string          `json:"keep"`
	Remove       string          `json:"remove"`
	Applied      bool            `json:"applied"`
	TargetDiff   string          `json:"target_diff"`
	LinkRewrites []DedupFileDiff `json:"link_rewrites"`
	Warnings     []string        `json:"warnings,omitempty"`
}

var mdLinkRewriteRe = regexp.MustCompile(`(!?\[[^\]]*\]\()([^)\s]+)((?:\s+"[^"]*")?\))`)

func rewriteBodyLinks(docPath, body, fromTarget, toTarget string) (string, bool) {
	dir := path.Dir(docPath)
	newLink := docAbsoluteLink(toTarget)
	lines := strings.Split(body, "\n")
	fenced := false
	changed := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		updated := mdLinkRewriteRe.ReplaceAllStringFunc(line, func(match string) string {
			parts := mdLinkRewriteRe.FindStringSubmatch(match)
			if len(parts) != 4 || strings.HasPrefix(parts[1], "![") {
				return match
			}
			raw := parts[2]
			suffix := ""
			if idx := strings.IndexAny(raw, "#?"); idx >= 0 {
				suffix = raw[idx:]
			}
			resolved, ok := store.ResolveMarkdownTarget(dir, raw)
			if !ok || resolved != fromTarget {
				return match
			}
			changed = true
			return parts[1] + newLink + suffix + parts[3]
		})
		lines[i] = updated
	}
	return strings.Join(lines, "\n"), changed
}

func mergeUniqueStrings(a, b []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, list := range [][]string{a, b} {
		for _, item := range list {
			t := strings.TrimSpace(item)
			if t == "" || seen[strings.ToLower(t)] {
				continue
			}
			seen[strings.ToLower(t)] = true
			out = append(out, t)
		}
	}
	return out
}

func mergeUniqueSources(a, b []SourceRef) []SourceRef {
	seen := map[string]bool{}
	out := []SourceRef{}
	for _, list := range [][]SourceRef{a, b} {
		for _, s := range list {
			key := strings.ToLower(strings.TrimSpace(s.Resource + "|" + s.Title + "|" + s.ID))
			if key == "||" || seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, s)
		}
	}
	return out
}

func (h Home) Dedup(keepTarget, removeTarget, space string, apply bool, by string) (*DedupPlan, error) {
	by = strings.TrimSpace(by)
	if apply {
		if by == "" {
			return nil, errf("--apply 시 작성자(by)를 지정하세요 (예: agent:<이름>, process:<이름>)")
		}
		if !okf.ValidActor(by) {
			return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
		}
	} else if by != "" && !okf.ValidActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}
	keepPath, err := h.Store().ResolvePath(keepTarget, space)
	if err != nil {
		return nil, err
	}
	removePath, err := h.Store().ResolvePath(removeTarget, space)
	if err != nil {
		return nil, err
	}
	if keepPath == removePath {
		return nil, errf("유지할 문서와 병합할 문서가 같습니다: %s", keepPath)
	}
	if !documentPath(keepPath) || !documentPath(removePath) {
		return nil, errf("병합할 수 없는 문서 경로입니다")
	}

	var unlock func()
	if apply {
		unlock, err = h.Lock()
		if err != nil {
			return nil, err
		}
		defer unlock()
	}

	keepRaw, err := os.ReadFile(h.path(keepPath))
	if err != nil {
		return nil, err
	}
	removeRaw, err := os.ReadFile(h.path(removePath))
	if err != nil {
		return nil, err
	}
	keepDoc := h.parseDoc(keepPath, string(keepRaw))
	removeDoc := h.parseDoc(removePath, string(removeRaw))
	if keepDoc.MetaErr != "" || removeDoc.MetaErr != "" {
		return nil, errf("손상된 프론트매터가 있어 병합할 수 없습니다")
	}

	mergedTags := mergeUniqueStrings(keepDoc.Tags, removeDoc.Tags)
	mergedSources := mergeUniqueSources(keepDoc.Sources, removeDoc.Sources)
	mergedBody := strings.TrimSpace(keepDoc.Body)
	remBody := strings.TrimSpace(removeDoc.Body)
	if remBody != "" && !strings.Contains(mergedBody, remBody) {
		if mergedBody != "" {
			mergedBody += "\n\n## 병합된 내용 (" + removeDoc.Title + ")\n\n" + remBody
		} else {
			mergedBody = remBody
		}
	}

	now := time.Now().UTC()
	updatedKeep, err := store.UpdateFrontmatter(keepDoc.Source, func(mapping *yaml.Node) error {
		wf := okf.WriteFields{
			HasTags:        len(mergedTags) > 0,
			Tags:           mergedTags,
			HasSources:     len(mergedSources) > 0,
			Sources:        mergedSources,
			By:             by,
			TouchGenerated: true,
			Existed:        true,
			Now:            now,
		}
		okf.ApplyWriteFields(mapping, wf)
		return nil
	})
	if err != nil {
		return nil, err
	}
	head, _ := splitFrontmatter(updatedKeep)
	updatedKeep = "---\n" + head + "---\n\n" + mergedBody + "\n"

	plan := &DedupPlan{
		Keep:         keepPath,
		Remove:       removePath,
		Applied:      false,
		TargetDiff:   store.UnifiedDiff(keepPath, keepDoc.Source, updatedKeep, true, true),
		LinkRewrites: []DedupFileDiff{},
		Warnings:     []string{},
	}

	allDocs, err := h.Load(Scope{All: true})
	if err != nil {
		return nil, err
	}
	type pendingRewrite struct {
		rel     string
		content string
	}
	rewrites := []pendingRewrite{}
	for _, d := range allDocs {
		if d.IsIndex || d.Path == keepPath || d.Path == removePath || d.MetaErr != "" {
			continue
		}
		newBody, bodyChanged := rewriteBodyLinks(d.Path, d.Body, removePath, keepPath)
		supChanged := false
		if d.SupersededBy != "" {
			if resolved, ok := store.ResolveMarkdownTarget(path.Dir(d.Path), d.SupersededBy); ok && resolved == removePath {
				supChanged = true
			}
		}
		if !bodyChanged && !supChanged {
			continue
		}
		nextSource := d.Source
		if bodyChanged {
			hText, _ := splitFrontmatter(d.Source)
			nextSource = "---\n" + hText + "---\n\n" + strings.TrimSpace(newBody) + "\n"
		}
		if supChanged {
			var uerr error
			nextSource, uerr = store.UpdateFrontmatter(nextSource, func(mapping *yaml.Node) error {
				okf.ApplyDeprecate(mapping, docAbsoluteLink(keepPath))
				return nil
			})
			if uerr != nil {
				plan.Warnings = append(plan.Warnings, d.Path+": "+uerr.Error())
				continue
			}
		}
		plan.LinkRewrites = append(plan.LinkRewrites, DedupFileDiff{
			Path: d.Path,
			Diff: store.UnifiedDiff(d.Path, d.Source, nextSource, true, true),
		})
		rewrites = append(rewrites, pendingRewrite{rel: d.Path, content: nextSource})
	}

	if apply {
		changedPaths := []string{keepPath, removePath}
		if err := writeFile(h.path(keepPath), updatedKeep); err != nil {
			return nil, err
		}
		for _, rw := range rewrites {
			if err := writeFile(h.path(rw.rel), rw.content); err != nil {
				return nil, err
			}
			changedPaths = append(changedPaths, rw.rel)
		}
		if err := os.Remove(h.path(removePath)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		synced, err := h.syncIndexesUnlocked()
		if err != nil {
			return nil, err
		}
		changedPaths = append(changedPaths, synced...)
		if err := h.commit("중복 문서 병합: "+path.Base(removePath)+" -> "+path.Base(keepPath), changedPaths...); err != nil {
			return nil, err
		}
		plan.Applied = true
	}

	return plan, nil
}
