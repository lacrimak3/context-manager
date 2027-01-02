package api

import (
	"bytes"
	"context"
	"encoding/json"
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

type pipeResponseWriter struct {
	header      http.Header
	pw          *io.PipeWriter
	ready       chan struct{}
	readyOnce   sync.Once
	mu          sync.Mutex
	wroteHeader bool
	status      int
	respHeader  http.Header
}

func newPipeResponseWriter(pw *io.PipeWriter) *pipeResponseWriter {
	return &pipeResponseWriter{
		header: make(http.Header),
		pw:     pw,
		ready:  make(chan struct{}),
		status: http.StatusOK,
	}
}

func (w *pipeResponseWriter) Header() http.Header { return w.header }

func (w *pipeResponseWriter) commitHeader(code int) {
	w.mu.Lock()
	if !w.wroteHeader {
		w.wroteHeader = true
		w.status = code
		w.respHeader = w.header.Clone()
		w.readyOnce.Do(func() { close(w.ready) })
	}
	w.mu.Unlock()
}

func (w *pipeResponseWriter) WriteHeader(statusCode int) { w.commitHeader(statusCode) }

func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.commitHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *pipeResponseWriter) Flush() { w.commitHeader(http.StatusOK) }

type cancelReadCloser struct {
	io.ReadCloser
	once   sync.Once
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.once.Do(c.cancel)
	return err
}

type localRoundTripper struct {
	handler http.Handler
}

func (t *localRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	srvCtx, cancel := context.WithCancel(req.Context())
	srvReq := req.Clone(srvCtx)
	srvReq.RequestURI = srvReq.URL.RequestURI()
	if srvReq.Body == nil {
		srvReq.Body = http.NoBody
	}
	if srvReq.RemoteAddr == "" {
		srvReq.RemoteAddr = "127.0.0.1:0"
	}

	pr, pw := io.Pipe()
	rw := newPipeResponseWriter(pw)
	go func() {
		defer func() {
			rw.commitHeader(http.StatusOK)
			_ = pw.Close()
		}()
		t.handler.ServeHTTP(rw, srvReq)
	}()

	select {
	case <-rw.ready:
		rw.mu.Lock()
		status, hdr := rw.status, rw.respHeader
		rw.mu.Unlock()
		return &http.Response{
			StatusCode: status,
			Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
			Proto:      "HTTP/1.1",
			ProtoMajor: 1,
			ProtoMinor: 1,
			Header:     hdr,
			Body:       &cancelReadCloser{ReadCloser: pr, cancel: cancel},
			Request:    req,
		}, nil
	case <-req.Context().Done():
		cancel()
		_ = pr.Close()
		return nil, req.Context().Err()
	}
}

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

func normalizeServerURL(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "http://ctm.local"
	}
	if !strings.HasPrefix(trimmed, "http://") && !strings.HasPrefix(trimmed, "https://") {
		trimmed = "http://" + trimmed
	}
	return strings.TrimRight(trimmed, "/")
}

func NewLocalClient(handler http.Handler) *Client {
	return &Client{
		baseURL:    "http://ctm.local",
		httpClient: &http.Client{Transport: &localRoundTripper{handler: handler}},
	}
}

func NewRemoteClient(serverURL, token string) *Client {
	return &Client{
		baseURL:    normalizeServerURL(serverURL),
		token:      strings.TrimSpace(token),
		httpClient: &http.Client{},
	}
}

