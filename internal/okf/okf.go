package okf

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

const (
	Version               = "0.3"
	TrustUnverified       = "unverified"
	TrustMachineConfirmed = "machine-confirmed"
	TrustHumanReviewed    = "human-reviewed"
)

type ActorTime struct {
	By string `yaml:"by" json:"by"`
	At string `yaml:"at" json:"at"`
}

type SourceRef struct {
	ID           string `yaml:"id,omitempty" json:"id,omitempty"`
	Title        string `yaml:"title,omitempty" json:"title,omitempty"`
	Resource     string `yaml:"resource,omitempty" json:"resource,omitempty"`
	LastModified string `yaml:"last_modified,omitempty" json:"last_modified,omitempty"`
	Author       string `yaml:"author,omitempty" json:"author,omitempty"`
}

type Fields struct {
	Type         string      `json:"type,omitempty"`
	Description  string      `json:"description,omitempty"`
	Tags         []string    `json:"tags,omitempty"`
	Resource     string      `json:"resource,omitempty"`
	Status       string      `json:"status,omitempty"`
	StaleAfter   string      `json:"stale_after,omitempty"`
	SupersededBy string      `json:"superseded_by,omitempty"`
	Generated    *ActorTime  `json:"generated,omitempty"`
	Verified     []ActorTime `json:"verified,omitempty"`
	Sources      []SourceRef `json:"sources,omitempty"`
	Trust        string      `json:"trust,omitempty"`
	Demoted      bool        `json:"demoted,omitempty"`
	Stale        bool        `json:"stale,omitempty"`
}

type WriteFields struct {
	HasType        bool
	Type           string
	HasTitle       bool
	Title          string
	HasDescription bool
	Description    string
	HasTags        bool
	Tags           []string
	HasResource    bool
	Resource       string
	HasStatus      bool
	Status         string
	HasStaleAfter  bool
	StaleAfter     string
	HasSources     bool
	Sources        []SourceRef
	Extra          map[string]any
	UnsetExtra     []string
	By             string
	Verify         bool
	TouchGenerated bool
	Existed        bool
	Now            time.Time
}

func (w WriteFields) HasContent() bool {
	return w.HasType || w.HasTitle || w.HasDescription || w.HasTags ||
		w.HasResource || w.HasStaleAfter || w.HasSources ||
		len(w.Extra) > 0 || len(w.UnsetExtra) > 0 || w.TouchGenerated
}

func metaText(meta map[string]any, key string) string {
	if meta == nil {
		return ""
	}
	text, _ := meta[key].(string)
	return strings.TrimSpace(text)
}

func metaStrings(meta map[string]any, key string) []string {
	if meta == nil {
		return nil
	}
	raw, ok := meta[key]
	if !ok {
		return nil
	}
	switch list := raw.(type) {
	case []any:
		out := []string{}
		for _, item := range list {
			if text, ok := item.(string); ok {
				if text = strings.TrimSpace(text); text != "" {
					out = append(out, text)
				}
			}
		}
		return out
	case []string:
		return CleanTags(list)
	case string:
		if text := strings.TrimSpace(list); text != "" {
			return []string{text}
		}
	}
	return nil
}

func parseActorTime(raw any) *ActorTime {
	switch value := raw.(type) {
	case map[string]any:
		at := &ActorTime{By: metaText(value, "by"), At: metaText(value, "at")}
		if at.By == "" && at.At == "" {
			return nil
		}
		return at
	case string:
		if text := strings.TrimSpace(value); text != "" {
			return &ActorTime{At: text}
		}
	}
	return nil
}

func parseVerified(meta map[string]any) []ActorTime {
	raw, ok := meta["verified"]
	if !ok || raw == nil {
		return nil
	}
	out := []ActorTime{}
	switch value := raw.(type) {
	case []any:
		for _, item := range value {
			if entry := parseActorTime(item); entry != nil {
				out = append(out, *entry)
			}
		}
	case map[string]any:
		if entry := parseActorTime(value); entry != nil {
			out = append(out, *entry)
		}
	case string:
		if text := strings.TrimSpace(value); text != "" {
			out = append(out, ActorTime{By: "process:legacy", At: text})
		}
	}
	return out
}

