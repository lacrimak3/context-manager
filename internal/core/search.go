package core

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

const DefaultSearchLimit = 20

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

type ParsedSearch struct {
	Text              string   `json:"text"`
	Scope             string   `json:"scope,omitempty"`
	Types             []string `json:"types,omitempty"`
	Trust             string   `json:"trust,omitempty"`
	Tags              []string `json:"tags,omitempty"`
	Status            string   `json:"status,omitempty"`
	IncludeDeprecated bool     `json:"include_deprecated,omitempty"`
	IncludeSpecs      bool     `json:"include_specs,omitempty"`
	IncludeTasks      bool     `json:"include_tasks,omitempty"`
	AllTerms          bool     `json:"all_terms,omitempty"`
}

type SearchResult struct {
	Items  []Hit        `json:"items"`
	Total  int          `json:"total"`
	Parsed ParsedSearch `json:"parsed"`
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

type queryToken struct {
	raw    string
	quoted bool
}

func splitQueryTokens(raw string) []queryToken {
	tokens := []queryToken{}
	runes := []rune(raw)
	n := len(runes)
	i := 0
	for i < n {
		for i < n && unicode.IsSpace(runes[i]) {
			i++
		}
		if i >= n {
			break
		}
		start := i
		if runes[i] == '"' {
			i++
			for i < n {
				if runes[i] == '\\' && i+1 < n && runes[i+1] == '"' {
					i += 2
					continue
				}
				if runes[i] == '"' {
					i++
					break
				}
				i++
			}
			tokens = append(tokens, queryToken{raw: string(runes[start:i]), quoted: true})
			continue
		}
		for i < n && !unicode.IsSpace(runes[i]) {
			i++
		}
		tokens = append(tokens, queryToken{raw: string(runes[start:i]), quoted: false})
	}
	return tokens
}

func hasLetterOrDigit(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return true
		}
	}
	return false
}

func appendUniqueFold(items []string, values ...string) []string {
	for _, raw := range values {
		v := strings.TrimSpace(raw)
		if v == "" {
			continue
		}
		vf := fold(v)
		dup := false
		for _, existing := range items {
			if fold(existing) == vf {
				dup = true
				break
			}
		}
		if !dup {
			items = append(items, v)
		}
	}
	return items
}

