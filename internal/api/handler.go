package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"ctm/internal/core"
)

const (
	defaultMaxBodyBytes = 8 << 20
	uploadMaxBodyBytes  = 16 << 20
)

type Server struct {
	home             core.Home
	peers            *PeerStore
	help             []core.HelpPage
	allowLocalUnauth bool
	hostToken        string

	sessionsMu sync.RWMutex
	sessions   map[string]webSession

	eventsMu      sync.Mutex
	subs          map[chan string]struct{}
	watcherActive bool
	lastRev       string
	closed        bool
	stopCh        chan struct{}
}

func NewServer(opts ServerOptions) *Server {
	peers := opts.Peers
	if peers == nil {
		peers = NewPeerStore(opts.Home)
	}
	helpPages := make([]core.HelpPage, len(opts.Help))
	copy(helpPages, opts.Help)
	return &Server{
		home:             opts.Home,
		peers:            peers,
		help:             helpPages,
		allowLocalUnauth: opts.AllowLocalUnauth,
		hostToken:        strings.TrimSpace(opts.HostToken),
		sessions:         map[string]webSession{},
		subs:             map[chan string]struct{}{},
		stopCh:           make(chan struct{}),
	}
}

func (s *Server) Home() core.Home   { return s.home }
func (s *Server) Peers() *PeerStore { return s.peers }

func readBoundedBody(r io.Reader, limit int64) ([]byte, error) {
	if r == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, &Error{Code: CodeFailed, Message: "요청 본문을 읽을 수 없습니다"}
	}
	if int64(len(data)) > limit {
		return nil, &Error{Code: CodeFailed, Message: "요청 본문 크기가 제한을 초과했습니다"}
	}
	return data, nil
}

func decodeBody(raw []byte, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return &Error{Code: CodeFailed, Message: "요청 본문이 비어 있습니다"}
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return &Error{Code: CodeFailed, Message: "요청 형식을 확인하세요"}
	}
	return nil
}

func decodeOptionalBody(raw []byte, target any) error {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return &Error{Code: CodeFailed, Message: "요청 형식을 확인하세요"}
	}
	return nil
}

func handlePost[Req any](body []byte, fn func(Req) (any, error)) (any, error) {
	var req Req
	if err := decodeBody(body, &req); err != nil {
		return nil, err
	}
	return fn(req)
}

func mutatePost[Req any](s *Server, body []byte, fn func(Req) (any, error)) (any, error) {
	res, err := handlePost(body, fn)
	if err != nil {
		return nil, err
	}
	s.NotifyRevision()
	return res, nil
}

func mutateOptPost[Req any](s *Server, body []byte, fn func(Req) (any, error)) (any, error) {
	var req Req
	if err := decodeOptionalBody(body, &req); err != nil {
		return nil, err
	}
	res, err := fn(req)
	if err != nil {
		return nil, err
	}
	s.NotifyRevision()
	return res, nil
}

