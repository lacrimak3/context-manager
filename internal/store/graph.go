package store

import (
	"math"
	"path"
	"sort"
	"strings"
)

const DeprecatedDemotion = 0.4

var graphEdgeWeights = map[string]float64{
	"SUPERSEDES": 0.85,
	"LINKS_TO":   0.10,
}

type ViaEdge struct {
	From      string `json:"from"`
	Type      string `json:"type"`
	Direction string `json:"direction"`
}

type EpistemicAlert struct {
	Path        string `json:"path"`
	Target      string `json:"target"`
	TargetTitle string `json:"target_title,omitempty"`
	Type        string `json:"type"`
	Direction   string `json:"direction"`
}

type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Type string `json:"type"`
}

func isAnchorPath(rel string) bool {
	base := strings.ToLower(path.Base(rel))
	switch base {
	case "index.md", "log.md", "purpose.md", "readme.md":
		return true
	}
	return false
}

func isDemotedStatus(status string) bool {
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "deprecated", "archived", "superseded":
		return true
	}
	return false
}

func ExtractDocEdges(doc Doc) []GraphEdge {
	dir := path.Dir(doc.Path)
	edges := []GraphEdge{}
	seen := map[string]bool{}
	add := func(rawTarget, edgeType string) {
		target, ok := ResolveMarkdownTarget(dir, rawTarget)
		if !ok || target == doc.Path {
			return
		}
		key := doc.Path + "|" + target + "|" + edgeType
		if seen[key] {
			return
		}
		seen[key] = true
		edges = append(edges, GraphEdge{From: doc.Path, To: target, Type: edgeType})
	}

	if sup := MetaText(doc.Meta, "superseded_by"); sup != "" {
		add(sup, "SUPERSEDES")
	}
	for _, link := range doc.Links {
		key := doc.Path + "|" + link + "|LINKS_TO"
		if link != doc.Path && !seen[key] {
			seen[key] = true
			edges = append(edges, GraphEdge{From: doc.Path, To: link, Type: "LINKS_TO"})
		}
	}
	return edges
}

