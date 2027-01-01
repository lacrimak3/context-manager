package protocol

import "encoding/json"

func marshalJSON(v any) ([]byte, error)   { return json.Marshal(v) }
func unmarshalJSON(b []byte, v any) error { return json.Unmarshal(b, v) }

type ActorTime struct {
	By string `json:"by"`
	At string `json:"at"`
}

type SourceRef struct {
	ID           string `json:"id,omitempty"`
	Title        string `json:"title,omitempty"`
	Resource     string `json:"resource,omitempty"`
	LastModified string `json:"last_modified,omitempty"`
	Author       string `json:"author,omitempty"`
}

type ValidationIssue struct {
	Path     string `json:"path"`
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
}

type GuideDoc struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content,omitempty"`
}

type PluginMeta struct {
	Name  string    `json:"name"`
	Guide *GuideDoc `json:"guide,omitempty"`
}

type InspectResult struct {
	Plugin  string `json:"plugin"`
	Summary string `json:"summary,omitempty"`
	Data    any    `json:"data,omitempty"`
}

type Doc struct {
	Path         string            `json:"path"`
	Space        string            `json:"space"`
	IsIndex      bool              `json:"is_index,omitempty"`
	Title        string            `json:"title"`
	Links        []string          `json:"links,omitempty"`
	Meta         map[string]any    `json:"meta"`
	Lines        int               `json:"lines"`
	Base         string            `json:"base,omitempty"`
	MetaErr      string            `json:"meta_error,omitempty"`
	Type         string            `json:"type,omitempty"`
	Description  string            `json:"description,omitempty"`
	Tags         []string          `json:"tags,omitempty"`
	Resource     string            `json:"resource,omitempty"`
	Status       string            `json:"status,omitempty"`
	StaleAfter   string            `json:"stale_after,omitempty"`
	SupersededBy string            `json:"superseded_by,omitempty"`
	Generated    *ActorTime        `json:"generated,omitempty"`
	Verified     []ActorTime       `json:"verified,omitempty"`
	Sources      []SourceRef       `json:"sources,omitempty"`
	Trust        string            `json:"trust,omitempty"`
	Demoted      bool              `json:"demoted,omitempty"`
	Stale        bool              `json:"stale,omitempty"`
	Warnings     []ValidationIssue `json:"warnings,omitempty"`
	Source       string            `json:"source,omitempty"`
	Body         string            `json:"body,omitempty"`
}

type Neighbor struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Type        string `json:"type,omitempty"`
	Trust       string `json:"trust,omitempty"`
	Description string `json:"description,omitempty"`
}

type NeighborsResult struct {
	Path      string     `json:"path"`
	Outgoing  []Neighbor `json:"outgoing"`
	Backlinks []Neighbor `json:"backlinks"`
}

type DocDetail struct {
	Doc              *Doc            `json:"doc"`
	Space            string          `json:"space"`
	SupersededTarget string          `json:"superseded_target,omitempty"`
	Outgoing         []Neighbor      `json:"outgoing"`
	Backlinks        []Neighbor      `json:"backlinks"`
	Inspect          []InspectResult `json:"inspect,omitempty"`
	Editable         bool            `json:"editable"`
	EditReason       string          `json:"edit_reason,omitempty"`
}

func (d *DocDetail) BacklinkPaths() []string {
	out := make([]string, 0, len(d.Backlinks))
	for _, b := range d.Backlinks {
		out = append(out, b.Path)
	}
	return out
}

type DocInput struct {
	Type        Optional[string]      `json:"type"`
	Title       Optional[string]      `json:"title"`
	Description Optional[string]      `json:"description"`
	Body        Optional[string]      `json:"body"`
	Tags        Optional[[]string]    `json:"tags"`
	Resource    Optional[string]      `json:"resource"`
	Status      Optional[string]      `json:"status"`
	StaleAfter  Optional[string]      `json:"stale_after"`
	Sources     Optional[[]SourceRef] `json:"sources"`
	Meta        map[string]any        `json:"meta,omitempty"`
	UnsetMeta   []string              `json:"unset_meta,omitempty"`
	By          string                `json:"by"`
	Verify      bool                  `json:"verify"`
	Base        string                `json:"base"`
	Force       bool                  `json:"force,omitempty"`
}

type FolderEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Docs int    `json:"docs"`
}

type DocList struct {
	Path    string        `json:"path"`
	Folders []FolderEntry `json:"folders"`
	Docs    []*Doc        `json:"docs"`
}

