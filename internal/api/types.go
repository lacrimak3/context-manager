package api

import "ctm/internal/core"

const (
	HostDeviceID       = core.HostDeviceID
	Version            = core.Version
	OKFVersion         = core.OKFVersion
	DefaultSearchLimit = core.DefaultSearchLimit
)

var (
	DefaultSkillTargetKeys      = core.DefaultSkillTargetKeys
	ParseScope                  = core.ParseScope
	ParseSpace                  = core.ParseSpace
	SpaceName                   = core.SpaceName
	SpaceRoot                   = core.SpaceRoot
	ValidateWorkspace           = core.ValidateWorkspace
	TrustBadge                  = core.TrustBadge
	NormalizeDeviceSkillsConfig = core.NormalizeDeviceSkillsConfig
	EffectiveTargetSkills       = core.EffectiveTargetSkills
	FormatStart                 = core.FormatStart
)

func Some[T any](v T) Optional[T] { return core.Some(v) }

type (
	Doc                  = core.Doc
	DocDetail            = core.DocDetail
	DocInput             = core.DocInput
	Scope                = core.Scope
	ActorTime            = core.ActorTime
	SourceRef            = core.SourceRef
	GuideDoc             = core.GuideDoc
	HelpPage             = core.HelpPage
	Skill                = core.Skill
	SkillSource          = core.SkillSource
	SkillUpdate          = core.SkillUpdate
	SkillFolder          = core.SkillFolder
	SkillFile            = core.SkillFile
	SkillForkResult      = core.SkillForkResult
	DeviceSkillsConfig   = core.DeviceSkillsConfig
	SkillTargetOverride  = core.SkillTargetOverride
	SkillManifestEntry   = core.SkillManifestEntry
	SkillBundleItem      = core.SkillBundleItem
	SkillUploadRequest   = core.SkillUploadRequest
	SearchOptions        = core.SearchOptions
	EnrichedSearchResult = core.EnrichedSearchResult
	EnrichedHit          = core.EnrichedHit
	SuggestOptions       = core.SuggestOptions
	SuggestItem          = core.SuggestItem
	ListOptions          = core.ListOptions
	DocList              = core.DocList
	TreeNode             = core.TreeNode
	FolderEntry          = core.FolderEntry
	CommitEntry          = core.CommitEntry
	ValidationIssue      = core.ValidationIssue
	CorrectRequest       = core.CorrectRequest
	CorrectPlan          = core.CorrectPlan
	DedupPlan            = core.DedupPlan
	BuiltinGuidesResult  = core.BuiltinGuidesResult
	Summary              = core.Summary
	NeighborsResult      = core.NeighborsResult
	Overview             = core.Overview
	Optional[T any]      = core.Optional[T]
)

type WorkspacesResult struct {
	Workspaces []string `json:"workspaces"`
}

type StartResult struct {
	Workspace string        `json:"workspace"`
	Command   string        `json:"command"`
	Summary   *core.Summary `json:"summary,omitempty"`
	Guide     string        `json:"guide"`
	Content   string        `json:"content"`
}

type GuidesResult struct {
	Guides []core.GuideDoc `json:"guides"`
}

type PluginHelp struct {
	Name        string          `json:"name"`
	Title       string          `json:"title,omitempty"`
	Description string          `json:"description,omitempty"`
	Guide       *core.GuideDoc  `json:"guide,omitempty"`
	Commands    []core.HelpPage `json:"commands,omitempty"`
}

type HelpResult struct {
	Pages      []core.HelpPage `json:"pages"`
	Setup      string          `json:"setup"`
	StartGuide string          `json:"start_guide"`
	Guides     []core.GuideDoc `json:"guides"`
	Plugins    []PluginHelp    `json:"plugins"`
}

type WriteDocRequest struct {
	Space string        `json:"space,omitempty"`
	Path  string        `json:"path"`
	Input core.DocInput `json:"input"`
}

type CreateDocRequest struct {
	Space  string         `json:"space"`
	Path   string         `json:"path,omitempty"`
	Type   string         `json:"type,omitempty"`
	Title  string         `json:"title,omitempty"`
	Status string         `json:"status,omitempty"`
	Body   string         `json:"body,omitempty"`
	By     string         `json:"by,omitempty"`
	Meta   map[string]any `json:"meta,omitempty"`
	Force  bool           `json:"force,omitempty"`
}

type UpdateDocRequest struct {
	Path string `json:"path"`
	core.DocInput
}

type SaveRawDocRequest struct {
	Space   string `json:"space,omitempty"`
	Path    string `json:"path"`
	Content string `json:"content"`
	Base    string `json:"base,omitempty"`
	By      string `json:"by,omitempty"`
	Verify  bool   `json:"verify,omitempty"`
	Force   bool   `json:"force,omitempty"`
}

type VerifyDocRequest struct {
	Target     string `json:"target,omitempty"`
	Path       string `json:"path,omitempty"`
	Space      string `json:"space,omitempty"`
	By         string `json:"by"`
	StaleAfter string `json:"stale_after,omitempty"`
	Reason     string `json:"reason,omitempty"`
}

type TargetReasonRequest struct {
	Target       string `json:"target,omitempty"`
	Path         string `json:"path,omitempty"`
	Space        string `json:"space,omitempty"`
	SupersededBy string `json:"superseded_by,omitempty"`
	Reason       string `json:"reason,omitempty"`
}

