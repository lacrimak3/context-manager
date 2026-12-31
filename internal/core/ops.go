package core

import (
	"fmt"
	"os"
	"path"
	"strings"
	"time"

	"ctm/internal/okf"
	"ctm/internal/store"
)

type EnrichedHit struct {
	Hit
	Trust      string `json:"trust,omitempty"`
	VerifiedBy string `json:"verified_by,omitempty"`
	Demoted    bool   `json:"demoted,omitempty"`
	Stale      bool   `json:"stale,omitempty"`
}

type EnrichedSearchResult struct {
	Items           []EnrichedHit          `json:"items"`
	Total           int                    `json:"total"`
	Parsed          ParsedSearch           `json:"parsed"`
	ExpandHops      int                    `json:"expand_hops,omitempty"`
	EpistemicAlerts []store.EpistemicAlert `json:"epistemic_alerts,omitempty"`
}

func (h Home) Search(opts SearchOptions) (EnrichedSearchResult, error) {
	now := time.Now().UTC()
	_, parsed, err := store.ResolveSearchOptions(opts)
	if err != nil {
		return EnrichedSearchResult{}, err
	}
	trustFilter := strings.TrimSpace(parsed.Trust)
	if trustFilter != "" && !strings.EqualFold(trustFilter, "all") {
		opts.ExtraFilter = func(sd store.Doc) bool {
			return okf.MatchesTrustFilter(okf.ParseFields(sd.Meta, now), trustFilter)
		}
	}
	opts.ScoreMultiplier = func(sd store.Doc) float64 {
		return okf.TrustBoost(okf.ParseFields(sd.Meta, now))
	}
	res, docs, err := h.Store().Search(opts)
	if err != nil {
		return EnrichedSearchResult{}, err
	}
	items := make([]EnrichedHit, 0, len(res.Items))
	for i, hit := range res.Items {
		f := okf.ParseFields(docs[i].Meta, now)
		items = append(items, EnrichedHit{
			Hit:        hit,
			Trust:      f.Trust,
			VerifiedBy: f.LatestVerifiedBy(),
			Demoted:    f.Demoted,
			Stale:      f.Stale,
		})
	}
	return EnrichedSearchResult{
		Items:           items,
		Total:           res.Total,
		Parsed:          res.Parsed,
		ExpandHops:      res.ExpandHops,
		EpistemicAlerts: res.EpistemicAlerts,
	}, nil
}

func (h Home) Suggest(opts SuggestOptions) ([]SuggestItem, error) {
	return h.Store().Suggest(opts)
}

type DocList struct {
	Path    string        `json:"path"`
	Folders []FolderEntry `json:"folders"`
	Docs    []*Doc        `json:"docs"`
}

func (h Home) List(opts ListOptions) (*DocList, error) {
	now := time.Now().UTC()
	res, err := h.Store().List(opts)
	if err != nil {
		return nil, err
	}
	docs := make([]*Doc, 0, len(res.Docs))
	for _, sd := range res.Docs {
		docs = append(docs, wrapDoc(sd, now))
	}
	return &DocList{Path: res.Path, Folders: res.Folders, Docs: docs}, nil
}

func (h Home) ListWithTrust(opts ListOptions, trust string) (*DocList, error) {
	now := time.Now().UTC()
	trustFilter := strings.TrimSpace(trust)
	if trustFilter != "" && !strings.EqualFold(trustFilter, "all") {
		opts.HasExtraFilter = true
		opts.ExtraFilter = func(sd store.Doc) bool {
			return okf.MatchesTrustFilter(okf.ParseFields(sd.Meta, now), trustFilter)
		}
	}
	return h.List(opts)
}

func (h Home) History(space, rel string, limit int) ([]CommitEntry, error) {
	return h.Store().History(space, rel, limit)
}

func (h Home) CommitDiff(id string) (*CommitEntry, string, error) {
	return h.Store().CommitDiff(id)
}

func (h Home) DocCommitDiff(rel, id string) (*CommitEntry, string, error) {
	return h.Store().DocCommitDiff(rel, id)
}

func (h Home) DocRangeDiff(rel, fromID, toID string) (*CommitEntry, *CommitEntry, string, error) {
	return h.Store().DocRangeDiff(rel, fromID, toID)
}

func (h Home) RevertCommit(id string, force bool) (*CommitEntry, error) {
	return h.Store().RevertCommit(id, force, h.syncIndexesUnlocked)
}

func (h Home) Validate(scope Scope, checkDrift bool) ([]ValidationIssue, error) {
	return h.ValidateWithOptions(scope, checkDrift, false)
}