type ListOptions struct {
	Scope     Scope               `json:"scope"`
	Dir       string              `json:"dir,omitempty"`
	Types     []string            `json:"types,omitempty"`
	Status    string              `json:"status,omitempty"`
	Tags      []string            `json:"tags,omitempty"`
	Meta      map[string][]string `json:"meta,omitempty"`
	Recursive bool                `json:"recursive,omitempty"`
	Trust     string              `json:"trust,omitempty"`
}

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

type EnrichedHit struct {
	Path            string           `json:"path"`
	Space           string           `json:"space"`
	Title           string           `json:"title"`
	Description     string           `json:"description,omitempty"`
	Type            string           `json:"type,omitempty"`
	Status          string           `json:"status,omitempty"`
	Tags            []string         `json:"tags,omitempty"`
	Line            int              `json:"line"`
	Snippet         string           `json:"snippet,omitempty"`
	Score           float64          `json:"score"`
	Trust           string           `json:"trust,omitempty"`
	VerifiedBy      string           `json:"verified_by,omitempty"`
	Demoted         bool             `json:"demoted,omitempty"`
	Stale           bool             `json:"stale,omitempty"`
	GraphBoost      float64          `json:"graph_boost,omitempty"`
	GraphExpanded   bool             `json:"graph_expanded,omitempty"`
	ViaEdges        []ViaEdge        `json:"via_edges,omitempty"`
	EpistemicAlerts []EpistemicAlert `json:"epistemic_alerts,omitempty"`
}

type EnrichedSearchResult struct {
	Items           []EnrichedHit    `json:"items"`
	Total           int              `json:"total"`
	Parsed          ParsedSearch     `json:"parsed"`
	ExpandHops      int              `json:"expand_hops,omitempty"`
	EpistemicAlerts []EpistemicAlert `json:"epistemic_alerts,omitempty"`
}

type SuggestOptions struct {
	Scope  Scope  `json:"scope"`
	Field  string `json:"field"`
	Key    string `json:"key,omitempty"`
	Prefix string `json:"prefix,omitempty"`
	Limit  int    `json:"limit,omitempty"`
}

type SuggestItem struct {
	Value string `json:"value"`
	Count int    `json:"count"`
}

type CommitEntry struct {
	ID      string   `json:"id"`
	At      int64    `json:"at"`
	Subject string   `json:"subject"`
	Body    string   `json:"body,omitempty"`
	Paths   []string `json:"paths"`
}

type DiffResult struct {
	Entry *CommitEntry `json:"entry,omitempty"`
	From  *CommitEntry `json:"from,omitempty"`
	To    *CommitEntry `json:"to,omitempty"`
	Diff  string       `json:"diff"`
}

type OverviewSpace struct {
	ID         string         `json:"id"`
	Docs       int            `json:"docs"`
	ByType     map[string]int `json:"by_type"`
	Attention  int            `json:"attention"`
	Unverified int            `json:"unverified"`
	Demoted    int            `json:"demoted"`
	Stale      int            `json:"stale"`
}

type Overview struct {
	Home       string          `json:"home"`
	Version    string          `json:"version"`
	OKFVersion string          `json:"okf_version"`
	Attention  int             `json:"attention"`
	Spaces     []OverviewSpace `json:"spaces"`
}

type TreeNode struct {
	Name     string      `json:"name"`
	Path     string      `json:"path"`
	Kind     string      `json:"kind"`
	Title    string      `json:"title,omitempty"`
	Type     string      `json:"type,omitempty"`
	Status   string      `json:"status,omitempty"`
	Trust    string      `json:"trust,omitempty"`
	Demoted  bool        `json:"demoted,omitempty"`
	DocCount int         `json:"doc_count,omitempty"`
	Children []*TreeNode `json:"children,omitempty"`
}

type WorkspaceTree struct {
	ID    string      `json:"id"`
	Nodes []*TreeNode `json:"nodes"`
}

type EntryDoc struct {
	Path  string `json:"path"`
	Title string `json:"title"`
	Body  string `json:"body"`
}

