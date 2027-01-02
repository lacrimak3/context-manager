package updater

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

const (
	DefaultRepo         = "lacrimak3/context-manager"
	DefaultInterval     = time.Hour
	DefaultInitialDelay = 30 * time.Second
	maxChecksumBytes    = 1 << 20
	maxBinaryBytes      = 256 << 20
)

type Options struct {
	CurrentVersion string
	Repo           string
	BaseURL        string
	ExecutablePath string
	StateDir       string
	GOOS           string
	GOARCH         string
	HTTPClient     *http.Client
	CheckOnly      bool
	NonBlocking    bool
}

type Result struct {
	CurrentVersion string `json:"current_version"`
	LatestVersion  string `json:"latest_version,omitempty"`
	UpdateNeeded   bool   `json:"update_needed"`
	Updated        bool   `json:"updated"`
	AlreadyOnDisk  bool   `json:"already_on_disk,omitempty"`
	Asset          string `json:"asset,omitempty"`
	ExecutablePath string `json:"executable_path,omitempty"`
}

type updateState struct {
	LastCheckedAt string `json:"last_checked_at,omitempty"`
	LatestVersion string `json:"latest_version,omitempty"`
}

func Disabled() bool {
	if isTruthy(os.Getenv("CTM_NO_AUTO_UPDATE")) {
		return true
	}
	if v, ok := os.LookupEnv("CTM_AUTO_UPDATE"); ok {
		trimmed := strings.ToLower(strings.TrimSpace(v))
		if trimmed == "0" || trimmed == "false" || trimmed == "no" || trimmed == "off" {
			return true
		}
	}
	return false
}

func isTruthy(v string) bool {
	trimmed := strings.ToLower(strings.TrimSpace(v))
	return trimmed == "1" || trimmed == "true" || trimmed == "yes" || trimmed == "on"
}

func AssetName(goos, goarch string) string {
	name := fmt.Sprintf("ctm-%s-%s", goos, goarch)
	if goos == "windows" {
		name += ".exe"
	}
	return name
}

func ParseVersion(raw string) ([3]int, bool) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "v")
	if idx := strings.IndexAny(s, "-+"); idx >= 0 {
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		if p == "" {
			return [3]int{}, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

func CompareVersions(a, b string) (int, bool) {
	va, oka := ParseVersion(a)
	vb, okb := ParseVersion(b)
	if !oka || !okb {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if va[i] < vb[i] {
			return -1, true
		}
		if va[i] > vb[i] {
			return 1, true
		}
	}
	return 0, true
}

func normalizeVersion(raw string) string {
	v, ok := ParseVersion(raw)
	if !ok {
		return strings.TrimSpace(raw)
	}
	return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2])
}

func resolveStateDir(explicit string) (string, error) {
	if strings.TrimSpace(explicit) != "" {
		return filepath.Abs(strings.TrimSpace(explicit))
	}
	user, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(user, ".ctm"), nil
}

func resolveBaseURL(opts Options) string {
	if u := strings.TrimSpace(opts.BaseURL); u != "" {
		return strings.TrimRight(u, "/")
	}
	if u := strings.TrimSpace(os.Getenv("CTM_UPDATE_BASE_URL")); u != "" {
		return strings.TrimRight(u, "/")
	}
	repo := strings.TrimSpace(opts.Repo)
	if repo == "" {
		repo = strings.TrimSpace(os.Getenv("CTM_UPDATE_REPO"))
	}
	if repo == "" {
		repo = DefaultRepo
	}
	return "https://github.com/" + strings.Trim(repo, "/")
}

func resolveExecutablePath(explicit string) (string, error) {
	p := strings.TrimSpace(explicit)
	if p == "" {
		var err error
		p, err = os.Executable()
		if err != nil {
			return "", err
		}
	}
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		p = resolved
	}
	return filepath.Abs(p)
}

func isTestBinary(exePath string) bool {
	base := strings.ToLower(filepath.Base(exePath))
	if strings.HasSuffix(base, ".test") || strings.HasSuffix(base, ".test.exe") {
		return true
	}
	slashed := filepath.ToSlash(exePath)
	return strings.Contains(slashed, "/go-build")
}

