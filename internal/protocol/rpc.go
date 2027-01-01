package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"sync"
	"sync/atomic"
	"time"
)

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    *Error `json:"data,omitempty"`
}

type rpcMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *int64          `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

func readRPCMessage(r *bufio.Reader) (rpcMessage, error) {
	line, err := r.ReadBytes('\n')
	if err != nil {
		return rpcMessage{}, err
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return rpcMessage{}, err
	}
	return msg, nil
}

func writeRPCMessage(mu *sync.Mutex, w io.Writer, msg rpcMessage) error {
	msg.JSONRPC = "2.0"
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	mu.Lock()
	defer mu.Unlock()
	_, err = w.Write(data)
	return err
}

func decodeParams[T any](raw json.RawMessage) (T, error) {
	var v T
	if len(raw) == 0 || string(raw) == "null" {
		return v, nil
	}
	err := json.Unmarshal(raw, &v)
	return v, err
}

func toRPCError(err error) *rpcError {
	if err == nil {
		return nil
	}
	pe := WrapError(err)
	return &rpcError{
		Code:    -32000,
		Message: pe.Message,
		Data:    pe,
	}
}

func fromRPCError(re *rpcError) error {
	if re == nil {
		return nil
	}
	if re.Data != nil {
		if re.Data.Message == "" {
			re.Data.Message = re.Message
		}
		if re.Data.Code == "" {
			re.Data.Code = CodeFailed
		}
		return re.Data
	}
	return &Error{Code: CodeFailed, Message: re.Message}
}

func dispatchRPC(ctx context.Context, b Backend, method string, params json.RawMessage) (any, error) {
	switch method {
	case "info":
		return b.Info(ctx)
	case "overview":
		return b.Overview(ctx)
	case "workspaces":
		return b.Workspaces(ctx)
	case "workspace.tree":
		p, err := decodeParams[struct {
			Space string `json:"space"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.WorkspaceTree(ctx, p.Space)
	case "start":
		p, err := decodeParams[struct {
			Space string `json:"space"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.Start(ctx, p.Space)
	case "revision":
		return b.Revision(ctx)
	case "guides.builtin":
		p, err := decodeParams[struct {
			Workspace string `json:"workspace"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.BuiltinGuides(ctx, p.Workspace)
	case "doc.list":
		p, err := decodeParams[ListOptions](params)
		if err != nil {
			return nil, err
		}
		return b.List(ctx, p)
	case "doc.read":
		p, err := decodeParams[struct {
			Target string `json:"target"`
			Space  string `json:"space"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.Read(ctx, p.Target, p.Space)
	case "doc.detail":
		p, err := decodeParams[struct {
			Target string `json:"target"`
			Space  string `json:"space"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.ReadDetail(ctx, p.Target, p.Space)
	case "doc.neighbors":
		p, err := decodeParams[struct {
			Target string `json:"target"`
			Space  string `json:"space"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.Neighbors(ctx, p.Target, p.Space)
	case "doc.search":
		p, err := decodeParams[SearchOptions](params)
		if err != nil {
			return nil, err
		}
		return b.Search(ctx, p)
	case "doc.suggest":
		p, err := decodeParams[SuggestOptions](params)
		if err != nil {
			return nil, err
		}
		return b.Suggest(ctx, p)
	case "doc.write":
		p, err := decodeParams[WriteDocRequest](params)
		if err != nil {
			return nil, err
		}
		return b.WriteDoc(ctx, p)
	case "doc.update":
		p, err := decodeParams[UpdateDocRequest](params)
		if err != nil {
			return nil, err
		}
		return b.UpdateDoc(ctx, p)
	case "doc.save_raw":
		p, err := decodeParams[SaveRawDocRequest](params)
		if err != nil {
			return nil, err
		}
		return b.SaveRawDoc(ctx, p)
	case "doc.create":
		p, err := decodeParams[CreateDocRequest](params)
		if err != nil {
			return nil, err
		}
		return b.CreateDoc(ctx, p)
	case "doc.verify":
		p, err := decodeParams[VerifyDocRequest](params)
		if err != nil {
			return nil, err
		}
		return b.VerifyDoc(ctx, p)
	case "doc.unverify":
		p, err := decodeParams[TargetReasonRequest](params)
		if err != nil {
			return nil, err
		}
		return b.UnverifyDoc(ctx, p)
	case "doc.deprecate":
		p, err := decodeParams[TargetReasonRequest](params)
		if err != nil {
			return nil, err
		}
		return b.DeprecateDoc(ctx, p)
	case "doc.restore":
		p, err := decodeParams[TargetReasonRequest](params)
		if err != nil {
			return nil, err
		}
		return b.RestoreDoc(ctx, p)
	case "doc.delete":
		p, err := decodeParams[SpacePathRequest](params)
		if err != nil {
			return nil, err
		}
		return b.DeleteDoc(ctx, p)
	case "folder.create":
		p, err := decodeParams[SpacePathRequest](params)
		if err != nil {
			return nil, err
		}
		return b.CreateFolder(ctx, p)
	case "folder.delete":
		p, err := decodeParams[SpacePathRequest](params)
		if err != nil {
			return nil, err
		}
		return b.DeleteFolder(ctx, p)
	case "indexes.sync":
		return b.SyncIndexes(ctx)
	case "validate":
		p, err := decodeParams[ValidateRequest](params)
		if err != nil {
			return nil, err
		}
		return b.Validate(ctx, p)
	case "attention":
		p, err := decodeParams[Scope](params)
		if err != nil {
			return nil, err
		}
		return b.Attention(ctx, p)
	case "doc.correct":
		p, err := decodeParams[CorrectRequest](params)
		if err != nil {
			return nil, err
		}
		return b.Correct(ctx, p)
	case "doc.dedup":
		p, err := decodeParams[DedupRequest](params)
		if err != nil {
			return nil, err
		}
		return b.Dedup(ctx, p)
	case "history":
		p, err := decodeParams[HistoryRequest](params)
		if err != nil {
			return nil, err
		}
		return b.History(ctx, p)
	case "history.diff":
		p, err := decodeParams[struct {
			ID string `json:"id"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.CommitDiff(ctx, p.ID)
	case "history.doc_diff":
		p, err := decodeParams[DiffRequest](params)
		if err != nil {
			return nil, err
		}
		return b.DocCommitDiff(ctx, p.Path, p.ID)
	case "history.doc_range_diff":
		p, err := decodeParams[DiffRequest](params)
		if err != nil {
			return nil, err
		}
		return b.DocRangeDiff(ctx, p.Path, p.FromID, p.ToID)
	case "history.revert":
		p, err := decodeParams[struct {
			ID    string `json:"id"`
			Force bool   `json:"force,omitempty"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.RevertCommit(ctx, p.ID, p.Force)
	case "plugins.meta":
		return b.PluginsMeta(ctx)
	case "plugins.guides":
		return b.Guides(ctx)
	case "plugins.guide":
		p, err := decodeParams[struct {
			Name string `json:"name"`
		}](params)
		if err != nil {
			return nil, err
		}
		g, ok, err := b.Guide(ctx, p.Name)
		if err != nil {
			return nil, err
		}
		return struct {
			Guide GuideDoc `json:"guide"`
			Found bool     `json:"found"`
		}{Guide: g, Found: ok}, nil
	case "plugins.call":
		p, err := decodeParams[PluginCallRequest](params)
		if err != nil {
			return nil, err
		}
		return b.PluginCall(ctx, p)
	case "skills.list":
		return b.Skills(ctx)
	case "skills.browse":
		p, err := decodeParams[struct {
			Path string `json:"path"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.SkillBrowse(ctx, p.Path)
	case "skills.file":
		p, err := decodeParams[struct {
			Path string `json:"path"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.ReadSkillFile(ctx, p.Path)
	case "skills.folders":
		return b.SkillFolders(ctx)
	case "skills.mkdir":
		p, err := decodeParams[struct {
			Path string `json:"path"`
		}](params)
		if err != nil {
			return nil, err
		}
		return nil, b.SkillMkdir(ctx, p.Path)
	case "skills.rmdir":
		p, err := decodeParams[struct {
			Path string `json:"path"`
		}](params)
		if err != nil {
			return nil, err
		}
		return nil, b.SkillRmdir(ctx, p.Path)
	case "skills.move":
		p, err := decodeParams[SkillMoveRequest](params)
		if err != nil {
			return nil, err
		}
		return b.SkillMove(ctx, p.From, p.To)
	case "skills.new":
		p, err := decodeParams[SkillNewRequest](params)
		if err != nil {
			return nil, err
		}
		return b.SkillNew(ctx, p.Name, p.Description)
	case "skills.fork":
		p, err := decodeParams[struct {
			Pattern string `json:"pattern"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.SkillFork(ctx, p.Pattern)
	case "skills.set":
		p, err := decodeParams[SkillSetRequest](params)
		if err != nil {
			return nil, err
		}
		return b.SkillSet(ctx, p.Patterns, p.On, p.Replace)
	case "skills.add":
		p, err := decodeParams[SkillAddRequest](params)
		if err != nil {
			return nil, err
		}
		return b.SkillAdd(ctx, p.URL, p.Name)
	case "skills.remove":
		p, err := decodeParams[struct {
			Source string `json:"source"`
		}](params)
		if err != nil {
			return nil, err
		}
		return nil, b.SkillRemove(ctx, p.Source)
	case "skills.fetch":
		p, err := decodeParams[struct {
			Source string `json:"source"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.SkillFetch(ctx, p.Source)
	case "skills.updates":
		return b.SkillUpdates(ctx)
	case "skills.diff":
		p, err := decodeParams[struct {
			Source string `json:"source"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.SkillDiff(ctx, p.Source)
	case "skills.resolve":
		p, err := decodeParams[SkillResolveRequest](params)
		if err != nil {
			return nil, err
		}
		return nil, b.SkillResolve(ctx, p.Source, p.Action)
	case "skills.manifest":
		return b.SkillManifest(ctx)
	case "skills.bundle":
		p, err := decodeParams[struct {
			IDs []string `json:"ids"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.SkillBundle(ctx, p.IDs)
	case "devices.list":
		return b.ListDevices(ctx)
	case "devices.skills":
		p, err := decodeParams[struct {
			DeviceID string `json:"device_id"`
		}](params)
		if err != nil {
			return nil, err
		}
		return b.DeviceSkills(ctx, p.DeviceID)
	case "devices.skill_apply":
		p, err := decodeParams[DeviceSkillApplyRequest](params)
		if err != nil {
			return nil, err
		}
		return b.ApplyDeviceSkills(ctx, p)
	case "devices.skill_toggle":
		p, err := decodeParams[DeviceSkillToggleRequest](params)
		if err != nil {
			return nil, err
		}
		return b.ToggleDeviceSkills(ctx, p)
	case "devices.skill_copy":
		p, err := decodeParams[DeviceSkillCopyRequest](params)
		if err != nil {
			return nil, err
		}
		return b.CopyDeviceSkills(ctx, p)
	case "share.status":
		return b.ShareStatus(ctx)
	case "share.start":
		return b.StartSharing(ctx)
	case "share.stop":
		return b.StopSharing(ctx)
	case "peers.issue_key":
		p, err := decodeParams[IssuePairingKeyRequest](params)
		if err != nil {
			return nil, err
		}
		return b.IssuePairingKey(ctx, p)
	case "peers.list":
		return b.ListPeers(ctx)
	case "peers.revoke":
		p, err := decodeParams[struct {
			PeerID string `json:"peer_id"`
		}](params)
		if err != nil {
			return nil, err
		}
		return nil, b.RevokePeer(ctx, p.PeerID)
	default:
		return nil, &Error{Code: CodeNotFound, Message: "지원하지 않는 RPC 메서드: " + method}
	}
}

type RPCServer struct {
	conn     io.ReadWriteCloser
	backend  Backend
	writeMu  sync.Mutex
	nextID   atomic.Int64
	mu       sync.Mutex
	pending  map[int64]chan rpcMessage
	closed   bool
	closeErr error
	done     chan struct{}
}

func NewRPCServer(conn io.ReadWriteCloser, backend Backend) *RPCServer {
	return &RPCServer{
		conn:    conn,
		backend: backend,
		pending: map[int64]chan rpcMessage{},
		done:    make(chan struct{}),
	}
}

func (s *RPCServer) Call(ctx context.Context, method string, params any, out any) error {
	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		rawParams = b
	}
	id := -s.nextID.Add(1)
	ch := make(chan rpcMessage, 1)
	s.mu.Lock()
	if s.closed {
		err := s.closeErr
		s.mu.Unlock()
		if err == nil {
			err = io.EOF
		}
		return &Error{Code: CodeUnavailable, Message: "원격 기기 연결이 종료되었습니다: " + err.Error()}
	}
	s.pending[id] = ch
	s.mu.Unlock()

	if err := writeRPCMessage(&s.writeMu, s.conn, rpcMessage{ID: &id, Method: method, Params: rawParams}); err != nil {
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return &Error{Code: CodeUnavailable, Message: "원격 기기 요청 전송 실패: " + err.Error()}
	}

	select {
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return ctx.Err()
	case msg, ok := <-ch:
		if !ok {
			return &Error{Code: CodeUnavailable, Message: "원격 기기 연결이 끊겼습니다"}
		}
		if msg.Error != nil {
			return fromRPCError(msg.Error)
		}
		if out != nil && len(msg.Result) > 0 && string(msg.Result) != "null" {
			return json.Unmarshal(msg.Result, out)
		}
		return nil
	}
}

func (s *RPCServer) StartHeartbeat(ctx context.Context, interval, timeout time.Duration) {
	if interval <= 0 || timeout <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.done:
				return
			case <-ticker.C:
				pCtx, cancel := context.WithTimeout(ctx, timeout)
				err := s.Call(pCtx, "rpc.ping", nil, nil)
				cancel()
				if err != nil {
					_ = s.conn.Close()
					return
				}
			}
		}
	}()
}

func (s *RPCServer) Serve(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer s.conn.Close()

	reader := bufio.NewReaderSize(s.conn, 64*1024)
	var subOnce sync.Once
	var wg sync.WaitGroup

	startEvents := func() {
		subOnce.Do(func() {
			ch, err := s.backend.SubscribeRevision(ctx)
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					select {
					case <-ctx.Done():
						return
					case rev, ok := <-ch:
						if !ok {
							return
						}
						raw, err := json.Marshal(struct {
							Revision string `json:"revision"`
						}{Revision: rev})
						if err != nil {
							continue
						}
						_ = writeRPCMessage(&s.writeMu, s.conn, rpcMessage{
							Method: "revision_changed",
							Params: raw,
						})
					}
				}
			}()
		})
	}

	var loopErr error
	for {
		msg, err := readRPCMessage(reader)
		if err != nil {
			loopErr = err
			break
		}
		if msg.ID == nil {
			continue
		}
		if msg.Method == "" {
			s.mu.Lock()
			ch := s.pending[*msg.ID]
			delete(s.pending, *msg.ID)
			s.mu.Unlock()
			if ch != nil {
				ch <- msg
				close(ch)
			}
			continue
		}
		id := *msg.ID
		if msg.Method == "rpc.ping" {
			_ = writeRPCMessage(&s.writeMu, s.conn, rpcMessage{
				ID:     &id,
				Result: json.RawMessage(`{"ok":true}`),
			})
			continue
		}
		if msg.Method == "events.subscribe" {
			startEvents()
			_ = writeRPCMessage(&s.writeMu, s.conn, rpcMessage{
				ID:     &id,
				Result: json.RawMessage(`{"ok":true}`),
			})
			continue
		}
		wg.Add(1)
		go func(req rpcMessage, reqID int64) {
			defer wg.Done()
			res, err := dispatchRPC(ctx, s.backend, req.Method, req.Params)
			resp := rpcMessage{ID: &reqID}
			if err != nil {
				resp.Error = toRPCError(err)
			} else {
				raw, mErr := json.Marshal(res)
				if mErr != nil {
					resp.Error = toRPCError(mErr)
				} else {
					resp.Result = raw
				}
			}
			_ = writeRPCMessage(&s.writeMu, s.conn, resp)
		}(msg, id)
	}

	s.mu.Lock()
	s.closed = true
	if loopErr == nil {
		loopErr = io.EOF
	}
	s.closeErr = loopErr
	for id, ch := range s.pending {
		delete(s.pending, id)
		close(ch)
	}
	s.mu.Unlock()
	close(s.done)

	cancel()
	wg.Wait()
	if errors.Is(loopErr, io.EOF) {
		return nil
	}
	return loopErr
}

func ServeRPC(ctx context.Context, conn io.ReadWriteCloser, backend Backend) error {
	return NewRPCServer(conn, backend).Serve(ctx)
}

type RPCHandlerFunc func(ctx context.Context, params json.RawMessage) (any, error)

type RPCClient struct {
	conn      io.ReadWriteCloser
	writeMu   sync.Mutex
	nextID    atomic.Int64
	mu        sync.Mutex
	pending   map[int64]chan rpcMessage
	subs      map[chan string]struct{}
	handlers  map[string]RPCHandlerFunc
	subSent   bool
	closed    bool
	closeErr  error
	done      chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	handlerWg sync.WaitGroup
}

func NewRPCClient(conn io.ReadWriteCloser) *RPCClient {
	return NewRPCClientWithHandlers(conn, nil)
}

func NewRPCClientWithHandlers(conn io.ReadWriteCloser, build func(*RPCClient) map[string]RPCHandlerFunc) *RPCClient {
	ctx, cancel := context.WithCancel(context.Background())
	c := &RPCClient{
		conn:     conn,
		pending:  map[int64]chan rpcMessage{},
		subs:     map[chan string]struct{}{},
		handlers: map[string]RPCHandlerFunc{},
		done:     make(chan struct{}),
		ctx:      ctx,
		cancel:   cancel,
	}
	if build != nil {
		for k, v := range build(c) {
			if v != nil {
				c.handlers[k] = v
			}
		}
	}
	go c.readLoop()
	return c
}

func (c *RPCClient) SetHandler(method string, fn RPCHandlerFunc) {
	c.mu.Lock()
	if fn == nil {
		delete(c.handlers, method)
	} else {
		c.handlers[method] = fn
	}
	c.mu.Unlock()
}

func (c *RPCClient) Done() <-chan struct{} {
	return c.done
}

func (c *RPCClient) StartHeartbeat(interval, timeout time.Duration) {
	if interval <= 0 || timeout <= 0 {
		return
	}
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-c.ctx.Done():
				return
			case <-c.done:
				return
			case <-ticker.C:
				pCtx, cancel := context.WithTimeout(c.ctx, timeout)
				err := c.call(pCtx, "rpc.ping", nil, nil)
				cancel()
				if err != nil {
					_ = c.conn.Close()
					return
				}
			}
		}
	}()
}

func (c *RPCClient) readLoop() {
	reader := bufio.NewReaderSize(c.conn, 64*1024)
	var loopErr error
	for {
		msg, err := readRPCMessage(reader)
		if err != nil {
			loopErr = err
			break
		}
		if msg.ID == nil {
			if msg.Method == "revision_changed" {
				var p struct {
					Revision string `json:"revision"`
				}
				if json.Unmarshal(msg.Params, &p) == nil {
					c.broadcast(p.Revision)
				}
			}
			continue
		}
		if msg.Method != "" {
			reqID := *msg.ID
			if msg.Method == "rpc.ping" {
				_ = writeRPCMessage(&c.writeMu, c.conn, rpcMessage{
					ID:     &reqID,
					Result: json.RawMessage(`{"ok":true}`),
				})
				continue
			}
			c.mu.Lock()
			handler := c.handlers[msg.Method]
			c.mu.Unlock()
			c.handlerWg.Add(1)
			go func(req rpcMessage, id int64, fn RPCHandlerFunc) {
				defer c.handlerWg.Done()
				resp := rpcMessage{ID: &id}
				if fn == nil {
					resp.Error = toRPCError(&Error{Code: CodeNotFound, Message: "지원하지 않는 클라이언트 RPC 메서드: " + req.Method})
				} else {
					res, err := fn(c.ctx, req.Params)
					if err != nil {
						resp.Error = toRPCError(err)
					} else {
						raw, mErr := json.Marshal(res)
						if mErr != nil {
							resp.Error = toRPCError(mErr)
						} else {
							resp.Result = raw
						}
					}
				}
				_ = writeRPCMessage(&c.writeMu, c.conn, resp)
			}(msg, reqID, handler)
			continue
		}
		c.mu.Lock()
		ch := c.pending[*msg.ID]
		delete(c.pending, *msg.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg
			close(ch)
		}
	}
	c.cancel()
	c.mu.Lock()
	c.closed = true
	if loopErr == nil {
		loopErr = io.EOF
	}
	c.closeErr = loopErr
	for id, ch := range c.pending {
		delete(c.pending, id)
		close(ch)
	}
	for ch := range c.subs {
		delete(c.subs, ch)
		close(ch)
	}
	c.mu.Unlock()
	c.handlerWg.Wait()
	close(c.done)
}

func (c *RPCClient) broadcast(rev string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for ch := range c.subs {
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

func (c *RPCClient) call(ctx context.Context, method string, params any, out any) error {
	var rawParams json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		rawParams = b
	}
	id := c.nextID.Add(1)
	ch := make(chan rpcMessage, 1)
	c.mu.Lock()
	if c.closed {
		err := c.closeErr
		c.mu.Unlock()
		if err == nil {
			err = io.EOF
		}
		return &Error{Code: CodeFailed, Message: "원격 연결이 종료되었습니다: " + err.Error()}
	}
	c.pending[id] = ch
	c.mu.Unlock()

	if err := writeRPCMessage(&c.writeMu, c.conn, rpcMessage{ID: &id, Method: method, Params: rawParams}); err != nil {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return &Error{Code: CodeFailed, Message: "원격 요청 전송 실패: " + err.Error()}
	}

	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case msg, ok := <-ch:
		if !ok {
			return &Error{Code: CodeFailed, Message: "원격 연결이 끊겼습니다"}
		}
		if msg.Error != nil {
			return fromRPCError(msg.Error)
		}
		if out != nil && len(msg.Result) > 0 && string(msg.Result) != "null" {
			return json.Unmarshal(msg.Result, out)
		}
		return nil
	}
}

func (c *RPCClient) Close() error {
	err := c.conn.Close()
	<-c.done
	return err
}

func (c *RPCClient) SubscribeRevision(ctx context.Context) (<-chan string, error) {
	ch := make(chan string, 4)
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		close(ch)
		return ch, &Error{Code: CodeFailed, Message: "원격 연결이 종료되었습니다"}
	}
	c.subs[ch] = struct{}{}
	needSub := !c.subSent
	c.subSent = true
	c.mu.Unlock()

	if needSub {
		if err := c.call(ctx, "events.subscribe", nil, nil); err != nil {
			c.mu.Lock()
			delete(c.subs, ch)
			c.subSent = false
			c.mu.Unlock()
			close(ch)
			return nil, err
		}
	}
	go func() {
		<-ctx.Done()
		c.mu.Lock()
		if _, ok := c.subs[ch]; ok {
			delete(c.subs, ch)
			close(ch)
		}
		c.mu.Unlock()
	}()
	return ch, nil
}