type Summary struct {
	Workspace       string    `json:"workspace"`
	Home            string    `json:"home"`
	IndexPath       string    `json:"index_path"`
	SharedIndexPath string    `json:"shared_index_path"`
	Entry           *EntryDoc `json:"entry,omitempty"`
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

type SkillUpdate struct {
	Source string `json:"source"`
	Kind   string `json:"kind"`
	Behind int    `json:"behind,omitempty"`
	Log    string `json:"log,omitempty"`
	Stat   string `json:"stat,omitempty"`
}

type AttentionReport struct {
	Items   []AttentionItem `json:"items"`
	Skills  []SkillUpdate   `json:"skills"`
	History []CommitEntry   `json:"history,omitempty"`
}

func (r *AttentionReport) Count() int { return len(r.Items) + len(r.Skills) }

type Skill struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Source      string `json:"source"`
	Description string `json:"description"`
	Path        string `json:"path"`
	Enabled     bool   `json:"enabled"`
	Problem     string `json:"problem,omitempty"`
}

type SkillSource struct {
	Name    string  `json:"name"`
	Kind    string  `json:"kind"`
	URL     string  `json:"url,omitempty"`
	Missing bool    `json:"missing,omitempty"`
	Skills  []Skill `json:"skills"`
}

type SkillEntry struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Kind    string `json:"kind"`
	Skill   *Skill `json:"skill,omitempty"`
	Skills  int    `json:"skills"`
	Enabled int    `json:"enabled"`
	Size    int64  `json:"size,omitempty"`
	URL     string `json:"url,omitempty"`
	Missing bool   `json:"missing,omitempty"`
	Update  string `json:"update,omitempty"`
}

type SkillFolder struct {
	Path    string       `json:"path"`
	Source  string       `json:"source,omitempty"`
	Own     bool         `json:"own"`
	URL     string       `json:"url,omitempty"`
	Missing bool         `json:"missing,omitempty"`
	Skill   *Skill       `json:"skill,omitempty"`
	Update  *SkillUpdate `json:"update,omitempty"`
	Entries []SkillEntry `json:"entries"`
	Skills  []Skill      `json:"skills"`
}

type SkillFile struct {
	Path     string         `json:"path"`
	Name     string         `json:"name"`
	Source   string         `json:"source"`
	Content  string         `json:"content,omitempty"`
	Binary   bool           `json:"binary,omitempty"`
	Markdown bool           `json:"markdown,omitempty"`
	Meta     map[string]any `json:"meta,omitempty"`
	Body     string         `json:"body,omitempty"`
}

type SkillForkResult struct {
	Path     string `json:"path"`
	Absolute string `json:"absolute_path"`
}

type SkillManifestEntry struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Files  map[string]string `json:"files"`
}

type SkillBundleItem struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Source string            `json:"source"`
	Files  map[string][]byte `json:"files"`
}

type PluginCallRequest struct {
	Plugin string              `json:"plugin"`
	Method string              `json:"method"`
	Action string              `json:"action"`
	Query  map[string][]string `json:"query,omitempty"`
	Body   []byte              `json:"body,omitempty"`
}

type PeerInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	Online     bool   `json:"online"`
	ActiveConn int    `json:"active_conn,omitempty"`
	CreatedAt  string `json:"created_at,omitempty"`
	LastSeenAt string `json:"last_seen_at,omitempty"`
	ExpiresAt  string `json:"expires_at,omitempty"`
}

type PairingKeyResult struct {
	Key       string `json:"key"`
	Kind      string `json:"kind"`
	Addr      string `json:"addr"`
	ExpiresAt string `json:"expires_at"`
	TTL       string `json:"ttl,omitempty"`
}

type ShareStatus struct {
	Sharing  bool   `json:"sharing"`
	Addr     string `json:"addr,omitempty"`
	Role     string `json:"role"`
	DeviceID string `json:"device_id,omitempty"`
}

const HostDeviceID = "host"

type SkillTargetOverride struct {
	Include []string `json:"include,omitempty"`
	Exclude []string `json:"exclude,omitempty"`
}

type DeviceSkillsConfig struct {
	Selected []string                       `json:"selected"`
	Targets  map[string]SkillTargetOverride `json:"targets,omitempty"`
}

type DeviceInfo struct {
	ID         string             `json:"id"`
	Name       string             `json:"name"`
	Kind       string             `json:"kind"`
	Online     bool               `json:"online"`
	Self       bool               `json:"self,omitempty"`
	LastSeenAt string             `json:"last_seen_at,omitempty"`
	Skills     DeviceSkillsConfig `json:"skills"`
}

type SkillSyncResult struct {
	Added          []string `json:"added"`
	Updated        []string `json:"updated"`
	Removed        []string `json:"removed"`
	Unchanged      []string `json:"unchanged"`
	Conflicts      []string `json:"conflicts"`
	SkippedTargets []string `json:"skipped_targets,omitempty"`
}