func parseSources(meta map[string]any) []SourceRef {
	out := []SourceRef{}
	if raw, ok := meta["sources"]; ok && raw != nil {
		switch items := raw.(type) {
		case []any:
			for _, item := range items {
				switch entry := item.(type) {
				case map[string]any:
					ref := SourceRef{
						ID:           metaText(entry, "id"),
						Title:        metaText(entry, "title"),
						Resource:     metaText(entry, "resource"),
						LastModified: metaText(entry, "last_modified"),
						Author:       metaText(entry, "author"),
					}
					if ref.ID != "" || ref.Title != "" || ref.Resource != "" {
						out = append(out, ref)
					}
				case string:
					if text := strings.TrimSpace(entry); text != "" {
						out = append(out, SourceRef{Resource: text})
					}
				}
			}
		case string:
			if text := strings.TrimSpace(items); text != "" {
				out = append(out, SourceRef{Resource: text})
			}
		}
	}
	if len(out) == 0 {
		if legacy := metaText(meta, "source"); legacy != "" {
			out = append(out, SourceRef{Resource: legacy})
		}
	}
	return out
}

func ParseTimestamp(text string) (time.Time, bool) {
	text = strings.TrimSpace(text)
	if text == "" {
		return time.Time{}, false
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02"} {
		if parsed, err := time.Parse(layout, text); err == nil {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func ComputeTrust(generated *ActorTime, verified []ActorTime) (tier string, demoted bool) {
	if len(verified) == 0 {
		return TrustUnverified, false
	}
	var genTime time.Time
	hasGen := false
	if generated != nil {
		genTime, hasGen = ParseTimestamp(generated.At)
	}
	tier = TrustUnverified
	validAny := false
	for _, entry := range verified {
		verTime, hasVer := ParseTimestamp(entry.At)
		if hasGen {
			if !hasVer || verTime.Before(genTime) {
				continue
			}
		}
		validAny = true
		lowerBy := strings.ToLower(strings.TrimSpace(entry.By))
		if lowerBy == "human" || strings.HasPrefix(lowerBy, "human:") {
			tier = TrustHumanReviewed
		} else if tier != TrustHumanReviewed {
			tier = TrustMachineConfirmed
		}
	}
	if !validAny {
		return TrustUnverified, true
	}
	return tier, false
}

func ParseFields(meta map[string]any, now time.Time) Fields {
	f := Fields{
		Type:         metaText(meta, "type"),
		Description:  metaText(meta, "description"),
		Tags:         metaStrings(meta, "tags"),
		Resource:     metaText(meta, "resource"),
		Status:       metaText(meta, "status"),
		StaleAfter:   metaText(meta, "stale_after"),
		SupersededBy: metaText(meta, "superseded_by"),
		Generated:    parseActorTime(meta["generated"]),
		Verified:     parseVerified(meta),
		Sources:      parseSources(meta),
	}
	if f.Generated == nil {
		if created := metaText(meta, "created"); created != "" {
			f.Generated = &ActorTime{At: created}
		}
	}
	f.Trust, f.Demoted = ComputeTrust(f.Generated, f.Verified)
	if staleAt, ok := ParseTimestamp(f.StaleAfter); ok && now.After(staleAt) {
		f.Stale = true
	}
	return f
}

func NeedsAttention(f Fields) bool {
	if f.Type == "" {
		return false
	}
	st := strings.ToLower(strings.TrimSpace(f.Status))
	if st == "deprecated" || st == "draft" || st == "done" {
		return false
	}
	if f.Demoted || f.Stale {
		return true
	}
	return (st == "" || st == "active") && f.Trust == TrustUnverified
}

func ValidActor(by string) bool {
	by = strings.ToLower(strings.TrimSpace(by))
	switch by {
	case "human", "agent", "process":
		return true
	}
	prefix, rest, ok := strings.Cut(by, ":")
	if !ok || strings.TrimSpace(rest) == "" {
		return false
	}
	switch prefix {
	case "human", "agent", "process":
		return true
	}
	return false
}

func TrustBadge(trust string, demoted, stale bool) string {
	parts := []string{}
	if trust != "" {
		parts = append(parts, trust)
	}
	if demoted {
		parts = append(parts, "demoted")
	}
	if stale {
		parts = append(parts, "stale")
	}
	return strings.Join(parts, "·")
}

func MatchesTrustFilter(f Fields, filter string) bool {
	switch strings.ToLower(strings.TrimSpace(filter)) {
	case "", "all":
		return true
	case "verified":
		return f.Trust == TrustHumanReviewed || f.Trust == TrustMachineConfirmed
	case TrustHumanReviewed, TrustMachineConfirmed, TrustUnverified:
		return f.Trust == strings.ToLower(strings.TrimSpace(filter))
	case "demoted":
		return f.Demoted
	case "stale":
		return f.Stale
	default:
		return strings.EqualFold(f.Trust, strings.TrimSpace(filter))
	}
}

func TrustBoost(f Fields) float64 {
	boost := 1.0
	switch f.Trust {
	case TrustHumanReviewed:
		boost = 1.15
	case TrustMachineConfirmed:
		boost = 1.05
	}
	if f.Stale || f.Demoted {
		boost *= 0.9
	}
	return boost
}

func (f Fields) SourceSummary() string {
	parts := []string{}
	for _, src := range f.Sources {
		if src.Resource != "" {
			parts = append(parts, src.Resource)
		} else if src.Title != "" {
			parts = append(parts, src.Title)
		}
	}
	return strings.Join(parts, ", ")
}

func (f Fields) latestVerifiedEntry() (ActorTime, bool) {
	var best ActorTime
	var bestTime time.Time
	found := false
	hasTime := false
	for _, entry := range f.Verified {
		if t, ok := ParseTimestamp(entry.At); ok {
			if !found || !hasTime || t.After(bestTime) {
				best, bestTime, found, hasTime = entry, t, true, true
			}
		} else if !found && entry.At != "" {
			best, found = entry, true
		}
	}
	return best, found
}

func (f Fields) LatestVerified() string {
	entry, ok := f.latestVerifiedEntry()
	if !ok {
		return ""
	}
	return entry.At
}

func (f Fields) LatestVerifiedBy() string {
	entry, ok := f.latestVerifiedEntry()
	if !ok {
		return ""
	}
	return entry.By
}

func CleanTags(items []string) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func CleanSources(items []SourceRef) []SourceRef {
	out := make([]SourceRef, 0, len(items))
	for _, src := range items {
		cleaned := SourceRef{
			ID:           strings.TrimSpace(src.ID),
			Title:        strings.TrimSpace(src.Title),
			Resource:     strings.TrimSpace(src.Resource),
			LastModified: strings.TrimSpace(src.LastModified),
			Author:       strings.TrimSpace(src.Author),
		}
		if cleaned.ID != "" || cleaned.Title != "" || cleaned.Resource != "" {
			out = append(out, cleaned)
		}
	}
	return out
}

func stringNode(value string) *yaml.Node {
	node := &yaml.Node{}
	node.SetString(value)
	return node
}

func stringsNode(items []string) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, item := range items {
		seq.Content = append(seq.Content, stringNode(item))
	}
	return seq
}

func anyNode(value any) *yaml.Node {
	var node yaml.Node
	if err := node.Encode(value); err == nil {
		return &node
	}
	return stringNode(fmt.Sprint(value))
}

func setKey(mapping *yaml.Node, key string, value *yaml.Node) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content[i+1] = value
			return
		}
	}
	mapping.Content = append(mapping.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, value)
}

