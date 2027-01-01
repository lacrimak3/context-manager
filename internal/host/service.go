package host

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"ctm/internal/core"
	"ctm/internal/protocol"
)

type ShareController interface {
	Start(ctx context.Context, svc *Service) (string, error)
	Stop() error
	Addr() string
	Running() bool
}

type Service struct {
	Home  core.Home
	Peers *PeerManager
	Share ShareController

	eventsMu      sync.Mutex
	subs          map[chan string]struct{}
	watcherActive bool
	lastRev       string

	shareMu      sync.Mutex
	localSyncMu  sync.RWMutex
	localSyncer  func(ctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error)
	deviceMuLock sync.Mutex
	deviceMu     map[string]*sync.Mutex
}

var (
	_ protocol.Backend              = (*Service)(nil)
	_ protocol.LocalSkillSyncSetter = (*Service)(nil)
)

func (s *Service) SetLocalSkillSyncer(fn func(ctx context.Context, req protocol.RemoteSkillSyncRequest) (*protocol.SkillSyncResult, error)) {
	s.localSyncMu.Lock()
	s.localSyncer = fn
	s.localSyncMu.Unlock()
}

func (s *Service) lockDevice(deviceID string) func() {
	s.deviceMuLock.Lock()
	if s.deviceMu == nil {
		s.deviceMu = map[string]*sync.Mutex{}
	}
	mu := s.deviceMu[deviceID]
	if mu == nil {
		mu = &sync.Mutex{}
		s.deviceMu[deviceID] = mu
	}
	s.deviceMuLock.Unlock()
	mu.Lock()
	return mu.Unlock
}

func NewService(h core.Home) *Service {
	stateDir := filepath.Join(h.Dir, ".ctm")
	return &Service{
		Home:  h,
		Peers: NewPeerManager(stateDir, h.Lock),
		subs:  map[chan string]struct{}{},
	}
}

func (s *Service) WithShareController(sc ShareController) *Service {
	s.Share = sc
	return s
}

func (s *Service) Close() error {
	s.shareMu.Lock()
	sc := s.Share
	s.shareMu.Unlock()
	if sc != nil && sc.Running() {
		return sc.Stop()
	}
	return nil
}

func (s *Service) notifyRevision() {
	rev := s.Home.Revision()
	if rev == "" {
		return
	}
	s.eventsMu.Lock()
	changed := rev != s.lastRev
	s.lastRev = rev
	if changed {
		for ch := range s.subs {
			select {
			case ch <- rev:
			default:
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- rev:
				default:
				}
			}
		}
	}
	s.eventsMu.Unlock()
}

func (s *Service) ensureWatcherLocked() {
	if s.watcherActive {
		return
	}
	s.watcherActive = true
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			s.eventsMu.Lock()
			active := len(s.subs) > 0
			if !active {
				s.watcherActive = false
				s.eventsMu.Unlock()
				return
			}
			s.eventsMu.Unlock()
			s.notifyRevision()
		}
	}()
}

func (s *Service) SubscribeRevision(ctx context.Context) (<-chan string, error) {
	ch := make(chan string, 4)
	rev := s.Home.Revision()
	s.eventsMu.Lock()
	if s.subs == nil {
		s.subs = map[chan string]struct{}{}
	}
	s.subs[ch] = struct{}{}
	if rev != "" {
		s.lastRev = rev
	}
	s.ensureWatcherLocked()
	s.eventsMu.Unlock()

	go func() {
		<-ctx.Done()
		s.eventsMu.Lock()
		if _, ok := s.subs[ch]; ok {
			delete(s.subs, ch)
			close(ch)
		}
		s.eventsMu.Unlock()
	}()
	return ch, nil
}

func (s *Service) Info(context.Context) (map[string]any, error) {
	return s.Home.Info(), nil
}

func (s *Service) Overview(context.Context) (*protocol.Overview, error) {
	ov, err := s.Home.Overview()
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.Overview](ov)
}

func (s *Service) Workspaces(context.Context) ([]string, error) {
	ws, err := s.Home.Workspaces()
	return ws, toProtocolError(err)
}

func (s *Service) WorkspaceTree(_ context.Context, space string) (*protocol.WorkspaceTree, error) {
	tr, err := s.Home.WorkspaceTree(space)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.WorkspaceTree{
		ID:    tr.ID,
		Nodes: toProtocolTreeNodes(tr.Nodes),
	}, nil
}

func (s *Service) Start(_ context.Context, space string) (*protocol.Summary, error) {
	sum, err := s.Home.Start(space)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.Summary](sum)
}

func (s *Service) Revision(context.Context) (string, error) {
	return s.Home.Revision(), nil
}

func (s *Service) BuiltinGuides(_ context.Context, workspace string) (*protocol.BuiltinGuide, error) {
	return &protocol.BuiltinGuide{
		Setup:          core.Setup(),
		SetupGlobal:    core.SetupGlobal(),
		SetupWorkspace: core.SetupWorkspace(),
		StartGuide:     core.Guide("start", workspace),
		DistillGuide:   core.DistillGuide(workspace),
		CurateGuide:    core.CurateGuide(workspace),
		CorrectGuide:   core.CorrectGuide(workspace),
	}, nil
}

func (s *Service) List(_ context.Context, opts protocol.ListOptions) (*protocol.DocList, error) {
	res, err := s.Home.ListWithTrust(core.ListOptions{
		Scope:     toCoreScope(opts.Scope),
		Dir:       opts.Dir,
		Types:     opts.Types,
		Status:    opts.Status,
		Tags:      opts.Tags,
		Meta:      opts.Meta,
		Recursive: opts.Recursive,
	}, opts.Trust)
	if err != nil {
		return nil, toProtocolError(err)
	}
	folders := make([]protocol.FolderEntry, len(res.Folders))
	for i, f := range res.Folders {
		folders[i] = protocol.FolderEntry{Path: f.Path, Name: f.Name, Docs: f.Docs}
	}
	docs := make([]*protocol.Doc, len(res.Docs))
	for i, d := range res.Docs {
		docs[i] = toProtocolDoc(d)
	}
	return &protocol.DocList{Path: res.Path, Folders: folders, Docs: docs}, nil
}

