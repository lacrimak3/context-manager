package ctm

import (
	"bytes"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

type AppRequest struct {
	Kind      string
	Workspace string
	Title     string
	Query     Query
	Scope     Scope
	History   HistoryRequest
	Target    string
	Data      json.RawMessage
}
type Endpoint struct {
	URL      string `json:"url"`
	Instance string `json:"instance"`
	PID      int    `json:"pid"`
}

func queryWire(q Query) any {
	switch q.Kind {
	case "Read", "Resolve", "Links", "Backlinks", "TaskShow":
		return Object{q.Kind: Object{"target": q.Target, "from": q.From}}
	case "Search":
		return Object{q.Kind: Object{"query": q.Text, "path_prefix": optional(q.PathPrefix), "content": q.Content, "limit": q.Limit, "all_terms": q.AllTerms, "filter": q.Filter}}
	case "Tokens":
		return Object{q.Kind: Object{"text": q.Text}}
	}
	return q.Kind
}
func requestWire(r AppRequest) any {
	if r.Kind == "TaskCreate" {
		body := Object{"workspace": r.Workspace, "title": r.Title}
		if len(r.Data) > 0 {
			body["data"] = r.Data
		}
		return Object{"TaskCreate": body}
	}
	if r.Kind == "TaskUpdate" {
		return Object{"TaskUpdate": Object{"workspace": r.Workspace, "target": r.Target, "data": r.Data}}
	}
	if r.Kind == "Create" {
		return Object{"Create": Object{"workspace": r.Workspace}}
	}
	if r.Kind == "History" {
		return Object{"History": r.History}
	}
	if r.Kind == "Query" {
		return Object{"Query": Object{"query": queryWire(r.Query), "scope": r.Scope}}
	}
	return r.Kind
}
func decodeRequest(raw json.RawMessage) (AppRequest, error) {
	var kind string
	if json.Unmarshal(raw, &kind) == nil {
		return AppRequest{Kind: kind}, nil
	}
	var object map[string]json.RawMessage
	if e := json.Unmarshal(raw, &object); e != nil {
		return AppRequest{}, e
	}
	if data, ok := object["TaskCreate"]; ok && len(object) == 1 {
		var r struct {
			Workspace string          `json:"workspace"`
			Title     string          `json:"title"`
			Data      json.RawMessage `json:"data"`
		}
		if e := json.Unmarshal(data, &r); e != nil {
			return AppRequest{}, e
		}
		return AppRequest{Kind: "TaskCreate", Workspace: r.Workspace, Title: r.Title, Data: r.Data}, nil
	}
	if data, ok := object["TaskUpdate"]; ok && len(object) == 1 {
		var r struct {
			Workspace string          `json:"workspace"`
			Target    string          `json:"target"`
			Data      json.RawMessage `json:"data"`
		}
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&r); err != nil {
			return AppRequest{}, err
		}
		return AppRequest{Kind: "TaskUpdate", Workspace: r.Workspace, Target: r.Target, Data: r.Data}, nil
	}
	if data, ok := object["Create"]; ok && len(object) == 1 {
		var r struct {
			Workspace string `json:"workspace"`
		}
		if e := json.Unmarshal(data, &r); e != nil {
			return AppRequest{}, e
		}
		return AppRequest{Kind: "Create", Workspace: r.Workspace}, nil
	}
	if data, ok := object["History"]; ok && len(object) == 1 {
		var r HistoryRequest
		if e := json.Unmarshal(data, &r); e != nil {
			return AppRequest{}, e
		}
		return AppRequest{Kind: "History", History: r}, nil
	}
	var body struct {
		Query json.RawMessage `json:"query"`
		Scope Scope           `json:"scope"`
	}
	data, ok := object["Query"]
	if !ok || len(object) != 1 {
		return AppRequest{}, errf("요청 오류")
	}
	if e := json.Unmarshal(data, &body); e != nil {
		return AppRequest{}, e
	}
	r := AppRequest{Kind: "Query", Scope: body.Scope}
	if json.Unmarshal(body.Query, &kind) == nil {
		r.Query.Kind = kind
		return r, nil
	}
	var queries map[string]json.RawMessage
	if e := json.Unmarshal(body.Query, &queries); e != nil {
		return r, e
	}
	if len(queries) != 1 {
		return r, errf("요청 오류")
	}
	for k, v := range queries {
		var q struct {
			Target     string  `json:"target"`
			From       *string `json:"from"`
			Query      string  `json:"query"`
			Text       string  `json:"text"`
			PathPrefix *string `json:"path_prefix"`
			Content    bool    `json:"content"`
			Limit      int     `json:"limit"`
			AllTerms   bool    `json:"all_terms"`
			Filter     string  `json:"filter"`
		}
		if e := json.Unmarshal(v, &q); e != nil {
			return r, e
		}
		r.Query = Query{Kind: k, Target: q.Target, From: q.From, Text: q.Query, Content: q.Content, Limit: q.Limit, AllTerms: q.AllTerms, Filter: q.Filter}
		if k == "Tokens" {
			r.Query.Text = q.Text
		}
		if q.PathPrefix != nil {
			r.Query.PathPrefix = *q.PathPrefix
		}
	}
	return r, nil
}
func endpointPath() (string, error) {
	h, e := AppHome()
	return filepath.Join(h, "system", "connection.json"), e
}
func Request(r AppRequest) (any, error) {
	const message = "프로그램에 연결할 수 없습니다. ctm web을 먼저 실행하세요"
	p, e := endpointPath()
	if e != nil {
		return nil, e
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, errf("%s", message)
	}
	var ep Endpoint
	if json.Unmarshal(b, &ep) != nil {
		return nil, errf("%s", message)
	}
	body, e := json.Marshal(Object{"instance": ep.Instance, "request": requestWire(r)})
	if e != nil {
		return nil, e
	}
	client := http.Client{Timeout: 5 * time.Minute, Transport: &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second}).DialContext}}
	resp, e := client.Post(ep.URL+"/api/command", "application/json", bytes.NewReader(body))
	if e != nil {
		return nil, errf("%s", message)
	}
	defer resp.Body.Close()
	b, e = io.ReadAll(resp.Body)
	if e != nil {
		return nil, e
	}
	var out map[string]json.RawMessage
	if e = json.Unmarshal(b, &out); e != nil {
		return nil, e
	}
	if raw, ok := out["error"]; ok {
		var s string
		_ = json.Unmarshal(raw, &s)
		return nil, errf("%s", s)
	}
	var v any
	if e = decodeJSON(out["result"], &v); e != nil {
		return nil, e
	}
	return v, nil
}

