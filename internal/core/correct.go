package core

import (
	"os"
	"path"
	"strings"
	"time"

	"ctm/internal/okf"
	"ctm/internal/store"
	"go.yaml.in/yaml/v3"
)

type CorrectRequest struct {
	Stale       string `json:"stale"`
	Replacement string `json:"replacement"`
	Target      string `json:"target,omitempty"`
	Space       string `json:"space,omitempty"`
	Scope       Scope  `json:"scope"`
	Apply       bool   `json:"apply,omitempty"`
	By          string `json:"by,omitempty"`
}

type CorrectFileDiff struct {
	Path           string `json:"path"`
	Title          string `json:"title"`
	Classification string `json:"classification"`
	Matches        int    `json:"matches"`
	Diff           string `json:"diff"`
}

type CorrectPlan struct {
	Target        string            `json:"target,omitempty"`
	Stale         string            `json:"stale"`
	Replacement   string            `json:"replacement"`
	Applied       bool              `json:"applied"`
	Authoritative []CorrectFileDiff `json:"authoritative"`
	Restatements  []CorrectFileDiff `json:"restatements"`
	Historical    []string          `json:"historical"`
	Warnings      []string          `json:"warnings,omitempty"`
}

func docAbsoluteLink(relPath string) string {
	trimmed := strings.TrimPrefix(relPath, KnowledgeRoot+"/")
	return "/" + strings.TrimPrefix(trimmed, "/")
}

func replaceOutsideCodeAndLinks(body, stale, replacement string) (string, int) {
	if stale == "" {
		return body, 0
	}
	lines := strings.Split(body, "\n")
	fenced := false
	total := 0
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		replaced, count := replaceLineOutsideInlineCode(line, stale, replacement)
		if count > 0 {
			lines[i] = replaced
			total += count
		}
	}
	return strings.Join(lines, "\n"), total
}

func replaceLineOutsideInlineCode(line, stale, replacement string) (string, int) {
	var out strings.Builder
	count := 0
	n := len(line)
	i := 0
	segStart := 0
	flush := func(end int) {
		if end <= segStart {
			return
		}
		seg := line[segStart:end]
		c := strings.Count(seg, stale)
		if c > 0 {
			out.WriteString(strings.ReplaceAll(seg, stale, replacement))
			count += c
		} else {
			out.WriteString(seg)
		}
	}
	for i < n {
		if line[i] == '`' {
			flush(i)
			tickEnd := i
			for tickEnd < n && line[tickEnd] == '`' {
				tickEnd++
			}
			ticks := line[i:tickEnd]
			closeIdx := strings.Index(line[tickEnd:], ticks)
			if closeIdx >= 0 {
				end := tickEnd + closeIdx + len(ticks)
				out.WriteString(line[i:end])
				i = end
				segStart = i
				continue
			}
			out.WriteString(line[i:])
			return out.String(), count
		}
		if line[i] == ']' && i+1 < n && line[i+1] == '(' {
			closeParen := strings.IndexByte(line[i+2:], ')')
			if closeParen >= 0 {
				flush(i + 1)
				end := i + 2 + closeParen + 1
				out.WriteString(line[i+1 : end])
				i = end
				segStart = i
				continue
			}
		}
		i++
	}
	flush(n)
	return out.String(), count
}