type SpacePathRequest struct {
	Space  string `json:"space,omitempty"`
	Path   string `json:"path"`
	Reason string `json:"reason,omitempty"`
}

type PathResult struct {
	Path string `json:"path"`
}

type SuggestResult struct {
	Items []core.SuggestItem `json:"items"`
}

type AttentionResult struct {
	Items   []core.AttentionItem   `json:"items"`
	Skills  []core.SkillUpdate     `json:"skills"`
	History []core.CommitEntry     `json:"history,omitempty"`
	Issues  []core.ValidationIssue `json:"issues,omitempty"`
}

type AttentionCountResult struct {
	Count int `json:"count"`
}

type ValidateRequest struct {
	Scope         core.Scope `json:"scope"`
	CheckDrift    bool       `json:"check_drift"`
	CheckMentions bool       `json:"check_mentions,omitempty"`
}

type ValidateResult struct {
	Issues []core.ValidationIssue `json:"issues"`
}

type SyncIndexesResult struct {
	Paths []string `json:"paths"`
}

type DedupRequest struct {
	Keep   string `json:"keep"`
	Remove string `json:"remove"`
	Space  string `json:"space,omitempty"`
	Apply  bool   `json:"apply,omitempty"`
	By     string `json:"by,omitempty"`
}

type HistoryResult struct {
	Entries []core.CommitEntry `json:"entries"`
}

type DiffResult struct {
	Entry *core.CommitEntry `json:"entry,omitempty"`
	From  *core.CommitEntry `json:"from,omitempty"`
	To    *core.CommitEntry `json:"to,omitempty"`
	Diff  string            `json:"diff"`
}

type RevertRequest struct {
	ID    string `json:"id"`
	Force bool   `json:"force,omitempty"`
}

type RevertResult struct {
	Entry *core.CommitEntry `json:"entry"`
}

type SkillsResult struct {
	DeviceID string             `json:"device_id"`
	Sources  []core.SkillSource `json:"sources"`
}

type SkillFoldersResult struct {
	Folders []string `json:"folders"`
}

type SkillUpdatesResult struct {
	Updates []core.SkillUpdate `json:"updates"`
}

type SkillManifestResult struct {
	Items []core.SkillManifestEntry `json:"items"`
}

type SkillBundleRequest struct {
	IDs []string `json:"ids"`
}

type SkillBundleResult struct {
	Items []core.SkillBundleItem `json:"items"`
}

type SkillNewRequest struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type SkillNewResult struct {
	Path     string `json:"path"`
	Absolute string `json:"absolute_path"`
}

type SkillMoveRequest struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type SkillForkRequest struct {
	ID       string `json:"id,omitempty"`
	Pattern  string `json:"pattern,omitempty"`
	DeviceID string `json:"device_id,omitempty"`
}

type SkillAddRequest struct {
	URL  string `json:"url"`
	Name string `json:"name,omitempty"`
}

type SkillSourceRequest struct {
	Source string `json:"source"`
}

type SkillResolveRequest struct {
	Source string `json:"source"`
	Action string `json:"action"`
}

type DeviceInfo struct {
	ID           string                  `json:"id"`
	Name         string                  `json:"name"`
	Kind         string                  `json:"kind"`
	Self         bool                    `json:"self,omitempty"`
	CreatedAt    string                  `json:"created_at,omitempty"`
	LastSeenAt   string                  `json:"last_seen_at,omitempty"`
	LastSyncedAt string                  `json:"last_synced_at,omitempty"`
	Skills       core.DeviceSkillsConfig `json:"skills"`
}

type DevicesResult struct {
	CallerDeviceID string             `json:"caller_device_id"`
	Devices        []DeviceInfo       `json:"devices"`
	Catalog        []core.SkillSource `json:"catalog"`
	DefaultTargets []string           `json:"default_targets"`
}

type DeviceSkillApplyRequest struct {
	DeviceID string                  `json:"device_id,omitempty"`
	Skills   core.DeviceSkillsConfig `json:"skills"`
}

type DeviceSkillToggleRequest struct {
	DeviceID string   `json:"device_id,omitempty"`
	Patterns []string `json:"patterns"`
	Target   string   `json:"target,omitempty"`
	On       bool     `json:"on"`
}

type DeviceSkillCopyRequest struct {
	FromDeviceID string `json:"from_device_id"`
	ToDeviceID   string `json:"to_device_id"`
}

type DeviceSkillApplyResult struct {
	Device DeviceInfo   `json:"device"`
	Skills []core.Skill `json:"skills,omitempty"`
}

type DeviceSyncedRequest struct {
	DeviceID string `json:"device_id,omitempty"`
	At       string `json:"at,omitempty"`
}

type IssueTicketRequest struct {
	TTL string `json:"ttl,omitempty"`
}

type PairExchangeRequest struct {
	Code string `json:"code"`
	Name string `json:"name,omitempty"`
}

type PeersResult struct {
	Peers []PeerInfo `json:"peers"`
}

type RevokePeerRequest struct {
	DeviceID string `json:"device_id,omitempty"`
	PeerID   string `json:"peer_id,omitempty"`
}

type RevokePeerResult struct {
	DeviceID string `json:"device_id"`
}