func (s *Service) Read(_ context.Context, target, space string) (*protocol.Doc, error) {
	d, err := s.Home.Read(target, space)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return toProtocolDoc(d), nil
}

func (s *Service) ReadDetail(_ context.Context, target, space string) (*protocol.DocDetail, error) {
	det, err := s.Home.ReadDetail(target, space)
	if err != nil {
		return nil, toProtocolError(err)
	}
	inspect := make([]protocol.InspectResult, len(det.Inspect))
	for i, ins := range det.Inspect {
		inspect[i] = protocol.InspectResult{Plugin: ins.Plugin, Summary: ins.Summary, Data: ins.Data}
	}
	return &protocol.DocDetail{
		Doc:              toProtocolDoc(det.Doc),
		Space:            det.Space,
		SupersededTarget: det.SupersededTarget,
		Outgoing:         toProtocolNeighbors(det.Outgoing),
		Backlinks:        toProtocolNeighbors(det.Backlinks),
		Inspect:          inspect,
		Editable:         det.Editable,
		EditReason:       det.EditReason,
	}, nil
}

func (s *Service) Neighbors(_ context.Context, target, space string) (*protocol.NeighborsResult, error) {
	nb, err := s.Home.Neighbors(target, space)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.NeighborsResult{
		Path:      nb.Path,
		Outgoing:  toProtocolNeighbors(nb.Outgoing),
		Backlinks: toProtocolNeighbors(nb.Backlinks),
	}, nil
}

func (s *Service) Search(_ context.Context, opts protocol.SearchOptions) (protocol.EnrichedSearchResult, error) {
	res, err := s.Home.Search(core.SearchOptions{
		Query:             opts.Query,
		Scope:             toCoreScope(opts.Scope),
		Types:             opts.Types,
		Trust:             opts.Trust,
		Tags:              opts.Tags,
		Status:            opts.Status,
		Meta:              opts.Meta,
		MetaExists:        opts.MetaExists,
		IncludeDone:       opts.IncludeDone,
		IncludeDeprecated: opts.IncludeDeprecated,
		Limit:             opts.Limit,
		AllTerms:          opts.AllTerms,
		ExpandHops:        opts.ExpandHops,
	})
	if err != nil {
		return protocol.EnrichedSearchResult{}, toProtocolError(err)
	}
	return jsonClone[protocol.EnrichedSearchResult](res)
}

func (s *Service) Suggest(_ context.Context, opts protocol.SuggestOptions) ([]protocol.SuggestItem, error) {
	items, err := s.Home.Suggest(core.SuggestOptions{
		Scope:  toCoreScope(opts.Scope),
		Field:  opts.Field,
		Key:    opts.Key,
		Prefix: opts.Prefix,
		Limit:  opts.Limit,
	})
	if err != nil {
		return nil, toProtocolError(err)
	}
	out := make([]protocol.SuggestItem, len(items))
	for i, it := range items {
		out[i] = protocol.SuggestItem{Value: it.Value, Count: it.Count}
	}
	return out, nil
}

