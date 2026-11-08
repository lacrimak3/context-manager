package ctm

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type HelpPage struct {
	Command string `json:"command"`
	Content string `json:"content"`
}
type WebApplication struct {
	Layout   Layout
	Memory   *MemoryService
	Help     []HelpPage
	Instance string
}

func NewWebApplication(l Layout, help []HelpPage) (*WebApplication, error) {
	m, e := OpenMemory(l)
	if e != nil {
		return nil, e
	}
	return &WebApplication{Layout: l, Memory: m, Help: help}, nil
}
func jsonReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func errorReply(w http.ResponseWriter, status int, code, label string) {
	jsonReply(w, status, Object{"error": Object{"code": code, "message": label}})
}
func (w *WebApplication) command(body []byte) (any, error) {
	var call struct {
		Instance string          `json:"instance"`
		Request  json.RawMessage `json:"request"`
	}
	if e := json.Unmarshal(body, &call); e != nil {
		return nil, e
	}
	if call.Instance != w.Instance {
		return nil, errf("프로그램 연결 정보가 다릅니다. ctm web 실행 상태를 확인하세요")
	}
	r, e := decodeRequest(call.Request)
	if e != nil {
		return nil, e
	}
	switch r.Kind {
	case "TaskCreate":
		return w.Memory.CreateTask(r.Workspace, r.Title, r.Data)
	case "TaskUpdate":
		return w.Memory.UpdateTask(r.Workspace, r.Target, r.Data)
	case "History":
		return w.Memory.History(r.History)
	case "Query":
		return w.Memory.Execute(r.Query, r.Scope)
	case "Refresh":
		return w.Memory.Refresh()
	case "Status":
		return w.Memory.Status(), nil
	case "Info":
		return w.Layout.Info(), nil
	case "Setup":
		return w.Layout.Setup()
	case "Create":
		return w.Memory.CreateWorkspace(r.Workspace)
	}
	return nil, errf("지원하지 않는 요청")
}
func (w *WebApplication) ServeHTTP(out http.ResponseWriter, r *http.Request) {
	out.Header().Set("Cache-Control", "no-cache")
	body, e := io.ReadAll(io.LimitReader(r.Body, 16*1024*1024+1))
	if e != nil {
		errorReply(out, 400, "invalid_body", "요청 오류")
		return
	}
	if len(body) > 16*1024*1024 {
		errorReply(out, 413, "too_large", "파일 크기 초과")
		return
	}
	path := r.URL.Path
	if path == "/api/command" {
		if r.Method != "POST" {
			errorReply(out, 405, "method_not_allowed", "지원하지 않는 요청")
			return
		}
		v, e := w.command(body)
		if e != nil {
			jsonReply(out, 200, Object{"error": e.Error()})
		} else {
			jsonReply(out, 200, Object{"result": v})
		}
		return
	}
	if r.Method == "GET" {
		static := map[string][2]string{"/": {"web/index.html", "text/html; charset=utf-8"}, "/viewer/app.js": {"web/app.js", "text/javascript; charset=utf-8"}, "/viewer/theme.js": {"web/theme.js", "text/javascript; charset=utf-8"}, "/viewer/app.css": {"web/app.css", "text/css; charset=utf-8"}}
		if a, ok := static[path]; ok {
			b, _ := assets.ReadFile(a[0])
			out.Header().Set("Content-Type", a[1])
			_, _ = out.Write(b)
			return
		}
		if path == "/favicon.ico" {
			out.WriteHeader(204)
			return
		}
	}
	op, ok := strings.CutPrefix(path, "/api/viewer/")
	if !ok {
		errorReply(out, 404, "not_found", "대상 없음")
		return
	}
	if r.Method != "GET" && !(r.Method == "POST" && (op == "write" || op == "mkdir" || op == "delete" || op == "refresh" || op == "history-restore" || op == "task-create" || op == "ignore")) {
		errorReply(out, 405, "method_not_allowed", "지원하지 않는 요청")
		return
	}
	if op == "ignore" && r.Method == "POST" {
		contentType, _, _ := strings.Cut(r.Header.Get("Content-Type"), ";")
		if strings.TrimSpace(contentType) != "application/json" {
			errorReply(out, 415, "invalid_body", "JSON으로 요청해 주세요.")
			return
		}
	}
	if op == "asset" && r.Method == "GET" {
		b, e := w.Memory.files.Asset(r.URL.Query().Get("path"))
		if e != nil {
			w.fail(out, op, e)
			return
		}
		name := r.URL.Query().Get("path")
		ext := strings.ToLower(name[strings.LastIndex(name, ".")+1:])
		kind := map[string]string{"png": "image/png", "jpg": "image/jpeg", "jpeg": "image/jpeg", "gif": "image/gif", "svg": "image/svg+xml", "webp": "image/webp", "pdf": "application/pdf"}[ext]
		if kind == "" {
			kind = "application/octet-stream"
		}
		out.Header().Set("Content-Type", kind)
		_, _ = out.Write(b)
		return
	}
	v, e := w.api(r, op, body)
	if e != nil {
		w.fail(out, op, e)
		return
	}
	if v == nil {
		errorReply(out, 404, "not_found", "대상 없음")
		return
	}
	jsonReply(out, 200, v)
}
func (w *WebApplication) fail(out http.ResponseWriter, op string, e error) {
	status, code, label := 400, "request_failed", "요청 실패"
	switch {
	case errors.Is(e, ErrProtectedPath):
		status, code, label = 403, "protected_path", "이 위치에서는 생성하거나 삭제할 수 없어요."
	case errors.Is(e, ErrInvalidIgnoreText):
		code, label = "invalid_ignore_text", e.Error()
	case errors.Is(e, ErrInvalidPath):
		code, label = "invalid_path", "경로 오류"
	case errors.Is(e, ErrNotFound):
		status, code, label = 404, "not_found", "문서 없음"
	case errors.Is(e, ErrExists):
		status, code, label = 409, "already_exists", "이름 중복"
	case errors.Is(e, ErrConflict):
		status, code, label = 409, "conflict", "변경 충돌"
		if op == "ignore" {
			label = "다른 곳에서 규칙이 바뀌었어요. 설정을 다시 열어 확인해 주세요."
		}
	case op == "ignore":
		code, label = "ignore_failed", "변경 이력 제외 설정을 처리하지 못했어요. 파일을 확인해 주세요."
	case op == "read" || op == "resolve":
		status, code, label = 404, "not_found", "문서 없음"
	case op == "write":
		code, label = "write_failed", "저장 실패"
	case op == "mkdir":
		code, label = "mkdir_failed", "폴더를 만들지 못했어요. 이름과 위치를 확인해 주세요."
	case op == "delete":
		code, label = "delete_failed", "삭제하지 못했어요. 잠시 후 다시 시도해 주세요."
	case op == "search":
		code, label = "search_failed", "검색 실패"
	}
	if op == "history-restore" {
		switch {
		case errors.Is(e, ErrHistoryExcluded):
			status, code, label = 409, "history_excluded", "이 문서를 복원하려면 변경 이력 제외를 해제해 주세요."
		case errors.Is(e, ErrNotFound):
			label = "기록을 찾을 수 없어요. 이력을 새로고침해 주세요."
		default:
			label = "복원하지 못했어요. 잠시 후 다시 시도해 주세요."
		}
	}
	log.Printf("ctm web %s: %v", op, e)
	errorReply(out, status, code, label)
}
func (w *WebApplication) api(r *http.Request, op string, body []byte) (any, error) {
	p := r.URL.Query()
	get := p.Get
	number := func(k string, fallback int) int {
		v, e := strconv.Atoi(get(k))
		if e != nil || v < 0 {
			return fallback
		}
		return v
	}
	if r.Method == "POST" {
		if op == "ignore" {
			var request struct {
				Workspace string  `json:"workspace"`
				Text      *string `json:"text"`
				Version   string  `json:"version"`
			}
			if e := json.Unmarshal(body, &request); e != nil {
				return nil, e
			}
			if request.Text == nil {
				return nil, errf("변경 이력 제외 설정 내용을 지정하세요")
			}
			return w.Memory.saveIgnore(request.Workspace, *request.Text, request.Version)
		}
		if op == "task-create" {
			var request struct {
				Workspace string `json:"workspace"`
				Title     string `json:"title"`
			}
			if e := json.Unmarshal(body, &request); e != nil {
				return nil, e
			}
			return w.Memory.CreateTask(request.Workspace, request.Title, nil)
		}
		if op == "refresh" {
			return w.Memory.Refresh()
		}
		if op == "history-restore" {
			var request HistoryRequest
			if e := json.Unmarshal(body, &request); e != nil {
				return nil, e
			}
			request.Operation = "restore"
			return w.Memory.History(request)
		}
		if op == "mkdir" || op == "delete" {
			var request struct {
				Path string `json:"path"`
			}
			if e := json.Unmarshal(body, &request); e != nil {
				return nil, e
			}
			if op == "mkdir" {
				return w.Memory.CreateDirectory(request.Path)
			}
			return w.Memory.DeleteEntry(request.Path)
		}
		var doc struct {
			Path    string  `json:"path"`
			Content string  `json:"content"`
			Version *string `json:"version"`
			Create  bool    `json:"create"`
		}
		if e := json.Unmarshal(body, &doc); e != nil {
			return nil, e
		}
		return w.Memory.WriteDocument(doc.Path, doc.Content, doc.Version, doc.Create)
	}
	switch op {
	case "tasks", "task-next":
		kind := "TaskList"
		if op == "task-next" {
			kind = "TaskNext"
		}
		return w.Memory.Execute(Query{Kind: kind}, Scope{Workspaces: []string{get("workspace")}})
	case "history", "history-show", "history-diff", "history-deleted":
		operation := strings.TrimPrefix(op, "history-")
		if op == "history" {
			operation = "list"
		}
		return w.Memory.History(HistoryRequest{Operation: operation, Path: get("path"), Revision: get("revision"), Before: get("before"), After: get("after"), Limit: min(100, max(1, number("limit", 20))), Cursor: number("cursor", 0)})
	case "list":
		items, e := w.Memory.files.List(get("path"))
		if e != nil {
			return nil, e
		}
		offset, limit := number("cursor", 0), min(100, max(1, number("limit", 40)))
		end := min(len(items), offset+limit)
		var next *int
		if end < len(items) {
			next = &end
		}
		return Object{"items": items[min(len(items), offset):end], "next_cursor": next}, nil
	case "read", "resolve", "links", "backlinks":
		var from *string
		if p.Has("from") {
			from = ptr(get("from"))
		}
		kind := strings.ToUpper(op[:1]) + op[1:]
		return w.Memory.Execute(Query{Kind: kind, Target: get("path"), From: from}, Scope{All: true})
	case "search":
		directory := strings.TrimRight(get("path"), "/")
		if directory != "" {
			if _, e := w.Memory.files.List(directory); e != nil {
				return nil, e
			}
		}
		prefix := ""
		if directory != "" {
			prefix = directory + "/"
		}
		offset, limit := min(1000, number("cursor", 0)), min(100, max(1, number("limit", 20)))
		v, e := w.Memory.Execute(Query{Kind: "Search", Text: get("query"), Content: true, Limit: min(1000, offset+limit+1), PathPrefix: prefix}, Scope{All: true})
		if e != nil {
			return nil, e
		}
		hits := v.([]Hit)
		items := []Object{}
		for _, h := range hits[min(len(hits), offset):min(len(hits), offset+limit)] {
			items = append(items, Object{"path": h.Path, "type": "file", "title": h.Title, "snippet": h.Content, "line": h.Line, "score": h.Score})
		}
		var next *int
		if len(hits) > offset+limit {
			next = ptr(offset + limit)
		}
		return Object{"items": items, "next_cursor": next}, nil
	case "ignore":
		document, e := w.Memory.ignoreDocument(get("workspace"))
		if e != nil {
			return nil, e
		}
		entries, e := w.Memory.files.List("workspaces")
		if e != nil && !errors.Is(e, ErrNotFound) {
			return nil, e
		}
		workspaces := make([]string, 0, len(entries))
		for _, entry := range entries {
			workspaces = append(workspaces, strings.TrimPrefix(entry.Path, "workspaces/"))
		}
		return Object{"text": document.Text, "version": document.Version, "workspaces": workspaces}, nil
	case "guide":
		topics := GuideTopics()
		if get("topic") == "" {
			return Object{"topics": topics}, nil
		}
		v, e := w.Memory.Guide(get("topic"))
		if e != nil {
			return nil, e
		}
		for _, topic := range topics {
			if topic.Topic == get("topic") {
				v["title"] = topic.Title
				break
			}
		}
		return v, nil
	case "help":
		if get("command") == "" {
			names := []string{}
			for _, p := range w.Help {
				names = append(names, p.Command)
			}
			return Object{"commands": names}, nil
		}
		for _, p := range w.Help {
			if p.Command == get("command") {
				return p, nil
			}
		}
		return nil, ErrNotFound
	case "info":
		return w.Memory.Status(), nil
	}
	return nil, nil
}
func Serve(ctx context.Context, l Layout, host string, port int, help []HelpPage, ready func(string)) error {
	registration, e := AcquireRegistration()
	if e != nil {
		return e
	}
	defer registration.Close()
	network := "tcp"
	if ip := net.ParseIP(host); ip != nil {
		if ip.To4() != nil {
			network = "tcp4"
		} else {
			network = "tcp6"
		}
	}
	listener, e := net.Listen(network, net.JoinHostPort(host, fmtInt(port)))
	if e != nil {
		return e
	}
	defer listener.Close()
	app, e := NewWebApplication(l, help)
	if e != nil {
		return e
	}
	defer app.Memory.Close()
	app.Instance = registration.Instance
	if e = registration.Publish(listener.Addr()); e != nil {
		return e
	}
	server := &http.Server{Handler: app, ReadHeaderTimeout: 10 * time.Second}
	done := make(chan struct{})
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		select {
		case <-ctx.Done():
			shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			if server.Shutdown(shutdown) != nil {
				_ = server.Close()
			}
		case <-done:
		}
	}()
	ready("http://" + listener.Addr().String())
	e = server.Serve(listener)
	close(done)
	<-shutdownDone
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
