package protocol

import (
	"context"
	"encoding/json"
)

type Backend interface {
	Info(ctx context.Context) (map[string]any, error)
	Overview(ctx context.Context) (*Overview, error)
	Workspaces(ctx context.Context) ([]string, error)
	WorkspaceTree(ctx context.Context, space string) (*WorkspaceTree, error)
	Start(ctx context.Context, space string) (*Summary, error)
	Revision(ctx context.Context) (string, error)
	BuiltinGuides(ctx context.Context, workspace string) (*BuiltinGuide, error)

	List(ctx context.Context, opts ListOptions) (*DocList, error)
	Read(ctx context.Context, target, space string) (*Doc, error)
	ReadDetail(ctx context.Context, target, space string) (*DocDetail, error)
	Neighbors(ctx context.Context, target, space string) (*NeighborsResult, error)
	Search(ctx context.Context, opts SearchOptions) (EnrichedSearchResult, error)
	Suggest(ctx context.Context, opts SuggestOptions) ([]SuggestItem, error)

	WriteDoc(ctx context.Context, req WriteDocRequest) (*Doc, error)
	UpdateDoc(ctx context.Context, req UpdateDocRequest) (*Doc, error)
	SaveRawDoc(ctx context.Context, req SaveRawDocRequest) (*Doc, error)
	CreateDoc(ctx context.Context, req CreateDocRequest) (*Doc, error)
	VerifyDoc(ctx context.Context, req VerifyDocRequest) (*Doc, error)
	UnverifyDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error)
	DeprecateDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error)
	RestoreDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error)
	DeleteDoc(ctx context.Context, req SpacePathRequest) (string, error)
	CreateFolder(ctx context.Context, req SpacePathRequest) (string, error)
	DeleteFolder(ctx context.Context, req SpacePathRequest) (string, error)
	SyncIndexes(ctx context.Context) ([]string, error)
	Validate(ctx context.Context, req ValidateRequest) ([]ValidationIssue, error)
	Attention(ctx context.Context, scope Scope) (*AttentionReport, error)
	Correct(ctx context.Context, req CorrectRequest) (*CorrectPlan, error)
	Dedup(ctx context.Context, req DedupRequest) (*DedupPlan, error)

	History(ctx context.Context, req HistoryRequest) ([]CommitEntry, error)
	CommitDiff(ctx context.Context, id string) (*DiffResult, error)
	DocCommitDiff(ctx context.Context, path, id string) (*DiffResult, error)
	DocRangeDiff(ctx context.Context, path, fromID, toID string) (*DiffResult, error)
	RevertCommit(ctx context.Context, id string, force bool) (*CommitEntry, error)

	PluginsMeta(ctx context.Context) ([]PluginMeta, error)
	Guides(ctx context.Context) ([]GuideDoc, error)
	Guide(ctx context.Context, name string) (GuideDoc, bool, error)
	PluginCall(ctx context.Context, req PluginCallRequest) (json.RawMessage, error)

	Skills(ctx context.Context) ([]SkillSource, error)
	SkillBrowse(ctx context.Context, path string) (*SkillFolder, error)
	ReadSkillFile(ctx context.Context, path string) (*SkillFile, error)
	SkillFolders(ctx context.Context) ([]string, error)
	SkillMkdir(ctx context.Context, path string) error
	SkillRmdir(ctx context.Context, path string) error
	SkillMove(ctx context.Context, from, to string) (string, error)
	SkillNew(ctx context.Context, name, description string) (string, error)
	SkillFork(ctx context.Context, pattern string) (SkillForkResult, error)
	SkillSet(ctx context.Context, patterns []string, on, replace bool) ([]Skill, error)
	SkillAdd(ctx context.Context, url, name string) (*SkillSource, error)
	SkillRemove(ctx context.Context, source string) error
	SkillFetch(ctx context.Context, source string) ([]SkillUpdate, error)
	SkillUpdates(ctx context.Context) ([]SkillUpdate, error)
	SkillDiff(ctx context.Context, source string) (string, error)
	SkillResolve(ctx context.Context, source, action string) error
	SkillManifest(ctx context.Context) ([]SkillManifestEntry, error)
	SkillBundle(ctx context.Context, ids []string) ([]SkillBundleItem, error)
	ListDevices(ctx context.Context) ([]DeviceInfo, error)
	DeviceSkills(ctx context.Context, deviceID string) (*DeviceInfo, error)
	ApplyDeviceSkills(ctx context.Context, req DeviceSkillApplyRequest) (*DeviceSkillApplyResult, error)
	ToggleDeviceSkills(ctx context.Context, req DeviceSkillToggleRequest) (*DeviceSkillApplyResult, error)
	CopyDeviceSkills(ctx context.Context, req DeviceSkillCopyRequest) (*DeviceSkillApplyResult, error)

	ShareStatus(ctx context.Context) (*ShareStatus, error)
	StartSharing(ctx context.Context) (*ShareStatus, error)
	StopSharing(ctx context.Context) (*ShareStatus, error)
	IssuePairingKey(ctx context.Context, req IssuePairingKeyRequest) (*PairingKeyResult, error)
	ListPeers(ctx context.Context) ([]PeerInfo, error)
	RevokePeer(ctx context.Context, peerID string) error

	SubscribeRevision(ctx context.Context) (<-chan string, error)
	Close() error
}

type LocalSkillSyncSetter interface {
	SetLocalSkillSyncer(fn func(ctx context.Context, req RemoteSkillSyncRequest) (*SkillSyncResult, error))
}
