package web

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"html"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ctm/internal/client"
	"ctm/internal/protocol"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
)

//go:embed web
var webAssets embed.FS

var markdown = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(gmhtml.WithHardWraps()),
)

func renderHTML(body string) string {
	var out bytes.Buffer
	if err := markdown.Convert([]byte(body), &out); err != nil {
		return ""
	}
	return out.String()
}

type HelpPage struct {
	Command string `json:"command"`
	Title   string `json:"title,omitempty"`
	Group   string `json:"group,omitempty"`
	Parent  string `json:"parent,omitempty"`
	Plugin  string `json:"plugin,omitempty"`
	Guide   string `json:"-"`
	Content string `json:"content"`
}

type Web struct {
	Manager  *client.Manager
	Help     []HelpPage
	BasePath string

	initOnce  sync.Once
	base      string
	baseErr   error
	indexHTML []byte
}

type object = map[string]any

func NormalizeBasePath(raw string) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "/" {
		return "", nil
	}
	if strings.ContainsAny(trimmed, "?#\\ \t\r\n\"'<>") || strings.Contains(trimmed, "//") {
		return "", errors.New("기본 경로 형식을 확인하세요")
	}
	if !strings.HasPrefix(trimmed, "/") {
		trimmed = "/" + trimmed
	}
	trimmed = strings.TrimRight(trimmed, "/")
	for _, seg := range strings.Split(trimmed[1:], "/") {
		if seg == "." || seg == ".." {
			return "", errors.New("기본 경로 형식을 확인하세요")
		}
	}
	return trimmed, nil
}

func renderIndexHTML(raw []byte, base string) []byte {
	doc := string(raw)
	escaped := html.EscapeString(base)
	meta := `<meta name="ctm-base" content="` + escaped + `">`
	if strings.Contains(doc, "</head>") {
		doc = strings.Replace(doc, "</head>", "  "+meta+"\n</head>", 1)
	}
	replacements := [][2]string{
		{`src="/theme.js"`, `src="` + escaped + `/theme.js"`},
		{`src="./app.js"`, `src="` + escaped + `/app.js"`},
		{`href="./app.css"`, `href="` + escaped + `/app.css"`},
	}
	for _, pair := range replacements {
		doc = strings.ReplaceAll(doc, pair[0], pair[1])
	}
	return []byte(doc)
}

