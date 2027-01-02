package web_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"ctm/internal/web"
)

func TestNormalizeBasePath(t *testing.T) {
	valid := map[string]string{
		"":       "",
		"/":      "",
		"ctm":    "/ctm",
		"/ctm/":  "/ctm",
		"/a/b/":  "/a/b",
		" /x/y ": "/x/y",
	}
	for in, want := range valid {
		got, err := web.NormalizeBasePath(in)
		if err != nil || got != want {
			t.Fatalf("NormalizeBasePath(%q) = (%q, %v), want (%q, nil)", in, got, err, want)
		}
	}
	for _, invalid := range []string{"/ctm?x=1", "/ctm/../x", "/ctm/.", "/a//b"} {
		if _, err := web.NormalizeBasePath(invalid); err == nil {
			t.Fatalf("NormalizeBasePath(%q) expected error", invalid)
		}
		if _, err := web.NewHandler(invalid, nil); err == nil {
			t.Fatalf("NewHandler(%q) expected error", invalid)
		}
	}
}

func TestStaticAssetsAndBaseMeta(t *testing.T) {
	h, err := web.NewHandler("", nil)
	if err != nil {
		t.Fatal(err)
	}

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s / status = %d", method, rec.Code)
		}
		if method == http.MethodGet && !strings.Contains(rec.Body.String(), `<meta name="ctm-base" content="">`) {
			t.Fatalf("root index missing ctm-base meta")
		}
		if method == http.MethodHead && rec.Body.Len() != 0 {
			t.Fatalf("HEAD / should have empty body")
		}

		for _, asset := range []string{"/app.js", "/app.css", "/theme.js"} {
			rec = httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(method, asset, nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d", method, asset, rec.Code)
			}
			if method == http.MethodHead && rec.Body.Len() != 0 {
				t.Fatalf("HEAD %s should have empty body", asset)
			}
		}

		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/favicon.ico", nil))
		if rec.Code != http.StatusNoContent {
			t.Fatalf("%s /favicon.ico status = %d, want 204", method, rec.Code)
		}
	}

	for _, missing := range []string{"/api/overview", "/does-not-exist.txt"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, missing, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", missing, rec.Code)
		}
		var body map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body["code"] != "not_found" {
			t.Fatalf("GET %s expected not_found JSON, got %q", missing, rec.Body.String())
		}
	}
}

func TestBasePathRedirectAndAPIDelegation(t *testing.T) {
	var seenPath, seenQuery string
	stubAPI := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		seenQuery = r.URL.RawQuery
		w.WriteHeader(http.StatusOK)
	})

	h, err := web.NewHandler("/ctm/", stubAPI)
	if err != nil {
		t.Fatal(err)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ctm?ws=shared", nil))
	if rec.Code != http.StatusPermanentRedirect || rec.Header().Get("Location") != "/ctm/?ws=shared" {
		t.Fatalf("redirect got %d %q", rec.Code, rec.Header().Get("Location"))
	}

	for _, bad := range []string{"/", "/api/overview", "/ctm2/"} {
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, bad, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("GET %s status = %d, want 404", bad, rec.Code)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ctm/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /ctm/ status = %d", rec.Code)
	}
	for _, want := range []string{`<meta name="ctm-base" content="/ctm">`, `src="/ctm/theme.js"`, `src="/ctm/app.js"`, `href="/ctm/app.css"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Fatalf("subpath index missing %s", want)
		}
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ctm/api/overview?space=demo", nil))
	if rec.Code != http.StatusOK || seenPath != "/api/overview" || seenQuery != "space=demo" {
		t.Fatalf("API delegation got code=%d path=%q query=%q", rec.Code, seenPath, seenQuery)
	}
}
