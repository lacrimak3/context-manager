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
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"ctm/internal/core"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
)

//go:embed web
var webAssets embed.FS

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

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
	Content string `json:"content"`
}

type Web struct {
	Home     core.Home
	Help     []HelpPage
	BasePath string

	initOnce     sync.Once
	base         string
	baseErr      error
	indexHTML    []byte
	eventsMu     sync.Mutex
	eventSubs    map[chan string]struct{}
	eventWatcher bool
	eventLastRev string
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
	if operation == "events" && r.Method == http.MethodGet {
		web.serveEvents(w, r)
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
	value, err := web.api(r.Method, operation, r.URL.Query().Get, body)
	if err != nil {
		status, code := http.StatusBadRequest, "failed"
		payload := object{"error": err.Error()}
		switch {
		case errors.Is(err, core.ErrNotFound):
			status, code = http.StatusNotFound, "not_found"
		case errors.Is(err, core.ErrConflict):
			status, code = http.StatusConflict, "conflict"
			var ce *core.ConflictError
			if errors.As(err, &ce) && len(ce.Conflicts) > 0 {
				payload["conflicts"] = ce.Conflicts
			}
		case errors.Is(err, core.ErrDoneBlocked):
			status, code = http.StatusConflict, "done_blocked"
			var de *core.DoneBlockedError
			if errors.As(err, &de) {
				if de.Target != "" {
					payload["target"] = de.Target
				}
				if de.Message != "" {
					payload["message"] = de.Message
				}
				if len(de.Items) > 0 {
					payload["items"] = de.Items
				}
			}
		case errors.Is(err, core.ErrSkillConflict):
			status, code = http.StatusConflict, "skill_conflict"
		}
		payload["code"] = code
		log.Printf("ctm web %s: %v", operation, err)
		reply(w, status, payload)
		return
	}
	reply(w, http.StatusOK, value)
	if r.Method == http.MethodPost {
		web.notifyRevision()
	}
}

func (web *Web) broadcastRevisionLocked(rev string) {
	for ch := range web.eventSubs {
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

func (web *Web) notifyRevision() {
	rev := web.Home.Revision()
	if rev == "" {
		return
	}
	web.eventsMu.Lock()
	changed := rev != web.eventLastRev
	web.eventLastRev = rev
	if changed {
		web.broadcastRevisionLocked(rev)
	}
	web.eventsMu.Unlock()
}

func (web *Web) ensureEventWatcherLocked() {
	if web.eventWatcher {
		return
	}
	web.eventWatcher = true
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for range ticker.C {
			web.eventsMu.Lock()
			active := len(web.eventSubs) > 0
			if !active {
				web.eventWatcher = false
				web.eventsMu.Unlock()
				return
			}
			web.eventsMu.Unlock()
			web.notifyRevision()
		}
	}()
}

func (web *Web) serveEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		reply(w, http.StatusInternalServerError, object{"error": "스트림을 지원하지 않습니다"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")

	rev := web.Home.Revision()
	ch := make(chan string, 1)
	web.eventsMu.Lock()
	if web.eventSubs == nil {
		web.eventSubs = make(map[chan string]struct{})
	}
	web.eventSubs[ch] = struct{}{}
	if rev != "" {
		web.eventLastRev = rev
	}
	web.ensureEventWatcherLocked()
	web.eventsMu.Unlock()
	defer func() {
		web.eventsMu.Lock()
		delete(web.eventSubs, ch)
		web.eventsMu.Unlock()
	}()

	writeEvent := func(value string) bool {
		if _, err := io.WriteString(w, "event: revision\ndata: "+value+"\n\n"); err != nil {
			return false
		}
		flusher.Flush()
		return true
	}
	if !writeEvent(rev) {
		return
	}
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case nextRev := <-ch:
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

func (web *Web) api(method, operation string, get func(string) string, body []byte) (any, error) {
	h := web.Home
	post := method == http.MethodPost
	decode := func(target any) error {
		if err := json.Unmarshal(body, target); err != nil {
			return errors.New("요청 형식을 확인하세요")
		}
		return nil
	}
	switch {
	case operation == "overview" && !post:
		return h.Overview()
	case operation == "tree" && !post:
		space, err := core.ParseSpace(get("id"))
		if err != nil {
			return nil, err
		}
		return h.WorkspaceTree(space)
	case operation == "doc-save" && post:
		var request struct {
			Path    string `json:"path"`
			Content string `json:"content"`
			Base    string `json:"base"`
			By      string `json:"by"`
			Verify  bool   `json:"verify"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		doc, err := h.SaveRawDoc(request.Path, request.Content, request.Base, request.By, request.Verify)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status, "trust": doc.Trust, "demoted": doc.Demoted, "base": doc.Base}, nil
	case operation == "doc-create" && post:
		var request struct {
			Space string `json:"space"`
			Kind  string `json:"kind"`
			Path  string `json:"path"`
			Title string `json:"title"`
			Spec  string `json:"spec"`
			Body  string `json:"body"`
			By    string `json:"by"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		space := strings.TrimSpace(request.Space)
		if space == "shared" {
			space = ""
		}
		doc, err := h.CreateDoc(space, request.Kind, request.Path, request.Title, request.Spec, request.Body, request.By)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "title": doc.Title, "layer": doc.Layer}, nil
	case operation == "folder-create" && post:
		var request struct {
			Space string `json:"space"`
			Path  string `json:"path"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		space := strings.TrimSpace(request.Space)
		if space == "shared" {
			space = ""
		}
		created, err := h.CreateFolder(space, request.Path)
		if err != nil {
			return nil, err
		}
		return object{"path": created}, nil
	case operation == "doc-history" && !post:
		entries, err := h.History("", get("path"), 50)
		if err != nil {
			return nil, err
		}
		return object{"entries": entries}, nil
	case operation == "doc-diff" && !post:
		if fromID, toID := get("from"), get("to"); fromID != "" && toID != "" {
			fromEntry, toEntry, diff, err := h.DocRangeDiff(get("path"), fromID, toID)
			if err != nil {
				return nil, err
			}
			return object{"from": fromEntry, "to": toEntry, "diff": diff}, nil
		}
		entry, diff, err := h.DocCommitDiff(get("path"), get("id"))
		if err != nil {
			return nil, err
		}
		return object{"entry": entry, "diff": diff}, nil
	case operation == "attention-count" && !post:
		report, err := h.Attention(core.Scope{All: true})
		if err != nil {
			return nil, err
		}
		return object{"count": report.Count()}, nil
	case operation == "space" && !post:
		space, err := core.ParseSpace(get("id"))
		if err != nil {
			return nil, err
		}
		rawDir := strings.TrimSpace(get("dir"))
		status := strings.TrimSpace(get("status"))
		sv, err := h.SpaceView(space)
		if err != nil {
			return nil, err
		}
		knowledge, err := h.ListKnowledge(core.ListOptions{
			Scope:  core.Scope{Spaces: []string{space}},
			Dir:    rawDir,
			Status: status,
		})
		if err != nil {
			if rawDir == "" && errors.Is(err, core.ErrNotFound) {
				knowledge = &core.KnowledgeList{
					Folders: []core.KnowledgeFolder{},
					Docs:    []*core.Doc{},
				}
			} else {
				return nil, err
			}
		}
		return object{
			"id":      sv.ID,
			"dir":     strings.TrimRight(rawDir, "/"),
			"path":    knowledge.Path,
			"folders": knowledge.Folders,
			"docs":    knowledge.Docs,
			"specs":   sv.Specs,
			"tasks":   sv.Tasks,
		}, nil
	case operation == "doc" && !post:
		detail, err := h.ReadDetail(get("path"), "")
		if err != nil {
			return nil, core.ErrNotFound
		}
		doc := detail.Doc
		sources := doc.Sources
		if sources == nil {
			sources = []core.SourceRef{}
		}
		result := object{
			"path":              doc.Path,
			"layer":             doc.Layer,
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
		if detail.Spec != nil {
			result["spec"] = *detail.Spec
		}
		if detail.SpecTasks != nil {
			result["spec_tasks"] = detail.SpecTasks
		}
		if detail.Task != nil {
			result["task"] = *detail.Task
			if detail.SpecPath != "" {
				result["spec_path"] = detail.SpecPath
			}
			result["dep_tasks"] = detail.DepTasks
		}
		if detail.TaskSections != nil {
			result["task_sections"] = detail.TaskSections
		}
		return result, nil
	case operation == "concept-update" && post:
		var request struct {
			Path string `json:"path"`
			core.ConceptInput
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		if strings.TrimSpace(request.By) == "" {
			request.By = "human"
		}
		doc, err := h.UpdateConcept(request.Path, request.ConceptInput)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status, "trust": doc.Trust, "demoted": doc.Demoted}, nil
	case operation == "spec-update" && post:
		var request struct {
			Path string `json:"path"`
			core.SpecInput
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		if strings.TrimSpace(request.By) == "" {
			request.By = "human"
		}
		spec, err := h.SpecUpdate("", request.Path, request.SpecInput)
		if err != nil {
			return nil, err
		}
		return object{"path": spec.Path, "id": spec.ID, "status": spec.Status, "trust": spec.Trust, "demoted": spec.Demoted}, nil
	case operation == "task-update" && post:
		var request struct {
			Path string `json:"path"`
			core.TaskInput
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		if strings.TrimSpace(request.By) == "" {
			request.By = "human"
		}
		task, err := h.TaskUpdate("", request.Path, request.TaskInput)
		if err != nil {
			return nil, err
		}
		return object{"path": task.Path, "id": task.ID, "status": task.Status, "check_done": task.CheckDone, "check_total": task.CheckTotal}, nil
	case operation == "task-check" && post:
		var request struct {
			Path    string           `json:"path"`
			Items   []core.CheckItem `json:"items"`
			Checked *bool            `json:"checked"`
			By      string           `json:"by"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		checked := true
		if request.Checked != nil {
			checked = *request.Checked
		}
		by := strings.TrimSpace(request.By)
		if by == "" {
			by = "human"
		}
		task, err := h.TaskCheck("", request.Path, request.Items, checked, by)
		if err != nil {
			return nil, err
		}
		checks := task.Checks
		if checks == nil {
			checks = []core.CheckItem{}
		}
		return object{"path": task.Path, "id": task.ID, "check_done": task.CheckDone, "check_total": task.CheckTotal, "checks": checks}, nil
	case operation == "spec-done" && post:
		var request struct {
			Path string `json:"path"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		res, err := h.SpecDone("", request.Path)
		if err != nil {
			return nil, err
		}
		decisions := res.Decisions
		if decisions == nil {
			decisions = []core.SpecItem{}
		}
		return object{
			"path":      res.Spec.Path,
			"id":        res.Spec.ID,
			"status":    res.Spec.Status,
			"trust":     res.Spec.Trust,
			"demoted":   res.Spec.Demoted,
			"decisions": decisions,
		}, nil
	case operation == "task-done" && post:
		var request struct {
			Path    string `json:"path"`
			Summary string `json:"summary"`
			By      string `json:"by"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		by := strings.TrimSpace(request.By)
		if by == "" {
			by = "human"
		}
		res, err := h.TaskDone("", request.Path, request.Summary, by)
		if err != nil {
			return nil, err
		}
		return object{
			"path":       res.Task.Path,
			"id":         res.Task.ID,
			"status":     res.Task.Status,
			"spec_ready": res.SpecReady,
		}, nil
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
		doc, err := h.VerifyDoc(request.Path, "", by, request.StaleAfter, request.Reason)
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
		doc, err := h.UnverifyDoc(request.Path, "", request.Reason)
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
		doc, err := h.DeprecateDoc(request.Path, "", request.SupersededBy, request.Reason)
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
		doc, err := h.RestoreDoc(request.Path, "", request.Reason)
		if err != nil {
			return nil, err
		}
		return object{"path": doc.Path, "status": doc.Status}, nil
	case operation == "spec-status" && post:
		var request struct {
			Path   string `json:"path"`
			Status string `json:"status"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		spec, err := h.SpecSetStatus(request.Path, request.Status)
		if err != nil {
			return nil, err
		}
		return object{"path": spec.Path, "status": spec.Status, "trust": spec.Trust, "demoted": spec.Demoted}, nil
	case operation == "doc-delete" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		rel, err := h.DeleteDoc(request.Path, "", "웹에서 삭제")
		return object{"path": rel}, err
	case operation == "folder-delete" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		rel, err := h.DeleteFolder(request.Path, "", "웹에서 삭제")
		return object{"path": rel}, err
	case operation == "search" && !post:
		scope := core.Scope{All: true}
		if id := get("scope"); id != "" && id != "all" {
			var err error
			if scope, err = core.ParseScope(id); err != nil {
				return nil, err
			}
		}
		var types, tags []string
		if raw := strings.TrimSpace(get("type")); raw != "" {
			types = []string{raw}
		}
		if raw := strings.TrimSpace(get("tag")); raw != "" {
			tags = []string{raw}
		}
		limit := 0
		if raw := strings.TrimSpace(get("limit")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil {
				return nil, errors.New("결과 수는 숫자로 지정하세요")
			}
			limit = n
		}
		return h.Search(core.SearchOptions{
			Query:             get("q"),
			Scope:             scope,
			Types:             types,
			Trust:             get("trust"),
			Tags:              tags,
			Status:            get("status"),
			IncludeDeprecated: get("deprecated") == "1",
			IncludeSpecs:      get("specs") == "1",
			IncludeTasks:      get("tasks") == "1",
			AllTerms:          get("all_terms") == "1",
			Limit:             limit,
		})
	case operation == "attention" && !post:
		report, err := h.Attention(core.Scope{All: true})
		if err != nil {
			return nil, err
		}
		report.History, err = h.History("", "", 20)
		if err != nil {
			return nil, err
		}
		issues, err := h.Validate(core.Scope{All: true}, true)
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
			diff, err := h.SkillDiff(source)
			return object{"diff": diff}, err
		}
		entry, diff, err := h.CommitDiff(get("id"))
		return object{"entry": entry, "diff": diff}, err
	case operation == "history-revert" && post:
		var request struct{ ID string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		entry, err := h.RevertCommit(request.ID)
		return object{"entry": entry}, err
	case operation == "skill-browse" && !post:
		return h.SkillBrowse(get("path"))
	case operation == "skill-file" && !post:
		file, err := h.ReadSkillFile(get("path"))
		if err != nil {
			return nil, err
		}
		result := object{"path": file.Path, "name": file.Name, "source": file.Source, "own": file.Source == "own", "binary": file.Binary, "content": file.Content}
		if file.Markdown {
			result["meta"], result["html"] = metaFields(file.Meta), renderHTML(file.Body)
		}
		return result, nil
	case operation == "skill-folders" && !post:
		folders, err := h.SkillFolders()
		return object{"folders": folders}, err
	case operation == "skill-mkdir" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, h.SkillMkdir(request.Path)
	case operation == "skill-rmdir" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, h.SkillRmdir(request.Path)
	case operation == "skill-move" && post:
		var request struct{ From, To string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		destination, err := h.SkillMove(request.From, request.To)
		return object{"path": destination}, err
	case operation == "skill-fork" && post:
		var request struct{ ID string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		forked, err := h.SkillFork(request.ID)
		if err != nil {
			return nil, err
		}
		return object{"path": forked.Path}, nil
	case operation == "skill-set" && post:
		var request struct {
			IDs     []string `json:"ids"`
			On      bool     `json:"on"`
			Replace bool     `json:"replace"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		skills, err := h.SkillSet(request.IDs, request.On, request.Replace)
		return object{"skills": skills}, err
	case operation == "skill-add" && post:
		var request struct{ URL, Name string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return h.SkillAdd(request.URL, request.Name)
	case operation == "skill-remove" && post:
		var request struct{ Source string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"source": request.Source}, h.SkillRemove(request.Source)
	case operation == "skill-fetch" && post:
		var request struct{ Source string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		updates, err := h.SkillFetch(request.Source)
		return object{"updates": updates}, err
	case operation == "skill-resolve" && post:
		var request struct{ Source, Action string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"source": request.Source}, h.SkillResolve(request.Source, request.Action)
	case operation == "help" && !post:
		return object{
			"pages":       web.Help,
			"setup":       core.Setup(),
			"start_guide": core.Guide("start", ""),
			"spec_guide":  core.Guide("spec-guide", ""),
			"task_guide":  core.Guide("task-guide", ""),
		}, nil
	case operation == "start-preview" && !post:
		ws := strings.TrimSpace(get("scope"))
		if ws == "" {
			return object{
				"workspace": "",
				"command":   "ctm start --scope <워크스페이스>",
				"content":   core.Guide("start", ""),
			}, nil
		}
		summary, err := h.Start(ws)
		if err != nil {
			return nil, err
		}
		return object{
			"workspace": ws,
			"command":   "ctm start --scope " + ws,
			"content":   core.FormatStart(summary, core.Guide("start", ws)),
		}, nil
	}
	return nil, core.ErrNotFound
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

func Serve(ctx context.Context, h core.Home, host string, port int, basePath string, help []HelpPage, ready func(string)) error {
	base, err := NormalizeBasePath(basePath)
	if err != nil {
		return err
	}
	if err := h.Open(); err != nil {
		return err
	}
	if _, err := h.CheckSkillUpdates(); err != nil {
		return err
	}
	if conflicts, err := h.SkillSync(false); err != nil {
		return err
	} else if len(conflicts) > 0 {
		log.Printf("같은 이름의 항목이 있어 노출하지 못한 스킬: %s", strings.Join(conflicts, ", "))
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return err
	}
	server := &http.Server{Handler: &Web{Home: h, Help: help, BasePath: base}, ReadHeaderTimeout: 10 * time.Second}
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