func (web *Web) ensureInit() error {
	web.initOnce.Do(func() {
		web.base, web.baseErr = NormalizeBasePath(web.BasePath)
		if web.baseErr != nil {
			return
		}
		raw, _ := webAssets.ReadFile("web/index.html")
		web.indexHTML = renderIndexHTML(raw, web.base)
	})
	return web.baseErr
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func requestHostID(r *http.Request) string {
	if h := strings.TrimSpace(r.URL.Query().Get("host")); h != "" {
		return h
	}
	if h := strings.TrimSpace(r.Header.Get("X-CTM-Host")); h != "" {
		return h
	}
	return ""
}

func (web *Web) resolveHostID(r *http.Request) string {
	if h := requestHostID(r); h != "" {
		return h
	}
	if web.Manager != nil {
		if def := strings.TrimSpace(web.Manager.DefaultHostID()); def != "" {
			return def
		}
	}
	return client.LocalHostID
}

func (web *Web) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	if err := web.ensureInit(); err != nil {
		reply(w, http.StatusInternalServerError, object{"error": err.Error()})
		return
	}
	base := web.base
	relPath := r.URL.Path
	if base != "" {
		if relPath == base {
			target := base + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		trimmed, ok := strings.CutPrefix(relPath, base+"/")
		if !ok {
			reply(w, http.StatusNotFound, object{"error": "대상 없음"})
			return
		}
		relPath = "/" + trimmed
	}
	static := map[string][2]string{
		"/":            {"web/index.html", "text/html; charset=utf-8"},
		"/app.js":      {"web/app.js", "text/javascript; charset=utf-8"},
		"/app.css":     {"web/app.css", "text/css; charset=utf-8"},
		"/theme.js":    {"web/theme.js", "text/javascript; charset=utf-8"},
		"/favicon.ico": {"", ""},
	}
	if asset, ok := static[relPath]; ok && r.Method == http.MethodGet {
		if asset[0] == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", asset[1])
		if relPath == "/" {
			_, _ = w.Write(web.indexHTML)
			return
		}
		raw, _ := webAssets.ReadFile(asset[0])
		_, _ = w.Write(raw)
		return
	}
	operation, ok := strings.CutPrefix(relPath, "/api/")
	if !ok {
		reply(w, http.StatusNotFound, object{"error": "대상 없음"})
		return
	}
	hostID := web.resolveHostID(r)
	if operation == "events" && r.Method == http.MethodGet {
		web.serveEvents(w, r, hostID)
		return
	}
	var body []byte
	if r.Method == http.MethodPost {
		if r.Header.Get("X-CTM") != "1" {
			reply(w, http.StatusForbidden, object{"error": "요청 확인 실패"})
			return
		}
		var err error
		if body, err = io.ReadAll(io.LimitReader(r.Body, 8<<20)); err != nil {
			reply(w, http.StatusBadRequest, object{"error": "요청 읽기 실패"})
			return
		}
	} else if r.Method != http.MethodGet {
		reply(w, http.StatusMethodNotAllowed, object{"error": "지원하지 않는 요청"})
		return
	}
	value, err := web.api(r.Context(), hostID, r.Method, operation, r.URL.Query(), body)
	if err != nil {
		status, code := http.StatusBadRequest, "failed"
		payload := object{"error": err.Error()}
		switch {
		case errors.Is(err, protocol.ErrNotFound):
			status, code = http.StatusNotFound, "not_found"
		case errors.Is(err, protocol.ErrUnauthorized):
			status, code = http.StatusUnauthorized, "unauthorized"
		case errors.Is(err, protocol.ErrForbidden):
			status, code = http.StatusForbidden, "forbidden"
		case errors.Is(err, protocol.ErrConflict):
			status, code = http.StatusConflict, "conflict"
			var pe *protocol.Error
			if errors.As(err, &pe) && len(pe.Conflicts) > 0 {
				payload["conflicts"] = pe.Conflicts
			}
		case errors.Is(err, protocol.ErrWriteBlocked):
			status, code = http.StatusConflict, "write_blocked"
			var pe *protocol.Error
			if errors.As(err, &pe) && len(pe.Issues) > 0 {
				payload["issues"] = pe.Issues
			}
		case errors.Is(err, protocol.ErrSkillConflict):
			status, code = http.StatusConflict, "skill_conflict"
		case errors.Is(err, protocol.ErrUnavailable):
			status, code = http.StatusServiceUnavailable, "unavailable"
		}
		payload["code"] = code
		log.Printf("ctm web %s: %v", operation, err)
		reply(w, status, payload)
		return
	}
	reply(w, http.StatusOK, value)
}

func (web *Web) serveEvents(w http.ResponseWriter, r *http.Request, hostID string) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		reply(w, http.StatusInternalServerError, object{"error": "스트림을 지원하지 않습니다"})
		return
	}
	b, _, err := web.Manager.Open(r.Context(), hostID)
	if err != nil {
		reply(w, http.StatusBadGateway, object{"error": err.Error()})
		return
	}
	ch, err := b.SubscribeRevision(r.Context())
	if err != nil {
		reply(w, http.StatusBadGateway, object{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	writeEvent := func(value string) bool {
		if _, err := io.WriteString(w, "event: revision\ndata: "+value+"\n\n"); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}

	rev, _ := b.Revision(r.Context())
	if !writeEvent(rev) {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case nextRev, ok := <-ch:
			if !ok {
				return
			}
			if !writeEvent(nextRev) {
				return
			}
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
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

func (web *Web) api(ctx context.Context, hostID, method, operation string, q url.Values, body []byte) (any, error) {
	post := method == http.MethodPost
	get := q.Get
	decode := func(target any) error {
		if err := json.Unmarshal(body, target); err != nil {
			return errors.New("요청 형식을 확인하세요")
		}
		return nil
	}

	switch {
	case operation == "hosts" && !post:
		hosts, defID, err := web.Manager.ListHosts(ctx)
		if err != nil {
			return nil, err
		}
		return object{"hosts": hosts, "default": defID, "active": hostID}, nil
	case operation == "hosts/default" && post:
		var req struct {
			ID string `json:"id"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		if err := web.Manager.SetDefaultHost(req.ID); err != nil {
			return nil, err
		}
		return object{"default": req.ID}, nil
	case operation == "hosts/connect-pair" && post:
		var req struct {
			Name string `json:"name"`
			Key  string `json:"key"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		cfg, err := web.Manager.ConnectPair(ctx, req.Name, req.Key)
		if err != nil {
			return nil, err
		}
		return cfg, nil
	case operation == "hosts/connect-ssh" && post:
		var req struct {
			Name    string `json:"name"`
			SSHHost string `json:"ssh_host"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		cfg, err := web.Manager.ConnectSSH(ctx, req.Name, req.SSHHost)
		if err != nil {
			return nil, err
		}
		return cfg, nil
	case operation == "hosts/remove" && post:
		var req struct {
			ID string `json:"id"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		if err := web.Manager.RemoveHost(req.ID); err != nil {
			return nil, err
		}
		return object{"removed": req.ID}, nil
	case operation == "ssh-hosts" && !post:
		return object{"hosts": web.Manager.ListSSHHosts()}, nil
	case operation == "skill-sync" && post:
		var req struct {
			Replace bool `json:"replace"`
		}
		if len(bytes.TrimSpace(body)) > 0 {
			if err := decode(&req); err != nil {
				return nil, err
			}
		}
		return web.Manager.SyncSkills(ctx, hostID, req.Replace)
	}

	b, resolvedHost, err := web.Manager.Open(ctx, hostID)
	if err != nil {
		return nil, err
	}

	switch {
	case operation == "host-peers" && !post:
		st, err := b.ShareStatus(ctx)
		if err != nil {
			return nil, err
		}
		peers := []protocol.PeerInfo{}
		if st.Role != "temporary" {
			list, err := b.ListPeers(ctx)
			if err == nil {
				peers = list
			}
		}
		return object{"host": resolvedHost, "share": st, "peers": peers}, nil
	case operation == "host-share" && post:
		var req struct {
			On bool `json:"on"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		if req.On {
			return b.StartSharing(ctx)
		}
		return b.StopSharing(ctx)
	case operation == "host-pair-key" && post:
		var req protocol.IssuePairingKeyRequest
		if len(bytes.TrimSpace(body)) > 0 {
			if err := decode(&req); err != nil {
				return nil, err
			}
		}
		return b.IssuePairingKey(ctx, req)
	case operation == "host-peer-revoke" && post:
		var req struct {
			PeerID string `json:"peer_id"`
		}
		if err := decode(&req); err != nil {
			return nil, err
		}
		if err := b.RevokePeer(ctx, req.PeerID); err != nil {
			return nil, err
		}
		return object{"peer_id": req.PeerID}, nil
	case operation == "devices" && !post:
		st, err := b.ShareStatus(ctx)
		if err != nil {
			return nil, err
		}
		if st.Role == "temporary" {
			return object{
				"host":      resolvedHost,
				"role":      st.Role,
				"device_id": st.DeviceID,
				"devices":   []protocol.DeviceInfo{},
				"catalog":   []protocol.SkillSource{},
				"targets":   []client.SkillTarget{},
			}, nil
		}
		catalog, err := b.Skills(ctx)
		if err != nil {
			return nil, err
		}
		targets, _ := client.SkillTargetList()
		devices, err := b.ListDevices(ctx)
		if err != nil {
			return nil, err
		}
		return object{
			"host":      resolvedHost,
			"role":      st.Role,
			"device_id": st.DeviceID,
			"devices":   devices,
			"catalog":   catalog,
			"targets":   targets,
		}, nil
	case operation == "device-skills/apply" && post:
		var req protocol.DeviceSkillApplyRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		return b.ApplyDeviceSkills(ctx, req)
	case operation == "device-skills/toggle" && post:
		var req protocol.DeviceSkillToggleRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		return b.ToggleDeviceSkills(ctx, req)
	case operation == "device-skills/copy" && post:
		var req protocol.DeviceSkillCopyRequest
		if err := decode(&req); err != nil {
			return nil, err
		}
		return b.CopyDeviceSkills(ctx, req)
	}

	if rest, ok := strings.CutPrefix(operation, "plugins/"); ok {
		name, action, hasAction := strings.Cut(strings.TrimRight(rest, "/"), "/")
		if !hasAction || name == "" || action == "" {
			return nil, protocol.ErrNotFound
		}
		raw, err := b.PluginCall(ctx, protocol.PluginCallRequest{
			Plugin: name,
			Method: method,
			Action: action,
			Query:  q,
			Body:   body,
		})
		if err != nil {
			return nil, err
		}
		var out any
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &out); err != nil {
				return nil, err
			}
		}
		return out, nil
	}

	switch {
	case operation == "overview" && !post:
		return b.Overview(ctx)
	case operation == "tree" && !post:
		space, err := protocol.ParseSpace(get("id"))
		if err != nil {
			return nil, err
		}
		return b.WorkspaceTree(ctx, space)
	case operation == "docs" && !post:
		scope := protocol.Scope{All: true}
		if id := strings.TrimSpace(get("scope")); id != "" && id != "all" {
			var err error
			if scope, err = protocol.ParseScope(id); err != nil {
				return nil, err
			}
		}
		metaFilters, err := parseMetaQuery(q["meta"])
		if err != nil {
			return nil, err
		}
		var types, tags []string
		if raw := strings.TrimSpace(get("type")); raw != "" {
			types = strings.Split(raw, ",")
		}
		if raw := strings.TrimSpace(get("tag")); raw != "" {
			tags = strings.Split(raw, ",")
		}
		return b.List(ctx, protocol.ListOptions{
			Scope:     scope,
			Dir:       get("dir"),
			Types:     types,
			Status:    get("status"),
			Tags:      tags,
			Meta:      metaFilters,
			Recursive: get("recursive") == "1",
			Trust:     get("trust"),
		})
	case operation == "doc" && !post:
		detail, err := b.ReadDetail(ctx, get("path"), "")
		if err != nil {
			return nil, err
		}
		doc := detail.Doc
		sources := doc.Sources
		if sources == nil {
			sources = []protocol.SourceRef{}
		}
		result := object{
			"path":              doc.Path,
			"is_index":          doc.IsIndex,
			"space":             detail.Space,
			"type":              doc.Type,
			"title":             doc.Title,
			"description":       doc.Description,
			"resource":          doc.Resource,
			"status":            doc.Status,
			"trust":             doc.Trust,
			"demoted":           doc.Demoted,
			"stale":             doc.Stale,
			"stale_after":       doc.StaleAfter,
			"superseded_by":     doc.SupersededBy,
			"superseded_target": detail.SupersededTarget,
			"tags":              doc.Tags,
			"generated":         doc.Generated,
			"verified":          doc.Verified,
			"sources":           sources,
			"outgoing":          detail.Outgoing,
			"backlinks":         detail.Backlinks,
			"meta":              doc.Meta,
			"body":              strings.TrimSpace(strings.ReplaceAll(doc.Body, "\r\n", "\n")),
			"html":              renderHTML(doc.Body),
			"source":            doc.Source,
			"base":              doc.Base,
			"editable":          detail.Editable,
			"edit_reason":       detail.EditReason,
		}
		if len(detail.Inspect) > 0 {
			result["inspect"] = detail.Inspect
		}
		return result, nil
	case operation == "doc-save" && post:
		var request protocol.SaveRawDocRequest
		if err := decode(&request); err != nil {
			return nil, err
		}
		doc, err := b.SaveRawDoc(ctx, request)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status, "trust": doc.Trust, "demoted": doc.Demoted, "base": doc.Base, "warnings": doc.Warnings}, nil
	case operation == "doc-update" && post:
		var request struct {
			Path string `json:"path"`
			protocol.DocInput
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		if strings.TrimSpace(request.By) == "" {
			request.By = "human"
		}
		doc, err := b.UpdateDoc(ctx, protocol.UpdateDocRequest{Path: request.Path, Input: request.DocInput})
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status, "trust": doc.Trust, "demoted": doc.Demoted, "base": doc.Base, "warnings": doc.Warnings}, nil
	case operation == "doc-create" && post:
		var request protocol.CreateDocRequest
		if err := decode(&request); err != nil {
			return nil, err
		}
		request.Space = strings.TrimSpace(request.Space)
		if request.Space == "shared" {
			request.Space = ""
		}
		doc, err := b.CreateDoc(ctx, request)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "title": doc.Title, "type": doc.Type, "status": doc.Status, "warnings": doc.Warnings}, nil
	case operation == "folder-create" && post:
		var request protocol.SpacePathRequest
		if err := decode(&request); err != nil {
			return nil, err
		}
		request.Space = strings.TrimSpace(request.Space)
		if request.Space == "shared" {
			request.Space = ""
		}
		created, err := b.CreateFolder(ctx, request)
		if err != nil {
			return nil, err
		}
		return object{"path": created}, nil
	case operation == "doc-history" && !post:
		entries, err := b.History(ctx, protocol.HistoryRequest{Path: get("path"), Limit: 50})
		if err != nil {
			return nil, err
		}
		return object{"entries": entries}, nil
	case operation == "doc-diff" && !post:
		if fromID, toID := get("from"), get("to"); fromID != "" && toID != "" {
			res, err := b.DocRangeDiff(ctx, get("path"), fromID, toID)
			if err != nil {
				return nil, err
			}
			return object{"from": res.From, "to": res.To, "diff": res.Diff}, nil
		}
		res, err := b.DocCommitDiff(ctx, get("path"), get("id"))
		if err != nil {
			return nil, err
		}
		return object{"entry": res.Entry, "diff": res.Diff}, nil
	case operation == "doc-verify" && post:
		var request struct {
			Path       string `json:"path"`
			By         string `json:"by"`
			StaleAfter string `json:"stale_after"`
			Reason     string `json:"reason"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		by := request.By
		if by == "" {
			by = "human"
		}
		doc, err := b.VerifyDoc(ctx, protocol.VerifyDocRequest{
			Target:     request.Path,
			By:         by,
			StaleAfter: request.StaleAfter,
			Reason:     request.Reason,
		})
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "trust": doc.Trust, "demoted": doc.Demoted}, nil
	case operation == "doc-unverify" && post:
		var request struct {
			Path   string `json:"path"`
			Reason string `json:"reason"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		doc, err := b.UnverifyDoc(ctx, protocol.TargetReasonRequest{Target: request.Path, Reason: request.Reason})
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "trust": doc.Trust, "demoted": doc.Demoted}, nil
	case operation == "doc-deprecate" && post:
		var request struct {
			Path         string `json:"path"`
			SupersededBy string `json:"superseded_by"`
			Reason       string `json:"reason"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		doc, err := b.DeprecateDoc(ctx, protocol.TargetReasonRequest{
			Target:       request.Path,
			SupersededBy: request.SupersededBy,
			Reason:       request.Reason,
		})
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status}, nil
	case operation == "doc-restore" && post:
		var request struct {
			Path   string `json:"path"`
			Reason string `json:"reason"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		doc, err := b.RestoreDoc(ctx, protocol.TargetReasonRequest{Target: request.Path, Reason: request.Reason})
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status}, nil
	case operation == "doc-delete" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		rel, err := b.DeleteDoc(ctx, protocol.SpacePathRequest{Path: request.Path})
		return object{"path": rel}, err
	case operation == "folder-delete" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		rel, err := b.DeleteFolder(ctx, protocol.SpacePathRequest{Path: request.Path})
		return object{"path": rel}, err
	case operation == "search" && !post:
		scope := protocol.Scope{All: true}
		if id := get("scope"); id != "" && id != "all" {
			var err error
			if scope, err = protocol.ParseScope(id); err != nil {
				return nil, err
			}
		}
		metaFilters, err := parseMetaQuery(q["meta"])
		if err != nil {
			return nil, err
		}
		var types, tags []string
		if raw := strings.TrimSpace(get("type")); raw != "" {
			types = strings.Split(raw, ",")
		}
		if raw := strings.TrimSpace(get("tag")); raw != "" {
			tags = strings.Split(raw, ",")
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
		return b.Search(ctx, protocol.SearchOptions{
			Query:             get("q"),
			Scope:             scope,
			Types:             types,
			Trust:             get("trust"),
			Tags:              tags,
			Status:            get("status"),
			Meta:              metaFilters,
			IncludeDone:       get("done") == "1",
			IncludeDeprecated: get("deprecated") == "1",
			AllTerms:          get("all_terms") == "1",
			Limit:             limit,
			ExpandHops:        expandHops,
		})
	case operation == "search-suggest" && !post:
		scope := protocol.Scope{All: true}
		if id := get("scope"); id != "" && id != "all" {
			var err error
			if scope, err = protocol.ParseScope(id); err != nil {
				return nil, err
			}
		}
		limit := 0
		if raw := strings.TrimSpace(get("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("결과 수는 숫자로 지정하세요")
			}
			limit = n
		}
		items, err := b.Suggest(ctx, protocol.SuggestOptions{
			Scope:  scope,
			Field:  get("field"),
			Key:    get("key"),
			Prefix: get("prefix"),
			Limit:  limit,
		})
		if err != nil {
			return nil, err
		}
		return object{"items": items}, nil
	case operation == "attention-count" && !post:
		report, err := b.Attention(ctx, protocol.Scope{All: true})
		if err != nil {
			return nil, err
		}
		return object{"count": report.Count()}, nil
	case operation == "attention" && !post:
		report, err := b.Attention(ctx, protocol.Scope{All: true})
		if err != nil {
			return nil, err
		}
		report.History, err = b.History(ctx, protocol.HistoryRequest{Limit: 20})
		if err != nil {
			return nil, err
		}
		issues, err := b.Validate(ctx, protocol.ValidateRequest{Scope: protocol.Scope{All: true}, CheckDrift: true})
		if err != nil {
			return nil, err
		}
		return object{
			"items":   report.Items,
			"skills":  report.Skills,
			"history": report.History,
			"issues":  issues,
		}, nil
	case operation == "history-diff" && !post:
		if source := get("skill"); source != "" {
			diff, err := b.SkillDiff(ctx, source)
			return object{"diff": diff}, err
		}
		res, err := b.CommitDiff(ctx, get("id"))
		if err != nil {
			return nil, err
		}
		return object{"entry": res.Entry, "diff": res.Diff}, nil
	case operation == "history-revert" && post:
		var request struct {
			ID    string
			Force bool
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		entry, err := b.RevertCommit(ctx, request.ID, request.Force)
		return object{"entry": entry}, err
	case operation == "guides" && !post:
		if name := strings.TrimSpace(get("name")); name != "" {
			g, ok, err := b.Guide(ctx, name)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, protocol.ErrNotFound
			}
			return g, nil
		}
		guides, err := b.Guides(ctx)
		if err != nil {
			return nil, err
		}
		return object{"guides": guides}, nil
	case operation == "help" && !post:
		corePages := []HelpPage{}
		cmdsByPlugin := map[string][]HelpPage{}
		extraOrder := []string{}
		for _, page := range web.Help {
			if page.Plugin == "" {
				corePages = append(corePages, page)
				continue
			}
			if _, exists := cmdsByPlugin[page.Plugin]; !exists {
				extraOrder = append(extraOrder, page.Plugin)
			}
			cmdsByPlugin[page.Plugin] = append(cmdsByPlugin[page.Plugin], page)
		}
		pluginsMeta, err := b.PluginsMeta(ctx)
		if err != nil {
			return nil, err
		}
		guides, err := b.Guides(ctx)
		if err != nil {
			return nil, err
		}
		bg, err := b.BuiltinGuides(ctx, "")
		if err != nil {
			return nil, err
		}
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
		type pluginHelp struct {
			Name        string             `json:"name"`
			Title       string             `json:"title,omitempty"`
			Description string             `json:"description,omitempty"`
			Guide       *protocol.GuideDoc `json:"guide,omitempty"`
			Commands    []HelpPage         `json:"commands,omitempty"`
		}
		pluginHelps := []pluginHelp{}
		seen := map[string]bool{}
		for _, pm := range pluginsMeta {
			entry := pluginHelp{
				Name:     pm.Name,
				Commands: cmdsByPlugin[pm.Name],
			}
			if pm.Guide != nil {
				entry.Guide = pm.Guide
				entry.Title = pm.Guide.Title
				entry.Description = pm.Guide.Description
			}
			pluginHelps = append(pluginHelps, entry)
			seen[pm.Name] = true
		}
		for _, name := range extraOrder {
			if !seen[name] {
				pluginHelps = append(pluginHelps, pluginHelp{
					Name:     name,
					Commands: cmdsByPlugin[name],
				})
			}
		}
		return object{
			"pages":       corePages,
			"setup":       bg.Setup,
			"start_guide": bg.StartGuide,
			"guides":      guides,
			"plugins":     pluginHelps,
		}, nil
	case operation == "start-preview" && !post:
		ws := strings.TrimSpace(get("scope"))
		bg, err := b.BuiltinGuides(ctx, ws)
		if err != nil {
			return nil, err
		}
		if ws == "" {
			return object{
				"workspace": "",
				"command":   "ctm start --scope <워크스페이스>",
				"content":   bg.StartGuide,
			}, nil
		}
		summary, err := b.Start(ctx, ws)
		if err != nil {
			return nil, err
		}
		return object{
			"workspace": ws,
			"command":   "ctm start --scope " + ws,
			"content":   protocol.FormatStart(summary, bg.StartGuide),
		}, nil
	case operation == "skill-browse" && !post:
		return b.SkillBrowse(ctx, get("path"))
	case operation == "skill-file" && !post:
		file, err := b.ReadSkillFile(ctx, get("path"))
		if err != nil {
			return nil, err
		}
		result := object{"path": file.Path, "name": file.Name, "source": file.Source, "own": file.Source == "own", "binary": file.Binary, "content": file.Content}
		if file.Markdown {
			result["meta"], result["html"] = metaFields(file.Meta), renderHTML(file.Body)
		}
		return result, nil
	case operation == "skill-folders" && !post:
		folders, err := b.SkillFolders(ctx)
		return object{"folders": folders}, err
	case operation == "skill-mkdir" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, b.SkillMkdir(ctx, request.Path)
	case operation == "skill-rmdir" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, b.SkillRmdir(ctx, request.Path)
	case operation == "skill-move" && post:
		var request struct{ From, To string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		destination, err := b.SkillMove(ctx, request.From, request.To)
		return object{"path": destination}, err
	case operation == "skill-fork" && post:
		var request struct{ ID string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		forked, err := b.SkillFork(ctx, request.ID)
		if err != nil {
			return nil, err
		}
		return object{"path": forked.Path}, nil
	case operation == "skill-set" && post:
		var request struct {
			IDs      []string `json:"ids"`
			On       bool     `json:"on"`
			Replace  bool     `json:"replace"`
			DeviceID string   `json:"device_id"`
			Target   string   `json:"target"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		res, err := b.ToggleDeviceSkills(ctx, protocol.DeviceSkillToggleRequest{
			DeviceID: request.DeviceID,
			Patterns: request.IDs,
			Target:   request.Target,
			On:       request.On,
			Replace:  request.Replace,
		})
		if err != nil {
			return nil, err
		}
		return object{"skills": res.Skills, "device": res.Device, "sync": res.Sync}, nil
	case operation == "skill-add" && post:
		var request struct{ URL, Name string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return b.SkillAdd(ctx, request.URL, request.Name)
	case operation == "skill-remove" && post:
		var request struct{ Source string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		if err := b.SkillRemove(ctx, request.Source); err != nil {
			return nil, err
		}
		_, _ = web.Manager.SyncSkills(ctx, resolvedHost, false)
		return object{"source": request.Source}, nil
	case operation == "skill-fetch" && post:
		var request struct{ Source string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		updates, err := b.SkillFetch(ctx, request.Source)
		return object{"updates": updates}, err
	case operation == "skill-resolve" && post:
		var request struct{ Source, Action string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		if err := b.SkillResolve(ctx, request.Source, request.Action); err != nil {
			return nil, err
		}
		if request.Action == "apply" {
			_, _ = web.Manager.SyncSkills(ctx, resolvedHost, false)
		}
		return object{"source": request.Source}, nil
	}
	return nil, protocol.ErrNotFound
}

func metaFields(meta map[string]any) []object {
	keys := []string{}
	for key := range meta {
		keys = append(keys, key)
	}
	rank := func(key string) int {
		if order, ok := map[string]int{"name": 0, "description": 1}[key]; ok {
			return order
		}
		return 2
	}
	sort.Slice(keys, func(i, j int) bool {
		if rank(keys[i]) != rank(keys[j]) {
			return rank(keys[i]) < rank(keys[j])
		}
		return keys[i] < keys[j]
	})
	fields := []object{}
	for _, key := range keys {
		value, ok := meta[key].(string)
		if !ok {
			raw, _ := json.Marshal(meta[key])
			value = string(raw)
		}
		fields = append(fields, object{"key": key, "value": value})
	}
	return fields
}

func Serve(ctx context.Context, mgr *client.Manager, host string, port int, basePath string, help []HelpPage, ready func(string)) error {
	base, err := NormalizeBasePath(basePath)
	if err != nil {
		return err
	}
	if mgr.DefaultHostID() == client.LocalHostID {
		b, _, err := mgr.Open(ctx, client.LocalHostID)
		if err != nil {
			return err
		}
		if _, err := b.SkillUpdates(ctx); err != nil {
			return err
		}
		if syncRes, err := mgr.SyncSkills(ctx, client.LocalHostID, false); err != nil {
			return err
		} else if len(syncRes.Conflicts) > 0 {
			log.Printf("같은 이름의 항목이 있어 동기화하지 못한 스킬: %s", strings.Join(syncRes.Conflicts, ", "))
		}
		mgr.MarkLocalSynced()
	}
	mgr.StartDefaultHostSync(ctx)
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: &Web{Manager: mgr, Help: help, BasePath: base}, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if server.Shutdown(shutdown) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	readyAddr := "http://" + listener.Addr().String()
	if base != "" {
		readyAddr += base + "/"
	}
	ready(readyAddr)
	err = server.Serve(listener)
	close(done)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