func CleanupOldBinary(explicitExe ...string) {
	explicit := ""
	if len(explicitExe) > 0 {
		explicit = explicitExe[0]
	}
	exePath, err := resolveExecutablePath(explicit)
	if err != nil || exePath == "" {
		return
	}
	_ = os.Remove(exePath + ".old")
}

func loadState(path string) updateState {
	raw, err := os.ReadFile(path)
	if err != nil {
		return updateState{}
	}
	var st updateState
	_ = json.Unmarshal(raw, &st)
	return st
}

func saveState(path string, st updateState) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".ctm-update-state-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_ = tmp.Chmod(0600)
	if _, err := tmp.Write(append(data, '\n')); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

func MaybeSpawnBackground(currentVersion string, interval time.Duration) {
	if Disabled() {
		return
	}
	if interval <= 0 {
		interval = DefaultInterval
	}
	exePath, err := resolveExecutablePath("")
	if err != nil || exePath == "" || isTestBinary(exePath) {
		return
	}
	CleanupOldBinary(exePath)

	stateDir, err := resolveStateDir("")
	if err != nil {
		return
	}
	statePath := filepath.Join(stateDir, "update-state.json")
	st := loadState(statePath)
	now := time.Now().UTC()
	if st.LastCheckedAt != "" {
		if prev, perr := time.Parse(time.RFC3339, st.LastCheckedAt); perr == nil && now.Sub(prev) < interval {
			return
		}
	}
	st.LastCheckedAt = now.Format(time.RFC3339)
	_ = saveState(statePath, st)

	env := append(os.Environ(), "CTM_NO_AUTO_UPDATE=1")
	_ = startDetached(exePath, []string{"update", "--background"}, env)
}

func LatestTag(ctx context.Context, client *http.Client, baseURL string) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/releases/latest", nil)
	if err != nil {
		return "", false, err
	}
	req.Header.Set("User-Agent", "ctm-updater")

	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}
	resp, err := noRedirect.Do(req)
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))

	if resp.StatusCode == http.StatusNotFound {
		return "", false, nil
	}
	if resp.StatusCode < 300 || resp.StatusCode >= 400 {
		return "", false, fmt.Errorf("최신 릴리스 확인 실패: HTTP %d", resp.StatusCode)
	}
	loc := strings.TrimSpace(resp.Header.Get("Location"))
	idx := strings.Index(loc, "/releases/tag/")
	if idx < 0 {
		return "", false, nil
	}
	tag := loc[idx+len("/releases/tag/"):]
	if q := strings.IndexAny(tag, "?#"); q >= 0 {
		tag = tag[:q]
	}
	tag = strings.Trim(tag, "/")
	if _, ok := ParseVersion(tag); !ok {
		return "", false, nil
	}
	return tag, true, nil
}

func parseChecksums(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(io.LimitReader(r, maxChecksumBytes))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		sum := strings.ToLower(strings.TrimSpace(fields[0]))
		name := strings.TrimPrefix(strings.TrimSpace(fields[1]), "*")
		if len(sum) == 64 && name != "" {
			out[name] = sum
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

func fetchChecksums(ctx context.Context, client *http.Client, baseURL, tag string) (map[string]string, error) {
	url := fmt.Sprintf("%s/releases/download/%s/checksums.txt", baseURL, tag)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "ctm-updater")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("체크섬 다운로드 실패: HTTP %d", resp.StatusCode)
	}
	return parseChecksums(resp.Body)
}

