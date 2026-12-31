package store

import (
	"math"
	"path"
	"sort"
	"strings"
	"unicode"
)

type DuplicateMatch struct {
	Path       string  `json:"path"`
	Space      string  `json:"space"`
	Title      string  `json:"title"`
	Similarity float64 `json:"similarity"`
	BM25Score  float64 `json:"bm25_score"`
	Reason     string  `json:"reason"`
}

type DuplicateReport struct {
	Query        string           `json:"query"`
	CreateSafety string           `json:"create_safety"`
	Matches      []DuplicateMatch `json:"matches"`
}

func NormalizeExactKey(text string) string {
	folded := fold(text)
	var b strings.Builder
	prevSpace := false
	for _, r := range folded {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			b.WriteRune(r)
			prevSpace = false
		} else if b.Len() > 0 && !prevSpace {
			b.WriteByte(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func isCJKRune(r rune) bool {
	return (r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0x3131 && r <= 0x318E) ||
		(r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3040 && r <= 0x30FF)
}

func TokenizeAtomicLeaves(text string) []string {
	base := Tokenize(text)
	seen := map[string]bool{}
	out := []string{}
	add := func(tok string) {
		if tok == "" || seen[tok] {
			return
		}
		seen[tok] = true
		out = append(out, tok)
	}
	for _, tok := range base {
		add(tok)
		runes := []rune(tok)
		if len(runes) >= 2 {
			hasCJK := false
			for _, r := range runes {
				if isCJKRune(r) {
					hasCJK = true
					break
				}
			}
			if hasCJK {
				for i := 0; i+1 < len(runes); i++ {
					if isCJKRune(runes[i]) && isCJKRune(runes[i+1]) {
						add(string(runes[i : i+2]))
					}
				}
			}
		}
	}
	return out
}

func ExtractHeadingsText(body string) string {
	lines := strings.Split(body, "\n")
	fenced := false
	parts := []string{}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			heading := strings.TrimSpace(strings.TrimLeft(trimmed, "#"))
			if heading != "" {
				parts = append(parts, heading)
			}
		}
	}
	return strings.Join(parts, " ")
}

func tokenSet(tokens []string) map[string]bool {
	set := make(map[string]bool, len(tokens))
	for _, t := range tokens {
		if t != "" {
			set[t] = true
		}
	}
	return set
}

func jaccardSimilarity(a, b map[string]bool) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	inter := 0
	for k := range a {
		if b[k] {
			inter++
		}
	}
	union := len(a) + len(b) - inter
	if union == 0 {
		return 0
	}
	return float64(inter) / float64(union)
}