func findKey(mapping *yaml.Node, key string) *yaml.Node {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			return mapping.Content[i+1]
		}
	}
	return nil
}

func removeKey(mapping *yaml.Node, key string) {
	for i := 0; i+1 < len(mapping.Content); i += 2 {
		if mapping.Content[i].Value == key {
			mapping.Content = append(mapping.Content[:i], mapping.Content[i+2:]...)
			return
		}
	}
}

func ActorTimeNode(entry ActorTime) *yaml.Node {
	node := &yaml.Node{Kind: yaml.MappingNode}
	if entry.By != "" {
		setKey(node, "by", stringNode(entry.By))
	}
	if entry.At != "" {
		setKey(node, "at", stringNode(entry.At))
	}
	return node
}

func sourcesNode(sources []SourceRef) *yaml.Node {
	seq := &yaml.Node{Kind: yaml.SequenceNode}
	for _, src := range sources {
		item := &yaml.Node{Kind: yaml.MappingNode}
		if src.ID != "" {
			setKey(item, "id", stringNode(src.ID))
		}
		if src.Title != "" {
			setKey(item, "title", stringNode(src.Title))
		}
		if src.Resource != "" {
			setKey(item, "resource", stringNode(src.Resource))
		}
		if src.LastModified != "" {
			setKey(item, "last_modified", stringNode(src.LastModified))
		}
		if src.Author != "" {
			setKey(item, "author", stringNode(src.Author))
		}
		seq.Content = append(seq.Content, item)
	}
	return seq
}

