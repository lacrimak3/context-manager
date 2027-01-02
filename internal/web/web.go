package web

import (
	"embed"
	"encoding/json"
	"errors"
	"html"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
)

//go:embed web
var webAssets embed.FS

type Handler struct {
	BasePath string
	API      http.Handler

	initOnce  sync.Once
	base      string
	baseErr   error
	indexHTML []byte
}

func NewHandler(basePath string, apiHandler http.Handler) (http.Handler, error) {
	h := &Handler{
		BasePath: basePath,
		API:      apiHandler,
	}
	if err := h.ensureInit(); err != nil {
		return nil, err
	}
	return h, nil
}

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

func (h *Handler) ensureInit() error {
	h.initOnce.Do(func() {
		h.base, h.baseErr = NormalizeBasePath(h.BasePath)
		if h.baseErr != nil {
			return
		}
		raw, _ := webAssets.ReadFile("web/index.html")
		h.indexHTML = renderIndexHTML(raw, h.base)
	})
	return h.baseErr
}

func replyJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func contentTypeFor(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json; charset=utf-8"
	}
	if ct := mime.TypeByExtension(path.Ext(name)); ct != "" {
		return ct
	}
	return "application/octet-stream"
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	if err := h.ensureInit(); err != nil {
		replyJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error(), "code": "failed"})
		return
	}
	base := h.base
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
			replyJSON(w, http.StatusNotFound, map[string]any{"error": "대상 없음", "code": "not_found"})
			return
		}
		relPath = "/" + trimmed
	}

	if relPath == "/api" || strings.HasPrefix(relPath, "/api/") {
		if h.API == nil {
			replyJSON(w, http.StatusNotFound, map[string]any{"error": "대상 없음", "code": "not_found"})
			return
		}
		if base != "" {
			r2 := r.Clone(r.Context())
			u := *r.URL
			u.Path = relPath
			u.RawPath = ""
			r2.URL = &u
			h.API.ServeHTTP(w, r2)
			return
		}
		h.API.ServeHTTP(w, r)
		return
	}

	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		if relPath == "/favicon.ico" {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if relPath == "/" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if r.Method == http.MethodGet {
				_, _ = w.Write(h.indexHTML)
			}
			return
		}
		cleaned := strings.TrimPrefix(path.Clean(relPath), "/")
		if cleaned != "" && cleaned != "." && !strings.HasPrefix(cleaned, "..") {
			if raw, err := webAssets.ReadFile("web/" + cleaned); err == nil {
				w.Header().Set("Content-Type", contentTypeFor(cleaned))
				if r.Method == http.MethodGet {
					_, _ = w.Write(raw)
				}
				return
			}
		}
	}

	replyJSON(w, http.StatusNotFound, map[string]any{"error": "대상 없음", "code": "not_found"})
}
