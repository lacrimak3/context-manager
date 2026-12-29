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
	Items  []EnrichedHit `json:"items"`
	Total  int           `json:"total"`
	Parsed ParsedSearch  `json:"parsed"`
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
	return EnrichedSearchResult{Items: items, Total: res.Total, Parsed: res.Parsed}, nil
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