func ApplyWriteFields(mapping *yaml.Node, w WriteFields) {
	by := strings.TrimSpace(w.By)
	if by == "" {
		by = "agent:ctm"
	}
	now := w.Now
	if now.IsZero() {
		now = time.Now().UTC()
	}
	if w.HasType {
		setKey(mapping, "type", stringNode(strings.TrimSpace(w.Type)))
	} else if findKey(mapping, "type") == nil {
		setKey(mapping, "type", stringNode("concept"))
	}
	if w.HasTitle {
		setKey(mapping, "title", stringNode(strings.TrimSpace(w.Title)))
	}
	if w.HasDescription {
		if desc := strings.TrimSpace(w.Description); desc != "" {
			setKey(mapping, "description", stringNode(desc))
		} else {
			removeKey(mapping, "description")
		}
	}
	if w.HasTags {
		if tags := CleanTags(w.Tags); len(tags) > 0 {
			setKey(mapping, "tags", stringsNode(tags))
		} else {
			removeKey(mapping, "tags")
		}
	}
	if w.HasResource {
		if res := strings.TrimSpace(w.Resource); res != "" {
			setKey(mapping, "resource", stringNode(res))
		} else {
			removeKey(mapping, "resource")
		}
	}
	if w.HasStatus {
		st := strings.TrimSpace(w.Status)
		if st != "" {
			setKey(mapping, "status", stringNode(st))
		} else {
			removeKey(mapping, "status")
		}
		if !strings.EqualFold(st, "deprecated") {
			removeKey(mapping, "superseded_by")
		}
	}
	if w.HasStaleAfter {
		if sa := strings.TrimSpace(w.StaleAfter); sa != "" {
			setKey(mapping, "stale_after", stringNode(sa))
		} else {
			removeKey(mapping, "stale_after")
		}
	}
	if w.HasSources {
		removeKey(mapping, "source")
		if sources := CleanSources(w.Sources); len(sources) > 0 {
			setKey(mapping, "sources", sourcesNode(sources))
		} else {
			removeKey(mapping, "sources")
		}
	}
	if len(w.Extra) > 0 {
		keys := make([]string, 0, len(w.Extra))
		for k := range w.Extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			setKey(mapping, k, anyNode(w.Extra[k]))
		}
	}
	for _, k := range w.UnsetExtra {
		removeKey(mapping, k)
	}
	if !w.Existed || w.HasContent() {
		setKey(mapping, "generated", ActorTimeNode(ActorTime{By: by, At: now.UTC().Format(time.RFC3339)}))
	}
	if w.Verify {
		ApplyVerify(mapping, by, now, "")
	}
}

func ApplyVerify(mapping *yaml.Node, by string, at time.Time, staleAfter string) {
	entry := ActorTimeNode(ActorTime{By: by, At: at.UTC().Format(time.RFC3339)})
	seq := &yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{entry}}
	setKey(mapping, "verified", seq)
	if staleAfter != "" {
		setKey(mapping, "stale_after", stringNode(staleAfter))
	}
}

func ApplyUnverify(mapping *yaml.Node) {
	removeKey(mapping, "verified")
}

func ApplyDeprecate(mapping *yaml.Node, supersededBy string) {
	setKey(mapping, "status", stringNode("deprecated"))
	if supersededBy != "" {
		setKey(mapping, "superseded_by", stringNode(supersededBy))
	}
}

func ApplyRestore(mapping *yaml.Node) {
	setKey(mapping, "status", stringNode("active"))
	removeKey(mapping, "superseded_by")
}