func (h Home) Correct(req CorrectRequest) (*CorrectPlan, error) {
	stale := strings.TrimSpace(req.Stale)
	if stale == "" {
		return nil, errf("--stale 값을 입력하세요")
	}
	replacement := strings.TrimSpace(req.Replacement)
	if replacement == "" {
		return nil, errf("--replacement 값을 입력하세요")
	}
	by := strings.TrimSpace(req.By)
	if req.Apply {
		if by == "" {
			return nil, errf("--apply 시 작성자(by)를 지정하세요 (예: agent:<이름>, process:<이름>)")
		}
		if !okf.ValidActor(by) {
			return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
		}
	} else if by != "" && !okf.ValidActor(by) {
		return nil, errf("작성자(by) 형식을 확인하세요: %s", by)
	}

	targetPath := ""
	if strings.TrimSpace(req.Target) != "" {
		resolved, err := h.Store().ResolvePath(req.Target, req.Space)
		if err != nil {
			return nil, err
		}
		if !documentPath(resolved) {
			return nil, errf("정정 대상 문서가 아닙니다: %s", resolved)
		}
		targetPath = resolved
	}

	scope := req.Scope
	if !scope.All && len(scope.Spaces) == 0 {
		scope = Scope{All: true}
	}

	var unlock func()
	if req.Apply {
		var err error
		unlock, err = h.Lock()
		if err != nil {
			return nil, err
		}
		defer unlock()
	}

	allDocs, err := h.Load(scope)
	if err != nil {
		return nil, err
	}

	plan := &CorrectPlan{
		Target:        targetPath,
		Stale:         stale,
		Replacement:   replacement,
		Applied:       false,
		Authoritative: []CorrectFileDiff{},
		Restatements:  []CorrectFileDiff{},
		Historical:    []string{},
		Warnings:      []string{},
	}

	now := time.Now().UTC()
	type pendingWrite struct {
		rel     string
		content string
	}
	writes := []pendingWrite{}

	restatementText := replacement
	if targetPath != "" {
		restatementText = "[" + replacement + "](" + docAbsoluteLink(targetPath) + ")"
	}

	for _, doc := range allDocs {
		if doc.IsIndex || !documentPath(doc.Path) || doc.MetaErr != "" {
			continue
		}
		isTarget := targetPath != "" && doc.Path == targetPath
		status := strings.ToLower(strings.TrimSpace(doc.Status))
		isHistorical := !isTarget && (status == "done" || status == "deprecated" || status == "archived")

		subText := replacement
		classification := "AUTHORITATIVE"
		if !isTarget {
			if isHistorical {
				classification = "HISTORICAL"
			} else {
				classification = "RESTATEMENT"
				subText = restatementText
			}
		}

		newBody, count := replaceOutsideCodeAndLinks(doc.Body, stale, subText)
		if count == 0 {
			continue
		}
		if isHistorical {
			plan.Historical = append(plan.Historical, doc.Path)
			continue
		}

		head, _ := splitFrontmatter(doc.Source)
		rebuilt := "---\n" + head + "---\n\n" + strings.TrimSpace(newBody) + "\n"
		updated, err := store.UpdateFrontmatter(rebuilt, func(mapping *yaml.Node) error {
			store.SetMappingNode(mapping, "generated", okf.ActorTimeNode(ActorTime{By: by, At: now.Format(time.RFC3339)}))
			return nil
		})
		if err != nil {
			plan.Warnings = append(plan.Warnings, doc.Path+": "+err.Error())
			continue
		}
		diff := store.UnifiedDiff(doc.Path, doc.Source, updated, true, true)
		entry := CorrectFileDiff{
			Path:           doc.Path,
			Title:          doc.Title,
			Classification: classification,
			Matches:        count,
			Diff:           diff,
		}
		if isTarget {
			plan.Authoritative = append(plan.Authoritative, entry)
		} else {
			plan.Restatements = append(plan.Restatements, entry)
		}
		writes = append(writes, pendingWrite{rel: doc.Path, content: updated})
	}

	if req.Apply && len(writes) > 0 {
		changedPaths := make([]string, 0, len(writes))
		for _, w := range writes {
			if err := writeFile(h.path(w.rel), w.content); err != nil {
				return nil, err
			}
			changedPaths = append(changedPaths, w.rel)
		}
		synced, err := h.syncIndexesUnlocked()
		if err != nil {
			return nil, err
		}
		changedPaths = append(changedPaths, synced...)
		msg := "사실 정정: " + stale
		if targetPath != "" {
			msg = "사실 정정: " + path.Base(targetPath)
		}
		if err := h.commit(msg, changedPaths...); err != nil {
			return nil, err
		}
		plan.Applied = true
	}

	return plan, nil
}

func (h Home) fileExists(rel string) bool {
	_, err := os.Stat(h.path(rel))
	return err == nil
}