func (s *Service) WriteDoc(_ context.Context, req protocol.WriteDocRequest) (*protocol.Doc, error) {
	doc, err := s.Home.WriteDoc(req.Space, req.Path, toCoreDocInput(req.Input))
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) UpdateDoc(_ context.Context, req protocol.UpdateDocRequest) (*protocol.Doc, error) {
	doc, err := s.Home.UpdateDoc(req.Path, toCoreDocInput(req.Input))
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) SaveRawDoc(_ context.Context, req protocol.SaveRawDocRequest) (*protocol.Doc, error) {
	var (
		doc *core.Doc
		err error
	)
	trimmedPath := strings.TrimPrefix(strings.TrimSpace(req.Path), "./")
	if req.Space != "" || !strings.HasPrefix(trimmedPath, core.KnowledgeRoot+"/") {
		doc, err = s.Home.WriteRawDocWithForce(req.Space, req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
	} else {
		doc, err = s.Home.SaveRawDocWithForce(req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
	}
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) CreateDoc(_ context.Context, req protocol.CreateDocRequest) (*protocol.Doc, error) {
	doc, err := s.Home.CreateDocWithForce(req.Space, req.Path, req.Type, req.Title, req.Status, req.Body, req.By, req.Meta, req.Force)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) VerifyDoc(_ context.Context, req protocol.VerifyDocRequest) (*protocol.Doc, error) {
	doc, err := s.Home.VerifyDoc(req.Target, req.Space, req.By, req.StaleAfter, req.Reason)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) UnverifyDoc(_ context.Context, req protocol.TargetReasonRequest) (*protocol.Doc, error) {
	doc, err := s.Home.UnverifyDoc(req.Target, req.Space, req.Reason)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) DeprecateDoc(_ context.Context, req protocol.TargetReasonRequest) (*protocol.Doc, error) {
	doc, err := s.Home.DeprecateDoc(req.Target, req.Space, req.SupersededBy, req.Reason)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) RestoreDoc(_ context.Context, req protocol.TargetReasonRequest) (*protocol.Doc, error) {
	doc, err := s.Home.RestoreDoc(req.Target, req.Space, req.Reason)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolDoc(doc), nil
}

func (s *Service) DeleteDoc(_ context.Context, req protocol.SpacePathRequest) (string, error) {
	rel, err := s.Home.DeleteDoc(req.Path, req.Space, "")
	if err != nil {
		return "", toProtocolError(err)
	}
	s.notifyRevision()
	return rel, nil
}

func (s *Service) CreateFolder(_ context.Context, req protocol.SpacePathRequest) (string, error) {
	rel, err := s.Home.CreateFolder(req.Space, req.Path)
	if err != nil {
		return "", toProtocolError(err)
	}
	s.notifyRevision()
	return rel, nil
}

func (s *Service) DeleteFolder(_ context.Context, req protocol.SpacePathRequest) (string, error) {
	rel, err := s.Home.DeleteFolder(req.Path, req.Space, "")
	if err != nil {
		return "", toProtocolError(err)
	}
	s.notifyRevision()
	return rel, nil
}

func (s *Service) SyncIndexes(context.Context) ([]string, error) {
	synced, err := s.Home.SyncIndexes()
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return synced, nil
}

func (s *Service) Validate(_ context.Context, req protocol.ValidateRequest) ([]protocol.ValidationIssue, error) {
	issues, err := s.Home.ValidateWithOptions(toCoreScope(req.Scope), req.CheckDrift, req.CheckMentions)
	if err != nil {
		return nil, toProtocolError(err)
	}
	out := toProtocolIssues(issues)
	if out == nil {
		out = []protocol.ValidationIssue{}
	}
	return out, nil
}

func (s *Service) Attention(_ context.Context, scope protocol.Scope) (*protocol.AttentionReport, error) {
	rep, err := s.Home.Attention(toCoreScope(scope))
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.AttentionReport](rep)
}

func (s *Service) Correct(_ context.Context, req protocol.CorrectRequest) (*protocol.CorrectPlan, error) {
	plan, err := s.Home.Correct(core.CorrectRequest{
		Stale:       req.Stale,
		Replacement: req.Replacement,
		Target:      req.Target,
		Space:       req.Space,
		Scope:       toCoreScope(req.Scope),
		Apply:       req.Apply,
		By:          req.By,
	})
	if err != nil {
		return nil, toProtocolError(err)
	}
	if plan.Applied {
		s.notifyRevision()
	}
	return jsonClone[*protocol.CorrectPlan](plan)
}

func (s *Service) Dedup(_ context.Context, req protocol.DedupRequest) (*protocol.DedupPlan, error) {
	plan, err := s.Home.Dedup(req.Keep, req.Remove, req.Space, req.Apply, req.By)
	if err != nil {
		return nil, toProtocolError(err)
	}
	if plan.Applied {
		s.notifyRevision()
	}
	return jsonClone[*protocol.DedupPlan](plan)
}

func (s *Service) History(_ context.Context, req protocol.HistoryRequest) ([]protocol.CommitEntry, error) {
	entries, err := s.Home.History(req.Space, req.Path, req.Limit)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return toProtocolCommits(entries), nil
}

func (s *Service) CommitDiff(_ context.Context, id string) (*protocol.DiffResult, error) {
	entry, diff, err := s.Home.CommitDiff(id)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.DiffResult{Entry: toProtocolCommit(entry), Diff: diff}, nil
}

func (s *Service) DocCommitDiff(_ context.Context, path, id string) (*protocol.DiffResult, error) {
	entry, diff, err := s.Home.DocCommitDiff(path, id)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.DiffResult{Entry: toProtocolCommit(entry), Diff: diff}, nil
}

func (s *Service) DocRangeDiff(_ context.Context, path, fromID, toID string) (*protocol.DiffResult, error) {
	fromEntry, toEntry, diff, err := s.Home.DocRangeDiff(path, fromID, toID)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.DiffResult{From: toProtocolCommit(fromEntry), To: toProtocolCommit(toEntry), Diff: diff}, nil
}

func (s *Service) RevertCommit(_ context.Context, id string, force bool) (*protocol.CommitEntry, error) {
	entry, err := s.Home.RevertCommit(id, force)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return toProtocolCommit(entry), nil
}

func (s *Service) PluginsMeta(context.Context) ([]protocol.PluginMeta, error) {
	plugins := s.Home.Plugins.Plugins()
	out := make([]protocol.PluginMeta, 0, len(plugins))
	for _, p := range plugins {
		g := p.Guide()
		if g.Name == "" {
			g.Name = p.Name()
		}
		meta := protocol.PluginMeta{Name: p.Name()}
		if g.Content != "" || g.Title != "" {
			meta.Guide = &protocol.GuideDoc{
				Name:        g.Name,
				Title:       g.Title,
				Description: g.Description,
				Content:     g.Content,
			}
		}
		out = append(out, meta)
	}
	return out, nil
}

func (s *Service) Guides(context.Context) ([]protocol.GuideDoc, error) {
	guides := s.Home.Plugins.Guides()
	out := make([]protocol.GuideDoc, len(guides))
	for i, g := range guides {
		out[i] = protocol.GuideDoc{Name: g.Name, Title: g.Title, Description: g.Description, Content: g.Content}
	}
	return out, nil
}

func (s *Service) Guide(_ context.Context, name string) (protocol.GuideDoc, bool, error) {
	g, ok := s.Home.Plugins.Guide(name)
	if !ok {
		return protocol.GuideDoc{}, false, nil
	}
	return protocol.GuideDoc{Name: g.Name, Title: g.Title, Description: g.Description, Content: g.Content}, true, nil
}

func (s *Service) PluginCall(_ context.Context, req protocol.PluginCallRequest) (json.RawMessage, error) {
	p := s.Home.Plugins.ByName(req.Plugin)
	wp, ok := p.(core.WebPlugin)
	if !ok {
		return nil, protocol.ErrNotFound
	}
	q := url.Values(req.Query)
	res, err := wp.HandleWeb(s.Home, core.WebRequest{
		Method: req.Method,
		Action: req.Action,
		Query:  q.Get,
		Body:   req.Body,
	})
	if err != nil {
		return nil, toProtocolError(err)
	}
	raw, err := json.Marshal(res)
	if err != nil {
		return nil, toProtocolError(err)
	}
	if req.Method == "POST" {
		s.notifyRevision()
	}
	return raw, nil
}

func (s *Service) Skills(context.Context) ([]protocol.SkillSource, error) {
	sources, err := s.Home.Skills()
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[[]protocol.SkillSource](sources)
}

func (s *Service) SkillBrowse(_ context.Context, path string) (*protocol.SkillFolder, error) {
	folder, err := s.Home.SkillBrowse(path)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.SkillFolder](folder)
}