func (c *Client) buildURL(endpoint string, q url.Values) string {
	u := c.baseURL + "/api/" + strings.TrimLeft(endpoint, "/")
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (c *Client) doRaw(ctx context.Context, method, endpoint string, q url.Values, body any) ([]byte, error) {
	var bodyReader io.Reader
	if body != nil {
		switch typed := body.(type) {
		case []byte:
			bodyReader = bytes.NewReader(typed)
		case json.RawMessage:
			bodyReader = bytes.NewReader(typed)
		default:
			encoded, err := json.Marshal(body)
			if err != nil {
				return nil, err
			}
			bodyReader = bytes.NewReader(encoded)
		}
	} else if method == http.MethodPost {
		bodyReader = bytes.NewReader([]byte("{}"))
	}

	req, err := http.NewRequestWithContext(ctx, method, c.buildURL(endpoint, q), bodyReader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-CTM", "1")
	if method == http.MethodPost {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		var ae Error
		if json.Unmarshal(raw, &ae) == nil && (ae.Message != "" || ae.Code != "") {
			if ae.Code == "" {
				ae.Code = codeForStatus(resp.StatusCode)
			}
			return nil, &ae
		}
		msg := strings.TrimSpace(string(raw))
		if msg == "" {
			msg = resp.Status
		}
		return nil, &Error{Code: codeForStatus(resp.StatusCode), Message: msg}
	}
	return raw, nil
}

func decodeResponse[T any](raw []byte) (T, error) {
	var out T
	if len(bytes.TrimSpace(raw)) == 0 {
		return out, nil
	}
	err := json.Unmarshal(raw, &out)
	return out, err
}

func getJSONVal[T any](ctx context.Context, c *Client, endpoint string, q url.Values) (T, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, endpoint, q, nil)
	if err != nil {
		var zero T
		return zero, err
	}
	return decodeResponse[T](raw)
}

func getJSONPtr[T any](ctx context.Context, c *Client, endpoint string, q url.Values) (*T, error) {
	out, err := getJSONVal[T](ctx, c, endpoint, q)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func postJSONVal[T any](ctx context.Context, c *Client, endpoint string, body any) (T, error) {
	raw, err := c.doRaw(ctx, http.MethodPost, endpoint, nil, body)
	if err != nil {
		var zero T
		return zero, err
	}
	return decodeResponse[T](raw)
}

func postJSONPtr[T any](ctx context.Context, c *Client, endpoint string, body any) (*T, error) {
	out, err := postJSONVal[T](ctx, c, endpoint, body)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func postVoid(ctx context.Context, c *Client, endpoint string, body any) error {
	_, err := c.doRaw(ctx, http.MethodPost, endpoint, nil, body)
	return err
}

func queryValues(kv ...string) url.Values {
	q := url.Values{}
	for i := 0; i+1 < len(kv); i += 2 {
		if kv[i+1] != "" {
			q.Set(kv[i], kv[i+1])
		}
	}
	return q
}

func encodeExactScope(sc core.Scope) string {
	if len(sc.Spaces) == 0 {
		return "all"
	}
	parts := make([]string, 0, len(sc.Spaces)+1)
	if sc.All {
		parts = append(parts, "all")
	}
	for _, sp := range sc.Spaces {
		parts = append(parts, core.SpaceName(sp))
	}
	return strings.Join(parts, ",")
}

func (c *Client) IssuePairingTicket(ctx context.Context, ttl time.Duration) (*PairingTicket, error) {
	req := IssueTicketRequest{}
	if ttl > 0 {
		req.TTL = ttl.String()
	}
	return postJSONPtr[PairingTicket](ctx, c, "pair/tickets", req)
}

func (c *Client) ExchangePairingTicket(ctx context.Context, code, name string) (*PairExchangeResult, error) {
	return postJSONPtr[PairExchangeResult](ctx, c, "pair/exchange", PairExchangeRequest{Code: code, Name: name})
}

func (c *Client) ListPeers(ctx context.Context) ([]PeerInfo, error) {
	out, err := getJSONVal[PeersResult](ctx, c, "peers", nil)
	return out.Peers, err
}

func (c *Client) RevokePeer(ctx context.Context, deviceID string) error {
	return postVoid(ctx, c, "peers/revoke", RevokePeerRequest{DeviceID: deviceID})
}

func (c *Client) Info(ctx context.Context) (map[string]any, error) {
	return getJSONVal[map[string]any](ctx, c, "info", nil)
}

func (c *Client) Start(ctx context.Context, workspace string) (*StartResult, error) {
	return getJSONPtr[StartResult](ctx, c, "start", queryValues("workspace", workspace))
}

func (c *Client) BuiltinGuides(ctx context.Context, workspace string) (core.BuiltinGuidesResult, error) {
	return getJSONVal[core.BuiltinGuidesResult](ctx, c, "builtin-guides", queryValues("workspace", workspace))
}

func (c *Client) ListDocs(ctx context.Context, opts core.ListOptions, trust string) (*core.DocList, error) {
	q := queryValues(
		"scope", encodeExactScope(opts.Scope),
		"dir", opts.Dir,
		"type", strings.Join(opts.Types, ","),
		"status", opts.Status,
		"tag", strings.Join(opts.Tags, ","),
		"trust", trust,
	)
	for key, vals := range opts.Meta {
		for _, val := range vals {
			q.Add("meta", key+"="+val)
		}
	}
	if opts.Recursive {
		q.Set("recursive", "1")
	}
	return getJSONPtr[core.DocList](ctx, c, "docs", q)
}

func (c *Client) ReadDetail(ctx context.Context, path, space string) (*core.DocDetail, error) {
	return getJSONPtr[core.DocDetail](ctx, c, "doc", queryValues("path", path, "space", space))
}

func (c *Client) ReadDoc(ctx context.Context, target, space, section string) (*core.Doc, error) {
	return getJSONPtr[core.Doc](ctx, c, "doc/read", queryValues("target", target, "space", space, "section", section))
}

func (c *Client) Neighbors(ctx context.Context, target, space string, depth int) (*core.NeighborsResult, error) {
	q := queryValues("target", target, "space", space)
	if depth > 0 {
		q.Set("depth", strconv.Itoa(depth))
	}
	return getJSONPtr[core.NeighborsResult](ctx, c, "neighbors", q)
}

func (c *Client) WriteDoc(ctx context.Context, space, path string, input core.DocInput) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/write", WriteDocRequest{Space: space, Path: path, Input: input})
}

func (c *Client) SaveRawDoc(ctx context.Context, req SaveRawDocRequest) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/save", req)
}

func (c *Client) VerifyDoc(ctx context.Context, req VerifyDocRequest) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/verify", req)
}

