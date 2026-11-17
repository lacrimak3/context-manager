package ctm

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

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

//go:embed builtin
var builtin embed.FS

// Guide returns instructions that a command prints for the agent running it:
// setup, start, tidy, or review. The instructions travel with the command, so
// they are read at the moment they apply and always match this version.
func Guide(name, workspace string) string {
	raw, _ := builtin.ReadFile("builtin/" + name + ".md")
	if workspace == "" {
		workspace = "<워크스페이스>"
	}
	return strings.ReplaceAll(string(raw), "<WS>", workspace)
}

// Setup returns the instructions an agent follows to start using ctm.
func Setup() string { return Guide("setup", "") }

// HelpPage is one command's help text, shown in the viewer.
type HelpPage struct {
	Command string `json:"command"`
	Content string `json:"content"`
}

// Web serves the viewer, where a person looks over what agents changed and
// corrects it.
type Web struct {
	Home Home
	Help []HelpPage
}

type object = map[string]any

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (web *Web) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	static := map[string][2]string{
		"/":            {"web/index.html", "text/html; charset=utf-8"},
		"/app.js":      {"web/app.js", "text/javascript; charset=utf-8"},
		"/app.css":     {"web/app.css", "text/css; charset=utf-8"},
		"/theme.js":    {"web/theme.js", "text/javascript; charset=utf-8"},
		"/favicon.ico": {"", ""},
	}
	if asset, ok := static[r.URL.Path]; ok && r.Method == http.MethodGet {
		if asset[0] == "" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		raw, _ := webAssets.ReadFile(asset[0])
		w.Header().Set("Content-Type", asset[1])
		_, _ = w.Write(raw)
		return
	}
	operation, ok := strings.CutPrefix(r.URL.Path, "/api/")
	if !ok {
		reply(w, http.StatusNotFound, object{"error": "대상 없음"})
		return
	}
	var body []byte
	if r.Method == http.MethodPost {
		// A custom header keeps other sites from sending approvals through the browser.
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
		switch {
		case errors.Is(err, ErrNotFound):
			status, code = http.StatusNotFound, "not_found"
		case errors.Is(err, ErrConflict):
			status, code = http.StatusConflict, "conflict"
		case errors.Is(err, ErrSkillConflict):
			status, code = http.StatusConflict, "skill_conflict"
		}
		log.Printf("ctm web %s: %v", operation, err)
		reply(w, status, object{"error": err.Error(), "code": code})
		return
	}
	reply(w, http.StatusOK, value)
}

type docLine struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Verified    string `json:"verified,omitempty"`
	Created     string `json:"created,omitempty"`
	Source      string `json:"source,omitempty"`
	Lines       int    `json:"lines"`
	Reads       int    `json:"reads"`
	LastRead    int64  `json:"last_read,omitempty"`
	Pending     string `json:"pending,omitempty"`
}