func (s *Service) ReadSkillFile(_ context.Context, path string) (*protocol.SkillFile, error) {
	file, err := s.Home.ReadSkillFile(path)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.SkillFile](file)
}

func (s *Service) SkillFolders(context.Context) ([]string, error) {
	folders, err := s.Home.SkillFolders()
	return folders, toProtocolError(err)
}

func (s *Service) SkillMkdir(_ context.Context, path string) error {
	return toProtocolError(s.Home.SkillMkdir(path))
}

func (s *Service) SkillRmdir(_ context.Context, path string) error {
	return toProtocolError(s.Home.SkillRmdir(path))
}

func (s *Service) SkillMove(_ context.Context, from, to string) (string, error) {
	dest, err := s.Home.SkillMove(from, to)
	if err != nil {
		return "", toProtocolError(err)
	}
	s.notifyRevision()
	return dest, nil
}

func (s *Service) SkillNew(_ context.Context, name, description string) (string, error) {
	p, err := s.Home.SkillNew(name, description)
	if err != nil {
		return "", toProtocolError(err)
	}
	s.notifyRevision()
	return p, nil
}

func replaceSkillIDInConfig(cfg core.DeviceSkillsConfig, oldID, newID string) (core.DeviceSkillsConfig, bool) {
	changed := false
	nextSelected := make([]string, len(cfg.Selected))
	for i, id := range cfg.Selected {
		if id == oldID {
			nextSelected[i] = newID
			changed = true
		} else {
			nextSelected[i] = id
		}
	}
	nextTargets := map[string]core.SkillTargetOverride{}
	for tk, ov := range cfg.Targets {
		inc := make([]string, len(ov.Include))
		for i, id := range ov.Include {
			if id == oldID {
				inc[i] = newID
				changed = true
			} else {
				inc[i] = id
			}
		}
		exc := make([]string, len(ov.Exclude))
		for i, id := range ov.Exclude {
			if id == oldID {
				exc[i] = newID
				changed = true
			} else {
				exc[i] = id
			}
		}
		nextTargets[tk] = core.SkillTargetOverride{Include: inc, Exclude: exc}
	}
	return core.NormalizeDeviceSkillsConfig(core.DeviceSkillsConfig{
		Selected: nextSelected,
		Targets:  nextTargets,
	}), changed
}

func (s *Service) skillForkFor(ctx context.Context, callerID, pattern string) (protocol.SkillForkResult, error) {
	srcSkill, res, err := s.Home.SkillForkCopy(pattern)
	if err != nil {
		return protocol.SkillForkResult{}, toProtocolError(err)
	}
	s.notifyRevision()
	if dev, derr := s.deviceSkillsFor(callerID, callerID); derr == nil && dev != nil && dev.Online {
		nextCfg, changed := replaceSkillIDInConfig(toCoreDeviceSkills(dev.Skills), srcSkill.ID, "own/"+srcSkill.Name)
		if changed {
			if _, aerr := s.applyDeviceSkillsFor(ctx, callerID, callerID, nextCfg, false, false, nil); aerr != nil {
				return protocol.SkillForkResult{}, aerr
			}
		}
	}
	return protocol.SkillForkResult{Path: res.Path, Absolute: res.Absolute}, nil
}

func (s *Service) SkillFork(ctx context.Context, pattern string) (protocol.SkillForkResult, error) {
	return s.skillForkFor(ctx, protocol.HostDeviceID, pattern)
}

func (s *Service) SkillSet(ctx context.Context, patterns []string, on, replace bool) ([]protocol.Skill, error) {
	res, err := s.toggleDeviceSkillsFor(ctx, protocol.HostDeviceID, protocol.DeviceSkillToggleRequest{
		DeviceID: protocol.HostDeviceID,
		Patterns: patterns,
		On:       on,
		Replace:  replace,
	})
	if err != nil {
		return nil, err
	}
	return res.Skills, nil
}

func (s *Service) SkillAdd(_ context.Context, urlStr, name string) (*protocol.SkillSource, error) {
	src, err := s.Home.SkillAdd(urlStr, name)
	if err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	return jsonClone[*protocol.SkillSource](src)
}

func (s *Service) SkillRemove(_ context.Context, source string) error {
	err := s.Home.SkillRemove(source)
	if err != nil {
		return toProtocolError(err)
	}
	s.notifyRevision()
	return nil
}

func (s *Service) SkillFetch(_ context.Context, source string) ([]protocol.SkillUpdate, error) {
	updates, err := s.Home.SkillFetch(source)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return toProtocolSkillUpdates(updates), nil
}

func (s *Service) SkillUpdates(context.Context) ([]protocol.SkillUpdate, error) {
	updates, err := s.Home.SkillUpdates()
	if err != nil {
		return nil, toProtocolError(err)
	}
	return toProtocolSkillUpdates(updates), nil
}

func (s *Service) SkillDiff(_ context.Context, source string) (string, error) {
	d, err := s.Home.SkillDiff(source)
	return d, toProtocolError(err)
}

func (s *Service) SkillResolve(_ context.Context, source, action string) error {
	err := s.Home.SkillResolve(source, action)
	if err != nil {
		return toProtocolError(err)
	}
	s.notifyRevision()
	return nil
}

func collectSkillFiles(root string) (map[string]string, map[string][]byte, error) {
	hashes := map[string]string{}
	contents := map[string][]byte{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		raw, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		hashes[rel] = hex.EncodeToString(sum[:])
		contents[rel] = raw
		return nil
	})
	return hashes, contents, err
}