func ExpandHitsWithGraph(baseHits []Hit, allDocs []Doc, limit, expandHops int) ([]Hit, []EpistemicAlert) {
	if len(baseHits) == 0 || expandHops <= 0 {
		if limit > 0 && len(baseHits) > limit {
			return baseHits[:limit], nil
		}
		return baseHits, nil
	}

	docsByPath := make(map[string]Doc, len(allDocs))
	for _, d := range allDocs {
		if d.IsIndex || isAnchorPath(d.Path) {
			continue
		}
		docsByPath[d.Path] = d
	}

	type adjEntry struct {
		target    string
		edgeType  string
		direction string
	}
	adj := map[string][]adjEntry{}
	degree := map[string]int{}
	for _, d := range docsByPath {
		for _, e := range ExtractDocEdges(d) {
			if _, ok := docsByPath[e.To]; !ok {
				continue
			}
			adj[e.From] = append(adj[e.From], adjEntry{target: e.To, edgeType: e.Type, direction: "outbound"})
			adj[e.To] = append(adj[e.To], adjEntry{target: e.From, edgeType: e.Type, direction: "inbound"})
			degree[e.From]++
			degree[e.To]++
		}
	}

	hitsByPath := make(map[string]Hit, len(baseHits))
	for _, h := range baseHits {
		hitsByPath[h.Path] = h
	}

	seedK := 3
	if len(baseHits) < seedK {
		seedK = len(baseHits)
	}
	seeds := baseHits[:seedK]

	neighborContribs := map[string][]float64{}
	neighborEdges := map[string][]ViaEdge{}

	for rankIdx, seed := range seeds {
		if seed.Score <= 0 {
			continue
		}
		seedDeprecated := isDemotedStatus(seed.Status)
		rankDecay := 1.0 / (1.0 + 0.35*float64(rankIdx))

		for _, edge := range adj[seed.Path] {
			nbrDoc, ok := docsByPath[edge.target]
			if !ok {
				continue
			}
			nbrDeprecated := isDemotedStatus(MetaText(nbrDoc.Meta, "status"))
			weight := graphEdgeWeights[edge.edgeType]
			if weight == 0 {
				weight = 0.10
			}
			effectiveScore := seed.Score
			if edge.edgeType == "SUPERSEDES" {
				if seedDeprecated && !nbrDeprecated {
					effectiveScore = seed.Score / DeprecatedDemotion
				} else if nbrDeprecated {
					continue
				}
			}
			deg := degree[edge.target]
			if deg < 1 {
				deg = 1
			}
			degDamp := 1.0 / math.Log2(2.5+float64(deg))
			contrib := effectiveScore * weight * rankDecay * degDamp
			if nbrDeprecated {
				contrib *= DeprecatedDemotion
			}
			if contrib <= 0 {
				continue
			}
			neighborContribs[edge.target] = append(neighborContribs[edge.target], contrib)
			neighborEdges[edge.target] = append(neighborEdges[edge.target], ViaEdge{
				From:      seed.Path,
				Type:      edge.edgeType,
				Direction: edge.direction,
			})
		}
	}

	for nbrPath := range neighborContribs {
		if _, exists := hitsByPath[nbrPath]; exists {
			continue
		}
		d := docsByPath[nbrPath]
		hitsByPath[nbrPath] = Hit{
			Path:          d.Path,
			Space:         d.Space,
			Type:          MetaText(d.Meta, "type"),
			Title:         d.Title,
			Description:   MetaText(d.Meta, "description"),
			Status:        MetaText(d.Meta, "status"),
			Tags:          MetaStrings(d.Meta, "tags"),
			Snippet:       Shorten(MetaText(d.Meta, "description"), 160),
			Score:         0,
			GraphExpanded: true,
		}
	}

	allAlerts := []EpistemicAlert{}
	globalAlertSeen := map[string]bool{}
	out := make([]Hit, 0, len(hitsByPath))

	for p, hit := range hitsByPath {
		if contribs := neighborContribs[p]; len(contribs) > 0 {
			boost := 0.0
			for _, c := range contribs {
				boost += c
			}
			hit.GraphBoost = math.Round(boost*1000) / 1000
			hit.Score = math.Round((hit.Score+boost)*1000) / 1000
			via := neighborEdges[p]
			sort.SliceStable(via, func(i, j int) bool {
				wi := graphEdgeWeights[via[i].Type]
				wj := graphEdgeWeights[via[j].Type]
				if wi != wj {
					return wi > wj
				}
				return via[i].From < via[j].From
			})
			dedupVia := []ViaEdge{}
			seenVia := map[string]bool{}
			for _, v := range via {
				key := v.From + "|" + v.Type
				if !seenVia[key] {
					seenVia[key] = true
					dedupVia = append(dedupVia, v)
					if len(dedupVia) >= 3 {
						break
					}
				}
			}
			hit.ViaEdges = dedupVia
		}

		noteAlerts := []EpistemicAlert{}
		seenAlert := map[string]bool{}
		for _, edge := range adj[p] {
			if edge.edgeType != "SUPERSEDES" {
				continue
			}
			key := edge.edgeType + "|" + edge.target
			if seenAlert[key] {
				continue
			}
			seenAlert[key] = true
			targetDoc := docsByPath[edge.target]
			alert := EpistemicAlert{
				Path:        p,
				Target:      edge.target,
				TargetTitle: targetDoc.Title,
				Type:        edge.edgeType,
				Direction:   edge.direction,
			}
			noteAlerts = append(noteAlerts, alert)
			gKey := p + "|" + edge.edgeType + "|" + edge.target
			if !globalAlertSeen[gKey] {
				globalAlertSeen[gKey] = true
				allAlerts = append(allAlerts, alert)
			}
		}
		if len(noteAlerts) > 0 {
			hit.EpistemicAlerts = noteAlerts
		}
		out = append(out, hit)
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].Path < out[j].Path
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, allAlerts
}