func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func downloadVerified(ctx context.Context, client *http.Client, url, dir, expectedHash string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "ctm-updater")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("바이너리 다운로드 실패: HTTP %d", resp.StatusCode)
	}

	tmp, err := os.CreateTemp(dir, ".ctm-update-bin-*")
	if err != nil {
		return "", err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, maxBinaryBytes+1))
	if err != nil {
		_ = tmp.Close()
		return "", err
	}
	if n > maxBinaryBytes {
		_ = tmp.Close()
		return "", fmt.Errorf("다운로드 파일 크기가 허용 한도를 초과했습니다")
	}
	if err := tmp.Chmod(0755); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}

	gotHash := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(gotHash, expectedHash) {
		return "", fmt.Errorf("체크섬이 일치하지 않습니다 (기대: %s, 실제: %s)", expectedHash, gotHash)
	}
	cleanup = false
	return tmpPath, nil
}

func Apply(ctx context.Context, opts Options) (*Result, error) {
	goos := opts.GOOS
	if goos == "" {
		goos = runtime.GOOS
	}
	goarch := opts.GOARCH
	if goarch == "" {
		goarch = runtime.GOARCH
	}
	asset := AssetName(goos, goarch)
	baseURL := resolveBaseURL(opts)

	exePath, err := resolveExecutablePath(opts.ExecutablePath)
	if err != nil {
		return nil, err
	}
	CleanupOldBinary(exePath)

	stateDir, err := resolveStateDir(opts.StateDir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(stateDir, 0700); err != nil {
		return nil, err
	}

	fileLock := flock.New(filepath.Join(stateDir, "update.lock"))
	if opts.NonBlocking {
		locked, lerr := fileLock.TryLock()
		if lerr != nil {
			return nil, lerr
		}
		if !locked {
			return &Result{
				CurrentVersion: normalizeVersion(opts.CurrentVersion),
				ExecutablePath: exePath,
				Asset:          asset,
			}, nil
		}
	} else {
		if err := fileLock.Lock(); err != nil {
			return nil, err
		}
	}
	defer func() { _ = fileLock.Unlock() }()

	metaClient := opts.HTTPClient
	if metaClient == nil {
		metaClient = &http.Client{Timeout: 15 * time.Second}
	}
	dlClient := opts.HTTPClient
	if dlClient == nil {
		dlClient = &http.Client{Timeout: 2 * time.Minute}
	}

	tag, found, err := LatestTag(ctx, metaClient, baseURL)
	if err != nil {
		return nil, err
	}

	statePath := filepath.Join(stateDir, "update-state.json")
	st := updateState{LastCheckedAt: time.Now().UTC().Format(time.RFC3339)}
	if found {
		st.LatestVersion = normalizeVersion(tag)
	}
	_ = saveState(statePath, st)

	res := &Result{
		CurrentVersion: normalizeVersion(opts.CurrentVersion),
		Asset:          asset,
		ExecutablePath: exePath,
	}
	if !found {
		return res, nil
	}
	res.LatestVersion = normalizeVersion(tag)

	cmp, ok := CompareVersions(tag, opts.CurrentVersion)
	if !ok || cmp <= 0 {
		return res, nil
	}
	res.UpdateNeeded = true
	if opts.CheckOnly {
		return res, nil
	}

	checksums, err := fetchChecksums(ctx, metaClient, baseURL, tag)
	if err != nil {
		return nil, err
	}
	expectedHash, ok := checksums[asset]
	if !ok {
		return nil, fmt.Errorf("현재 플랫폼(%s/%s)용 릴리스 파일(%s)이 없습니다", goos, goarch, asset)
	}

	if curHash, herr := sha256File(exePath); herr == nil && strings.EqualFold(curHash, expectedHash) {
		res.Updated = true
		res.AlreadyOnDisk = true
		return res, nil
	}

	assetURL := fmt.Sprintf("%s/releases/download/%s/%s", baseURL, tag, asset)
	tmpPath, err := downloadVerified(ctx, dlClient, assetURL, filepath.Dir(exePath), expectedHash)
	if err != nil {
		return nil, err
	}
	if err := replaceBinary(exePath, tmpPath); err != nil {
		_ = os.Remove(tmpPath)
		return nil, err
	}
	res.Updated = true
	return res, nil
}

var ErrRestartUnsupported = errors.New("이 플랫폼에서는 자동 재시작을 지원하지 않습니다")
