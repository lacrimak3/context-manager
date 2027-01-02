package store

import (
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

const DefaultSearchLimit = 20

type SearchOptions struct {
	Query             string              `json:"query,omitempty"`
	Scope             Scope               `json:"scope"`
	Types             []string            `json:"types,omitempty"`
	Trust             string              `json:"trust,omitempty"`
	Tags              []string            `json:"tags,omitempty"`
	Status            string              `json:"status,omitempty"`
	Meta              map[string][]string `json:"meta,omitempty"`
	MetaExists        []string            `json:"meta_exists,omitempty"`
	IncludeDone       bool                `json:"include_done,omitempty"`
	IncludeDeprecated bool                `json:"include_deprecated,omitempty"`
	Limit             int                 `json:"limit,omitempty"`
	AllTerms          bool                `json:"all_terms,omitempty"`
	ExpandHops        int                 `json:"expand_hops,omitempty"`
	ExtraFilter       func(Doc) bool      `json:"-"`
	ScoreMultiplier   func(Doc) float64   `json:"-"`
}

type ParsedSearch struct {
	Text              string              `json:"text"`
	Scope             string              `json:"scope,omitempty"`
	Types             []string            `json:"types,omitempty"`
	Trust             string              `json:"trust,omitempty"`
	Tags              []string            `json:"tags,omitempty"`
	Status            string              `json:"status,omitempty"`
	Meta              map[string][]string `json:"meta,omitempty"`
	MetaExists        []string            `json:"meta_exists,omitempty"`
	IncludeDone       bool                `json:"include_done,omitempty"`
	IncludeDeprecated bool                `json:"include_deprecated,omitempty"`
	AllTerms          bool                `json:"all_terms,omitempty"`
}

type SearchResult struct {
	Items           []Hit            `json:"items"`
	Total           int              `json:"total"`
	Parsed          ParsedSearch     `json:"parsed"`
	ExpandHops      int              `json:"expand_hops,omitempty"`
	EpistemicAlerts []EpistemicAlert `json:"epistemic_alerts,omitempty"`
}

type SuggestItem struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type SuggestOptions struct {
	Scope  Scope  `json:"scope"`
	Field  string `json:"field"`
	Key    string `json:"key,omitempty"`
	Prefix string `json:"prefix,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

var standardMetaKeys = map[string]bool{
	"type":          true,
	"title":         true,
	"description":   true,
	"tags":          true,
	"status":        true,
	"generated":     true,
	"verified":      true,
	"sources":       true,
	"source":        true,
	"stale_after":   true,
	"superseded_by": true,
	"resource":      true,
}

func scalarSuggestValues(val any) []string {
	switch typed := val.(type) {
	case string:
		if t := strings.TrimSpace(typed); t != "" {
			return []string{t}
		}
	case bool:
		return []string{strconv.FormatBool(typed)}
	case int, int64, int32, uint, uint64, float64, float32:
		return []string{fmt.Sprint(typed)}
	case []any:
		out := []string{}
		for _, item := range typed {
			out = append(out, scalarSuggestValues(item)...)
		}
		return out
	case []string:
		out := []string{}
		for _, item := range typed {
			if t := strings.TrimSpace(item); t != "" {
				out = append(out, t)
			}
		}
		return out
	}
	return nil
}

func (s Store) Suggest(opts SuggestOptions) ([]SuggestItem, error) {
	field := strings.ToLower(strings.TrimSpace(opts.Field))
	key := strings.TrimSpace(opts.Key)
	switch field {
	case "type", "status", "tag", "meta-key":
	case "meta-val":
		if key == "" {
			return nil, errf("meta-val 추천에는 key가 필요합니다")
		}
	default:
		return nil, errf("지원하지 않는 추천 항목입니다: %s", opts.Field)
	}
	limit := opts.Limit
	if limit <= 0 {
		limit = 12
	}
	if limit > 50 {
		limit = 50
	}
	scope := opts.Scope
	if !scope.All && len(scope.Spaces) == 0 {
		scope = Scope{All: true}
	}
	docs, err := s.Load(scope)
	if err != nil {
		return nil, err
	}
	counts := map[string]int{}
	labels := map[string]string{}
	for _, doc := range docs {
		var vals []string
		switch field {
		case "type":
			if t := MetaText(doc.Meta, "type"); t != "" {
				vals = []string{t}
			}
		case "status":
			if st := MetaText(doc.Meta, "status"); st != "" {
				vals = []string{st}
			}
		case "tag":
			vals = MetaStrings(doc.Meta, "tags")
		case "meta-key":
			for k := range doc.Meta {
				trimmed := strings.TrimSpace(k)
				if trimmed != "" && !standardMetaKeys[strings.ToLower(trimmed)] {
					vals = append(vals, trimmed)
				}
			}
		case "meta-val":
			if raw, ok := LookupMeta(doc.Meta, key); ok {
				vals = scalarSuggestValues(raw)
			}
		}
		seen := map[string]bool{}
		for _, val := range vals {
			fk := fold(val)
			if fk == "" || seen[fk] {
				continue
			}
			seen[fk] = true
			if _, exists := labels[fk]; !exists {
				labels[fk] = val
			}
			counts[fk]++
		}
	}
	foldPrefix := fold(strings.TrimSpace(opts.Prefix))
	items := make([]SuggestItem, 0, len(counts))
	for fk, count := range counts {
		label := labels[fk]
		if foldPrefix != "" && !strings.Contains(fk, foldPrefix) {
			continue
		}
		items = append(items, SuggestItem{Value: label, Count: count})
	}
	sort.Slice(items, func(i, j int) bool {
		if foldPrefix != "" {
			pi := strings.HasPrefix(fold(items[i].Value), foldPrefix)
			pj := strings.HasPrefix(fold(items[j].Value), foldPrefix)
			if pi != pj {
				return pi
			}
		}
		if items[i].Count != items[j].Count {
			return items[i].Count > items[j].Count
		}
		return strings.ToLower(items[i].Value) < strings.ToLower(items[j].Value)
	})
	if len(items) > limit {
		items = items[:limit]
	}
	return items, nil
}

type Hit struct {
	Path            string           `json:"path"`
	Space           string           `json:"space"`
	Type            string           `json:"type,omitempty"`
	Title           string           `json:"title"`
	Description     string           `json:"description,omitempty"`
	Status          string           `json:"status,omitempty"`
	Tags            []string         `json:"tags,omitempty"`
	Line            int              `json:"line"`
	Snippet         string           `json:"snippet"`
	Score           float64          `json:"score"`
	GraphBoost      float64          `json:"graph_boost,omitempty"`
	GraphExpanded   bool             `json:"graph_expanded,omitempty"`
	ViaEdges        []ViaEdge        `json:"via_edges,omitempty"`
	EpistemicAlerts []EpistemicAlert `json:"epistemic_alerts,omitempty"`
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
		if runes[i] == '[' {
			i++
			inQuote := false
			for i < n {
				r := runes[i]
				if inQuote {
					if r == '\\' && i+1 < n && runes[i+1] == '"' {
						i += 2
						continue
					}
					if r == '"' {
						inQuote = false
					}
					i++
					continue
				}
				if r == '"' {
					inQuote = true
					i++
					continue
				}
				if r == ']' {
					i++
					break
				}
				if unicode.IsSpace(r) {
					break
				}
				i++
			}
			tokens = append(tokens, queryToken{raw: string(runes[start:i]), quoted: false})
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

func splitBracketValuesKeepEmpty(raw string) []string {
	if raw == "" {
		return []string{""}
	}
	runes := []rune(raw)
	out := []string{}
	var buf strings.Builder
	inQuote := false
	wasQuoted := false
	flush := func() {
		val := buf.String()
		if !wasQuoted {
			val = strings.TrimSpace(val)
		}
		out = append(out, val)
		buf.Reset()
		wasQuoted = false
	}
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if inQuote {
			if r == '\\' && i+1 < len(runes) && runes[i+1] == '"' {
				buf.WriteRune('"')
				i++
				continue
			}
			if r == '"' {
				inQuote = false
				continue
			}
			buf.WriteRune(r)
			continue
		}
		if r == '"' && strings.TrimSpace(buf.String()) == "" {
			buf.Reset()
			inQuote = true
			wasQuoted = true
			continue
		}
		if r == ',' {
			flush()
			continue
		}
		buf.WriteRune(r)
	}
	flush()
	return out
}

func cloneMetaFilters(in map[string][]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for k, vals := range in {
		key := strings.TrimSpace(k)
		if key == "" {
			continue
		}
		out[key] = append(out[key], vals...)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func FormatScope(sc Scope) string {
	if sc.All || len(sc.Spaces) == 0 {
		return ""
	}
	nonEmpty := []string{}
	hasShared := false
	for _, sp := range sc.Spaces {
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

func ResolveSearchOptions(opts SearchOptions) (Scope, ParsedSearch, error) {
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
	metaFilters := cloneMetaFilters(opts.Meta)
	metaExists := []string{}
	for _, raw := range opts.MetaExists {
		if k := strings.TrimSpace(raw); k != "" {
			metaExists = appendUnique(metaExists, k)
		}
	}
	trust := strings.TrimSpace(opts.Trust)
	status := strings.TrimSpace(opts.Status)
	includeDone := opts.IncludeDone
	includeDeprecated := opts.IncludeDeprecated
	allTerms := opts.AllTerms

	inlineScope := ""
	hasInlineScope := false
	freeParts := []string{}

	for _, tok := range splitQueryTokens(opts.Query) {
		if tok.quoted {
			freeParts = append(freeParts, tok.raw)
			continue
		}
		if strings.HasPrefix(tok.raw, "[") && strings.HasSuffix(tok.raw, "]") && len(tok.raw) >= 2 {
			inner := strings.TrimSpace(tok.raw[1 : len(tok.raw)-1])
			if inner == "" {
				freeParts = append(freeParts, tok.raw)
				continue
			}
			if metaKey, metaVal, hasColon := strings.Cut(inner, ":"); hasColon {
				metaKey = strings.TrimSpace(metaKey)
				if metaKey == "" || !hasLetterOrDigit(metaKey) {
					freeParts = append(freeParts, tok.raw)
					continue
				}
				if metaFilters == nil {
					metaFilters = map[string][]string{}
				}
				metaFilters[metaKey] = append(metaFilters[metaKey], splitBracketValuesKeepEmpty(metaVal)...)
				continue
			}
			if hasLetterOrDigit(inner) {
				metaExists = appendUnique(metaExists, inner)
				continue
			}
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
		if !hasColon {
			freeParts = append(freeParts, tok.raw)
			continue
		}
		lowerKey := strings.ToLower(key)
		if val == "" {
			freeParts = append(freeParts, tok.raw)
			continue
		}
		switch lowerKey {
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
			doneHit, depHit, valid := false, false, true
			for _, item := range vals {
				switch strings.ToLower(item) {
				case "done":
					doneHit = true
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
			includeDone = includeDone || doneHit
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

	parsed := ParsedSearch{
		Text:              strings.Join(freeParts, " "),
		Scope:             FormatScope(scope),
		Types:             types,
		Trust:             trust,
		Tags:              tags,
		Status:            status,
		Meta:              metaFilters,
		MetaExists:        metaExists,
		IncludeDone:       includeDone,
		IncludeDeprecated: includeDeprecated,
		AllTerms:          allTerms,
	}
	return scope, parsed, nil
}

func (p ParsedSearch) HasFilter() bool {
	return p.Scope != "" ||
		len(p.Types) > 0 ||
		p.Trust != "" ||
		len(p.Tags) > 0 ||
		p.Status != "" ||
		len(p.Meta) > 0 ||
		len(p.MetaExists) > 0 ||
		p.IncludeDone ||
		p.IncludeDeprecated ||
		p.AllTerms
}

func fold(text string) string {
	return strings.ToLower(norm.NFKC.String(text))
}

func Tokenize(text string) []string {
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

func MatchesAnyFold(value string, filter []string) bool {
	if len(filter) == 0 {
		return true
	}
	vf := fold(value)
	for _, want := range filter {
		if fold(want) == vf {
			return true
		}
	}
	return false
}

func HasAnyTag(docTags, filter []string) bool {
	if len(filter) == 0 {
		return true
	}
	for _, want := range filter {
		wf := fold(want)
		for _, tag := range docTags {
			if fold(tag) == wf {
				return true
			}
		}
	}
	return false
}

func MatchesStatus(docStatus, filter string) bool {
	f := strings.ToLower(strings.TrimSpace(filter))
	if f == "" || f == "all" {
		return true
	}
	st := strings.ToLower(strings.TrimSpace(docStatus))
	if f == "open" {
		return st != "deprecated" && st != "done"
	}
	if st == "" {
		st = "active"
	}
	return st == f
}

func (s Store) Search(opts SearchOptions) (SearchResult, []Doc, error) {
	scope, parsed, err := ResolveSearchOptions(opts)
	if err != nil {
		return SearchResult{}, nil, err
	}
	terms := Tokenize(parsed.Text)
	if len(terms) == 0 && !parsed.HasFilter() {
		return SearchResult{}, nil, errf("검색어나 필터를 입력하세요")
	}
	limit := opts.Limit
	if limit == 0 {
		limit = DefaultSearchLimit
	}
	if limit < 1 || limit > 200 {
		return SearchResult{}, nil, errf("결과 수는 1부터 200까지 지정하세요")
	}
	allDocs, err := s.Load(scope)
	if err != nil {
		return SearchResult{}, nil, err
	}
	expandHops := opts.ExpandHops
	candidates := []Doc{}
	for _, doc := range allDocs {
		status := MetaText(doc.Meta, "status")
		if expandHops <= 0 && !parsed.IncludeDeprecated && strings.EqualFold(status, "deprecated") && !strings.EqualFold(parsed.Status, "deprecated") {
			continue
		}
		if !parsed.IncludeDone && strings.EqualFold(status, "done") && !strings.EqualFold(parsed.Status, "done") {
			continue
		}
		if parsed.Status != "" && !MatchesStatus(status, parsed.Status) {
			continue
		}
		if !MatchesAnyFold(MetaText(doc.Meta, "type"), parsed.Types) {
			continue
		}
		if !HasAnyTag(MetaStrings(doc.Meta, "tags"), parsed.Tags) {
			continue
		}
		if !MatchesMetaFilters(doc.Meta, parsed.Meta) {
			continue
		}
		if !MatchesMetaExists(doc.Meta, parsed.MetaExists) {
			continue
		}
		if opts.ExtraFilter != nil && !opts.ExtraFilter(doc) {
			continue
		}
		candidates = append(candidates, doc)
	}
	n := len(candidates)
	if n == 0 {
		return SearchResult{Items: []Hit{}, Total: 0, Parsed: parsed}, []Doc{}, nil
	}
	hits := []Hit{}
	hitDocs := map[string]Doc{}
	if len(terms) == 0 {
		for _, doc := range candidates {
			hitDocs[doc.Path] = doc
			hits = append(hits, Hit{
				Path:        doc.Path,
				Space:       doc.Space,
				Type:        MetaText(doc.Meta, "type"),
				Title:       doc.Title,
				Description: MetaText(doc.Meta, "description"),
				Status:      MetaText(doc.Meta, "status"),
				Tags:        MetaStrings(doc.Meta, "tags"),
				Snippet:     Shorten(MetaText(doc.Meta, "description"), 160),
				Score:       0,
			})
		}
	} else {
		type indexed struct {
			doc        Doc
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
			tToks := Tokenize(doc.Title)
			dToks := Tokenize(MetaText(doc.Meta, "description"))
			mToks := Tokenize(MetaText(doc.Meta, "type") + " " + strings.Join(MetaStrings(doc.Meta, "tags"), " "))
			pToks := Tokenize(doc.Path)
			bToks := Tokenize(doc.Body)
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
			if opts.ScoreMultiplier != nil {
				score *= opts.ScoreMultiplier(item.doc)
			}
			if isDemotedStatus(MetaText(item.doc.Meta, "status")) {
				score *= DeprecatedDemotion
			}
			hit := Hit{
				Path:        item.doc.Path,
				Space:       item.doc.Space,
				Type:        MetaText(item.doc.Meta, "type"),
				Title:       item.doc.Title,
				Description: MetaText(item.doc.Meta, "description"),
				Status:      MetaText(item.doc.Meta, "status"),
				Tags:        MetaStrings(item.doc.Meta, "tags"),
				Score:       math.Round(score*1000) / 1000,
			}
			offset := LineCount(item.doc.Source) - LineCount(item.doc.Body)
			for lineIdx, line := range strings.Split(item.doc.Body, "\n") {
				folded := fold(line)
				for _, term := range terms {
					if hit.Line == 0 && strings.Contains(folded, term) {
						hit.Line = offset + lineIdx + 1
						hit.Snippet = Shorten(line, 160)
						break
					}
				}
				if hit.Line > 0 {
					break
				}
			}
			hitDocs[item.doc.Path] = item.doc
			hits = append(hits, hit)
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].Path < hits[j].Path
	})
	var alerts []EpistemicAlert
	if expandHops > 0 && len(terms) > 0 {
		hits, alerts = ExpandHitsWithGraph(hits, candidates, limit, expandHops)
		for _, d := range candidates {
			if _, exists := hitDocs[d.Path]; !exists {
				hitDocs[d.Path] = d
			}
		}
	}
	total := len(hits)
	if len(hits) > limit {
		hits = hits[:limit]
	}
	matchedDocs := make([]Doc, 0, len(hits))
	for _, h := range hits {
		matchedDocs = append(matchedDocs, hitDocs[h.Path])
	}
	return SearchResult{
		Items:           hits,
		Total:           total,
		Parsed:          parsed,
		ExpandHops:      expandHops,
		EpistemicAlerts: alerts,
	}, matchedDocs, nil
}

type ListOptions struct {
	Scope          Scope               `json:"scope"`
	Dir            string              `json:"dir,omitempty"`
	Types          []string            `json:"types,omitempty"`
	Status         string              `json:"status,omitempty"`
	Tags           []string            `json:"tags,omitempty"`
	Meta           map[string][]string `json:"meta,omitempty"`
	Recursive      bool                `json:"recursive,omitempty"`
	ExtraFilter    func(Doc) bool      `json:"-"`
	HasExtraFilter bool                `json:"-"`
}

type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Docs int    `json:"docs"`
}

type DocList struct {
	Path    string        `json:"path"`
	Folders []FolderEntry `json:"folders"`
	Docs    []Doc         `json:"docs"`
}

func cleanListDir(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if strings.Contains(raw, "\\") || strings.HasPrefix(raw, "/") || filepath.IsAbs(raw) {
		return "", errf("%w: %s", ErrInvalidPath, raw)
	}
	trimmed := strings.TrimRight(raw, "/")
	if trimmed == "" || !CleanRelative(trimmed) {
		return "", errf("%w: %s", ErrInvalidPath, raw)
	}
	return trimmed, nil
}

func hasListFilter(opts ListOptions) bool {
	st := strings.ToLower(strings.TrimSpace(opts.Status))
	return (st != "" && st != "all") || len(opts.Types) > 0 || len(opts.Tags) > 0 || len(opts.Meta) > 0 || opts.HasExtraFilter
}

func includesReservedIndex(opts ListOptions) bool {
	if len(opts.Types) > 0 || len(opts.Tags) > 0 || len(opts.Meta) > 0 || opts.HasExtraFilter {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(opts.Status)) {
	case "", "all", "open", "active":
		return true
	default:
		return false
	}
}

func (s Store) List(opts ListOptions) (*DocList, error) {
	dir, err := cleanListDir(opts.Dir)
	if err != nil {
		return nil, err
	}
	scope := opts.Scope
	if !scope.All && len(scope.Spaces) == 0 {
		scope = Scope{All: true}
	}
	multiScope := !scope.All && len(scope.Spaces) > 1
	base := KnowledgeRoot
	if !scope.All && len(scope.Spaces) == 1 {
		sp := scope.Spaces[0]
		if sp != "" {
			if err := ValidateWorkspace(sp); err != nil {
				return nil, err
			}
		}
		base = SpaceRoot(sp)
	}
	targetDir := base
	if !multiScope && dir != "" {
		targetDir = base + "/" + dir
		if !CleanRelative(targetDir) || !strings.HasPrefix(targetDir, KnowledgeRoot+"/") {
			return nil, errf("%w: %s", ErrInvalidPath, opts.Dir)
		}
	}
	if multiScope {
		if dir != "" {
			foundDir := false
			for _, sp := range scope.Spaces {
				candidate := SpaceRoot(sp) + "/" + dir
				info, statErr := os.Stat(s.Path(candidate))
				if statErr == nil {
					if !info.IsDir() {
						return nil, errf("%w: %s", ErrInvalidPath, candidate)
					}
					foundDir = true
					break
				}
				if !os.IsNotExist(statErr) {
					return nil, statErr
				}
			}
			if !foundDir {
				return nil, errf("%w: %s", ErrNotFound, dir)
			}
		}
	} else {
		info, statErr := os.Stat(s.Path(targetDir))
		if os.IsNotExist(statErr) {
			return nil, errf("%w: %s", ErrNotFound, targetDir)
		}
		if statErr != nil {
			return nil, statErr
		}
		if !info.IsDir() {
			return nil, errf("%w: %s", ErrInvalidPath, targetDir)
		}
	}
	allDocs, err := s.Load(scope)
	if err != nil {
		return nil, err
	}
	matched := []Doc{}
	for _, doc := range allDocs {
		if multiScope {
			if dir != "" {
				prefix := SpaceRoot(doc.Space) + "/" + dir + "/"
				if !strings.HasPrefix(doc.Path, prefix) {
					continue
				}
			}
		} else if !strings.HasPrefix(doc.Path, targetDir+"/") {
			continue
		}
		if !MatchesAnyFold(MetaText(doc.Meta, "type"), opts.Types) {
			continue
		}
		if !MatchesStatus(MetaText(doc.Meta, "status"), opts.Status) {
			continue
		}
		if !HasAnyTag(MetaStrings(doc.Meta, "tags"), opts.Tags) {
			continue
		}
		if !MatchesMetaFilters(doc.Meta, opts.Meta) {
			continue
		}
		if opts.ExtraFilter != nil && !opts.ExtraFilter(doc) {
			continue
		}
		matched = append(matched, doc)
	}
	if opts.Recursive || multiScope {
		listPath := targetDir
		if multiScope {
			listPath = KnowledgeRoot
		}
		return &DocList{
			Path:    listPath,
			Folders: []FolderEntry{},
			Docs:    matched,
		}, nil
	}
	entries, err := os.ReadDir(s.Path(targetDir))
	if err != nil {
		return nil, err
	}
	folders := []FolderEntry{}
	docs := []Doc{}
	for _, doc := range matched {
		if path.Dir(doc.Path) == targetDir {
			docs = append(docs, doc)
		}
	}
	filtered := hasListFilter(opts)
	includeReserved := includesReservedIndex(opts)
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		rel := targetDir + "/" + name
		if entry.IsDir() {
			prefix := rel + "/"
			count := 0
			for _, doc := range matched {
				if strings.HasPrefix(doc.Path, prefix) {
					count++
				}
			}
			if count > 0 || (!filtered && targetDir == KnowledgeRoot) {
				folders = append(folders, FolderEntry{Name: name, Path: rel, Docs: count})
			}
			continue
		}
		if !includeReserved || !entry.Type().IsRegular() || !IsReservedIndex(rel) {
			continue
		}
		raw, err := os.ReadFile(s.Path(rel))
		if err != nil {
			return nil, err
		}
		source := string(raw)
		if !utf8.ValidString(source) {
			return nil, errf("UTF-8 문서가 아닙니다: %s", rel)
		}
		docs = append(docs, ParseDoc(rel, source))
	}
	sort.Slice(folders, func(i, j int) bool { return folders[i].Name < folders[j].Name })
	sort.Slice(docs, func(i, j int) bool { return docs[i].Path < docs[j].Path })
	return &DocList{
		Path:    targetDir,
		Folders: folders,
		Docs:    docs,
	}, nil
}
