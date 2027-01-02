package updater

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sha256Bytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"v0.5.0", "0.3.0", 1, true},
		{"0.5.0", "v0.5.0", 0, true},
		{"0.4.9", "0.5.0", -1, true},
		{"v1.0.0", "0.99.99", 1, true},
		{"latest", "0.5.0", 0, false},
		{"v0.5", "0.5.0", 0, false},
	}
	for _, tc := range cases {
		got, ok := CompareVersions(tc.a, tc.b)
		if ok != tc.ok || got != tc.want {
			t.Errorf("CompareVersions(%q, %q) = (%d, %v), want (%d, %v)", tc.a, tc.b, got, ok, tc.want, tc.ok)
		}
	}
}

func TestApplyDownloadsVerifiesAndReplacesBinary(t *testing.T) {
	tmp := t.TempDir()
	exePath := filepath.Join(tmp, "ctm")
	oldBytes := []byte("old-binary-v0.3.0")
	newBytes := []byte("new-binary-v0.5.0")
	if err := os.WriteFile(exePath, oldBytes, 0755); err != nil {
		t.Fatal(err)
	}
	stateDir := filepath.Join(tmp, "state")

	asset := AssetName("linux", "amd64")
	checksums := fmt.Sprintf("%s  %s\n", sha256Bytes(newBytes), asset)
	var downloadHits int

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v0.5.0", http.StatusFound)
		case "/releases/download/v0.5.0/checksums.txt":
			_, _ = w.Write([]byte(checksums))
		case "/releases/download/v0.5.0/" + asset:
			downloadHits++
			_, _ = w.Write(newBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	checkRes, err := Apply(context.Background(), Options{
		CurrentVersion: "0.3.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       stateDir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		HTTPClient:     ts.Client(),
		CheckOnly:      true,
	})
	if err != nil {
		t.Fatalf("check-only failed: %v", err)
	}
	if !checkRes.UpdateNeeded || checkRes.Updated || checkRes.LatestVersion != "0.5.0" {
		t.Fatalf("unexpected check-only result: %+v", checkRes)
	}
	if downloadHits != 0 {
		t.Fatalf("check-only must not download binary, got %d hits", downloadHits)
	}

	res, err := Apply(context.Background(), Options{
		CurrentVersion: "0.3.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       stateDir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		HTTPClient:     ts.Client(),
	})
	if err != nil {
		t.Fatalf("apply failed: %v", err)
	}
	if !res.Updated || res.AlreadyOnDisk || res.LatestVersion != "0.5.0" {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	got, err := os.ReadFile(exePath)
	if err != nil || string(got) != string(newBytes) {
		t.Fatalf("binary not replaced: got=%q err=%v", string(got), err)
	}

	alreadyRes, err := Apply(context.Background(), Options{
		CurrentVersion: "0.3.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       stateDir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		HTTPClient:     ts.Client(),
	})
	if err != nil {
		t.Fatalf("second apply failed: %v", err)
	}
	if !alreadyRes.Updated || !alreadyRes.AlreadyOnDisk {
		t.Fatalf("expected AlreadyOnDisk when disk binary already matches latest hash: %+v", alreadyRes)
	}
	if downloadHits != 1 {
		t.Fatalf("expected no second download when hash already matches, got %d", downloadHits)
	}

	sameRes, err := Apply(context.Background(), Options{
		CurrentVersion: "0.5.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       stateDir,
		GOOS:           "linux",
		GOARCH:         "amd64",
		HTTPClient:     ts.Client(),
	})
	if err != nil {
		t.Fatalf("same-version apply failed: %v", err)
	}
	if sameRes.UpdateNeeded || sameRes.Updated {
		t.Fatalf("expected no update when already on latest version: %+v", sameRes)
	}
}

func TestApplyRejectsChecksumMismatch(t *testing.T) {
	tmp := t.TempDir()
	exePath := filepath.Join(tmp, "ctm")
	orig := []byte("original-binary")
	if err := os.WriteFile(exePath, orig, 0755); err != nil {
		t.Fatal(err)
	}
	asset := AssetName("linux", "amd64")
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/releases/latest":
			http.Redirect(w, r, "/releases/tag/v0.6.0", http.StatusFound)
		case "/releases/download/v0.6.0/checksums.txt":
			_, _ = w.Write([]byte(strings.Repeat("a", 64) + "  " + asset + "\n"))
		case "/releases/download/v0.6.0/" + asset:
			_, _ = w.Write([]byte("tampered-binary"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	_, err := Apply(context.Background(), Options{
		CurrentVersion: "0.5.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       filepath.Join(tmp, "state"),
		GOOS:           "linux",
		GOARCH:         "amd64",
		HTTPClient:     ts.Client(),
	})
	if err == nil || !strings.Contains(err.Error(), "체크섬") {
		t.Fatalf("expected checksum mismatch error, got %v", err)
	}
	got, _ := os.ReadFile(exePath)
	if string(got) != string(orig) {
		t.Fatalf("binary must remain untouched on checksum failure, got %q", string(got))
	}
}

func TestApplyHandlesNoStableRelease(t *testing.T) {
	tmp := t.TempDir()
	exePath := filepath.Join(tmp, "ctm")
	if err := os.WriteFile(exePath, []byte("bin"), 0755); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases", http.StatusFound)
	}))
	defer ts.Close()

	res, err := Apply(context.Background(), Options{
		CurrentVersion: "0.5.0",
		BaseURL:        ts.URL,
		ExecutablePath: exePath,
		StateDir:       filepath.Join(tmp, "state"),
		HTTPClient:     ts.Client(),
	})
	if err != nil {
		t.Fatalf("expected nil error when no stable release exists, got %v", err)
	}
	if res.UpdateNeeded || res.Updated || res.LatestVersion != "" {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestDisabledEnvVars(t *testing.T) {
	t.Setenv("CTM_NO_AUTO_UPDATE", "")
	t.Setenv("CTM_AUTO_UPDATE", "")
	if Disabled() {
		t.Fatal("expected auto-update enabled by default")
	}
	t.Setenv("CTM_NO_AUTO_UPDATE", "1")
	if !Disabled() {
		t.Fatal("expected CTM_NO_AUTO_UPDATE=1 to disable")
	}
	t.Setenv("CTM_NO_AUTO_UPDATE", "")
	t.Setenv("CTM_AUTO_UPDATE", "false")
	if !Disabled() {
		t.Fatal("expected CTM_AUTO_UPDATE=false to disable")
	}
}
