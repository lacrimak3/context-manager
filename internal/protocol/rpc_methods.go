package protocol

import (
	"context"
	"encoding/json"
)

var _ Backend = (*RPCClient)(nil)

func (c *RPCClient) Info(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	return out, c.call(ctx, "info", nil, &out)
}

func (c *RPCClient) Overview(ctx context.Context) (*Overview, error) {
	var out Overview
	return &out, c.call(ctx, "overview", nil, &out)
}

func (c *RPCClient) Workspaces(ctx context.Context) ([]string, error) {
	var out []string
	return out, c.call(ctx, "workspaces", nil, &out)
}

func (c *RPCClient) WorkspaceTree(ctx context.Context, space string) (*WorkspaceTree, error) {
	var out WorkspaceTree
	return &out, c.call(ctx, "workspace.tree", map[string]string{"space": space}, &out)
}

func (c *RPCClient) Start(ctx context.Context, space string) (*Summary, error) {
	var out Summary
	return &out, c.call(ctx, "start", map[string]string{"space": space}, &out)
}

func (c *RPCClient) Revision(ctx context.Context) (string, error) {
	var out string
	return out, c.call(ctx, "revision", nil, &out)
}

func (c *RPCClient) BuiltinGuides(ctx context.Context, workspace string) (*BuiltinGuide, error) {
	var out BuiltinGuide
	return &out, c.call(ctx, "guides.builtin", map[string]string{"workspace": workspace}, &out)
}

func (c *RPCClient) List(ctx context.Context, opts ListOptions) (*DocList, error) {
	var out DocList
	return &out, c.call(ctx, "doc.list", opts, &out)
}

func (c *RPCClient) Read(ctx context.Context, target, space string) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.read", map[string]string{"target": target, "space": space}, &out)
}

func (c *RPCClient) ReadDetail(ctx context.Context, target, space string) (*DocDetail, error) {
	var out DocDetail
	return &out, c.call(ctx, "doc.detail", map[string]string{"target": target, "space": space}, &out)
}

func (c *RPCClient) Neighbors(ctx context.Context, target, space string) (*NeighborsResult, error) {
	var out NeighborsResult
	return &out, c.call(ctx, "doc.neighbors", map[string]string{"target": target, "space": space}, &out)
}

func (c *RPCClient) Search(ctx context.Context, opts SearchOptions) (EnrichedSearchResult, error) {
	var out EnrichedSearchResult
	return out, c.call(ctx, "doc.search", opts, &out)
}

func (c *RPCClient) Suggest(ctx context.Context, opts SuggestOptions) ([]SuggestItem, error) {
	var out []SuggestItem
	return out, c.call(ctx, "doc.suggest", opts, &out)
}

func (c *RPCClient) WriteDoc(ctx context.Context, req WriteDocRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.write", req, &out)
}

func (c *RPCClient) UpdateDoc(ctx context.Context, req UpdateDocRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.update", req, &out)
}

func (c *RPCClient) SaveRawDoc(ctx context.Context, req SaveRawDocRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.save_raw", req, &out)
}

func (c *RPCClient) CreateDoc(ctx context.Context, req CreateDocRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.create", req, &out)
}

func (c *RPCClient) VerifyDoc(ctx context.Context, req VerifyDocRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.verify", req, &out)
}

func (c *RPCClient) UnverifyDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.unverify", req, &out)
}

func (c *RPCClient) DeprecateDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.deprecate", req, &out)
}

func (c *RPCClient) RestoreDoc(ctx context.Context, req TargetReasonRequest) (*Doc, error) {
	var out Doc
	return &out, c.call(ctx, "doc.restore", req, &out)
}

func (c *RPCClient) DeleteDoc(ctx context.Context, req SpacePathRequest) (string, error) {
	var out string
	return out, c.call(ctx, "doc.delete", req, &out)
}

func (c *RPCClient) CreateFolder(ctx context.Context, req SpacePathRequest) (string, error) {
	var out string
	return out, c.call(ctx, "folder.create", req, &out)
}

func (c *RPCClient) DeleteFolder(ctx context.Context, req SpacePathRequest) (string, error) {
	var out string
	return out, c.call(ctx, "folder.delete", req, &out)
}

func (c *RPCClient) SyncIndexes(ctx context.Context) ([]string, error) {
	var out []string
	return out, c.call(ctx, "indexes.sync", nil, &out)
}

