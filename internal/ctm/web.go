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

func Guide(name, workspace string) string {
	raw, _ := builtin.ReadFile("builtin/" + name + ".md")
	if workspace == "" {
		workspace = "<워크스페이스>"
	}
	return strings.ReplaceAll(string(raw), "<WS>", workspace)
}

func Setup() string { return Guide("setup", "") }

type HelpPage struct {
	Command string `json:"command"`
	Title   string `json:"title,omitempty"`
	Group   string `json:"group,omitempty"`
	Parent  string `json:"parent,omitempty"`
	Content string `json:"content"`
}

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
	Path        string   `json:"path"`
	Type        string   `json:"type,omitempty"`
	Title       string   `json:"title"`
	Description string   `json:"description,omitempty"`
	Trust       string   `json:"trust,omitempty"`
	Status      string   `json:"status,omitempty"`
	Demoted     bool     `json:"demoted,omitempty"`
	Stale       bool     `json:"stale,omitempty"`
	StaleAfter  string   `json:"stale_after,omitempty"`
	Verified    string   `json:"verified,omitempty"`
	VerifiedBy  string   `json:"verified_by,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Lines       int      `json:"lines"`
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
		stats, err := h.Stats()
		if err != nil {
			return nil, err
		}
		updates, err := h.SkillUpdates()
		if err != nil {
			return nil, err
		}
		workspaces, err := h.Workspaces()
		if err != nil {
			return nil, err
		}
		spaces := []object{}
		totalAttention := len(updates)
		for _, space := range append([]string{""}, workspaces...) {
			s := stats[space]
			totalAttention += s.Attention
			spaces = append(spaces, object{
				"id":         spaceName(space),
				"concepts":   s.Concepts,
				"specs":      s.Specs,
				"tasks":      s.Tasks,
				"attention":  s.Attention,
				"unverified": s.Unverified,
				"demoted":    s.Demoted,
				"stale":      s.Stale,
			})
		}
		return object{
			"home":        h.Dir,
			"version":     Version,
			"okf_version": OKFVersion,
			"attention":   totalAttention,
			"spaces":      spaces,
		}, nil
	case operation == "attention-count" && !post:
		report, err := h.Attention(Scope{All: true})
		if err != nil {
			return nil, err
		}
		return object{"count": report.Count()}, nil
	case operation == "space" && !post:
		space, err := ParseSpace(get("id"))
		if err != nil {
			return nil, err
		}
		view, err := h.Load(Scope{Spaces: []string{space}})
		if err != nil {
			return nil, err
		}
		concepts := []docLine{}
		for _, doc := range view.layer(space, LayerKnowledge) {
			concepts = append(concepts, docLine{
				Path:        doc.Path,
				Type:        doc.Type,
				Title:       doc.Title,
				Description: doc.Description,
				Trust:       doc.Trust,
				Status:      doc.Status,
				Demoted:     doc.Demoted,
				Stale:       doc.Stale,
				StaleAfter:  doc.StaleAfter,
				Verified:    doc.LatestVerified(),
				VerifiedBy:  doc.LatestVerifiedBy(),
				Tags:        doc.Tags,
				Lines:       doc.Lines,
			})
		}
		return object{
			"id":       spaceName(space),
			"concepts": concepts,
			"specs":    specsIn(view, space, true),
			"tasks":    tasksIn(view, space, "", true),
		}, nil
	case operation == "doc" && !post:
		doc, err := h.Read(get("path"), "")
		if err != nil {
			return nil, ErrNotFound
		}
		neighbors := &NeighborsResult{Path: doc.Path, Outgoing: []Neighbor{}, Backlinks: []Neighbor{}}
		if doc.Layer == LayerKnowledge || doc.Layer == LayerSpecs {
			if n, err := h.Neighbors(doc.Path, ""); err == nil {
				neighbors = n
			}
		}
		supTarget := ""
		if doc.SupersededBy != "" {
			if resolved, ok := resolveMarkdownTarget(path.Dir(doc.Path), doc.SupersededBy); ok {
				supTarget = resolved
			}
		}
		result := object{
			"path":              doc.Path,
			"layer":             doc.Layer,
			"space":             spaceName(doc.Space),
			"type":              doc.Type,
			"title":             doc.Title,
			"description":       doc.Description,
			"status":            doc.Status,
			"trust":             doc.Trust,
			"demoted":           doc.Demoted,
			"stale":             doc.Stale,
			"stale_after":       doc.StaleAfter,
			"superseded_by":     doc.SupersededBy,
			"superseded_target": supTarget,
			"tags":              doc.Tags,
			"generated":         doc.Generated,
			"verified":          doc.Verified,
			"sources":           doc.Sources,
			"outgoing":          neighbors.Outgoing,
			"backlinks":         neighbors.Backlinks,
			"meta":              doc.Meta,
			"html":              renderHTML(doc.Body),
			"source":            doc.Source,
		}
		if doc.Layer == LayerSpecs && isCanonicalSpec(doc.Path) {
			if view, err := h.Load(Scope{Spaces: []string{doc.Space}}); err == nil {
				slug := specSlugOf(doc.Path)
				for _, spec := range specsIn(view, doc.Space, true) {
					if spec.ID == slug {
						result["spec"] = spec
						break
					}
				}
				result["spec_tasks"] = tasksIn(view, doc.Space, slug, true)
			}
		}
		if doc.Layer == LayerTasks {
			if view, err := h.Load(Scope{Spaces: []string{doc.Space}}); err == nil {
				allTasks := tasksIn(view, doc.Space, "", true)
				byID := map[string]Task{}
				var current Task
				for _, t := range allTasks {
					byID[t.ID] = t
					if t.Path == doc.Path {
						current = t
					}
				}
				result["task"] = current
				if current.Spec != "" {
					if sp := specDocPath(doc.Space, current.Spec); documentPath(sp) {
						if _, err := os.Stat(h.path(sp)); err == nil {
							result["spec_path"] = sp
						}
					}
				}
				deps := []object{}
				for _, depID := range current.DependsOn {
					if depTask, ok := byID[depID]; ok {
						depStatus := depTask.Status
						if depTask.Blocked && depTask.Status == "todo" {
							depStatus = "blocked"
						}
						deps = append(deps, object{"id": depTask.ID, "title": depTask.Title, "status": depStatus, "path": depTask.Path})
					} else {
						deps = append(deps, object{"id": depID, "title": depID, "status": "missing"})
					}
				}
				result["dep_tasks"] = deps
			}
		}
		return result, nil
	case operation == "doc" && post:
		var request struct{ Path, Content, Base string }
		if err := decode(&request); err != nil {
			return nil, err
		}
		return object{"path": request.Path}, h.Edit(request.Path, request.Content, request.Base)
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
	case operation == "search" && !post:
		scope := Scope{All: true}
		if id := get("scope"); id != "" && id != "all" {
			var err error
			if scope, err = ParseScope(id); err != nil {
				return nil, err
			}
		}
		var types []string
		if t := get("type"); t != "" {
			types = []string{t}
		}
		hits, err := h.Search(SearchOptions{
			Query:             get("q"),
			Scope:             scope,
			Types:             types,
			Trust:             get("trust"),
			IncludeDeprecated: get("deprecated") == "1",
			IncludeSpecs:      true,
			IncludeTasks:      true,
			Limit:             50,
		})
		return object{"items": hits}, err
	case operation == "attention" && !post:
		report, err := h.Attention(Scope{All: true})
		if err != nil {
			return nil, err
		}
		report.History, err = h.History("", "", 20)
		if err != nil {
			return nil, err
		}
		issues, err := h.Validate(Scope{All: true}, true)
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
		return object{"pages": web.Help, "setup": Setup(), "start_guide": Guide("start", "")}, nil
	case operation == "start-preview" && !post:
		ws := strings.TrimSpace(get("scope"))
		if ws == "" {
			return object{
				"workspace": "",
				"command":   "ctm start --scope <워크스페이스>",
				"content":   Guide("start", ""),
			}, nil
		}
		summary, err := h.Start(ws)
		if err != nil {
			return nil, err
		}
		return object{
			"workspace": ws,
			"command":   "ctm start --scope " + ws,
			"content":   FormatStart(summary, Guide("start", ws)),
		}, nil
	}
	return nil, ErrNotFound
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

func (h Home) Edit(rel, content, base string) error {
	if !documentPath(rel) {
		return ErrInvalidPath
	}
	unlock, err := h.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	current, err := os.ReadFile(h.path(rel))
	if os.IsNotExist(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if string(current) != base {
		return errf("%w. 문서를 다시 열어 주세요", ErrConflict)
	}
	if err := writeFile(h.path(rel), content); err != nil {
		return err
	}
	paths := []string{rel}
	if _, layer, _, _ := locate(rel); layer == LayerKnowledge {
		synced, err := h.syncIndexesUnlocked()
		if err != nil {
			return err
		}
		logPath, err := h.appendLog("Edited `" + rel + "` (human)")
		if err != nil {
			return err
		}
		paths = append(paths, logPath)
		paths = append(paths, synced...)
	}
	return h.commit("직접 수정: "+rel, paths...)
}

func Serve(ctx context.Context, h Home, host string, port int, help []HelpPage, ready func(string)) error {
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