func stripCodeAndLinksForMentions(body string) string {
	lines := strings.Split(body, "\n")
	fenced := false
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		cleaned := mdLinkRewriteRe.ReplaceAllString(line, " ")
		var b strings.Builder
		inCode := false
		for i := 0; i < len(cleaned); i++ {
			if cleaned[i] == '`' {
				inCode = !inCode
				continue
			}
			if !inCode {
				b.WriteByte(cleaned[i])
			}
		}
		out = append(out, b.String())
	}
	return strings.Join(out, "\n")
}

func (h Home) ValidateWithOptions(scope Scope, checkDrift, checkMentions bool) ([]ValidationIssue, error) {
	issues := []ValidationIssue{}
	rootIndex := KnowledgeRoot + "/index.md"
	raw, err := os.ReadFile(h.path(rootIndex))
	if os.IsNotExist(err) {
		issues = append(issues, okf.ValidateRootIndex(rootIndex, nil, "", false)...)
	} else if err == nil {
		head, _ := splitFrontmatter(string(raw))
		meta, metaErr := parseMeta(head)
		errText := ""
		if metaErr != nil {
			errText = metaErr.Error()
		}
		issues = append(issues, okf.ValidateRootIndex(rootIndex, meta, errText, true)...)
	}

	all, err := h.Load(scope)
	if err != nil {
		return nil, err
	}
	byPath := make(map[string]*Doc, len(all))
	for _, doc := range all {
		byPath[doc.Path] = doc
	}
	for _, doc := range all {
		issues = append(issues, okf.ValidateDoc(doc.Path, doc.Fields, doc.MetaErr, checkDrift)...)
		if doc.MetaErr != "" {
			continue
		}
		if doc.SupersededBy != "" {
			target, ok := store.ResolveMarkdownTarget(path.Dir(doc.Path), doc.SupersededBy)
			if !ok {
				issues = append(issues, ValidationIssue{Path: doc.Path, Code: "broken_superseded_by", Severity: "error", Message: "superseded_by 경로가 올바르지 않습니다: " + doc.SupersededBy})
			} else if _, err := os.Stat(h.path(target)); os.IsNotExist(err) {
				issues = append(issues, ValidationIssue{Path: doc.Path, Code: "broken_superseded_by", Severity: "error", Message: "superseded_by 대상 문서가 없습니다: " + doc.SupersededBy})
			}
		}
		for _, link := range doc.Links {
			if _, err := os.Stat(h.path(link)); os.IsNotExist(err) {
				issues = append(issues, ValidationIssue{Path: doc.Path, Code: "broken_link", Severity: "warning", Message: "깨진 문서 링크: " + link})
			}
		}
	}

	issues = append(issues, h.Plugins.Validate(all)...)

	if checkDrift {
		homeDocs := all
		if !scope.All {
			if loaded, lerr := h.Load(Scope{All: true}); lerr == nil {
				homeDocs = loaded
			}
		}
		inbound := map[string]int{}
		for _, d := range homeDocs {
			if d.IsIndex {
				continue
			}
			for _, e := range store.ExtractDocEdges(d.Doc) {
				inbound[e.To]++
			}
			for _, src := range d.Sources {
				if src.Resource != "" {
					if resolved, ok := store.ResolveMarkdownTarget(path.Dir(d.Path), src.Resource); ok {
						inbound[resolved]++
					}
				}
			}
		}
		homeByPath := make(map[string]*Doc, len(homeDocs))
		for _, d := range homeDocs {
			homeByPath[d.Path] = d
		}
		for _, doc := range all {
			if doc.IsIndex || doc.MetaErr != "" {
				continue
			}
			st := strings.ToLower(strings.TrimSpace(doc.Status))
			if st == "deprecated" || st == "done" {
				continue
			}
			if path.Base(doc.Path) != "start.md" && inbound[doc.Path] == 0 {
				issues = append(issues, ValidationIssue{
					Path:     doc.Path,
					Code:     "orphan_doc",
					Severity: "warning",
					Message:  "다른 문서에서 링크되지 않은 고아 문서입니다",
				})
			}
			var docFreshTime time.Time
			hasDocFresh := false
			if doc.Generated != nil {
				if t, ok := okf.ParseTimestamp(doc.Generated.At); ok {
					docFreshTime = t
					hasDocFresh = true
				}
			}
			for _, v := range doc.Verified {
				if t, ok := okf.ParseTimestamp(v.At); ok && (!hasDocFresh || t.After(docFreshTime)) {
					docFreshTime = t
					hasDocFresh = true
				}
			}
			if hasDocFresh {
				refPaths := map[string]bool{}
				for _, src := range doc.Sources {
					if src.Resource != "" {
						if resolved, ok := store.ResolveMarkdownTarget(path.Dir(doc.Path), src.Resource); ok {
							refPaths[resolved] = true
						}
					}
				}
				for refPath := range refPaths {
					if refPath == doc.Path {
						continue
					}
					refDoc, ok := homeByPath[refPath]
					if !ok || refDoc.Generated == nil {
						continue
					}
					if refGenTime, hasRef := okf.ParseTimestamp(refDoc.Generated.At); hasRef && refGenTime.After(docFreshTime) {
						issues = append(issues, ValidationIssue{
							Path:     doc.Path,
							Code:     "stale_synthesis",
							Severity: "warning",
							Message:  "출처 문서(" + refPath + ")가 이 문서보다 최근에 수정되었습니다",
						})
					}
				}
			}
		}

		desired, err := h.buildIndexes()
		if err != nil {
			return nil, err
		}
		for rel, want := range desired {
			if cur, err := os.ReadFile(h.path(rel)); err != nil || string(cur) != want {
				issues = append(issues, ValidationIssue{Path: rel, Code: "index_drift", Severity: "warning", Message: "index.md가 현재 문서 목록과 다릅니다 (ctm sync로 동기화)"})
			}
		}
	}

	if checkMentions {
		activeTargets := []*Doc{}
		for _, doc := range all {
			if doc.IsIndex || doc.MetaErr != "" {
				continue
			}
			st := strings.ToLower(strings.TrimSpace(doc.Status))
			if st == "deprecated" || st == "done" {
				continue
			}
			if len([]rune(strings.TrimSpace(doc.Title))) >= 4 {
				activeTargets = append(activeTargets, doc)
			}
		}
		for _, doc := range all {
			if doc.IsIndex || doc.MetaErr != "" {
				continue
			}
			st := strings.ToLower(strings.TrimSpace(doc.Status))
			if st == "deprecated" || st == "done" {
				continue
			}
			linked := map[string]bool{doc.Path: true}
			for _, l := range doc.Links {
				linked[l] = true
			}
			plain := strings.ToLower(stripCodeAndLinksForMentions(doc.Body))
			for _, target := range activeTargets {
				if linked[target.Path] {
					continue
				}
				needle := strings.ToLower(strings.TrimSpace(target.Title))
				if needle != "" && strings.Contains(plain, needle) {
					issues = append(issues, ValidationIssue{
						Path:     doc.Path,
						Code:     "unlinked_mention",
						Severity: "warning",
						Message:  "본문에 링크 없이 언급된 문서가 있습니다: " + target.Title + " (" + target.Path + ")",
					})
				}
			}
		}
	}

	sortIssues(issues)
	return issues, nil
}