func (c *RPCClient) Validate(ctx context.Context, req ValidateRequest) ([]ValidationIssue, error) {
	var out []ValidationIssue
	return out, c.call(ctx, "validate", req, &out)
}

func (c *RPCClient) Attention(ctx context.Context, scope Scope) (*AttentionReport, error) {
	var out AttentionReport
	return &out, c.call(ctx, "attention", scope, &out)
}

func (c *RPCClient) Correct(ctx context.Context, req CorrectRequest) (*CorrectPlan, error) {
	var out CorrectPlan
	return &out, c.call(ctx, "doc.correct", req, &out)
}

func (c *RPCClient) Dedup(ctx context.Context, req DedupRequest) (*DedupPlan, error) {
	var out DedupPlan
	return &out, c.call(ctx, "doc.dedup", req, &out)
}

func (c *RPCClient) History(ctx context.Context, req HistoryRequest) ([]CommitEntry, error) {
	var out []CommitEntry
	return out, c.call(ctx, "history", req, &out)
}

func (c *RPCClient) CommitDiff(ctx context.Context, id string) (*DiffResult, error) {
	var out DiffResult
	return &out, c.call(ctx, "history.diff", map[string]string{"id": id}, &out)
}

func (c *RPCClient) DocCommitDiff(ctx context.Context, path, id string) (*DiffResult, error) {
	var out DiffResult
	return &out, c.call(ctx, "history.doc_diff", DiffRequest{Path: path, ID: id}, &out)
}

func (c *RPCClient) DocRangeDiff(ctx context.Context, path, fromID, toID string) (*DiffResult, error) {
	var out DiffResult
	return &out, c.call(ctx, "history.doc_range_diff", DiffRequest{Path: path, FromID: fromID, ToID: toID}, &out)
}

func (c *RPCClient) RevertCommit(ctx context.Context, id string, force bool) (*CommitEntry, error) {
	var out CommitEntry
	return &out, c.call(ctx, "history.revert", struct {
		ID    string `json:"id"`
		Force bool   `json:"force,omitempty"`
	}{ID: id, Force: force}, &out)
}

func (c *RPCClient) PluginsMeta(ctx context.Context) ([]PluginMeta, error) {
	var out []PluginMeta
	return out, c.call(ctx, "plugins.meta", nil, &out)
}

func (c *RPCClient) Guides(ctx context.Context) ([]GuideDoc, error) {
	var out []GuideDoc
	return out, c.call(ctx, "plugins.guides", nil, &out)
}

func (c *RPCClient) Guide(ctx context.Context, name string) (GuideDoc, bool, error) {
	var out struct {
		Guide GuideDoc `json:"guide"`
		Found bool     `json:"found"`
	}
	err := c.call(ctx, "plugins.guide", map[string]string{"name": name}, &out)
	return out.Guide, out.Found, err
}

func (c *RPCClient) PluginCall(ctx context.Context, req PluginCallRequest) (json.RawMessage, error) {
	var out json.RawMessage
	return out, c.call(ctx, "plugins.call", req, &out)
}

func (c *RPCClient) Skills(ctx context.Context) ([]SkillSource, error) {
	var out []SkillSource
	return out, c.call(ctx, "skills.list", nil, &out)
}

func (c *RPCClient) SkillBrowse(ctx context.Context, path string) (*SkillFolder, error) {
	var out SkillFolder
	return &out, c.call(ctx, "skills.browse", map[string]string{"path": path}, &out)
}

func (c *RPCClient) ReadSkillFile(ctx context.Context, path string) (*SkillFile, error) {
	var out SkillFile
	return &out, c.call(ctx, "skills.file", map[string]string{"path": path}, &out)
}

func (c *RPCClient) SkillFolders(ctx context.Context) ([]string, error) {
	var out []string
	return out, c.call(ctx, "skills.folders", nil, &out)
}

func (c *RPCClient) SkillMkdir(ctx context.Context, path string) error {
	return c.call(ctx, "skills.mkdir", map[string]string{"path": path}, nil)
}

func (c *RPCClient) SkillRmdir(ctx context.Context, path string) error {
	return c.call(ctx, "skills.rmdir", map[string]string{"path": path}, nil)
}

func (c *RPCClient) SkillMove(ctx context.Context, from, to string) (string, error) {
	var out string
	return out, c.call(ctx, "skills.move", SkillMoveRequest{From: from, To: to}, &out)
}

func (c *RPCClient) SkillNew(ctx context.Context, name, description string) (string, error) {
	var out string
	return out, c.call(ctx, "skills.new", SkillNewRequest{Name: name, Description: description}, &out)
}