func (c *Client) UnverifyDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/unverify", req)
}

func (c *Client) DeprecateDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/deprecate", req)
}

func (c *Client) RestoreDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	return postJSONPtr[core.Doc](ctx, c, "doc/restore", req)
}

func (c *Client) DeleteDoc(ctx context.Context, space, path string) (string, error) {
	out, err := postJSONVal[PathResult](ctx, c, "doc/delete", SpacePathRequest{Space: space, Path: path})
	return out.Path, err
}

func (c *Client) DeleteFolder(ctx context.Context, space, path string) (string, error) {
	out, err := postJSONVal[PathResult](ctx, c, "folder/delete", SpacePathRequest{Space: space, Path: path})
	return out.Path, err
}

func (c *Client) Search(ctx context.Context, opts core.SearchOptions) (core.EnrichedSearchResult, error) {
	return postJSONVal[core.EnrichedSearchResult](ctx, c, "search", opts)
}

func (c *Client) Validate(ctx context.Context, scope core.Scope, checkDrift, checkMentions bool) ([]core.ValidationIssue, error) {
	out, err := postJSONVal[ValidateResult](ctx, c, "validate", ValidateRequest{
		Scope:         scope,
		CheckDrift:    checkDrift,
		CheckMentions: checkMentions,
	})
	return out.Issues, err
}

func (c *Client) SyncIndexes(ctx context.Context) ([]string, error) {
	out, err := postJSONVal[SyncIndexesResult](ctx, c, "sync-indexes", nil)
	return out.Paths, err
}

func (c *Client) Correct(ctx context.Context, req core.CorrectRequest) (*core.CorrectPlan, error) {
	return postJSONPtr[core.CorrectPlan](ctx, c, "correct", req)
}

func (c *Client) Dedup(ctx context.Context, req DedupRequest) (*core.DedupPlan, error) {
	return postJSONPtr[core.DedupPlan](ctx, c, "dedup", req)
}

func (c *Client) History(ctx context.Context, space, path string, limit int) ([]core.CommitEntry, error) {
	q := queryValues("space", space, "path", path)
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	out, err := getJSONVal[HistoryResult](ctx, c, "history", q)
	return out.Entries, err
}

func (c *Client) CommitDiff(ctx context.Context, id string) (*DiffResult, error) {
	return getJSONPtr[DiffResult](ctx, c, "diff", queryValues("id", id))
}

func (c *Client) SkillDiff(ctx context.Context, source string) (string, error) {
	out, err := getJSONVal[DiffResult](ctx, c, "diff", queryValues("skill", source))
	return out.Diff, err
}