func (web *Web) api(method, operation string, get func(string) string, body []byte) (any, error) {
	h := web.Home
	post := method == http.MethodPost
	decode := func(target any) error {
		if err := json.Unmarshal(body, target); err != nil {
			return errf("요청 형식을 확인하세요")
		}
		return nil
	}
	switch {
	case operation == "overview" && !post:
		review, err := h.Review()
		if err != nil {
			return nil, err
		}
		view, err := h.Load(Scope{All: true})
		if err != nil {
			return nil, err
		}
		workspaces, err := h.Workspaces()
		if err != nil {
			return nil, err
		}
		spaces := []object{}
		for _, space := range append([]string{""}, workspaces...) {
			pending := 0
			for _, item := range review.Items {
				if item.Space == spaceName(space) {
					pending++
				}
			}
			spaces = append(spaces, object{"id": spaceName(space), "tasks": len(view.layer(space, LayerTasks)), "notes": len(view.layer(space, LayerNotes)), "memos": len(view.layer(space, LayerMemos)), "pending": pending})
		}
		return object{"home": h.Dir, "version": Version, "review": review.Count(), "spaces": spaces}, nil
	case operation == "space" && !post:
		space, err := ParseSpace(get("id"))
		if err != nil {
			return nil, err
		}
		view, err := h.Load(Scope{Spaces: []string{space}})
		if err != nil {
			return nil, err
		}
		usage, err := h.usage(view)
		if err != nil {
			return nil, err
		}
		lines := func(layer string) []docLine {
			out := []docLine{}
			for _, doc := range view.layer(space, layer) {
				out = append(out, docLine{doc.Path, doc.Title, doc.Description, metaText(doc.Meta, "verified"), metaText(doc.Meta, "created"), metaText(doc.Meta, "source"), doc.Lines, usage[doc.Path].Reads, usage[doc.Path].LastRead, doc.Pending})
			}
			return out
		}
		memos := lines(LayerMemos)
		for i, j := 0, len(memos)-1; i < j; i, j = i+1, j-1 {
			memos[i], memos[j] = memos[j], memos[i]
		}
		state, err := h.tidyState(space)
		if err != nil {
			return nil, err
		}
		tidy := ""
		if state != nil && state.Finished {
			tidy = "awaiting_review"
		} else if state != nil {
			tidy = "in_progress"
		}
		return object{"id": spaceName(space), "tasks": tasksIn(view, space), "notes": lines(LayerNotes), "memos": memos, "tidy": tidy}, nil
	case operation == "doc" && !post:
		doc, err := h.Read(get("path"), "")
		if err != nil {
			return nil, ErrNotFound
		}
		return object{"path": doc.Path, "layer": doc.Layer, "space": spaceName(doc.Space), "title": doc.Title, "meta": doc.Meta, "html": renderHTML(doc.Body), "source": doc.Source, "pending": doc.Pending}, nil
	case operation == "doc" && post:
		var request struct{ Path, Content, Base string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, h.Edit(request.Path, request.Content, request.Base)
	case operation == "doc-delete" && post:
		var request struct{ Path string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, h.Delete(request.Path)
	case operation == "search" && !post:
		scope := Scope{All: true}
		if id := get("scope"); id != "" && id != "all" {
			var err error
			if scope, err = ParseScope(id); err != nil {
				return nil, err
			}
		}
		hits, err := h.Search(get("q"), scope, nil, 50, false)
		return object{"items": hits}, err
	case operation == "review" && !post:
		review, err := h.Review()
		if err != nil {
			return nil, err
		}
		review.History, err = h.Decisions(20)
		return review, err
	case operation == "review-diff" && !post:
		var diff string
		var err error
		if source := get("skill"); source != "" {
			diff, err = h.SkillDiff(source)
		} else {
			diff, err = h.ReviewDiff(get("path"))
		}
		return object{"diff": diff}, err
	case operation == "review-decision" && !post:
		decision, diff, err := h.ReviewDecision(get("id"))
		return object{"decision": decision, "diff": diff}, err
	case (operation == "review-approve" || operation == "review-reject") && post:
		var request struct {
			Paths  []string `json:"paths"`
			Reason string   `json:"reason"`
		}
		if err := decode(&request); err != nil {
			return nil, err
		}
		act := h.ReviewApprove
		if operation == "review-reject" {
			act = h.ReviewReject
		}
		count, err := act(request.Paths, request.Reason)
		return object{"count": count}, err
	case operation == "review-undo" && post:
		var request struct{ ID string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		decision, err := h.ReviewUndo(request.ID)
		return object{"decision": decision}, err
	case operation == "skill-browse" && !post:
		rel := get("path")
		if rel == "" {
			rel = libraryRoot
		}
		return h.SkillBrowse(rel)
	case operation == "skill-file" && !post:
		file, err := h.ReadSkillFile(get("path"))
		if err != nil {
			return nil, err
		}
		result := object{"path": file.Path, "name": file.Name, "source": file.Source, "own": file.Source == "own", "binary": file.Binary, "content": file.Content}
		if ext := strings.ToLower(path.Ext(file.Name)); !file.Binary && (ext == ".md" || ext == ".markdown") {
			head, body := splitFrontmatter(file.Content)
			meta, _ := parseMeta(head)
			result["meta"], result["html"] = metaFields(meta), renderHTML(body)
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
		dir, err := h.SkillFork(request.ID)
		if err != nil {
			return nil, err
		}
		rel, _ := filepath.Rel(h.Dir, dir)
		return object{"path": filepath.ToSlash(rel)}, nil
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
		return object{"pages": web.Help, "setup": Setup()}, nil
	}
	return nil, ErrNotFound
}

// metaFields lists a file's properties for display, name and description first.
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

// Edit saves a document a person changed in the viewer. The edit is approved
// by the act of making it, so it is recorded right away.
func (h Home) Edit(path, content, base string) error {
	if !documentPath(path) {
		return ErrInvalidPath
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := h.Pending()
	if err != nil {
		return err
	}
	for _, change := range pending {
		if change.Path == path {
			return errf("%w. 검토 화면에서 대기 중인 변경을 먼저 처리해 주세요", ErrConflict)
		}
	}
	current, err := os.ReadFile(h.path(path))
	if os.IsNotExist(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if string(current) != base {
		return errf("%w. 문서를 다시 열어 주세요", ErrConflict)
	}
	if err := writeFile(h.path(path), content); err != nil {
		return err
	}
	return h.commit("직접 수정: "+path, path)
}

// Delete removes a document on a person's request.
func (h Home) Delete(path string) error {
	if !documentPath(path) {
		return ErrInvalidPath
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(h.path(path)); os.IsNotExist(err) {
		return ErrNotFound
	} else if err != nil {
		return err
	}
	return h.commit("직접 삭제: "+path, path)
}

// Serve runs the viewer until the context ends.
func Serve(ctx context.Context, h Home, host string, port int, help []HelpPage, ready func(string)) error {
	if err := h.Open(); err != nil {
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
	server := &http.Server{Handler: &Web{Home: h, Help: help}, ReadHeaderTimeout: 10 * time.Second}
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
	ready("http://" + listener.Addr().String())
	err = server.Serve(listener)
	close(done)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