func mutateSpacePost[Req any](s *Server, body []byte, spaceOf func(Req) string, fn func(string, Req) (any, error)) (any, error) {
	return mutatePost(s, body, func(req Req) (any, error) {
		space, err := parseOptionalSpace(spaceOf(req))
		if err != nil {
			return nil, err
		}
		return fn(space, req)
	})
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func parseIntParam(q url.Values, key string, defaultVal int, errMsg string) (int, error) {
	raw := strings.TrimSpace(q.Get(key))
	if raw == "" {
		return defaultVal, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, errors.New(errMsg)
	}
	return n, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func parseOptionalSpace(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "shared" {
		return "", nil
	}
	return core.ParseSpace(trimmed)
}

func parseListScope(raw string) (core.Scope, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "all" {
		return core.Scope{All: true}, nil
	}
	scope := core.Scope{}
	seen := map[string]bool{}
	for _, part := range strings.Split(trimmed, ",") {
		part = strings.TrimSpace(part)
		if part == "all" {
			scope.All = true
			continue
		}
		sp, err := core.ParseSpace(part)
		if err != nil {
			return core.Scope{}, err
		}
		if !seen[sp] {
			seen[sp] = true
			scope.Spaces = append(scope.Spaces, sp)
		}
	}
	return scope, nil
}

func parseQueryScope(q url.Values) (core.Scope, error) {
	if spacesRaw := strings.TrimSpace(q.Get("spaces")); spacesRaw != "" {
		return parseListScope(spacesRaw)
	}
	raw := strings.TrimSpace(q.Get("scope"))
	if raw == "" || raw == "all" {
		return core.Scope{All: true}, nil
	}
	return core.ParseScope(raw)
}

func parseMetaQuery(values []string) (map[string][]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	out := map[string][]string{}
	for _, raw := range values {
		key, val, ok := strings.Cut(raw, "=")
		key = strings.TrimSpace(key)
		if !ok || key == "" {
			return nil, errors.New("meta 필터는 key=value 형식이어야 합니다")
		}
		out[key] = append(out[key], strings.TrimSpace(val))
	}
	return out, nil
}

func splitCSVQuery(values []string) []string {
	var out []string
	for _, raw := range values {
		for _, item := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(item); trimmed != "" {
				out = append(out, trimmed)
			}
		}
	}
	return out
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")

	operation, ok := strings.CutPrefix(r.URL.Path, "/api/")
	if !ok {
		writeError(w, &Error{Code: CodeNotFound, Message: "대상을 찾을 수 없습니다"})
		return
	}
	operation = strings.TrimRight(operation, "/")

	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusMethodNotAllowed)
		_ = json.NewEncoder(w).Encode(&Error{Code: CodeFailed, Message: "지원하지 않는 HTTP 메서드입니다"})
		return
	}

	_, hasAuthHeader, _ := extractBearerToken(r)
	if err := checkCSRF(r, hasAuthHeader); err != nil {
		writeError(w, err)
		return
	}

	var body []byte
	if r.Method == http.MethodPost {
		limit := int64(defaultMaxBodyBytes)
		if operation == "skills/upload" {
			limit = uploadMaxBodyBytes
		}
		var err error
		if body, err = readBoundedBody(r.Body, limit); err != nil {
			writeError(w, err)
			return
		}
	}

	switch {
	case operation == "auth/session" && r.Method == http.MethodGet:
		s.handleAuthSession(w, r)
		return
	case operation == "auth/login" && r.Method == http.MethodPost:
		s.handleAuthLogin(w, r, body)
		return
	case operation == "auth/logout" && r.Method == http.MethodPost:
		s.handleAuthLogout(w, r)
		return
	case operation == "pair/exchange" && r.Method == http.MethodPost:
		res, err := mutatePost(s, body, func(req PairExchangeRequest) (any, error) {
			return s.peers.ExchangeTicket(req.Code, req.Name)
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	caller, _, err := s.authenticateRequest(r)
	if err != nil {
		writeError(w, err)
		return
	}
	r = r.WithContext(withCaller(r.Context(), caller))

	if operation == "events" && r.Method == http.MethodGet {
		s.serveEvents(w, r)
		return
	}

	value, err := s.dispatch(r.Context(), caller, r.Method, operation, r.URL.Query(), body)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, value)
}

func (s *Server) buildHelp() (*HelpResult, error) {
	corePages := []core.HelpPage{}
	cmdsByPlugin := map[string][]core.HelpPage{}
	extraOrder := []string{}
	for _, page := range s.help {
		if page.Plugin == "" {
			corePages = append(corePages, page)
			continue
		}
		if _, exists := cmdsByPlugin[page.Plugin]; !exists {
			extraOrder = append(extraOrder, page.Plugin)
		}
		cmdsByPlugin[page.Plugin] = append(cmdsByPlugin[page.Plugin], page)
	}
	bg := s.home.BuiltinGuides("")
	builtinGuideContent := map[string]string{
		"correct": bg.CorrectGuide,
		"distill": bg.DistillGuide,
		"curate":  bg.CurateGuide,
	}
	for i := range corePages {
		if text, ok := builtinGuideContent[corePages[i].Guide]; ok && corePages[i].Guide != "" {
			corePages[i].Content = text
		}
	}
	guides := s.home.Plugins.Guides()
	pluginHelps := []PluginHelp{}
	seen := map[string]bool{}
	for _, p := range s.home.Plugins.Plugins() {
		name := p.Name()
		g := p.Guide()
		if g.Name == "" {
			g.Name = name
		}
		entry := PluginHelp{Name: name, Commands: cmdsByPlugin[name]}
		if g.Content != "" || g.Title != "" {
			cp := g
			entry.Guide = &cp
			entry.Title = cp.Title
			entry.Description = cp.Description
		}
		pluginHelps = append(pluginHelps, entry)
		seen[name] = true
	}
	for _, name := range extraOrder {
		if !seen[name] {
			pluginHelps = append(pluginHelps, PluginHelp{Name: name, Commands: cmdsByPlugin[name]})
		}
	}
	return &HelpResult{
		Pages:      corePages,
		Setup:      bg.Setup,
		StartGuide: bg.StartGuide,
		Guides:     guides,
		Plugins:    pluginHelps,
	}, nil
}

func (s *Server) listDevices(callerID string) ([]DeviceInfo, error) {
	df, err := s.home.Devices()
	if err != nil {
		return nil, err
	}
	peers, err := s.peers.ListPeers()
	if err != nil {
		return nil, err
	}
	hostCfg, _, err := s.home.DeviceConfig(core.HostDeviceID)
	if err != nil {
		return nil, err
	}
	out := []DeviceInfo{{
		ID:           core.HostDeviceID,
		Name:         hostCfg.Name,
		Kind:         "host",
		Self:         callerID == core.HostDeviceID,
		LastSyncedAt: hostCfg.LastSyncedAt,
		Skills:       core.NormalizeDeviceSkillsConfig(hostCfg.Skills),
	}}
	for _, p := range peers {
		devCfg := df.Devices[p.ID]
		out = append(out, DeviceInfo{
			ID:           p.ID,
			Name:         firstNonEmpty(p.Name, devCfg.Name, p.ID),
			Kind:         "peer",
			Self:         callerID == p.ID,
			CreatedAt:    p.CreatedAt,
			LastSeenAt:   p.LastSeenAt,
			LastSyncedAt: devCfg.LastSyncedAt,
			Skills:       core.NormalizeDeviceSkillsConfig(devCfg.Skills),
		})
	}
	return out, nil
}

func (s *Server) deviceFor(callerID, deviceID string) (*DeviceInfo, error) {
	targetID := firstNonEmpty(deviceID, callerID)
	devices, err := s.listDevices(callerID)
	if err != nil {
		return nil, err
	}
	for i := range devices {
		if devices[i].ID == targetID {
			cp := devices[i]
			return &cp, nil
		}
	}
	return nil, &Error{Code: CodeNotFound, Message: "등록된 기기를 찾을 수 없습니다: " + targetID}
}

func (s *Server) dispatch(_ context.Context, caller callerInfo, method, operation string, q url.Values, body []byte) (any, error) {
	post := method == http.MethodPost
	get := q.Get

	if rest, ok := strings.CutPrefix(operation, "plugins/"); ok {
		name, action, hasAction := strings.Cut(rest, "/")
		if !hasAction || name == "" || action == "" {
			return nil, core.ErrNotFound
		}
		wp, ok := s.home.Plugins.ByName(name).(core.WebPlugin)
		if !ok {
			return nil, core.ErrNotFound
		}
		res, err := wp.HandleWeb(s.home, core.WebRequest{Method: method, Action: action, Query: get, Body: body})
		if err != nil {
			return nil, err
		}
		if post {
			s.NotifyRevision()
		}
		return res, nil
	}

	switch {
	case operation == "info" && !post:
		return s.home.Info(), nil

	case operation == "overview" && !post:
		return s.home.Overview()

	case operation == "tree" && !post:
		space, err := parseOptionalSpace(firstNonEmpty(get("space"), get("id")))
		if err != nil {
			return nil, err
		}
		return s.home.WorkspaceTree(space)

	case operation == "workspaces" && !post:
		ws, err := s.home.Workspaces()
		if err != nil {
			return nil, err
		}
		return WorkspacesResult{Workspaces: nonNilSlice(ws)}, nil

	case operation == "start" && !post:
		wsRaw := firstNonEmpty(get("workspace"), get("scope"))
		if wsRaw == "" && get("preview") == "1" {
			bg := s.home.BuiltinGuides("")
			return &StartResult{Command: "ctm start --scope <워크스페이스>", Guide: bg.StartGuide, Content: bg.StartGuide}, nil
		}
		if wsRaw == "" {
			_, err := s.home.Start("")
			return nil, err
		}
		space, err := core.ParseSpace(wsRaw)
		if err != nil {
			return nil, err
		}
		if space == "" {
			return nil, errors.New("워크스페이스를 지정하세요")
		}
		sum, err := s.home.Start(space)
		if err != nil {
			return nil, err
		}
		bg := s.home.BuiltinGuides(space)
		return &StartResult{
			Workspace: space,
			Command:   "ctm start --scope " + space,
			Summary:   sum,
			Guide:     bg.StartGuide,
			Content:   core.FormatStart(sum, bg.StartGuide),
		}, nil

	case operation == "builtin-guides" && !post:
		return s.home.BuiltinGuides(strings.TrimSpace(get("workspace"))), nil

	case operation == "guides" && !post:
		if name := strings.TrimSpace(get("name")); name != "" {
			g, ok := s.home.Plugins.Guide(name)
			if !ok {
				return nil, core.ErrNotFound
			}
			return g, nil
		}
		return GuidesResult{Guides: s.home.Plugins.Guides()}, nil

	case operation == "help" && !post:
		return s.buildHelp()

	case operation == "docs" && !post:
		scope, err := parseListScope(get("scope"))
		if err != nil {
			return nil, err
		}
		metaFilters, err := parseMetaQuery(q["meta"])
		if err != nil {
			return nil, err
		}
		res, err := s.home.ListWithTrust(core.ListOptions{
			Scope:     scope,
			Dir:       get("dir"),
			Types:     splitCSVQuery(q["type"]),
			Status:    get("status"),
			Tags:      splitCSVQuery(q["tag"]),
			Meta:      metaFilters,
			Recursive: get("recursive") == "1" || strings.EqualFold(get("recursive"), "true"),
		}, get("trust"))
		if err != nil {
			return nil, err
		}
		for _, d := range res.Docs {
			d.Source = ""
			d.Body = ""
		}
		return res, nil

	case operation == "doc" && !post:
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		return s.home.ReadDetail(firstNonEmpty(get("path"), get("target")), space)

	case operation == "doc/read" && !post:
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		doc, err := s.home.Read(firstNonEmpty(get("target"), get("path")), space)
		if err != nil {
			return nil, err
		}
		if sec := strings.TrimSpace(get("section")); sec != "" {
			extracted, ok := doc.ExtractSection(sec)
			if !ok {
				return nil, fmt.Errorf("%w: 섹션을 찾을 수 없습니다: %s", core.ErrNotFound, sec)
			}
			cp := *doc
			cp.Body = extracted
			cp.Source = extracted
			doc = &cp
		}
		return doc, nil

	case operation == "neighbors" && !post:
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		if rawDepth := strings.TrimSpace(get("depth")); rawDepth != "" {
			if n, err := strconv.Atoi(rawDepth); err != nil || n < 1 {
				return nil, errors.New("depth는 1 이상의 숫자여야 합니다")
			}
		}
		return s.home.Neighbors(firstNonEmpty(get("target"), get("path")), space)

	case operation == "doc/write" && post:
		return mutateSpacePost(s, body, func(r WriteDocRequest) string { return r.Space }, func(space string, req WriteDocRequest) (any, error) {
			return s.home.WriteDoc(space, req.Path, req.Input)
		})

	case operation == "doc/create" && post:
		return mutateSpacePost(s, body, func(r CreateDocRequest) string { return r.Space }, func(space string, req CreateDocRequest) (any, error) {
			return s.home.CreateDocWithForce(space, req.Path, req.Type, req.Title, req.Status, req.Body, req.By, req.Meta, req.Force)
		})

	case operation == "doc/update" && post:
		return mutatePost(s, body, func(req UpdateDocRequest) (any, error) {
			return s.home.UpdateDoc(req.Path, req.DocInput)
		})

	case operation == "doc/save" && post:
		return mutateSpacePost(s, body, func(r SaveRawDocRequest) string { return r.Space }, func(space string, req SaveRawDocRequest) (any, error) {
			trimmedPath := strings.TrimPrefix(strings.TrimSpace(req.Path), "./")
			if strings.TrimSpace(req.Space) != "" || !strings.HasPrefix(trimmedPath, core.KnowledgeRoot+"/") {
				return s.home.WriteRawDocWithForce(space, req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
			}
			return s.home.SaveRawDocWithForce(req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
		})

	case operation == "doc/verify" && post:
		return mutateSpacePost(s, body, func(r VerifyDocRequest) string { return r.Space }, func(space string, req VerifyDocRequest) (any, error) {
			return s.home.VerifyDoc(firstNonEmpty(req.Target, req.Path), space, req.By, req.StaleAfter, req.Reason)
		})

	case operation == "doc/unverify" && post:
		return mutateSpacePost(s, body, func(r TargetReasonRequest) string { return r.Space }, func(space string, req TargetReasonRequest) (any, error) {
			return s.home.UnverifyDoc(firstNonEmpty(req.Target, req.Path), space, req.Reason)
		})

	case operation == "doc/deprecate" && post:
		return mutateSpacePost(s, body, func(r TargetReasonRequest) string { return r.Space }, func(space string, req TargetReasonRequest) (any, error) {
			return s.home.DeprecateDoc(firstNonEmpty(req.Target, req.Path), space, req.SupersededBy, req.Reason)
		})

	case operation == "doc/restore" && post:
		return mutateSpacePost(s, body, func(r TargetReasonRequest) string { return r.Space }, func(space string, req TargetReasonRequest) (any, error) {
			return s.home.RestoreDoc(firstNonEmpty(req.Target, req.Path), space, req.Reason)
		})

	case operation == "doc/delete" && post:
		return mutateSpacePost(s, body, func(r SpacePathRequest) string { return r.Space }, func(space string, req SpacePathRequest) (any, error) {
			rel, err := s.home.DeleteDoc(req.Path, space, req.Reason)
			return PathResult{Path: rel}, err
		})

	case operation == "folder/create" && post:
		return mutateSpacePost(s, body, func(r SpacePathRequest) string { return r.Space }, func(space string, req SpacePathRequest) (any, error) {
			rel, err := s.home.CreateFolder(space, req.Path)
			return PathResult{Path: rel}, err
		})

	case operation == "folder/delete" && post:
		return mutateSpacePost(s, body, func(r SpacePathRequest) string { return r.Space }, func(space string, req SpacePathRequest) (any, error) {
			rel, err := s.home.DeleteFolder(req.Path, space, req.Reason)
			return PathResult{Path: rel}, err
		})

	case operation == "search" && post:
		return handlePost(body, func(opts core.SearchOptions) (any, error) {
			return s.home.Search(opts)
		})

	case operation == "search" && !post:
		scope, err := parseQueryScope(q)
		if err != nil {
			return nil, err
		}
		metaFilters, err := parseMetaQuery(q["meta"])
		if err != nil {
			return nil, err
		}
		limit, err := parseIntParam(q, "limit", 0, "결과 수는 숫자로 지정하세요")
		if err != nil {
			return nil, err
		}
		expandHops, err := parseIntParam(q, "expand_hops", 0, "확장 홉 수는 숫자로 지정하세요")
		if err != nil {
			return nil, err
		}
		queryText := get("q")
		if queryText == "" {
			queryText = get("query")
		}
		return s.home.Search(core.SearchOptions{
			Query:             queryText,
			Scope:             scope,
			Types:             splitCSVQuery(q["type"]),
			Trust:             get("trust"),
			Tags:              splitCSVQuery(q["tag"]),
			Status:            get("status"),
			Meta:              metaFilters,
			MetaExists:        splitCSVQuery(q["meta_exists"]),
			IncludeDone:       get("done") == "1" || get("include_done") == "1",
			IncludeDeprecated: get("deprecated") == "1" || get("include_deprecated") == "1",
			AllTerms:          get("all_terms") == "1",
			Limit:             limit,
			ExpandHops:        expandHops,
		})

	case operation == "search/suggest" && !post:
		scope, err := parseQueryScope(q)
		if err != nil {
			return nil, err
		}
		limit, err := parseIntParam(q, "limit", 0, "결과 수는 숫자로 지정하세요")
		if err != nil {
			return nil, err
		}
		items, err := s.home.Suggest(core.SuggestOptions{
			Scope:  scope,
			Field:  get("field"),
			Key:    get("key"),
			Prefix: get("prefix"),
			Limit:  limit,
		})
		if err != nil {
			return nil, err
		}
		return SuggestResult{Items: nonNilSlice(items)}, nil

	case operation == "attention/count" && !post:
		scope, err := parseQueryScope(q)
		if err != nil {
			return nil, err
		}
		rep, err := s.home.Attention(scope)
		if err != nil {
			return nil, err
		}
		return AttentionCountResult{Count: rep.Count()}, nil

	case operation == "attention" && !post:
		scope, err := parseQueryScope(q)
		if err != nil {
			return nil, err
		}
		rep, err := s.home.Attention(scope)
		if err != nil {
			return nil, err
		}
		out := &AttentionResult{Items: rep.Items, Skills: rep.Skills}
		if get("include_validation") == "1" {
			hist, err := s.home.History("", "", 20)
			if err != nil {
				return nil, err
			}
			issues, err := s.home.ValidateWithOptions(scope, true, false)
			if err != nil {
				return nil, err
			}
			out.History = hist
			out.Issues = nonNilSlice(issues)
		}
		return out, nil

	case operation == "validate" && post:
		var req ValidateRequest
		if err := decodeOptionalBody(body, &req); err != nil {
			return nil, err
		}
		if !req.Scope.All && len(req.Scope.Spaces) == 0 {
			req.Scope = core.Scope{All: true}
		}
		issues, err := s.home.ValidateWithOptions(req.Scope, req.CheckDrift, req.CheckMentions)
		if err != nil {
			return nil, err
		}
		return ValidateResult{Issues: nonNilSlice(issues)}, nil

	case operation == "sync-indexes" && post:
		paths, err := s.home.SyncIndexes()
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return SyncIndexesResult{Paths: nonNilSlice(paths)}, nil

	case operation == "correct" && post:
		return handlePost(body, func(req core.CorrectRequest) (any, error) {
			if req.Space != "" {
				sp, err := parseOptionalSpace(req.Space)
				if err != nil {
					return nil, err
				}
				req.Space = sp
			}
			plan, err := s.home.Correct(req)
			if err != nil {
				return nil, err
			}
			if plan.Applied {
				s.NotifyRevision()
			}
			return plan, nil
		})

	case operation == "dedup" && post:
		return handlePost(body, func(req DedupRequest) (any, error) {
			space, err := parseOptionalSpace(req.Space)
			if err != nil {
				return nil, err
			}
			plan, err := s.home.Dedup(req.Keep, req.Remove, space, req.Apply, req.By)
			if err != nil {
				return nil, err
			}
			if plan.Applied {
				s.NotifyRevision()
			}
			return plan, nil
		})

	case operation == "history" && !post:
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		limit, err := parseIntParam(q, "limit", 20, "결과 수는 숫자로 지정하세요")
		if err != nil {
			return nil, err
		}
		entries, err := s.home.History(space, get("path"), limit)
		if err != nil {
			return nil, err
		}
		return HistoryResult{Entries: nonNilSlice(entries)}, nil

	case operation == "diff" && !post:
		if source := strings.TrimSpace(get("skill")); source != "" {
			diff, err := s.home.SkillDiff(source)
			return &DiffResult{Diff: diff}, err
		}
		docPath, fromID, toID, id := strings.TrimSpace(get("path")), strings.TrimSpace(get("from")), strings.TrimSpace(get("to")), strings.TrimSpace(get("id"))
		if docPath != "" && fromID != "" && toID != "" {
			fromEntry, toEntry, diff, err := s.home.DocRangeDiff(docPath, fromID, toID)
			return &DiffResult{From: fromEntry, To: toEntry, Diff: diff}, err
		}
		if docPath != "" && id != "" {
			entry, diff, err := s.home.DocCommitDiff(docPath, id)
			return &DiffResult{Entry: entry, Diff: diff}, err
		}
		if id != "" {
			entry, diff, err := s.home.CommitDiff(id)
			return &DiffResult{Entry: entry, Diff: diff}, err
		}
		return nil, errors.New("비교할 이력 ID 또는 스킬 묶음을 지정하세요")

	case operation == "history/revert" && post:
		return mutatePost(s, body, func(req RevertRequest) (any, error) {
			entry, err := s.home.RevertCommit(req.ID, req.Force)
			return RevertResult{Entry: entry}, err
		})

	case operation == "skills" && !post:
		deviceID := firstNonEmpty(get("device_id"), caller.ID)
		sources, err := s.home.SkillsForDevice(deviceID)
		return SkillsResult{DeviceID: deviceID, Sources: sources}, err

	case operation == "skills/browse" && !post:
		return s.home.SkillBrowseForDevice(get("path"), firstNonEmpty(get("device_id"), caller.ID))

	case operation == "skills/file" && !post:
		return s.home.ReadSkillFile(get("path"))

	case operation == "skills/folders" && !post:
		folders, err := s.home.SkillFolders()
		return SkillFoldersResult{Folders: folders}, err

	case operation == "skills/updates" && !post:
		updates, err := s.home.SkillUpdates()
		return SkillUpdatesResult{Updates: updates}, err

	case operation == "skills/manifest" && !post:
		items, err := s.home.SkillManifest()
		return SkillManifestResult{Items: items}, err

	case operation == "skills/bundle" && post:
		return handlePost(body, func(req SkillBundleRequest) (any, error) {
			items, err := s.home.SkillBundle(req.IDs)
			return SkillBundleResult{Items: items}, err
		})

	case operation == "skills/upload" && post:
		return mutatePost(s, body, func(req core.SkillUploadRequest) (any, error) {
			return s.home.SkillUpload(req)
		})

	case operation == "skills/new" && post:
		return mutatePost(s, body, func(req SkillNewRequest) (any, error) {
			abs, err := s.home.SkillNew(req.Name, req.Description)
			return SkillNewResult{Path: "skills/own/" + strings.TrimSpace(req.Name) + "/SKILL.md", Absolute: abs}, err
		})

	case operation == "skills/mkdir" && post:
		return mutatePost(s, body, func(req PathResult) (any, error) {
			return PathResult{Path: req.Path}, s.home.SkillMkdir(req.Path)
		})

	case operation == "skills/rmdir" && post:
		return mutatePost(s, body, func(req PathResult) (any, error) {
			return PathResult{Path: req.Path}, s.home.SkillRmdir(req.Path)
		})

	case operation == "skills/move" && post:
		return mutatePost(s, body, func(req SkillMoveRequest) (any, error) {
			dest, err := s.home.SkillMove(req.From, req.To)
			return PathResult{Path: dest}, err
		})

	case operation == "skills/fork" && post:
		return mutatePost(s, body, func(req SkillForkRequest) (any, error) {
			return s.home.SkillForkForDevice(firstNonEmpty(req.DeviceID, caller.ID), firstNonEmpty(req.Pattern, req.ID))
		})

	case operation == "skills/add" && post:
		return mutatePost(s, body, func(req SkillAddRequest) (any, error) {
			return s.home.SkillAdd(req.URL, req.Name)
		})

	case operation == "skills/remove" && post:
		return mutatePost(s, body, func(req SkillSourceRequest) (any, error) {
			return SkillSourceRequest{Source: req.Source}, s.home.SkillRemove(req.Source)
		})

	case operation == "skills/fetch" && post:
		return mutateOptPost(s, body, func(req SkillSourceRequest) (any, error) {
			updates, err := s.home.SkillFetch(req.Source)
			return SkillUpdatesResult{Updates: updates}, err
		})

	case operation == "skills/resolve" && post:
		return mutatePost(s, body, func(req SkillResolveRequest) (any, error) {
			return SkillSourceRequest{Source: req.Source}, s.home.SkillResolve(req.Source, req.Action)
		})

	case operation == "devices" && !post:
		devices, err := s.listDevices(caller.ID)
		if err != nil {
			return nil, err
		}
		catalog, err := s.home.SkillsForDevice(caller.ID)
		if err != nil {
			return nil, err
		}
		return &DevicesResult{
			CallerDeviceID: caller.ID,
			Devices:        devices,
			Catalog:        catalog,
			DefaultTargets: append([]string{}, core.DefaultSkillTargetKeys...),
		}, nil

	case operation == "devices/skills" && !post:
		return s.deviceFor(caller.ID, get("device_id"))

	case operation == "devices/skills/apply" && post:
		return mutatePost(s, body, func(req DeviceSkillApplyRequest) (any, error) {
			dev, err := s.deviceFor(caller.ID, req.DeviceID)
			if err != nil {
				return nil, err
			}
			if _, err := s.home.SaveDeviceSkills(dev.ID, dev.Name, req.Skills, nil); err != nil {
				return nil, err
			}
			updated, err := s.deviceFor(caller.ID, dev.ID)
			if err != nil {
				return nil, err
			}
			return &DeviceSkillApplyResult{Device: *updated}, nil
		})

	case operation == "devices/skills/toggle" && post:
		return mutatePost(s, body, func(req DeviceSkillToggleRequest) (any, error) {
			dev, err := s.deviceFor(caller.ID, req.DeviceID)
			if err != nil {
				return nil, err
			}
			_, matched, err := s.home.ToggleDeviceSkills(dev.ID, dev.Name, req.Patterns, req.Target, req.On)
			if err != nil {
				return nil, err
			}
			updated, err := s.deviceFor(caller.ID, dev.ID)
			if err != nil {
				return nil, err
			}
			return &DeviceSkillApplyResult{Device: *updated, Skills: matched}, nil
		})

	case operation == "devices/skills/copy" && post:
		return mutatePost(s, body, func(req DeviceSkillCopyRequest) (any, error) {
			if strings.TrimSpace(req.FromDeviceID) == "" || strings.TrimSpace(req.ToDeviceID) == "" {
				return nil, errors.New("복사할 원본 기기와 대상 기기를 지정하세요")
			}
			fromDev, err := s.deviceFor(caller.ID, req.FromDeviceID)
			if err != nil {
				return nil, err
			}
			toDev, err := s.deviceFor(caller.ID, req.ToDeviceID)
			if err != nil {
				return nil, err
			}
			if _, err := s.home.SaveDeviceSkills(toDev.ID, toDev.Name, fromDev.Skills, nil); err != nil {
				return nil, err
			}
			updated, err := s.deviceFor(caller.ID, toDev.ID)
			if err != nil {
				return nil, err
			}
			return &DeviceSkillApplyResult{Device: *updated}, nil
		})

	case operation == "devices/skills/synced" && post:
		return mutateOptPost(s, body, func(req DeviceSyncedRequest) (any, error) {
			dev, err := s.deviceFor(caller.ID, req.DeviceID)
			if err != nil {
				return nil, err
			}
			at := time.Now().UTC()
			if trimmed := strings.TrimSpace(req.At); trimmed != "" {
				parsed, perr := time.Parse(time.RFC3339, trimmed)
				if perr != nil {
					return nil, errors.New("시각 형식(RFC3339)을 확인하세요")
				}
				at = parsed.UTC()
			}
			if err := s.home.MarkDeviceSynced(dev.ID, at); err != nil {
				return nil, err
			}
			return s.deviceFor(caller.ID, dev.ID)
		})

	case operation == "pair/tickets" && post:
		var req IssueTicketRequest
		if err := decodeOptionalBody(body, &req); err != nil {
			return nil, err
		}
		var ttl time.Duration
		if trimmed := strings.TrimSpace(req.TTL); trimmed != "" {
			parsed, perr := time.ParseDuration(trimmed)
			if perr != nil || parsed <= 0 {
				return nil, errors.New("TTL 형식을 확인하세요 (예: 10m, 1h)")
			}
			ttl = parsed
		}
		return s.peers.IssueTicket(ttl)

	case operation == "peers" && !post:
		peers, err := s.peers.ListPeers()
		return PeersResult{Peers: peers}, err

	case operation == "peers/revoke" && post:
		return mutatePost(s, body, func(req RevokePeerRequest) (any, error) {
			id := firstNonEmpty(req.DeviceID, req.PeerID)
			if err := s.peers.RevokePeer(id); err != nil {
				return nil, err
			}
			s.dropDeviceSessions(id)
			return RevokePeerResult{DeviceID: id}, nil
		})
	}

	return nil, core.ErrNotFound
}