func (c *Client) RevertCommit(ctx context.Context, id string, force bool) (*core.CommitEntry, error) {
	out, err := postJSONVal[RevertResult](ctx, c, "history/revert", RevertRequest{ID: id, Force: force})
	return out.Entry, err
}

func (c *Client) PluginCall(ctx context.Context, plugin, method, action string, query url.Values, body any) (json.RawMessage, error) {
	endpoint := "plugins/" + strings.Trim(plugin, "/") + "/" + strings.Trim(action, "/")
	raw, err := c.doRaw(ctx, method, endpoint, query, body)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

func (c *Client) Skills(ctx context.Context, deviceID string) ([]core.SkillSource, error) {
	out, err := getJSONVal[SkillsResult](ctx, c, "skills", queryValues("device_id", deviceID))
	return out.Sources, err
}

func (c *Client) SkillManifest(ctx context.Context) ([]core.SkillManifestEntry, error) {
	out, err := getJSONVal[SkillManifestResult](ctx, c, "skills/manifest", nil)
	return out.Items, err
}

func (c *Client) SkillBundle(ctx context.Context, ids []string) ([]core.SkillBundleItem, error) {
	out, err := postJSONVal[SkillBundleResult](ctx, c, "skills/bundle", SkillBundleRequest{IDs: ids})
	return out.Items, err
}

func (c *Client) SkillUpload(ctx context.Context, req core.SkillUploadRequest) (core.Skill, error) {
	return postJSONVal[core.Skill](ctx, c, "skills/upload", req)
}

func (c *Client) SkillNew(ctx context.Context, name, description string) (*SkillNewResult, error) {
	return postJSONPtr[SkillNewResult](ctx, c, "skills/new", SkillNewRequest{Name: name, Description: description})
}

func (c *Client) SkillFork(ctx context.Context, pattern, deviceID string) (core.SkillForkResult, error) {
	return postJSONVal[core.SkillForkResult](ctx, c, "skills/fork", SkillForkRequest{Pattern: pattern, DeviceID: deviceID})
}

func (c *Client) SkillAdd(ctx context.Context, repoURL, name string) (*core.SkillSource, error) {
	return postJSONPtr[core.SkillSource](ctx, c, "skills/add", SkillAddRequest{URL: repoURL, Name: name})
}

func (c *Client) SkillRemove(ctx context.Context, source string) error {
	return postVoid(ctx, c, "skills/remove", SkillSourceRequest{Source: source})
}

func (c *Client) SkillFetch(ctx context.Context, source string) ([]core.SkillUpdate, error) {
	out, err := postJSONVal[SkillUpdatesResult](ctx, c, "skills/fetch", SkillSourceRequest{Source: source})
	return out.Updates, err
}

func (c *Client) SkillResolve(ctx context.Context, source, action string) error {
	return postVoid(ctx, c, "skills/resolve", SkillResolveRequest{Source: source, Action: action})
}

func (c *Client) DeviceSkills(ctx context.Context, deviceID string) (*DeviceInfo, error) {
	return getJSONPtr[DeviceInfo](ctx, c, "devices/skills", queryValues("device_id", deviceID))
}

func (c *Client) ApplyDeviceSkills(ctx context.Context, deviceID string, skills core.DeviceSkillsConfig) (*DeviceSkillApplyResult, error) {
	return postJSONPtr[DeviceSkillApplyResult](ctx, c, "devices/skills/apply", DeviceSkillApplyRequest{DeviceID: deviceID, Skills: skills})
}

func (c *Client) ToggleDeviceSkills(ctx context.Context, req DeviceSkillToggleRequest) (*DeviceSkillApplyResult, error) {
	return postJSONPtr[DeviceSkillApplyResult](ctx, c, "devices/skills/toggle", req)
}

func (c *Client) MarkDeviceSynced(ctx context.Context, deviceID string, at time.Time) (*DeviceInfo, error) {
	req := DeviceSyncedRequest{DeviceID: deviceID}
	if !at.IsZero() {
		req.At = at.UTC().Format(time.RFC3339)
	}
	return postJSONPtr[DeviceInfo](ctx, c, "devices/skills/synced", req)
}