type DeviceSkillApplyRequest struct {
	DeviceID string             `json:"device_id,omitempty"`
	Skills   DeviceSkillsConfig `json:"skills"`
	Replace  bool               `json:"replace,omitempty"`
}

type DeviceSkillToggleRequest struct {
	DeviceID string   `json:"device_id,omitempty"`
	Patterns []string `json:"patterns"`
	Target   string   `json:"target,omitempty"`
	On       bool     `json:"on"`
	Replace  bool     `json:"replace,omitempty"`
}

type DeviceSkillCopyRequest struct {
	FromDeviceID string `json:"from_device_id"`
	ToDeviceID   string `json:"to_device_id"`
	Replace      bool   `json:"replace,omitempty"`
}

type DeviceSkillApplyResult struct {
	Device DeviceInfo      `json:"device"`
	Sync   SkillSyncResult `json:"sync"`
	Skills []Skill         `json:"skills,omitempty"`
}

type RemoteSkillSyncRequest struct {
	DeviceID        string               `json:"device_id"`
	Skills          DeviceSkillsConfig   `json:"skills"`
	Catalog         []SkillManifestEntry `json:"catalog"`
	Replace         bool                 `json:"replace,omitempty"`
	RequiredTargets []string             `json:"required_targets,omitempty"`
}

type BuiltinGuide struct {
	Setup          string `json:"setup"`
	SetupGlobal    string `json:"setup_global"`
	SetupWorkspace string `json:"setup_workspace"`
	StartGuide     string `json:"start_guide"`
	DistillGuide   string `json:"distill_guide"`
	CurateGuide    string `json:"curate_guide"`
	CorrectGuide   string `json:"correct_guide"`
}

type WriteDocRequest struct {
	Space string   `json:"space"`
	Path  string   `json:"path"`
	Input DocInput `json:"input"`
}

type UpdateDocRequest struct {
	Path  string   `json:"path"`
	Input DocInput `json:"input"`
}

type SaveRawDocRequest struct {
	Space   string `json:"space,omitempty"`
	Path    string `json:"path"`
	Content string `json:"content"`
	Base    string `json:"base"`
	By      string `json:"by"`
	Verify  bool   `json:"verify"`
	Force   bool   `json:"force,omitempty"`
}

type CreateDocRequest struct {
	Space  string         `json:"space"`
	Path   string         `json:"path"`
	Type   string         `json:"type"`
	Title  string         `json:"title"`
	Status string         `json:"status"`
	Body   string         `json:"body"`
	By     string         `json:"by"`
	Meta   map[string]any `json:"meta,omitempty"`
	Force  bool           `json:"force,omitempty"`
}

type VerifyDocRequest struct {
	Target     string `json:"target"`
	Space      string `json:"space"`
	By         string `json:"by"`
	StaleAfter string `json:"stale_after"`
	Reason     string `json:"reason"`
}

type TargetReasonRequest struct {
	Target       string `json:"target"`
	Space        string `json:"space"`
	SupersededBy string `json:"superseded_by,omitempty"`
	Reason       string `json:"reason"`
}

type SpacePathRequest struct {
	Space string `json:"space"`
	Path  string `json:"path"`
}

type HistoryRequest struct {
	Space string `json:"space"`
	Path  string `json:"path"`
	Limit int    `json:"limit"`
}

type DiffRequest struct {
	Path   string `json:"path,omitempty"`
	ID     string `json:"id,omitempty"`
	FromID string `json:"from_id,omitempty"`
	ToID   string `json:"to_id,omitempty"`
}

type ValidateRequest struct {
	Scope         Scope `json:"scope"`
	CheckDrift    bool  `json:"check_drift"`
	CheckMentions bool  `json:"check_mentions,omitempty"`
}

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

type DedupRequest struct {
	Keep   string `json:"keep"`
	Remove string `json:"remove"`
	Space  string `json:"space,omitempty"`
	Apply  bool   `json:"apply,omitempty"`
	By     string `json:"by,omitempty"`
}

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

type SkillSetRequest struct {
	Patterns []string `json:"patterns"`
	On       bool     `json:"on"`
	Replace  bool     `json:"replace"`
}

type SkillAddRequest struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

type SkillMoveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type SkillNewRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type SkillResolveRequest struct {
	Source string `json:"source"`
	Action string `json:"action"`
}

type IssuePairingKeyRequest struct {
	Kind string `json:"kind"`
	TTL  string `json:"ttl,omitempty"`
}