func splitCommaValues(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func formatScope(s Scope) string {
	if s.All || len(s.Spaces) == 0 {
		return ""
	}
	nonEmpty := []string{}
	hasShared := false
	for _, sp := range s.Spaces {
		if sp == "" {
			hasShared = true
		} else {
			nonEmpty = append(nonEmpty, sp)
		}
	}
	if len(nonEmpty) == 0 {
		return "shared"
	}
	if len(nonEmpty) == 1 {
		return nonEmpty[0]
	}
	if hasShared {
		nonEmpty = append(nonEmpty, "shared")
	}
	return strings.Join(nonEmpty, ",")
}

func resolveSearchOptions(opts SearchOptions) (Scope, ParsedSearch, error) {
	scope := opts.Scope
	if !scope.All && len(scope.Spaces) == 0 {
		scope = Scope{All: true}
	}
	types := []string{}
	for _, raw := range opts.Types {
		types = appendUniqueFold(types, splitCommaValues(raw)...)
	}
	tags := []string{}
	for _, raw := range opts.Tags {
		tags = appendUniqueFold(tags, splitCommaValues(raw)...)
	}
	trust := strings.TrimSpace(opts.Trust)
	status := strings.TrimSpace(opts.Status)
	includeDeprecated := opts.IncludeDeprecated
	includeSpecs := opts.IncludeSpecs
	includeTasks := opts.IncludeTasks
	allTerms := opts.AllTerms

	inlineScope := ""
	hasInlineScope := false
	freeParts := []string{}

	for _, tok := range splitQueryTokens(opts.Query) {
		if tok.quoted {
			freeParts = append(freeParts, tok.raw)
			continue
		}
		if strings.HasPrefix(tok.raw, "#") {
			tagVal := strings.TrimSpace(tok.raw[1:])
			if tagVal != "" && hasLetterOrDigit(tagVal) {
				tags = appendUniqueFold(tags, splitCommaValues(tagVal)...)
				continue
			}
			freeParts = append(freeParts, tok.raw)
			continue
		}
		key, val, hasColon := strings.Cut(tok.raw, ":")
		if !hasColon || val == "" {
			freeParts = append(freeParts, tok.raw)
			continue
		}
		switch strings.ToLower(key) {
		case "scope":
			inlineScope = val
			hasInlineScope = true
		case "type":
			vals := splitCommaValues(val)
			if len(vals) == 0 {
				freeParts = append(freeParts, tok.raw)
				continue
			}
			types = appendUniqueFold(types, vals...)
		case "trust":
			trust = strings.TrimSpace(val)
		case "status":
			status = strings.TrimSpace(val)
		case "tag":
			vals := splitCommaValues(val)
			if len(vals) == 0 {
				freeParts = append(freeParts, tok.raw)
				continue
			}
			tags = appendUniqueFold(tags, vals...)
		case "include":
			vals := splitCommaValues(val)
			if len(vals) == 0 {
				freeParts = append(freeParts, tok.raw)
				continue
			}
			specsHit, tasksHit, depHit, valid := false, false, false, true
			for _, item := range vals {
				switch strings.ToLower(item) {
				case "specs":
					specsHit = true
				case "tasks":
					tasksHit = true
				case "deprecated":
					depHit = true
				default:
					valid = false
				}
			}
			if !valid {
				freeParts = append(freeParts, tok.raw)
				continue
			}
			includeSpecs = includeSpecs || specsHit
			includeTasks = includeTasks || tasksHit
			includeDeprecated = includeDeprecated || depHit
		case "match":
			if strings.EqualFold(val, "all") {
				allTerms = true
			} else {
				freeParts = append(freeParts, tok.raw)
			}
		default:
			freeParts = append(freeParts, tok.raw)
		}
	}

	if hasInlineScope {
		parsedScope, err := ParseScope(inlineScope)
		if err != nil {
			return Scope{}, ParsedSearch{}, err
		}
		scope = parsedScope
	}

	for _, t := range types {
		switch strings.ToLower(t) {
		case "spec":
			includeSpecs = true
		case "task":
			includeTasks = true
		}
	}

	parsed := ParsedSearch{
		Text:              strings.Join(freeParts, " "),
		Scope:             formatScope(scope),
		Types:             types,
		Trust:             trust,
		Tags:              tags,
		Status:            status,
		IncludeDeprecated: includeDeprecated,
		IncludeSpecs:      includeSpecs,
		IncludeTasks:      includeTasks,
		AllTerms:          allTerms,
	}
	return scope, parsed, nil
}

func (p ParsedSearch) hasFilter() bool {
	return p.Scope != "" ||
		len(p.Types) > 0 ||
		p.Trust != "" ||
		len(p.Tags) > 0 ||
		p.Status != "" ||
		p.IncludeDeprecated ||
		p.IncludeSpecs ||
		p.IncludeTasks ||
		p.AllTerms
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

func (h Home) Search(opts SearchOptions) (SearchResult, error) {
	scope, parsed, err := resolveSearchOptions(opts)
	if err != nil {
		return SearchResult{}, err
	}
	terms := tokenize(parsed.Text)
	if len(terms) == 0 && !parsed.hasFilter() {
		return SearchResult{}, errf("검색어나 필터를 입력하세요")
	}
	limit := opts.Limit
	if limit == 0 {
		limit = DefaultSearchLimit
	}
	if limit < 1 || limit > 200 {
		return SearchResult{}, errf("결과 수는 1부터 200까지 지정하세요")
	}
	view, err := h.Load(scope)
	if err != nil {
		return SearchResult{}, err
	}
	taskStatusByPath := map[string]string{}
	if parsed.IncludeTasks {
		taskSpaces := map[string]bool{}
		for _, doc := range view.Docs {
			if doc.Layer == LayerTasks {
				taskSpaces[doc.Space] = true
			}
		}
		for sp := range taskSpaces {
			for _, task := range tasksIn(view, sp, "", true) {
				st := task.Status
				if task.Blocked && st == "todo" {
					st = "blocked"
				}
				taskStatusByPath[task.Path] = st
			}
		}
	}
	effectiveStatusOf := func(doc *Doc) string {
		if doc.Layer == LayerTasks {
			if st, ok := taskStatusByPath[doc.Path]; ok {
				return st
			}
		}
		return doc.Status
	}
	candidates := []*Doc{}
	for _, doc := range view.Docs {
		switch doc.Layer {
		case LayerTasks:
			if !parsed.IncludeTasks {
				continue
			}
		case LayerSpecs:
			if !parsed.IncludeSpecs {
				continue
			}
			if !parsed.IncludeDeprecated && strings.EqualFold(doc.Status, "deprecated") && !strings.EqualFold(parsed.Status, "deprecated") {
				continue
			}
		default:
			if !parsed.IncludeDeprecated && strings.EqualFold(doc.Status, "deprecated") && !strings.EqualFold(parsed.Status, "deprecated") {
				continue
			}
		}
		if parsed.Status != "" && !strings.EqualFold(effectiveStatusOf(doc), parsed.Status) {
			continue
		}
		if !matchesTypeFilter(doc.Type, parsed.Types) {
			continue
		}
		if !matchesTrustFilter(doc, parsed.Trust) {
			continue
		}
		if !hasAnyTag(doc.Tags, parsed.Tags) {
			continue
		}
		candidates = append(candidates, doc)
	}
	n := len(candidates)
	if n == 0 {
		return SearchResult{Items: []Hit{}, Total: 0, Parsed: parsed}, nil
	}

	hits := []Hit{}
	if len(terms) == 0 {
		for _, doc := range candidates {
			hits = append(hits, Hit{
				Path:        doc.Path,
				Layer:       doc.Layer,
				Space:       doc.Space,
				Type:        doc.Type,
				Title:       doc.Title,
				Description: doc.Description,
				Trust:       doc.Trust,
				VerifiedBy:  doc.LatestVerifiedBy(),
				Status:      effectiveStatusOf(doc),
				Demoted:     doc.Demoted,
				Stale:       doc.Stale,
				Tags:        doc.Tags,
				Snippet:     shorten(doc.Description, 160),
				Score:       0,
			})
		}
	} else {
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
			if matched == 0 || (parsed.AllTerms && matched < len(terms)) {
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
				Status:      effectiveStatusOf(item.doc),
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
	}

	layerRank := func(layer string) int {
		switch layer {
		case LayerKnowledge:
			return 0
		case LayerSpecs:
			return 1
		case LayerTasks:
			return 2
		default:
			return 3
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		if ri, rj := layerRank(hits[i].Layer), layerRank(hits[j].Layer); ri != rj {
			return ri < rj
		}
		return hits[i].Path < hits[j].Path
	})
	total := len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
	}
	return SearchResult{Items: hits, Total: total, Parsed: parsed}, nil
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