func (s *Service) SkillManifest(context.Context) ([]protocol.SkillManifestEntry, error) {
	sources, err := s.Home.CatalogSkills()
	if err != nil {
		return nil, toProtocolError(err)
	}
	out := []protocol.SkillManifestEntry{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			if sk.Problem != "" {
				continue
			}
			root := filepath.Join(s.Home.Dir, filepath.FromSlash(sk.Path))
			hashes, _, err := collectSkillFiles(root)
			if err != nil {
				return nil, toProtocolError(err)
			}
			out = append(out, protocol.SkillManifestEntry{
				ID:     sk.ID,
				Name:   sk.Name,
				Source: sk.Source,
				Files:  hashes,
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

func (s *Service) SkillBundle(_ context.Context, ids []string) ([]protocol.SkillBundleItem, error) {
	sources, err := s.Home.CatalogSkills()
	if err != nil {
		return nil, toProtocolError(err)
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	out := []protocol.SkillBundleItem{}
	for _, src := range sources {
		for _, sk := range src.Skills {
			if !want[sk.ID] {
				continue
			}
			root := filepath.Join(s.Home.Dir, filepath.FromSlash(sk.Path))
			_, contents, err := collectSkillFiles(root)
			if err != nil {
				return nil, toProtocolError(err)
			}
			out = append(out, protocol.SkillBundleItem{
				ID:     sk.ID,
				Name:   sk.Name,
				Source: sk.Source,
				Files:  contents,
			})
		}
	}
	return out, nil
}

func (s *Service) listDevicesFor(callerID string) ([]protocol.DeviceInfo, error) {
	df, err := s.Home.Devices()
	if err != nil {
		return nil, toProtocolError(err)
	}
	peers, err := s.Peers.ListPeers()
	if err != nil {
		return nil, toProtocolError(err)
	}
	hostCfg, _, err := s.Home.DeviceConfig(core.HostDeviceID)
	if err != nil {
		return nil, toProtocolError(err)
	}
	out := []protocol.DeviceInfo{
		{
			ID:     protocol.HostDeviceID,
			Name:   hostCfg.Name,
			Kind:   "host",
			Online: true,
			Self:   callerID == protocol.HostDeviceID,
			Skills: toProtocolDeviceSkills(hostCfg.Skills),
		},
	}
	for _, p := range peers {
		if p.Role != "permanent" {
			continue
		}
		devCfg := df.Devices[p.ID]
		name := p.Name
		if strings.TrimSpace(name) == "" {
			name = devCfg.Name
		}
		if strings.TrimSpace(name) == "" {
			name = p.ID
		}
		out = append(out, protocol.DeviceInfo{
			ID:         p.ID,
			Name:       name,
			Kind:       "peer",
			Online:     p.Online,
			Self:       callerID == p.ID,
			LastSeenAt: p.LastSeenAt,
			Skills:     toProtocolDeviceSkills(devCfg.Skills),
		})
	}
	return out, nil
}

func (s *Service) deviceSkillsFor(callerID, deviceID string) (*protocol.DeviceInfo, error) {
	targetID := strings.TrimSpace(deviceID)
	if targetID == "" {
		targetID = callerID
	}
	devices, err := s.listDevicesFor(callerID)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		if devices[i].ID == targetID {
			dev := devices[i]
			return &dev, nil
		}
	}
	return nil, &protocol.Error{Code: protocol.CodeNotFound, Message: "등록된 기기를 찾을 수 없습니다: " + targetID}
}

func targetOverrideEqual(a, b core.SkillTargetOverride) bool {
	if len(a.Include) != len(b.Include) || len(a.Exclude) != len(b.Exclude) {
		return false
	}
	for i := range a.Include {
		if a.Include[i] != b.Include[i] {
			return false
		}
	}
	for i := range a.Exclude {
		if a.Exclude[i] != b.Exclude[i] {
			return false
		}
	}
	return true
}

func (s *Service) applyDeviceSkillsLocked(
	ctx context.Context,
	callerID string,
	dev *protocol.DeviceInfo,
	candidate core.DeviceSkillsConfig,
	replace bool,
	allowSkipTargets bool,
	explicitTarget string,
	matched []protocol.Skill,
) (*protocol.DeviceSkillApplyResult, error) {
	if !dev.Online {
		return nil, &protocol.Error{Code: protocol.CodeUnavailable, Message: "오프라인 기기의 스킬 설정은 변경할 수 없습니다: " + dev.Name}
	}
	norm := core.NormalizeDeviceSkillsConfig(candidate)
	prev := toCoreDeviceSkills(dev.Skills)
	if _, err := s.Home.ValidateDeviceSkillsChange(prev, norm, nil); err != nil {
		return nil, toProtocolError(err)
	}
	catalog, err := s.SkillManifest(ctx)
	if err != nil {
		return nil, err
	}
	requiredTargets := []string{}
	if !allowSkipTargets {
		if explicitTarget != "" {
			requiredTargets = []string{explicitTarget}
		} else {
			for k, nextOv := range norm.Targets {
				prevOv, existed := prev.Targets[k]
				if !existed || !targetOverrideEqual(prevOv, nextOv) {
					requiredTargets = append(requiredTargets, k)
				}
			}
			sort.Strings(requiredTargets)
		}
	}
	syncReq := protocol.RemoteSkillSyncRequest{
		DeviceID:        dev.ID,
		Skills:          toProtocolDeviceSkills(norm),
		Catalog:         catalog,
		Replace:         replace,
		RequiredTargets: requiredTargets,
	}
	var syncRes protocol.SkillSyncResult
	if dev.ID == protocol.HostDeviceID {
		s.localSyncMu.RLock()
		localFn := s.localSyncer
		s.localSyncMu.RUnlock()
		if localFn != nil {
			res, serr := localFn(ctx, syncReq)
			if serr != nil {
				return nil, toProtocolError(serr)
			}
			if res != nil {
				syncRes = *res
			}
		}
	} else {
		syncCtx, cancel := context.WithTimeout(ctx, 25*time.Second)
		err := s.Peers.CallPeer(syncCtx, dev.ID, "client.skill_sync", syncReq, &syncRes)
		cancel()
		if err != nil {
			return nil, toProtocolError(err)
		}
	}
	if len(syncRes.Conflicts) > 0 && !replace {
		return nil, &protocol.Error{
			Code:      protocol.CodeConflict,
			Message:   "로컬 파일 충돌이 있어 기기 설정을 반영하지 않았습니다",
			Conflicts: syncRes.Conflicts,
		}
	}
	if len(syncRes.SkippedTargets) > 0 {
		if len(requiredTargets) > 0 {
			skippedMap := make(map[string]bool, len(syncRes.SkippedTargets))
			for _, sk := range syncRes.SkippedTargets {
				skippedMap[sk] = true
			}
			missing := []string{}
			for _, rk := range requiredTargets {
				if skippedMap[rk] {
					missing = append(missing, rk)
				}
			}
			if len(missing) > 0 {
				return nil, &protocol.Error{
					Code:    protocol.CodeFailed,
					Message: "대상 기기에 등록되지 않은 스킬 설치 위치입니다: " + strings.Join(missing, ", "),
				}
			}
		}
		if allowSkipTargets && len(norm.Targets) > 0 {
			for _, skipped := range syncRes.SkippedTargets {
				delete(norm.Targets, skipped)
			}
			norm = core.NormalizeDeviceSkillsConfig(norm)
		}
	}
	if _, err := s.Home.SaveDeviceSkills(dev.ID, dev.Name, norm, nil); err != nil {
		return nil, toProtocolError(err)
	}
	s.notifyRevision()
	updated, err := s.deviceSkillsFor(callerID, dev.ID)
	if err != nil {
		return nil, err
	}
	return &protocol.DeviceSkillApplyResult{
		Device: *updated,
		Sync:   syncRes,
		Skills: matched,
	}, nil
}

func (s *Service) applyDeviceSkillsFor(
	ctx context.Context,
	callerID, deviceID string,
	candidate core.DeviceSkillsConfig,
	replace bool,
	allowSkipTargets bool,
	matched []protocol.Skill,
) (*protocol.DeviceSkillApplyResult, error) {
	targetID := strings.TrimSpace(deviceID)
	if targetID == "" {
		targetID = callerID
	}
	unlock := s.lockDevice(targetID)
	defer unlock()
	dev, err := s.deviceSkillsFor(callerID, targetID)
	if err != nil {
		return nil, err
	}
	return s.applyDeviceSkillsLocked(ctx, callerID, dev, candidate, replace, allowSkipTargets, "", matched)
}

func skillExistsInConfig(cfg protocol.DeviceSkillsConfig, id string) bool {
	for _, s := range cfg.Selected {
		if s == id {
			return true
		}
	}
	for _, ov := range cfg.Targets {
		for _, s := range ov.Include {
			if s == id {
				return true
			}
		}
		for _, s := range ov.Exclude {
			if s == id {
				return true
			}
		}
	}
	return false
}

func (s *Service) toggleDeviceSkillsFor(ctx context.Context, callerID string, req protocol.DeviceSkillToggleRequest) (*protocol.DeviceSkillApplyResult, error) {
	targetID := strings.TrimSpace(req.DeviceID)
	if targetID == "" {
		targetID = callerID
	}
	unlock := s.lockDevice(targetID)
	defer unlock()
	dev, err := s.deviceSkillsFor(callerID, targetID)
	if err != nil {
		return nil, err
	}
	if !dev.Online {
		return nil, &protocol.Error{Code: protocol.CodeUnavailable, Message: "오프라인 기기의 스킬 설정은 변경할 수 없습니다: " + dev.Name}
	}
	if len(req.Patterns) == 0 {
		return nil, &protocol.Error{Code: protocol.CodeFailed, Message: "스킬을 지정하세요"}
	}
	for _, p := range req.Patterns {
		if strings.TrimSpace(p) == "" {
			return nil, &protocol.Error{Code: protocol.CodeFailed, Message: "비어 있는 스킬 ID는 지정할 수 없습니다"}
		}
	}
	ids := make([]string, 0, len(req.Patterns))
	matched := make([]protocol.Skill, 0, len(req.Patterns))
	for _, pattern := range req.Patterns {
		skills, rerr := s.Home.ResolveSkillPatterns([]string{pattern})
		if rerr != nil {
			if !req.On && errorsIs(rerr, core.ErrNotFound) && skillExistsInConfig(dev.Skills, pattern) {
				ids = append(ids, pattern)
				matched = append(matched, protocol.Skill{ID: pattern})
				continue
			}
			return nil, toProtocolError(rerr)
		}
		for _, sk := range skills {
			if req.On && sk.Problem != "" {
				return nil, &protocol.Error{Code: protocol.CodeFailed, Message: sk.ID + ": " + sk.Problem}
			}
			ids = append(ids, sk.ID)
			matched = append(matched, toProtocolSkill(sk))
		}
	}
	current := toCoreDeviceSkills(dev.Skills)
	candidate := core.ApplySkillToggle(current, ids, req.Target, req.On)
	return s.applyDeviceSkillsLocked(ctx, callerID, dev, candidate, req.Replace, false, strings.TrimSpace(req.Target), matched)
}

func (s *Service) copyDeviceSkillsFor(ctx context.Context, callerID string, req protocol.DeviceSkillCopyRequest) (*protocol.DeviceSkillApplyResult, error) {
	fromID := strings.TrimSpace(req.FromDeviceID)
	toID := strings.TrimSpace(req.ToDeviceID)
	if fromID == "" || toID == "" {
		return nil, &protocol.Error{Code: protocol.CodeFailed, Message: "복사할 원본 기기와 대상 기기를 지정하세요"}
	}
	unlock := s.lockDevice(toID)
	defer unlock()
	fromDev, err := s.deviceSkillsFor(callerID, fromID)
	if err != nil {
		return nil, err
	}
	toDev, err := s.deviceSkillsFor(callerID, toID)
	if err != nil {
		return nil, err
	}
	if !toDev.Online {
		return nil, &protocol.Error{Code: protocol.CodeUnavailable, Message: "오프라인 기기에는 설정을 복사해 적용할 수 없습니다: " + toDev.Name}
	}
	candidate := toCoreDeviceSkills(fromDev.Skills)
	return s.applyDeviceSkillsLocked(ctx, callerID, toDev, candidate, req.Replace, true, "", nil)
}

func (s *Service) ListDevices(context.Context) ([]protocol.DeviceInfo, error) {
	return s.listDevicesFor(protocol.HostDeviceID)
}

func (s *Service) DeviceSkills(_ context.Context, deviceID string) (*protocol.DeviceInfo, error) {
	return s.deviceSkillsFor(protocol.HostDeviceID, deviceID)
}

func (s *Service) ApplyDeviceSkills(ctx context.Context, req protocol.DeviceSkillApplyRequest) (*protocol.DeviceSkillApplyResult, error) {
	return s.applyDeviceSkillsFor(ctx, protocol.HostDeviceID, req.DeviceID, toCoreDeviceSkills(req.Skills), req.Replace, false, nil)
}

func (s *Service) ToggleDeviceSkills(ctx context.Context, req protocol.DeviceSkillToggleRequest) (*protocol.DeviceSkillApplyResult, error) {
	return s.toggleDeviceSkillsFor(ctx, protocol.HostDeviceID, req)
}

func (s *Service) CopyDeviceSkills(ctx context.Context, req protocol.DeviceSkillCopyRequest) (*protocol.DeviceSkillApplyResult, error) {
	return s.copyDeviceSkillsFor(ctx, protocol.HostDeviceID, req)
}

func (s *Service) ShareStatus(context.Context) (*protocol.ShareStatus, error) {
	s.shareMu.Lock()
	sc := s.Share
	s.shareMu.Unlock()
	if sc == nil {
		return &protocol.ShareStatus{Sharing: false, Role: "local", DeviceID: protocol.HostDeviceID}, nil
	}
	return &protocol.ShareStatus{
		Sharing:  sc.Running(),
		Addr:     sc.Addr(),
		Role:     "local",
		DeviceID: protocol.HostDeviceID,
	}, nil
}

func (s *Service) StartSharing(ctx context.Context) (*protocol.ShareStatus, error) {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	if s.Share == nil {
		return nil, &protocol.Error{Code: protocol.CodeFailed, Message: "공유 기능이 연결되지 않았습니다"}
	}
	if s.Share.Running() {
		return &protocol.ShareStatus{Sharing: true, Addr: s.Share.Addr(), Role: "local", DeviceID: protocol.HostDeviceID}, nil
	}
	addr, err := s.Share.Start(ctx, s)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return &protocol.ShareStatus{Sharing: true, Addr: addr, Role: "local", DeviceID: protocol.HostDeviceID}, nil
}

func (s *Service) StopSharing(context.Context) (*protocol.ShareStatus, error) {
	s.shareMu.Lock()
	defer s.shareMu.Unlock()
	if s.Share != nil && s.Share.Running() {
		if err := s.Share.Stop(); err != nil {
			return nil, toProtocolError(err)
		}
	}
	addr := ""
	if s.Share != nil {
		addr = s.Share.Addr()
	}
	return &protocol.ShareStatus{Sharing: false, Addr: addr, Role: "local", DeviceID: protocol.HostDeviceID}, nil
}

func (s *Service) IssuePairingKey(_ context.Context, req protocol.IssuePairingKeyRequest) (*protocol.PairingKeyResult, error) {
	s.shareMu.Lock()
	sc := s.Share
	s.shareMu.Unlock()
	addr := ""
	if sc != nil {
		addr = sc.Addr()
	}
	if addr == "" {
		return nil, &protocol.Error{Code: protocol.CodeFailed, Message: "먼저 홈 공유를 시작하세요"}
	}
	res, err := s.Peers.IssueTicket(addr, req.Kind, req.TTL)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return res, nil
}

func (s *Service) ListPeers(context.Context) ([]protocol.PeerInfo, error) {
	peers, err := s.Peers.ListPeers()
	return peers, toProtocolError(err)
}

func (s *Service) RevokePeer(_ context.Context, peerID string) error {
	if err := s.Peers.RevokePeer(peerID); err != nil {
		return toProtocolError(err)
	}
	_ = s.Home.RemoveDevice(peerID)
	s.notifyRevision()
	return nil
}

type scopedBackend struct {
	*Service
	role   string
	peerID string
}

func ScopedBackend(svc *Service, role, peerID string) protocol.Backend {
	return &scopedBackend{Service: svc, role: role, peerID: peerID}
}

func (b *scopedBackend) ShareStatus(ctx context.Context) (*protocol.ShareStatus, error) {
	st, err := b.Service.ShareStatus(ctx)
	if err != nil {
		return nil, err
	}
	st.Role = b.role
	st.DeviceID = b.peerID
	return st, nil
}

func tempSkillForbidden() error {
	return &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 스킬 기능을 사용할 수 없습니다"}
}

func (b *scopedBackend) Skills(context.Context) ([]protocol.SkillSource, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	sources, err := b.Service.Home.SkillsForDevice(b.peerID)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[[]protocol.SkillSource](sources)
}

func (b *scopedBackend) SkillBrowse(_ context.Context, path string) (*protocol.SkillFolder, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	folder, err := b.Service.Home.SkillBrowseForDevice(path, b.peerID)
	if err != nil {
		return nil, toProtocolError(err)
	}
	return jsonClone[*protocol.SkillFolder](folder)
}

func (b *scopedBackend) ReadSkillFile(ctx context.Context, path string) (*protocol.SkillFile, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.ReadSkillFile(ctx, path)
}

func (b *scopedBackend) SkillFolders(ctx context.Context) ([]string, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillFolders(ctx)
}

func (b *scopedBackend) SkillMkdir(ctx context.Context, path string) error {
	if b.role == "temporary" {
		return tempSkillForbidden()
	}
	return b.Service.SkillMkdir(ctx, path)
}

func (b *scopedBackend) SkillRmdir(ctx context.Context, path string) error {
	if b.role == "temporary" {
		return tempSkillForbidden()
	}
	return b.Service.SkillRmdir(ctx, path)
}

func (b *scopedBackend) SkillMove(ctx context.Context, from, to string) (string, error) {
	if b.role == "temporary" {
		return "", tempSkillForbidden()
	}
	return b.Service.SkillMove(ctx, from, to)
}

func (b *scopedBackend) SkillNew(ctx context.Context, name, description string) (string, error) {
	if b.role == "temporary" {
		return "", tempSkillForbidden()
	}
	return b.Service.SkillNew(ctx, name, description)
}

func (b *scopedBackend) SkillFork(ctx context.Context, pattern string) (protocol.SkillForkResult, error) {
	if b.role == "temporary" {
		return protocol.SkillForkResult{}, tempSkillForbidden()
	}
	return b.Service.skillForkFor(ctx, b.peerID, pattern)
}

func (b *scopedBackend) SkillAdd(ctx context.Context, urlStr, name string) (*protocol.SkillSource, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillAdd(ctx, urlStr, name)
}

func (b *scopedBackend) SkillRemove(ctx context.Context, source string) error {
	if b.role == "temporary" {
		return tempSkillForbidden()
	}
	return b.Service.SkillRemove(ctx, source)
}

func (b *scopedBackend) SkillFetch(ctx context.Context, source string) ([]protocol.SkillUpdate, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillFetch(ctx, source)
}

func (b *scopedBackend) SkillUpdates(ctx context.Context) ([]protocol.SkillUpdate, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillUpdates(ctx)
}

func (b *scopedBackend) SkillDiff(ctx context.Context, source string) (string, error) {
	if b.role == "temporary" {
		return "", tempSkillForbidden()
	}
	return b.Service.SkillDiff(ctx, source)
}

func (b *scopedBackend) SkillResolve(ctx context.Context, source, action string) error {
	if b.role == "temporary" {
		return tempSkillForbidden()
	}
	return b.Service.SkillResolve(ctx, source, action)
}

func (b *scopedBackend) SkillManifest(ctx context.Context) ([]protocol.SkillManifestEntry, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillManifest(ctx)
}

func (b *scopedBackend) SkillBundle(ctx context.Context, ids []string) ([]protocol.SkillBundleItem, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	return b.Service.SkillBundle(ctx, ids)
}

func (b *scopedBackend) SkillSet(ctx context.Context, patterns []string, on, replace bool) ([]protocol.Skill, error) {
	if b.role == "temporary" {
		return nil, tempSkillForbidden()
	}
	res, err := b.Service.toggleDeviceSkillsFor(ctx, b.peerID, protocol.DeviceSkillToggleRequest{
		DeviceID: b.peerID,
		Patterns: patterns,
		On:       on,
		Replace:  replace,
	})
	if err != nil {
		return nil, err
	}
	return res.Skills, nil
}

func (b *scopedBackend) ListDevices(context.Context) ([]protocol.DeviceInfo, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 기기 목록을 조회할 수 없습니다"}
	}
	return b.Service.listDevicesFor(b.peerID)
}

func (b *scopedBackend) DeviceSkills(_ context.Context, deviceID string) (*protocol.DeviceInfo, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 기기 설정을 조회할 수 없습니다"}
	}
	return b.Service.deviceSkillsFor(b.peerID, deviceID)
}

func (b *scopedBackend) ApplyDeviceSkills(ctx context.Context, req protocol.DeviceSkillApplyRequest) (*protocol.DeviceSkillApplyResult, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 호스트 기기 설정을 변경할 수 없습니다"}
	}
	return b.Service.applyDeviceSkillsFor(ctx, b.peerID, req.DeviceID, toCoreDeviceSkills(req.Skills), req.Replace, false, nil)
}

func (b *scopedBackend) ToggleDeviceSkills(ctx context.Context, req protocol.DeviceSkillToggleRequest) (*protocol.DeviceSkillApplyResult, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 호스트 기기 설정을 변경할 수 없습니다"}
	}
	return b.Service.toggleDeviceSkillsFor(ctx, b.peerID, req)
}

