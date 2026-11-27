package core

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

type SearchOptions struct {
	Query             string
	Scope             Scope
	Types             []string
	Trust             string
	Tags              []string
	Status            string
	IncludeDeprecated bool
	IncludeSpecs      bool
	IncludeTasks      bool
	Limit             int
	AllTerms          bool
}

type Hit struct {
	Path        string   `json:"path"`
	Layer       string   `json:"layer"`
	Space       string   `json:"space"`
	Type        string   `json:"type,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	VerifiedBy  string   `json:"verified_by,omitempty"`
	Status      string   `json:"status,omitempty"`
	Demoted     bool     `json:"demoted,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Line        int      `json:"line"`
	Snippet     string   `json:"snippet"`
	Score       float64  `json:"score"`
}

func fold(text string) string { return strings.ToLower(norm.NFKC.String(text)) }

func tokenize(text string) []string {
	folded := fold(text)
	tokens := []string{}
	var buf strings.Builder
	flush := func() {
		if buf.Len() > 0 {
			tokens = append(tokens, buf.String())
			buf.Reset()
		}
	}
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			buf.WriteRune(r)
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func tokenFreq(docTokens []string, queryTerm string) float64 {
	qRunes := len([]rune(queryTerm))
	freq := 0.0
	for _, tok := range docTokens {
		if tok == queryTerm {
			freq += 1.0
		} else if qRunes >= 2 && strings.Contains(tok, queryTerm) {
			freq += 0.8
		}
	}
	return freq
}

func matchesTrustFilter(doc *Doc, filter string) bool {
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "", "all":
		return true
	case "verified":
		return doc.Trust == TrustHumanReviewed || doc.Trust == TrustMachineConfirmed
	case TrustHumanReviewed, TrustMachineConfirmed, TrustUnverified:
		return doc.Trust == strings.ToLower(strings.TrimSpace(filter))
	case "demoted":
		return doc.Demoted
	case "stale":
		return doc.Stale
	default:
		return strings.EqualFold(doc.Trust, strings.TrimSpace(filter))
	}
}

func hasAnyTag(docTags, filter []string) bool {
	if len(filter) == 0 {
		return true
	}
	for _, want := range filter {
		w := fold(want)
		for _, tag := range docTags {
			if fold(tag) == w {
				return true
			}
		}
	}
	return false
}

func matchesTypeFilter(docType string, filter []string) bool {
	if len(filter) == 0 {
		return true
	}
	dt := fold(docType)
	for _, want := range filter {
		if fold(want) == dt {
			return true
		}
	}
	return false
}