func (c *RPCClient) SkillFork(ctx context.Context, pattern string) (SkillForkResult, error) {
	var out SkillForkResult
	return out, c.call(ctx, "skills.fork", map[string]string{"pattern": pattern}, &out)
}

func (c *RPCClient) SkillSet(ctx context.Context, patterns []string, on, replace bool) ([]Skill, error) {
	var out []Skill
	return out, c.call(ctx, "skills.set", SkillSetRequest{Patterns: patterns, On: on, Replace: replace}, &out)
}

func (c *RPCClient) SkillAdd(ctx context.Context, url, name string) (*SkillSource, error) {
	var out SkillSource
	return &out, c.call(ctx, "skills.add", SkillAddRequest{URL: url, Name: name}, &out)
}

func (c *RPCClient) SkillRemove(ctx context.Context, source string) error {
	return c.call(ctx, "skills.remove", map[string]string{"source": source}, nil)
}

func (c *RPCClient) SkillFetch(ctx context.Context, source string) ([]SkillUpdate, error) {
	var out []SkillUpdate
	return out, c.call(ctx, "skills.fetch", map[string]string{"source": source}, &out)
}

func (c *RPCClient) SkillUpdates(ctx context.Context) ([]SkillUpdate, error) {
	var out []SkillUpdate
	return out, c.call(ctx, "skills.updates", nil, &out)
}

func (c *RPCClient) SkillDiff(ctx context.Context, source string) (string, error) {
	var out string
	return out, c.call(ctx, "skills.diff", map[string]string{"source": source}, &out)
}

func (c *RPCClient) SkillResolve(ctx context.Context, source, action string) error {
	return c.call(ctx, "skills.resolve", SkillResolveRequest{Source: source, Action: action}, nil)
}

func (c *RPCClient) SkillManifest(ctx context.Context) ([]SkillManifestEntry, error) {
	var out []SkillManifestEntry
	return out, c.call(ctx, "skills.manifest", nil, &out)
}

func (c *RPCClient) SkillBundle(ctx context.Context, ids []string) ([]SkillBundleItem, error) {
	var out []SkillBundleItem
	return out, c.call(ctx, "skills.bundle", map[string][]string{"ids": ids}, &out)
}

func (c *RPCClient) ListDevices(ctx context.Context) ([]DeviceInfo, error) {
	var out []DeviceInfo
	return out, c.call(ctx, "devices.list", nil, &out)
}

func (c *RPCClient) DeviceSkills(ctx context.Context, deviceID string) (*DeviceInfo, error) {
	var out DeviceInfo
	return &out, c.call(ctx, "devices.skills", map[string]string{"device_id": deviceID}, &out)
}

func (c *RPCClient) ApplyDeviceSkills(ctx context.Context, req DeviceSkillApplyRequest) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	return &out, c.call(ctx, "devices.skill_apply", req, &out)
}

func (c *RPCClient) ToggleDeviceSkills(ctx context.Context, req DeviceSkillToggleRequest) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	return &out, c.call(ctx, "devices.skill_toggle", req, &out)
}

func (c *RPCClient) CopyDeviceSkills(ctx context.Context, req DeviceSkillCopyRequest) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	return &out, c.call(ctx, "devices.skill_copy", req, &out)
}

func (c *RPCClient) ShareStatus(ctx context.Context) (*ShareStatus, error) {
	var out ShareStatus
	return &out, c.call(ctx, "share.status", nil, &out)
}

func (c *RPCClient) StartSharing(ctx context.Context) (*ShareStatus, error) {
	var out ShareStatus
	return &out, c.call(ctx, "share.start", nil, &out)
}

func (c *RPCClient) StopSharing(ctx context.Context) (*ShareStatus, error) {
	var out ShareStatus
	return &out, c.call(ctx, "share.stop", nil, &out)
}

func (c *RPCClient) IssuePairingKey(ctx context.Context, req IssuePairingKeyRequest) (*PairingKeyResult, error) {
	var out PairingKeyResult
	return &out, c.call(ctx, "peers.issue_key", req, &out)
}

func (c *RPCClient) ListPeers(ctx context.Context) ([]PeerInfo, error) {
	var out []PeerInfo
	return out, c.call(ctx, "peers.list", nil, &out)
}

func (c *RPCClient) RevokePeer(ctx context.Context, peerID string) error {
	return c.call(ctx, "peers.revoke", map[string]string{"peer_id": peerID}, nil)
}
