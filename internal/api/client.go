package api

import (
	"bufio"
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

func (w *pipeResponseWriter) Header() http.Header {
	return w.header
}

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

func (w *pipeResponseWriter) WriteHeader(statusCode int) {
	w.commitHeader(statusCode)
}

func (w *pipeResponseWriter) Write(p []byte) (int, error) {
	w.commitHeader(http.StatusOK)
	return w.pw.Write(p)
}

func (w *pipeResponseWriter) Flush() {
	w.commitHeader(http.StatusOK)
}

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
		status := rw.status
		hdr := rw.respHeader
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
		baseURL: "http://ctm.local",
		httpClient: &http.Client{
			Transport: &localRoundTripper{handler: handler},
		},
	}
}

func NewRemoteClient(serverURL, token string) *Client {
	return NewRemoteClientWithHTTP(serverURL, token, &http.Client{})
}

func NewRemoteClientWithHTTP(serverURL, token string, hc *http.Client) *Client {
	if hc == nil {
		hc = &http.Client{}
	}
	return &Client{
		baseURL:    normalizeServerURL(serverURL),
		token:      strings.TrimSpace(token),
		httpClient: hc,
	}
}

func (c *Client) WithToken(token string) *Client {
	return &Client{
		baseURL:    c.baseURL,
		token:      strings.TrimSpace(token),
		httpClient: c.httpClient,
	}
}

func (c *Client) HTTPClient() *http.Client {
	return c.httpClient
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
		return nil, &Error{
			Code:    codeForStatus(resp.StatusCode),
			Message: msg,
		}
	}
	return raw, nil
}

