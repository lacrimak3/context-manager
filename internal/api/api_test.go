package api_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
	"ctm/internal/plugins/spec"
	"ctm/internal/plugins/task"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	h := core.Home{Dir: filepath.Join(t.TempDir(), "home")}.WithPlugins(core.NewRegistry(spec.New(), task.New()))
	if err := h.Open(); err != nil {
		t.Fatal(err)
	}
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func doJSON(t *testing.T, hc *http.Client, method, target, body string, headers map[string]string) (int, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, target, r)
	check(t, err)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := hc.Do(req)
	check(t, err)
	defer res.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func TestAuthPairingSessionCSRFAndRevocation(t *testing.T) {
	ctx := context.Background()
	h := testHome(t)
	srv := api.NewServer(api.ServerOptions{
		Home:             h,
		AllowLocalUnauth: false,
		HostToken:        "host-secret-token",
	})
	defer srv.Close()

	ts := httptest.NewServer(srv)
	defer ts.Close()
	hc := ts.Client()

	st, sess := doJSON(t, hc, http.MethodGet, ts.URL+"/api/auth/session", "", nil)
	equal(t, st, http.StatusOK)
	equal(t, sess["authenticated"].(bool), false)
	equal(t, sess["require_auth"].(bool), true)

	unauth := api.NewRemoteClient(ts.URL, "")
	if _, err := unauth.Info(ctx); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}

	st, _ = doJSON(t, hc, http.MethodPost, ts.URL+"/api/auth/login", `{"token":"host-secret-token"}`, nil)
	equal(t, st, http.StatusForbidden)

	st, _ = doJSON(t, hc, http.MethodPost, ts.URL+"/api/sync-indexes", `{}`, map[string]string{"Authorization": "Bearer host-secret-token"})
	equal(t, st, http.StatusOK)

	expTicket, err := srv.Peers().IssueTicket(1 * time.Millisecond)
	check(t, err)
	time.Sleep(5 * time.Millisecond)
	if _, err := unauth.ExchangePairingTicket(ctx, expTicket.Code, "Expired"); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected expired ticket to fail with ErrUnauthorized, got %v", err)
	}

	hostClient := api.NewRemoteClient(ts.URL, "host-secret-token")
	ticket, err := hostClient.IssuePairingTicket(ctx, 5*time.Minute)
	check(t, err)
	if !strings.HasPrefix(ticket.Code, "ctmp_") || len(ticket.Code) != len("ctmp_")+32 {
		t.Fatalf("unexpected pairing code format: %q", ticket.Code)
	}
	ticketsInfo, err := os.Stat(filepath.Join(h.Dir, ".ctm", "pairing-tickets.json"))
	check(t, err)
	equal(t, ticketsInfo.Mode().Perm(), os.FileMode(0600))

	exchanged, err := unauth.ExchangePairingTicket(ctx, ticket.Code, "MacBook")
	check(t, err)
	if !strings.HasPrefix(exchanged.DeviceID, "dev-") || !strings.HasPrefix(exchanged.Token, "ctmt_") {
		t.Fatalf("unexpected exchange result: %+v", exchanged)
	}
	peersInfo, err := os.Stat(filepath.Join(h.Dir, ".ctm", "peers.json"))
	check(t, err)
	equal(t, peersInfo.Mode().Perm(), os.FileMode(0600))

	if _, err := unauth.ExchangePairingTicket(ctx, ticket.Code, "Replay"); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected ticket replay to fail with ErrUnauthorized, got %v", err)
	}

	peerBearer := api.NewRemoteClient(ts.URL, exchanged.Token)
	if _, err := peerBearer.Info(ctx); err != nil {
		t.Fatalf("peer bearer auth failed: %v", err)
	}

	jar, err := cookiejar.New(nil)
	check(t, err)
	cookieHC := &http.Client{Jar: jar}
	st, loginRes := doJSON(t, cookieHC, http.MethodPost, ts.URL+"/api/auth/login", `{"token":"`+exchanged.Token+`"}`, map[string]string{"X-CTM": "1"})
	equal(t, st, http.StatusOK)
	equal(t, loginRes["authenticated"].(bool), true)
	equal(t, loginRes["device_id"].(string), exchanged.DeviceID)

	st, _ = doJSON(t, cookieHC, http.MethodGet, ts.URL+"/api/info", "", nil)
	equal(t, st, http.StatusOK)

	st, _ = doJSON(t, cookieHC, http.MethodPost, ts.URL+"/api/sync-indexes", `{}`, nil)
	equal(t, st, http.StatusForbidden)

	peers, err := hostClient.ListPeers(ctx)
	check(t, err)
	equal(t, len(peers), 1)
	equal(t, peers[0].ID, exchanged.DeviceID)

	check(t, hostClient.RevokePeer(ctx, exchanged.DeviceID))

	if _, err := peerBearer.Info(ctx); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected revoked bearer token to fail, got %v", err)
	}
	st, _ = doJSON(t, cookieHC, http.MethodGet, ts.URL+"/api/info", "", nil)
	equal(t, st, http.StatusUnauthorized)

	hostJar, err := cookiejar.New(nil)
	check(t, err)
	hostCookieHC := &http.Client{Jar: hostJar}
	st, _ = doJSON(t, hostCookieHC, http.MethodPost, ts.URL+"/api/auth/login", `{"token":"host-secret-token"}`, map[string]string{"X-CTM": "1"})
	equal(t, st, http.StatusOK)
	st, afterLogout := doJSON(t, hostCookieHC, http.MethodPost, ts.URL+"/api/auth/logout", `{}`, map[string]string{"X-CTM": "1"})
	equal(t, st, http.StatusOK)
	equal(t, afterLogout["authenticated"].(bool), false)
	st, _ = doJSON(t, hostCookieHC, http.MethodGet, ts.URL+"/api/info", "", nil)
	equal(t, st, http.StatusUnauthorized)
}