func (b *scopedBackend) CopyDeviceSkills(ctx context.Context, req protocol.DeviceSkillCopyRequest) (*protocol.DeviceSkillApplyResult, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 호스트 기기 설정을 복사할 수 없습니다"}
	}
	return b.Service.copyDeviceSkillsFor(ctx, b.peerID, req)
}

func (b *scopedBackend) StartSharing(ctx context.Context) (*protocol.ShareStatus, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 공유 설정을 변경할 수 없습니다"}
	}
	return b.Service.StartSharing(ctx)
}

func (b *scopedBackend) StopSharing(ctx context.Context) (*protocol.ShareStatus, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 공유 설정을 변경할 수 없습니다"}
	}
	return b.Service.StopSharing(ctx)
}

func (b *scopedBackend) IssuePairingKey(ctx context.Context, req protocol.IssuePairingKeyRequest) (*protocol.PairingKeyResult, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 페어링 키를 발급할 수 없습니다"}
	}
	return b.Service.IssuePairingKey(ctx, req)
}

func (b *scopedBackend) ListPeers(ctx context.Context) ([]protocol.PeerInfo, error) {
	if b.role == "temporary" {
		return nil, &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 피어 목록을 조회할 수 없습니다"}
	}
	return b.Service.ListPeers(ctx)
}

func (b *scopedBackend) RevokePeer(ctx context.Context, peerID string) error {
	if b.role == "temporary" {
		return &protocol.Error{Code: protocol.CodeForbidden, Message: "임시 피어는 피어를 해지할 수 없습니다"}
	}
	return b.Service.RevokePeer(ctx, peerID)
}