type AttentionItem struct {
	Path        string `json:"path"`
	Space       string `json:"space"`
	Type        string `json:"type"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Trust       string `json:"trust"`
	Status      string `json:"status,omitempty"`
	Demoted     bool   `json:"demoted,omitempty"`
	Stale       bool   `json:"stale,omitempty"`
	StaleAfter  string `json:"stale_after,omitempty"`
	GeneratedBy string `json:"generated_by,omitempty"`
	GeneratedAt string `json:"generated_at,omitempty"`
}

type AttentionReport struct {
	Items   []AttentionItem `json:"items"`
	Skills  []SkillUpdate   `json:"skills"`
	History []CommitEntry   `json:"history,omitempty"`
}

func (r *AttentionReport) Count() int { return len(r.Items) + len(r.Skills) }

func (h Home) Attention(scope Scope) (*AttentionReport, error) {
	all, err := h.Load(scope)
	if err != nil {
		return nil, err
	}
	items := []AttentionItem{}
	for _, doc := range all {
		if !doc.NeedsAttention() {
			continue
		}
		item := AttentionItem{
			Path:        doc.Path,
			Space:       SpaceName(doc.Space),
			Type:        doc.Type,
			Title:       doc.Title,
			Description: doc.Description,
			Trust:       doc.Trust,
			Status:      doc.Status,
			Demoted:     doc.Demoted,
			Stale:       doc.Stale,
			StaleAfter:  doc.StaleAfter,
		}
		if doc.Generated != nil {
			item.GeneratedBy = doc.Generated.By
			item.GeneratedAt = doc.Generated.At
		}
		items = append(items, item)
	}
	skills, err := h.SkillUpdates()
	if err != nil {
		return nil, err
	}
	return &AttentionReport{Items: items, Skills: skills}, nil
}

func FormatStart(s *Summary, guide string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "워크스페이스: %s (--scope %s)\n", s.Workspace, s.Workspace)
	if trimmed := strings.TrimSpace(guide); trimmed != "" {
		b.WriteString("\n" + trimmed + "\n")
	}
	if s.Entry != nil {
		if body := strings.TrimSpace(s.Entry.Body); body != "" {
			b.WriteString("\n" + body + "\n")
		}
	}
	return b.String()
}