func TestTypedErrorRoundTripLocalAndRemote(t *testing.T) {
	run := func(t *testing.T, makeClient func(core.Home) (*api.Client, func())) {
		ctx := context.Background()
		h := testHome(t)
		c, cleanup := makeClient(h)
		defer cleanup()

		if _, err := c.ReadDoc(ctx, "missing.md", "demo", ""); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("expected core.ErrNotFound, got %v", err)
		}

		_, err := c.WriteDoc(ctx, "demo", "specs/s1/spec.md", core.DocInput{
			Type:   core.Some("spec"),
			Title:  core.Some("S1"),
			Status: core.Some("active"),
			Meta:   map[string]any{"x-id": "s1"},
			Body:   core.Some("# S1\n\n## 요구사항\n- **R1**: req\n"),
			By:     "agent:test",
		})
		check(t, err)

		_, err = c.WriteDoc(ctx, "demo", "tasks/t1.md", core.DocInput{
			Type:   core.Some("task"),
			Title:  core.Some("T1"),
			Status: core.Some("todo"),
			Meta:   map[string]any{"x-id": "t1", "x-spec": "s1", "x-covers": []string{"R1"}},
			Body:   core.Some("# T1\n\n## 완료 조건\n- [ ] unchecked\n"),
			By:     "agent:test",
		})
		check(t, err)
		_, err = c.WriteDoc(ctx, "demo", "tasks/t1.md", core.DocInput{Status: core.Some("done"), By: "agent:test"})
		var wb *core.WriteBlockedError
		if !errors.Is(err, core.ErrWriteBlocked) || !errors.As(err, &wb) || len(wb.Issues) == 0 {
			t.Fatalf("expected WriteBlockedError with Issues, got %v", err)
		}

		note, err := c.WriteDoc(ctx, "demo", "notes/n1.md", core.DocInput{
			Title:       core.Some("N1"),
			Description: core.Some("v1"),
			Body:        core.Some("body"),
			By:          "agent:a",
		})
		check(t, err)
		_, err = c.WriteDoc(ctx, "demo", "notes/n1.md", core.DocInput{Description: core.Some("v2"), Base: note.Base, By: "agent:a"})
		check(t, err)
		_, err = c.WriteDoc(ctx, "demo", "notes/n1.md", core.DocInput{Description: core.Some("v3"), Base: note.Base, By: "agent:b"})
		var ce *core.ConflictError
		if !errors.Is(err, core.ErrConflict) || !errors.As(err, &ce) || len(ce.Conflicts) == 0 {
			t.Fatalf("expected ConflictError with Conflicts, got %v", err)
		}
	}

	t.Run("LocalInMemory", func(t *testing.T) {
		run(t, func(h core.Home) (*api.Client, func()) {
			srv := api.NewServer(api.ServerOptions{Home: h, AllowLocalUnauth: true})
			return api.NewLocalClient(srv), func() { _ = srv.Close() }
		})
	})

	t.Run("RemoteHTTP", func(t *testing.T) {
		run(t, func(h core.Home) (*api.Client, func()) {
			srv := api.NewServer(api.ServerOptions{Home: h, AllowLocalUnauth: false, HostToken: "tok"})
			ts := httptest.NewServer(srv)
			return api.NewRemoteClient(ts.URL, "tok"), func() { ts.Close(); _ = srv.Close() }
		})
	})
}

func TestEventsSSERevisionBroadcast(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	h := testHome(t)
	srv := api.NewServer(api.ServerOptions{Home: h, AllowLocalUnauth: true})
	defer srv.Close()
	ts := httptest.NewServer(srv)
	defer ts.Close()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	check(t, err)
	resp, err := ts.Client().Do(req)
	check(t, err)
	defer resp.Body.Close()
	equal(t, resp.StatusCode, http.StatusOK)

	revs := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(resp.Body)
		for scanner.Scan() {
			if data, ok := strings.CutPrefix(scanner.Text(), "data:"); ok {
				revs <- strings.TrimSpace(data)
			}
		}
	}()

	var initial string
	select {
	case initial = <-revs:
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial SSE revision")
	}

	c := api.NewRemoteClient(ts.URL, "")
	_, err = c.WriteDoc(ctx, "demo", "sse.md", core.DocInput{Title: core.Some("SSE"), Body: core.Some("hello"), By: "agent:test"})
	check(t, err)

	select {
	case next := <-revs:
		if next == "" || next == initial {
			t.Fatalf("expected updated revision different from %q, got %q", initial, next)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for SSE revision update")
	}
}