func (c *Client) getJSON(ctx context.Context, endpoint string, q url.Values, out any) error {
	raw, err := c.doRaw(ctx, http.MethodGet, endpoint, q, nil)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func (c *Client) postJSON(ctx context.Context, endpoint string, body any, out any) error {
	raw, err := c.doRaw(ctx, http.MethodPost, endpoint, nil, body)
	if err != nil {
		return err
	}
	if out == nil || len(bytes.TrimSpace(raw)) == 0 {
		return nil
	}
	return json.Unmarshal(raw, out)
}

func encodeExactScope(sc core.Scope) string {
	if sc.All && len(sc.Spaces) == 0 {
		return "all"
	}
	if !sc.All && len(sc.Spaces) == 0 {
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

func (c *Client) SubscribeEvents(ctx context.Context) (<-chan string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.buildURL("events", nil), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "text/event-stream")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var ae Error
		if json.Unmarshal(raw, &ae) == nil && (ae.Message != "" || ae.Code != "") {
			if ae.Code == "" {
				ae.Code = codeForStatus(resp.StatusCode)
			}
			return nil, &ae
		}
		return nil, &Error{
			Code:    codeForStatus(resp.StatusCode),
			Message: strings.TrimSpace(string(raw)),
		}
	}

	ch := make(chan string, 8)
	go func() {
		defer close(ch)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		eventType := ""
		for scanner.Scan() {
			line := scanner.Text()
			if line == "" {
				eventType = ""
				continue
			}
			if strings.HasPrefix(line, ":") {
				continue
			}
			if ev, ok := strings.CutPrefix(line, "event:"); ok {
				eventType = strings.TrimSpace(ev)
				continue
			}
			if data, ok := strings.CutPrefix(line, "data:"); ok {
				if eventType == "" || eventType == "revision" {
					val := strings.TrimSpace(data)
					select {
					case ch <- val:
					case <-ctx.Done():
						return
					}
				}
			}
		}
	}()
	return ch, nil
}

func (c *Client) Session(ctx context.Context) (*SessionInfo, error) {
	var out SessionInfo
	if err := c.getJSON(ctx, "auth/session", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Login(ctx context.Context, token string) (*SessionInfo, error) {
	var out SessionInfo
	err := c.postJSON(ctx, "auth/login", map[string]string{"token": token}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Logout(ctx context.Context) (*SessionInfo, error) {
	var out SessionInfo
	if err := c.postJSON(ctx, "auth/logout", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) IssuePairingTicket(ctx context.Context, ttl time.Duration) (*PairingTicket, error) {
	req := IssueTicketRequest{}
	if ttl > 0 {
		req.TTL = ttl.String()
	}
	var out PairingTicket
	if err := c.postJSON(ctx, "pair/tickets", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ExchangePairingTicket(ctx context.Context, code, name string) (*PairExchangeResult, error) {
	var out PairExchangeResult
	err := c.postJSON(ctx, "pair/exchange", PairExchangeRequest{Code: code, Name: name}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListPeers(ctx context.Context) ([]PeerInfo, error) {
	var out PeersResult
	if err := c.getJSON(ctx, "peers", nil, &out); err != nil {
		return nil, err
	}
	return out.Peers, nil
}

func (c *Client) RevokePeer(ctx context.Context, deviceID string) error {
	return c.postJSON(ctx, "peers/revoke", RevokePeerRequest{DeviceID: deviceID}, nil)
}

func (c *Client) Info(ctx context.Context) (map[string]any, error) {
	var out map[string]any
	if err := c.getJSON(ctx, "info", nil, &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Client) Overview(ctx context.Context) (*core.Overview, error) {
	var out core.Overview
	if err := c.getJSON(ctx, "overview", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) WorkspaceTree(ctx context.Context, space string) (*core.WorkspaceTree, error) {
	q := url.Values{}
	q.Set("space", core.SpaceName(space))
	var out core.WorkspaceTree
	if err := c.getJSON(ctx, "tree", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Workspaces(ctx context.Context) ([]string, error) {
	var out WorkspacesResult
	if err := c.getJSON(ctx, "workspaces", nil, &out); err != nil {
		return nil, err
	}
	return out.Workspaces, nil
}

func (c *Client) Start(ctx context.Context, workspace string) (*StartResult, error) {
	q := url.Values{}
	if workspace != "" {
		q.Set("workspace", workspace)
	}
	var out StartResult
	if err := c.getJSON(ctx, "start", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) BuiltinGuides(ctx context.Context, workspace string) (core.BuiltinGuidesResult, error) {
	q := url.Values{}
	if workspace != "" {
		q.Set("workspace", workspace)
	}
	var out core.BuiltinGuidesResult
	err := c.getJSON(ctx, "builtin-guides", q, &out)
	return out, err
}

func (c *Client) Guides(ctx context.Context) ([]core.GuideDoc, error) {
	var out GuidesResult
	if err := c.getJSON(ctx, "guides", nil, &out); err != nil {
		return nil, err
	}
	return out.Guides, nil
}

func (c *Client) Guide(ctx context.Context, name string) (core.GuideDoc, error) {
	q := url.Values{}
	q.Set("name", name)
	var out core.GuideDoc
	err := c.getJSON(ctx, "guides", q, &out)
	return out, err
}

func (c *Client) Help(ctx context.Context) (*HelpResult, error) {
	var out HelpResult
	if err := c.getJSON(ctx, "help", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ListDocs(ctx context.Context, opts core.ListOptions, trust string) (*core.DocList, error) {
	q := url.Values{}
	q.Set("scope", encodeExactScope(opts.Scope))
	if opts.Dir != "" {
		q.Set("dir", opts.Dir)
	}
	if len(opts.Types) > 0 {
		q.Set("type", strings.Join(opts.Types, ","))
	}
	if opts.Status != "" {
		q.Set("status", opts.Status)
	}
	if len(opts.Tags) > 0 {
		q.Set("tag", strings.Join(opts.Tags, ","))
	}
	for key, vals := range opts.Meta {
		for _, val := range vals {
			q.Add("meta", key+"="+val)
		}
	}
	if opts.Recursive {
		q.Set("recursive", "1")
	}
	if trust != "" {
		q.Set("trust", trust)
	}
	var out core.DocList
	if err := c.getJSON(ctx, "docs", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReadDetail(ctx context.Context, path, space string) (*core.DocDetail, error) {
	q := url.Values{}
	q.Set("path", path)
	if space != "" {
		q.Set("space", space)
	}
	var out core.DocDetail
	if err := c.getJSON(ctx, "doc", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReadDoc(ctx context.Context, target, space, section string) (*core.Doc, error) {
	q := url.Values{}
	q.Set("target", target)
	if space != "" {
		q.Set("space", space)
	}
	if section != "" {
		q.Set("section", section)
	}
	var out core.Doc
	if err := c.getJSON(ctx, "doc/read", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Neighbors(ctx context.Context, target, space string, depth int) (*core.NeighborsResult, error) {
	q := url.Values{}
	q.Set("target", target)
	if space != "" {
		q.Set("space", space)
	}
	if depth > 0 {
		q.Set("depth", strconv.Itoa(depth))
	}
	var out core.NeighborsResult
	if err := c.getJSON(ctx, "neighbors", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) WriteDoc(ctx context.Context, space, path string, input core.DocInput) (*core.Doc, error) {
	var out core.Doc
	err := c.postJSON(ctx, "doc/write", WriteDocRequest{Space: space, Path: path, Input: input}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CreateDoc(ctx context.Context, req CreateDocRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/create", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UpdateDoc(ctx context.Context, path string, input core.DocInput) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/update", UpdateDocRequest{Path: path, DocInput: input}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SaveRawDoc(ctx context.Context, req SaveRawDocRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/save", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) VerifyDoc(ctx context.Context, req VerifyDocRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/verify", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) UnverifyDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/unverify", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeprecateDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/deprecate", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) RestoreDoc(ctx context.Context, req TargetReasonRequest) (*core.Doc, error) {
	var out core.Doc
	if err := c.postJSON(ctx, "doc/restore", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeleteDoc(ctx context.Context, space, path string) (string, error) {
	var out PathResult
	if err := c.postJSON(ctx, "doc/delete", SpacePathRequest{Space: space, Path: path}, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

func (c *Client) CreateFolder(ctx context.Context, space, path string) (string, error) {
	var out PathResult
	if err := c.postJSON(ctx, "folder/create", SpacePathRequest{Space: space, Path: path}, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

func (c *Client) DeleteFolder(ctx context.Context, space, path string) (string, error) {
	var out PathResult
	if err := c.postJSON(ctx, "folder/delete", SpacePathRequest{Space: space, Path: path}, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

func (c *Client) Search(ctx context.Context, opts core.SearchOptions) (core.EnrichedSearchResult, error) {
	var out core.EnrichedSearchResult
	err := c.postJSON(ctx, "search", opts, &out)
	return out, err
}

func (c *Client) SearchQuery(ctx context.Context, q url.Values) (core.EnrichedSearchResult, error) {
	var out core.EnrichedSearchResult
	err := c.getJSON(ctx, "search", q, &out)
	return out, err
}

func (c *Client) Suggest(ctx context.Context, opts core.SuggestOptions) ([]core.SuggestItem, error) {
	q := url.Values{}
	q.Set("spaces", encodeExactScope(opts.Scope))
	q.Set("field", opts.Field)
	if opts.Key != "" {
		q.Set("key", opts.Key)
	}
	if opts.Prefix != "" {
		q.Set("prefix", opts.Prefix)
	}
	if opts.Limit > 0 {
		q.Set("limit", strconv.Itoa(opts.Limit))
	}
	var out SuggestResult
	if err := c.getJSON(ctx, "search/suggest", q, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) Attention(ctx context.Context, scope core.Scope, includeValidation bool) (*AttentionResult, error) {
	q := url.Values{}
	q.Set("spaces", encodeExactScope(scope))
	if includeValidation {
		q.Set("include_validation", "1")
	}
	var out AttentionResult
	if err := c.getJSON(ctx, "attention", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) AttentionCount(ctx context.Context, scope core.Scope) (int, error) {
	q := url.Values{}
	q.Set("spaces", encodeExactScope(scope))
	var out AttentionCountResult
	if err := c.getJSON(ctx, "attention/count", q, &out); err != nil {
		return 0, err
	}
	return out.Count, nil
}

func (c *Client) Validate(ctx context.Context, scope core.Scope, checkDrift, checkMentions bool) ([]core.ValidationIssue, error) {
	var out ValidateResult
	err := c.postJSON(ctx, "validate", ValidateRequest{
		Scope:         scope,
		CheckDrift:    checkDrift,
		CheckMentions: checkMentions,
	}, &out)
	if err != nil {
		return nil, err
	}
	return out.Issues, nil
}

func (c *Client) SyncIndexes(ctx context.Context) ([]string, error) {
	var out SyncIndexesResult
	if err := c.postJSON(ctx, "sync-indexes", nil, &out); err != nil {
		return nil, err
	}
	return out.Paths, nil
}

func (c *Client) Correct(ctx context.Context, req core.CorrectRequest) (*core.CorrectPlan, error) {
	var out core.CorrectPlan
	if err := c.postJSON(ctx, "correct", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) Dedup(ctx context.Context, req DedupRequest) (*core.DedupPlan, error) {
	var out core.DedupPlan
	if err := c.postJSON(ctx, "dedup", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) History(ctx context.Context, space, path string, limit int) ([]core.CommitEntry, error) {
	q := url.Values{}
	if space != "" {
		q.Set("space", space)
	}
	if path != "" {
		q.Set("path", path)
	}
	if limit > 0 {
		q.Set("limit", strconv.Itoa(limit))
	}
	var out HistoryResult
	if err := c.getJSON(ctx, "history", q, &out); err != nil {
		return nil, err
	}
	return out.Entries, nil
}

func (c *Client) CommitDiff(ctx context.Context, id string) (*DiffResult, error) {
	q := url.Values{}
	q.Set("id", id)
	var out DiffResult
	if err := c.getJSON(ctx, "diff", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DocCommitDiff(ctx context.Context, path, id string) (*DiffResult, error) {
	q := url.Values{}
	q.Set("path", path)
	q.Set("id", id)
	var out DiffResult
	if err := c.getJSON(ctx, "diff", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DocRangeDiff(ctx context.Context, path, fromID, toID string) (*DiffResult, error) {
	q := url.Values{}
	q.Set("path", path)
	q.Set("from", fromID)
	q.Set("to", toID)
	var out DiffResult
	if err := c.getJSON(ctx, "diff", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SkillDiff(ctx context.Context, source string) (string, error) {
	q := url.Values{}
	q.Set("skill", source)
	var out DiffResult
	if err := c.getJSON(ctx, "diff", q, &out); err != nil {
		return "", err
	}
	return out.Diff, nil
}

func (c *Client) RevertCommit(ctx context.Context, id string, force bool) (*core.CommitEntry, error) {
	var out RevertResult
	if err := c.postJSON(ctx, "history/revert", RevertRequest{ID: id, Force: force}, &out); err != nil {
		return nil, err
	}
	return out.Entry, nil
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
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var out SkillsResult
	if err := c.getJSON(ctx, "skills", q, &out); err != nil {
		return nil, err
	}
	return out.Sources, nil
}

func (c *Client) SkillBrowse(ctx context.Context, path, deviceID string) (*core.SkillFolder, error) {
	q := url.Values{}
	if path != "" {
		q.Set("path", path)
	}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var out core.SkillFolder
	if err := c.getJSON(ctx, "skills/browse", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ReadSkillFile(ctx context.Context, path string) (*core.SkillFile, error) {
	q := url.Values{}
	q.Set("path", path)
	var out core.SkillFile
	if err := c.getJSON(ctx, "skills/file", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SkillFolders(ctx context.Context) ([]string, error) {
	var out SkillFoldersResult
	if err := c.getJSON(ctx, "skills/folders", nil, &out); err != nil {
		return nil, err
	}
	return out.Folders, nil
}

func (c *Client) SkillUpdates(ctx context.Context) ([]core.SkillUpdate, error) {
	var out SkillUpdatesResult
	if err := c.getJSON(ctx, "skills/updates", nil, &out); err != nil {
		return nil, err
	}
	return out.Updates, nil
}

func (c *Client) SkillManifest(ctx context.Context) ([]core.SkillManifestEntry, error) {
	var out SkillManifestResult
	if err := c.getJSON(ctx, "skills/manifest", nil, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) SkillBundle(ctx context.Context, ids []string) ([]core.SkillBundleItem, error) {
	var out SkillBundleResult
	if err := c.postJSON(ctx, "skills/bundle", SkillBundleRequest{IDs: ids}, &out); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) SkillUpload(ctx context.Context, req core.SkillUploadRequest) (core.Skill, error) {
	var out core.Skill
	err := c.postJSON(ctx, "skills/upload", req, &out)
	return out, err
}

func (c *Client) SkillNew(ctx context.Context, name, description string) (*SkillNewResult, error) {
	var out SkillNewResult
	if err := c.postJSON(ctx, "skills/new", SkillNewRequest{Name: name, Description: description}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SkillMkdir(ctx context.Context, path string) error {
	return c.postJSON(ctx, "skills/mkdir", PathResult{Path: path}, nil)
}

func (c *Client) SkillRmdir(ctx context.Context, path string) error {
	return c.postJSON(ctx, "skills/rmdir", PathResult{Path: path}, nil)
}

func (c *Client) SkillMove(ctx context.Context, from, to string) (string, error) {
	var out PathResult
	if err := c.postJSON(ctx, "skills/move", SkillMoveRequest{From: from, To: to}, &out); err != nil {
		return "", err
	}
	return out.Path, nil
}

func (c *Client) SkillFork(ctx context.Context, pattern, deviceID string) (core.SkillForkResult, error) {
	var out core.SkillForkResult
	err := c.postJSON(ctx, "skills/fork", SkillForkRequest{Pattern: pattern, DeviceID: deviceID}, &out)
	return out, err
}

func (c *Client) SkillAdd(ctx context.Context, repoURL, name string) (*core.SkillSource, error) {
	var out core.SkillSource
	if err := c.postJSON(ctx, "skills/add", SkillAddRequest{URL: repoURL, Name: name}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) SkillRemove(ctx context.Context, source string) error {
	return c.postJSON(ctx, "skills/remove", SkillSourceRequest{Source: source}, nil)
}

func (c *Client) SkillFetch(ctx context.Context, source string) ([]core.SkillUpdate, error) {
	var out SkillUpdatesResult
	if err := c.postJSON(ctx, "skills/fetch", SkillSourceRequest{Source: source}, &out); err != nil {
		return nil, err
	}
	return out.Updates, nil
}

func (c *Client) SkillResolve(ctx context.Context, source, action string) error {
	return c.postJSON(ctx, "skills/resolve", SkillResolveRequest{Source: source, Action: action}, nil)
}

func (c *Client) Devices(ctx context.Context) (*DevicesResult, error) {
	var out DevicesResult
	if err := c.getJSON(ctx, "devices", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) DeviceSkills(ctx context.Context, deviceID string) (*DeviceInfo, error) {
	q := url.Values{}
	if deviceID != "" {
		q.Set("device_id", deviceID)
	}
	var out DeviceInfo
	if err := c.getJSON(ctx, "devices/skills", q, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ApplyDeviceSkills(ctx context.Context, deviceID string, skills core.DeviceSkillsConfig) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	err := c.postJSON(ctx, "devices/skills/apply", DeviceSkillApplyRequest{
		DeviceID: deviceID,
		Skills:   skills,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) ToggleDeviceSkills(ctx context.Context, req DeviceSkillToggleRequest) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	if err := c.postJSON(ctx, "devices/skills/toggle", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) CopyDeviceSkills(ctx context.Context, fromDeviceID, toDeviceID string) (*DeviceSkillApplyResult, error) {
	var out DeviceSkillApplyResult
	err := c.postJSON(ctx, "devices/skills/copy", DeviceSkillCopyRequest{
		FromDeviceID: fromDeviceID,
		ToDeviceID:   toDeviceID,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) MarkDeviceSynced(ctx context.Context, deviceID string, at time.Time) (*DeviceInfo, error) {
	req := DeviceSyncedRequest{DeviceID: deviceID}
	if !at.IsZero() {
		req.At = at.UTC().Format(time.RFC3339)
	}
	var out DeviceInfo
	if err := c.postJSON(ctx, "devices/skills/synced", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