func (s Store) CheckDuplicate(candidateText, excludePath string, limit int) (DuplicateReport, error) {
	if limit <= 0 {
		limit = 5
	}
	candNorm := NormalizeExactKey(candidateText)
	candFullSet := tokenSet(Tokenize(candidateText))
	candLeafSet := tokenSet(TokenizeAtomicLeaves(candidateText))
	if candNorm == "" && len(candFullSet) == 0 {
		return DuplicateReport{Query: candidateText, CreateSafety: "unknown", Matches: []DuplicateMatch{}}, nil
	}

	bm25ByPath := map[string]float64{}
	if len(candFullSet) > 0 {
		res, _, err := s.Search(SearchOptions{
			Query: candidateText,
			Scope: Scope{All: true},
			Limit: 200,
		})
		if err == nil {
			for _, hit := range res.Items {
				bm25ByPath[hit.Path] = hit.Score
			}
		}
	}

	allDocs, err := s.Load(Scope{All: true})
	if err != nil {
		return DuplicateReport{}, err
	}

	type scored struct {
		match    DuplicateMatch
		tier     string
		tierRank int
	}
	evaluated := []scored{}
	excludePath = strings.TrimSpace(excludePath)

	for _, doc := range allDocs {
		if doc.IsIndex || doc.Path == excludePath {
			continue
		}
		status := strings.ToLower(strings.TrimSpace(MetaText(doc.Meta, "status")))
		if status == "deprecated" || status == "done" {
			continue
		}
		title := strings.TrimSpace(doc.Title)
		stem := strings.TrimSuffix(path.Base(doc.Path), path.Ext(doc.Path))
		aliases := MetaStrings(doc.Meta, "aliases")

		targets := make([]string, 0, 2+len(aliases))
		if title != "" {
			targets = append(targets, title)
		}
		if stem != "" {
			targets = append(targets, stem)
		}
		targets = append(targets, aliases...)

		exactMatched := false
		bestTitleSim := 0.0
		for _, target := range targets {
			tNorm := NormalizeExactKey(target)
			if candNorm != "" && tNorm != "" && candNorm == tNorm {
				exactMatched = true
				bestTitleSim = 1.0
				break
			}
			tLeafSet := tokenSet(TokenizeAtomicLeaves(target))
			tFullSet := tokenSet(Tokenize(target))
			sim := math.Max(
				jaccardSimilarity(candLeafSet, tLeafSet),
				jaccardSimilarity(candFullSet, tFullSet),
			)
			if sim > bestTitleSim {
				bestTitleSim = sim
			}
		}

		combined := strings.TrimSpace(title + " " + stem + " " + strings.Join(aliases, " "))
		combinedLeafSet := tokenSet(TokenizeAtomicLeaves(combined))
		if combinedSim := jaccardSimilarity(candLeafSet, combinedLeafSet); combinedSim > bestTitleSim {
			bestTitleSim = combinedSim
		}

		structuralLeafSet := map[string]bool{}
		for k := range combinedLeafSet {
			structuralLeafSet[k] = true
		}
		for _, tok := range TokenizeAtomicLeaves(ExtractHeadingsText(doc.Body)) {
			structuralLeafSet[tok] = true
		}
		coverage := 0.0
		if len(candLeafSet) > 0 {
			inter := 0
			for k := range candLeafSet {
				if structuralLeafSet[k] {
					inter++
				}
			}
			coverage = float64(inter) / float64(len(candLeafSet))
		}

		bm25Score := bm25ByPath[doc.Path]
		if !exactMatched && bestTitleSim == 0 && bm25Score <= 0 {
			continue
		}

		tier := "unknown"
		reason := "낮은 토큰 겹침"
		switch {
		case exactMatched:
			tier = "exists"
			reason = "제목/파일명/별칭 완전 일치"
		case bestTitleSim >= 0.85:
			tier = "exists"
			reason = "제목/별칭 유사도 높음"
		case bestTitleSim >= 0.45:
			tier = "probable"
			reason = "제목/별칭 부분 일치"
		case bm25Score > 0 && coverage >= 0.60:
			tier = "probable"
			reason = "본문 BM25 일치 및 제목/헤딩 커버리지 높음"
		}

		simOut := math.Max(bestTitleSim, coverage*0.85)
		if exactMatched {
			simOut = 1.0
		}
		simOut = math.Round(simOut*10000) / 10000
		tierRank := 0
		if tier == "exists" {
			tierRank = 2
		} else if tier == "probable" {
			tierRank = 1
		}
		evaluated = append(evaluated, scored{
			match: DuplicateMatch{
				Path:       doc.Path,
				Space:      doc.Space,
				Title:      title,
				Similarity: simOut,
				BM25Score:  math.Round(bm25Score*10000) / 10000,
				Reason:     reason,
			},
			tier:     tier,
			tierRank: tierRank,
		})
	}

	sort.SliceStable(evaluated, func(i, j int) bool {
		if evaluated[i].tierRank != evaluated[j].tierRank {
			return evaluated[i].tierRank > evaluated[j].tierRank
		}
		if evaluated[i].match.Similarity != evaluated[j].match.Similarity {
			return evaluated[i].match.Similarity > evaluated[j].match.Similarity
		}
		if evaluated[i].match.BM25Score != evaluated[j].match.BM25Score {
			return evaluated[i].match.BM25Score > evaluated[j].match.BM25Score
		}
		return evaluated[i].match.Path < evaluated[j].match.Path
	})

	safety := "unknown"
	if len(evaluated) > 0 && (evaluated[0].tier == "exists" || evaluated[0].tier == "probable") {
		safety = evaluated[0].tier
	}

	matches := make([]DuplicateMatch, 0, limit)
	for i := 0; i < len(evaluated) && i < limit; i++ {
		if evaluated[i].tier == "exists" || evaluated[i].tier == "probable" {
			matches = append(matches, evaluated[i].match)
		}
	}
	return DuplicateReport{
		Query:        candidateText,
		CreateSafety: safety,
		Matches:      matches,
	}, nil
}
