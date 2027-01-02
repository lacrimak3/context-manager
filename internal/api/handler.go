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

func (s *Server) Home() core.Home {
	return s.home
}

func (s *Server) Peers() *PeerStore {
	return s.peers
}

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
		dup := false
		for _, existing := range scope.Spaces {
			if existing == sp {
				dup = true
				break
			}
		}
		if !dup {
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
	if len(values) == 0 {
		return nil
	}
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
		body, err = readBoundedBody(r.Body, limit)
		if err != nil {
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
		var req PairExchangeRequest
		if err := decodeBody(body, &req); err != nil {
			writeError(w, err)
			return
		}
		res, err := s.peers.ExchangeTicket(req.Code, req.Name)
		if err != nil {
			writeError(w, err)
			return
		}
		s.NotifyRevision()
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
		if corePages[i].Guide != "" {
			if text, ok := builtinGuideContent[corePages[i].Guide]; ok {
				corePages[i].Content = text
			}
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
		entry := PluginHelp{
			Name:     name,
			Commands: cmdsByPlugin[name],
		}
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
			pluginHelps = append(pluginHelps, PluginHelp{
				Name:     name,
				Commands: cmdsByPlugin[name],
			})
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
	out := []DeviceInfo{
		{
			ID:           core.HostDeviceID,
			Name:         hostCfg.Name,
			Kind:         "host",
			Self:         callerID == core.HostDeviceID,
			LastSyncedAt: hostCfg.LastSyncedAt,
			Skills:       core.NormalizeDeviceSkillsConfig(hostCfg.Skills),
		},
	}
	for _, p := range peers {
		devCfg := df.Devices[p.ID]
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = strings.TrimSpace(devCfg.Name)
		}
		if name == "" {
			name = p.ID
		}
		out = append(out, DeviceInfo{
			ID:           p.ID,
			Name:         name,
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
	targetID := strings.TrimSpace(deviceID)
	if targetID == "" {
		targetID = callerID
	}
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
		p := s.home.Plugins.ByName(name)
		wp, ok := p.(core.WebPlugin)
		if !ok {
			return nil, core.ErrNotFound
		}
		res, err := wp.HandleWeb(s.home, core.WebRequest{
			Method: method,
			Action: action,
			Query:  get,
			Body:   body,
		})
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
		if ws == nil {
			ws = []string{}
		}
		return WorkspacesResult{Workspaces: ws}, nil

	case operation == "start" && !post:
		wsRaw := firstNonEmpty(get("workspace"), get("scope"))
		if wsRaw == "" && get("preview") == "1" {
			bg := s.home.BuiltinGuides("")
			return &StartResult{
				Workspace: "",
				Command:   "ctm start --scope <워크스페이스>",
				Guide:     bg.StartGuide,
				Content:   bg.StartGuide,
			}, nil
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
		target := firstNonEmpty(get("path"), get("target"))
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		det, err := s.home.ReadDetail(target, space)
		if err != nil {
			return nil, err
		}
		return det, nil

	case operation == "doc/read" && !post:
		target := firstNonEmpty(get("target"), get("path"))
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		doc, err := s.home.Read(target, space)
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
		target := firstNonEmpty(get("target"), get("path"))
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		if rawDepth := strings.TrimSpace(get("depth")); rawDepth != "" {
			if n, err := strconv.Atoi(rawDepth); err != nil || n < 1 {
				return nil, errors.New("depth는 1 이상의 숫자여야 합니다")
			}
		}
		return s.home.Neighbors(target, space)

	case operation == "doc/write" && post:
		var req WriteDocRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.WriteDoc(space, req.Path, req.Input)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/create" && post:
		var req CreateDocRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.CreateDocWithForce(space, req.Path, req.Type, req.Title, req.Status, req.Body, req.By, req.Meta, req.Force)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/update" && post:
		var req UpdateDocRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		doc, err := s.home.UpdateDoc(req.Path, req.DocInput)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/save" && post:
		var req SaveRawDocRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		var doc *core.Doc
		trimmedPath := strings.TrimPrefix(strings.TrimSpace(req.Path), "./")
		if strings.TrimSpace(req.Space) != "" || !strings.HasPrefix(trimmedPath, core.KnowledgeRoot+"/") {
			doc, err = s.home.WriteRawDocWithForce(space, req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
		} else {
			doc, err = s.home.SaveRawDocWithForce(req.Path, req.Content, req.Base, req.By, req.Verify, req.Force)
		}
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/verify" && post:
		var req VerifyDocRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.VerifyDoc(firstNonEmpty(req.Target, req.Path), space, req.By, req.StaleAfter, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/unverify" && post:
		var req TargetReasonRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.UnverifyDoc(firstNonEmpty(req.Target, req.Path), space, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/deprecate" && post:
		var req TargetReasonRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.DeprecateDoc(firstNonEmpty(req.Target, req.Path), space, req.SupersededBy, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/restore" && post:
		var req TargetReasonRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		doc, err := s.home.RestoreDoc(firstNonEmpty(req.Target, req.Path), space, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return doc, nil

	case operation == "doc/delete" && post:
		var req SpacePathRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		rel, err := s.home.DeleteDoc(req.Path, space, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: rel}, nil

	case operation == "folder/create" && post:
		var req SpacePathRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		rel, err := s.home.CreateFolder(space, req.Path)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: rel}, nil

	case operation == "folder/delete" && post:
		var req SpacePathRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		space, err := parseOptionalSpace(req.Space)
		if err != nil {
			return nil, err
		}
		rel, err := s.home.DeleteFolder(req.Path, space, req.Reason)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: rel}, nil

	case operation == "search" && post:
		var opts core.SearchOptions
		if err := decodeBody(body, &opts); err != nil {
			return nil, err
		}
		return s.home.Search(opts)

	case operation == "search" && !post:
		scope, err := parseQueryScope(q)
		if err != nil {
			return nil, err
		}
		metaFilters, err := parseMetaQuery(q["meta"])
		if err != nil {
			return nil, err
		}
		limit := 0
		if raw := strings.TrimSpace(get("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("결과 수는 숫자로 지정하세요")
			}
			limit = n
		}
		expandHops := 0
		if raw := strings.TrimSpace(get("expand_hops")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("확장 홉 수는 숫자로 지정하세요")
			}
			expandHops = n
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
		limit := 0
		if raw := strings.TrimSpace(get("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("결과 수는 숫자로 지정하세요")
			}
			limit = n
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
		if items == nil {
			items = []core.SuggestItem{}
		}
		return SuggestResult{Items: items}, nil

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
		out := &AttentionResult{
			Items:  rep.Items,
			Skills: rep.Skills,
		}
		if get("include_validation") == "1" {
			hist, herr := s.home.History("", "", 20)
			if herr != nil {
				return nil, herr
			}
			issues, verr := s.home.ValidateWithOptions(scope, true, false)
			if verr != nil {
				return nil, verr
			}
			if issues == nil {
				issues = []core.ValidationIssue{}
			}
			out.History = hist
			out.Issues = issues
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
		if issues == nil {
			issues = []core.ValidationIssue{}
		}
		return ValidateResult{Issues: issues}, nil

	case operation == "sync-indexes" && post:
		paths, err := s.home.SyncIndexes()
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		if paths == nil {
			paths = []string{}
		}
		return SyncIndexesResult{Paths: paths}, nil

	case operation == "correct" && post:
		var req core.CorrectRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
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

	case operation == "dedup" && post:
		var req DedupRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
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

	case operation == "history" && !post:
		space, err := parseOptionalSpace(get("space"))
		if err != nil {
			return nil, err
		}
		limit := 20
		if raw := strings.TrimSpace(get("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("결과 수는 숫자로 지정하세요")
			}
			limit = n
		}
		entries, err := s.home.History(space, get("path"), limit)
		if err != nil {
			return nil, err
		}
		if entries == nil {
			entries = []core.CommitEntry{}
		}
		return HistoryResult{Entries: entries}, nil

	case operation == "diff" && !post:
		if source := strings.TrimSpace(get("skill")); source != "" {
			diff, err := s.home.SkillDiff(source)
			if err != nil {
				return nil, err
			}
			return &DiffResult{Diff: diff}, nil
		}
		docPath := strings.TrimSpace(get("path"))
		fromID := strings.TrimSpace(get("from"))
		toID := strings.TrimSpace(get("to"))
		id := strings.TrimSpace(get("id"))
		if docPath != "" && fromID != "" && toID != "" {
			fromEntry, toEntry, diff, err := s.home.DocRangeDiff(docPath, fromID, toID)
			if err != nil {
				return nil, err
			}
			return &DiffResult{From: fromEntry, To: toEntry, Diff: diff}, nil
		}
		if docPath != "" && id != "" {
			entry, diff, err := s.home.DocCommitDiff(docPath, id)
			if err != nil {
				return nil, err
			}
			return &DiffResult{Entry: entry, Diff: diff}, nil
		}
		if id != "" {
			entry, diff, err := s.home.CommitDiff(id)
			if err != nil {
				return nil, err
			}
			return &DiffResult{Entry: entry, Diff: diff}, nil
		}
		return nil, errors.New("비교할 이력 ID 또는 스킬 묶음을 지정하세요")

	case operation == "history/revert" && post:
		var req RevertRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		entry, err := s.home.RevertCommit(req.ID, req.Force)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return RevertResult{Entry: entry}, nil

	case operation == "skills" && !post:
		deviceID := firstNonEmpty(get("device_id"), caller.ID)
		sources, err := s.home.SkillsForDevice(deviceID)
		if err != nil {
			return nil, err
		}
		return SkillsResult{DeviceID: deviceID, Sources: sources}, nil

	case operation == "skills/browse" && !post:
		deviceID := firstNonEmpty(get("device_id"), caller.ID)
		return s.home.SkillBrowseForDevice(get("path"), deviceID)

	case operation == "skills/file" && !post:
		return s.home.ReadSkillFile(get("path"))

	case operation == "skills/folders" && !post:
		folders, err := s.home.SkillFolders()
		if err != nil {
			return nil, err
		}
		return SkillFoldersResult{Folders: folders}, nil

	case operation == "skills/updates" && !post:
		updates, err := s.home.SkillUpdates()
		if err != nil {
			return nil, err
		}
		return SkillUpdatesResult{Updates: updates}, nil

	case operation == "skills/manifest" && !post:
		items, err := s.home.SkillManifest()
		if err != nil {
			return nil, err
		}
		return SkillManifestResult{Items: items}, nil

	case operation == "skills/bundle" && post:
		var req SkillBundleRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		items, err := s.home.SkillBundle(req.IDs)
		if err != nil {
			return nil, err
		}
		return SkillBundleResult{Items: items}, nil

	case operation == "skills/upload" && post:
		var req core.SkillUploadRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		sk, err := s.home.SkillUpload(req)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return sk, nil

	case operation == "skills/new" && post:
		var req SkillNewRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		abs, err := s.home.SkillNew(req.Name, req.Description)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return SkillNewResult{
			Path:     "skills/own/" + strings.TrimSpace(req.Name) + "/SKILL.md",
			Absolute: abs,
		}, nil

	case operation == "skills/mkdir" && post:
		var req PathResult
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		if err := s.home.SkillMkdir(req.Path); err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: req.Path}, nil

	case operation == "skills/rmdir" && post:
		var req PathResult
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		if err := s.home.SkillRmdir(req.Path); err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: req.Path}, nil

	case operation == "skills/move" && post:
		var req SkillMoveRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		dest, err := s.home.SkillMove(req.From, req.To)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return PathResult{Path: dest}, nil

	case operation == "skills/fork" && post:
		var req SkillForkRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		pattern := firstNonEmpty(req.Pattern, req.ID)
		deviceID := firstNonEmpty(req.DeviceID, caller.ID)
		res, err := s.home.SkillForkForDevice(deviceID, pattern)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return res, nil

	case operation == "skills/add" && post:
		var req SkillAddRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		src, err := s.home.SkillAdd(req.URL, req.Name)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return src, nil

	case operation == "skills/remove" && post:
		var req SkillSourceRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		if err := s.home.SkillRemove(req.Source); err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return SkillSourceRequest{Source: req.Source}, nil

	case operation == "skills/fetch" && post:
		var req SkillSourceRequest
		if err := decodeOptionalBody(body, &req); err != nil {
			return nil, err
		}
		updates, err := s.home.SkillFetch(req.Source)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return SkillUpdatesResult{Updates: updates}, nil

	case operation == "skills/resolve" && post:
		var req SkillResolveRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		if err := s.home.SkillResolve(req.Source, req.Action); err != nil {
			return nil, err
		}
		s.NotifyRevision()
		return SkillSourceRequest{Source: req.Source}, nil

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
		var req DeviceSkillApplyRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		dev, err := s.deviceFor(caller.ID, req.DeviceID)
		if err != nil {
			return nil, err
		}
		if _, err := s.home.SaveDeviceSkills(dev.ID, dev.Name, req.Skills, nil); err != nil {
			return nil, err
		}
		s.NotifyRevision()
		updated, err := s.deviceFor(caller.ID, dev.ID)
		if err != nil {
			return nil, err
		}
		return &DeviceSkillApplyResult{Device: *updated}, nil

	case operation == "devices/skills/toggle" && post:
		var req DeviceSkillToggleRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		dev, err := s.deviceFor(caller.ID, req.DeviceID)
		if err != nil {
			return nil, err
		}
		_, matched, err := s.home.ToggleDeviceSkills(dev.ID, dev.Name, req.Patterns, req.Target, req.On)
		if err != nil {
			return nil, err
		}
		s.NotifyRevision()
		updated, err := s.deviceFor(caller.ID, dev.ID)
		if err != nil {
			return nil, err
		}
		return &DeviceSkillApplyResult{Device: *updated, Skills: matched}, nil

	case operation == "devices/skills/copy" && post:
		var req DeviceSkillCopyRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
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
		s.NotifyRevision()
		updated, err := s.deviceFor(caller.ID, toDev.ID)
		if err != nil {
			return nil, err
		}
		return &DeviceSkillApplyResult{Device: *updated}, nil

	case operation == "devices/skills/synced" && post:
		var req DeviceSyncedRequest
		if err := decodeOptionalBody(body, &req); err != nil {
			return nil, err
		}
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
		s.NotifyRevision()
		return s.deviceFor(caller.ID, dev.ID)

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
		if err != nil {
			return nil, err
		}
		return PeersResult{Peers: peers}, nil

	case operation == "peers/revoke" && post:
		var req RevokePeerRequest
		if err := decodeBody(body, &req); err != nil {
			return nil, err
		}
		id := firstNonEmpty(req.DeviceID, req.PeerID)
		if err := s.peers.RevokePeer(id); err != nil {
			return nil, err
		}
		s.dropDeviceSessions(id)
		s.NotifyRevision()
		return RevokePeerResult{DeviceID: id}, nil
	}

	return nil, core.ErrNotFound
}