type Registration struct {
	lock     *flock.Flock
	path     string
	Instance string
}

func AcquireRegistration() (*Registration, error) {
	p, e := endpointPath()
	if e != nil {
		return nil, e
	}
	if e = os.MkdirAll(filepath.Dir(p), 0755); e != nil {
		return nil, e
	}
	lock := flock.New(filepath.Join(filepath.Dir(p), "connection.lock"))
	ok, e := lock.TryLock()
	if e != nil {
		return nil, e
	}
	if !ok {
		return nil, errf("이미 실행 중입니다")
	}
	return &Registration{lock: lock, path: p, Instance: fmtInt(os.Getpid()) + "-" + fmtInt64(time.Now().UnixNano())}, nil
}
func (r *Registration) Publish(address net.Addr) error {
	host, port, e := net.SplitHostPort(address.String())
	if e != nil {
		return e
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsUnspecified() {
		if ip.To4() != nil {
			host = "127.0.0.1"
		} else {
			host = "::1"
		}
	}
	b, e := json.Marshal(Endpoint{"http://" + net.JoinHostPort(host, port), r.Instance, os.Getpid()})
	if e != nil {
		return e
	}
	temp := r.path + ".pending"
	if e = os.WriteFile(temp, b, 0600); e != nil {
		return e
	}
	return os.Rename(temp, r.path)
}
func (r *Registration) Close() { _ = os.Remove(r.path); _ = r.lock.Close() }