func (h Home) Search(opts SearchOptions) ([]Hit, error) {
	terms := tokenize(opts.Query)
	if len(terms) == 0 {
		return nil, errf("검색어를 입력하세요")
	}
	limit := opts.Limit
	if limit == 0 {
		limit = 20
	}
	if limit < 1 || limit > 200 {
		return nil, errf("결과 수는 1부터 200까지 지정하세요")
	}
	view, err := h.Load(opts.Scope)
	if err != nil {
		return nil, err
	}
	candidates := []*Doc{}
	for _, doc := range view.Docs {
		switch doc.Layer {
		case LayerTasks:
			if !opts.IncludeTasks {
				continue
			}
			if opts.Status != "" && !strings.EqualFold(doc.Status, opts.Status) {
				continue
			}
			if !matchesTypeFilter(doc.Type, opts.Types) {
				continue
			}
			if !matchesTrustFilter(doc, opts.Trust) {
				continue
			}
			if !hasAnyTag(doc.Tags, opts.Tags) {
				continue
			}
		case LayerSpecs:
			if !opts.IncludeSpecs {
				continue
			}
			if !opts.IncludeDeprecated && strings.EqualFold(doc.Status, "deprecated") && !strings.EqualFold(opts.Status, "deprecated") {
				continue
			}
			if opts.Status != "" && !strings.EqualFold(doc.Status, opts.Status) {
				continue
			}
			if !matchesTypeFilter(doc.Type, opts.Types) {
				continue
			}
			if !matchesTrustFilter(doc, opts.Trust) {
				continue
			}
			if !hasAnyTag(doc.Tags, opts.Tags) {
				continue
			}
		default:
			if !opts.IncludeDeprecated && strings.EqualFold(doc.Status, "deprecated") && !strings.EqualFold(opts.Status, "deprecated") {
				continue
			}
			if opts.Status != "" && !strings.EqualFold(doc.Status, opts.Status) {
				continue
			}
			if !matchesTypeFilter(doc.Type, opts.Types) {
				continue
			}
			if !matchesTrustFilter(doc, opts.Trust) {
				continue
			}
			if !hasAnyTag(doc.Tags, opts.Tags) {
				continue
			}
		}
		candidates = append(candidates, doc)
	}
	n := len(candidates)
	if n == 0 {
		return []Hit{}, nil
	}

	type indexed struct {
		doc        *Doc
		titleToks  []string
		descToks   []string
		metaToks   []string
		pathToks   []string
		bodyToks   []string
		weightedDL float64
	}
	docs := make([]indexed, n)
	totalDL := 0.0
	for i, doc := range candidates {
		tToks := tokenize(doc.Title)
		dToks := tokenize(doc.Description)
		mToks := tokenize(doc.Type + " " + strings.Join(doc.Tags, " "))
		pToks := tokenize(doc.Path)
		bToks := tokenize(doc.Body)
		dl := float64(len(tToks)+len(dToks)+len(mToks)+len(pToks)+len(bToks)) + 1.0
		docs[i] = indexed{doc, tToks, dToks, mToks, pToks, bToks, dl}
		totalDL += dl
	}
	avgDL := totalDL / float64(n)

	df := make([]int, len(terms))
	for tIdx, term := range terms {
		for i := range docs {
			if tokenFreq(docs[i].titleToks, term) > 0 ||
				tokenFreq(docs[i].descToks, term) > 0 ||
				tokenFreq(docs[i].metaToks, term) > 0 ||
				tokenFreq(docs[i].pathToks, term) > 0 ||
				tokenFreq(docs[i].bodyToks, term) > 0 {
				df[tIdx]++
			}
		}
	}

	const (
		k1 = 1.2
		b  = 0.75
	)
	trustBoost := map[string]float64{
		TrustHumanReviewed:    1.15,
		TrustMachineConfirmed: 1.05,
		TrustUnverified:       1.0,
	}

	hits := []Hit{}
	for i := range docs {
		item := docs[i]
		score := 0.0
		matched := 0
		for tIdx, term := range terms {
			tf := 3.0*tokenFreq(item.titleToks, term) +
				2.5*tokenFreq(item.descToks, term) +
				2.0*tokenFreq(item.metaToks, term) +
				1.5*tokenFreq(item.pathToks, term) +
				1.0*tokenFreq(item.bodyToks, term)
			if tf == 0 {
				continue
			}
			matched++
			idf := math.Log(1.0 + (float64(n)-float64(df[tIdx])+0.5)/(float64(df[tIdx])+0.5))
			denom := tf + k1*(1.0-b+b*(item.weightedDL/avgDL))
			score += idf * (tf * (k1 + 1.0) / denom)
		}
		if matched == 0 || (opts.AllTerms && matched < len(terms)) {
			continue
		}
		if boost := trustBoost[item.doc.Trust]; boost > 0 {
			score *= boost
		}
		if item.doc.Stale || item.doc.Demoted {
			score *= 0.9
		}
		hit := Hit{
			Path:        item.doc.Path,
			Layer:       item.doc.Layer,
			Space:       item.doc.Space,
			Type:        item.doc.Type,
			Title:       item.doc.Title,
			Description: item.doc.Description,
			Trust:       item.doc.Trust,
			VerifiedBy:  item.doc.LatestVerifiedBy(),
			Status:      item.doc.Status,
			Demoted:     item.doc.Demoted,
			Stale:       item.doc.Stale,
			Tags:        item.doc.Tags,
			Score:       math.Round(score*1000) / 1000,
		}
		offset := lineCount(item.doc.Source) - lineCount(item.doc.Body)
		for lineIdx, line := range strings.Split(item.doc.Body, "\n") {
			folded := fold(line)
			for _, term := range terms {
				if hit.Line == 0 && strings.Contains(folded, term) {
					hit.Line = offset + lineIdx + 1
					hit.Snippet = shorten(line, 160)
					break
				}
			}
			if hit.Line > 0 {
				break
			}
		}
		hits = append(hits, hit)
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if hits[i].Layer != hits[j].Layer {
			return hits[i].Layer == LayerKnowledge
		}
		return hits[i].Path < hits[j].Path
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return hits, nil
}

type ListOptions struct {
	Scope  Scope
	Types  []string
	Trust  string
	Status string
	Tags   []string
}

func (h Home) ListKnowledge(opts ListOptions) ([]*Doc, error) {
	view, err := h.Load(opts.Scope)
	if err != nil {
		return nil, err
	}
	docs := []*Doc{}
	for _, doc := range view.Docs {
		if doc.Layer != LayerKnowledge {
			continue
		}
		if !matchesTypeFilter(doc.Type, opts.Types) {
			continue
		}
		if opts.Status != "" && !strings.EqualFold(doc.Status, opts.Status) {
			continue
		}
		if !matchesTrustFilter(doc, opts.Trust) {
			continue
		}
		if !hasAnyTag(doc.Tags, opts.Tags) {
			continue
		}
		docs = append(docs, doc)
	}
	return docs, nil
}
