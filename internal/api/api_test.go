package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ctm/internal/api"
	"ctm/internal/core"
	"ctm/internal/plugins/spec"
	"ctm/internal/plugins/task"
	git "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

func testHome(t *testing.T) core.Home {
	t.Helper()
	reg := core.NewRegistry(spec.New(), task.New())
	h := core.Home{Dir: filepath.Join(t.TempDir(), "home")}.WithPlugins(reg)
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

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "origin")
	for rel, content := range files {
		full := filepath.Join(dir, filepath.FromSlash(rel))
		check(t, os.MkdirAll(filepath.Dir(full), 0755))
		check(t, os.WriteFile(full, []byte(content), 0644))
	}
	repo, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	check(t, err)
	wt, err := repo.Worktree()
	check(t, err)
	_, err = wt.Add(".")
	check(t, err)
	_, err = wt.Commit("init", &git.CommitOptions{
		Author: &object.Signature{Name: "t", Email: "t@t", When: time.Now()},
	})
	check(t, err)
	return dir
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

	unauth := api.NewRemoteClient(ts.URL, "")
	sess, err := unauth.Session(ctx)
	check(t, err)
	equal(t, sess.Authenticated, false)
	equal(t, sess.RequireAuth, true)

	_, err = unauth.Overview(ctx)
	if !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized for unauthenticated overview, got %v", err)
	}

	rawPostNoCSRF, err := http.NewRequest(http.MethodPost, ts.URL+"/api/auth/login", strings.NewReader(`{"token":"host-secret-token"}`))
	check(t, err)
	respNoCSRF, err := ts.Client().Do(rawPostNoCSRF)
	check(t, err)
	respNoCSRF.Body.Close()
	equal(t, respNoCSRF.StatusCode, http.StatusForbidden)

	rawPostBearerNoXCTM, err := http.NewRequest(http.MethodPost, ts.URL+"/api/sync-indexes", strings.NewReader(`{}`))
	check(t, err)
	rawPostBearerNoXCTM.Header.Set("Authorization", "Bearer host-secret-token")
	respBearer, err := ts.Client().Do(rawPostBearerNoXCTM)
	check(t, err)
	respBearer.Body.Close()
	equal(t, respBearer.StatusCode, http.StatusOK)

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
	equal(t, exchanged.Name, "MacBook")

	peersInfo, err := os.Stat(filepath.Join(h.Dir, ".ctm", "peers.json"))
	check(t, err)
	equal(t, peersInfo.Mode().Perm(), os.FileMode(0600))

	_, err = unauth.ExchangePairingTicket(ctx, ticket.Code, "Replay")
	if !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected one-time ticket replay to fail with ErrUnauthorized, got %v", err)
	}

	peerBearer := api.NewRemoteClient(ts.URL, exchanged.Token)
	peerSess, err := peerBearer.Session(ctx)
	check(t, err)
	equal(t, peerSess.Authenticated, true)
	equal(t, peerSess.DeviceID, exchanged.DeviceID)
	equal(t, peerSess.DeviceName, "MacBook")

	devs, err := peerBearer.Devices(ctx)
	check(t, err)
	equal(t, devs.CallerDeviceID, exchanged.DeviceID)
	equal(t, len(devs.Devices), 2)

	jar, err := cookiejar.New(nil)
	check(t, err)
	cookieClient := api.NewRemoteClientWithHTTP(ts.URL, "", &http.Client{Jar: jar})
	loggedIn, err := cookieClient.Login(ctx, exchanged.Token)
	check(t, err)
	equal(t, loggedIn.Authenticated, true)
	equal(t, loggedIn.DeviceID, exchanged.DeviceID)

	if _, err := cookieClient.Overview(ctx); err != nil {
		t.Fatalf("cookie session should allow Overview, got %v", err)
	}

	peers, err := hostClient.ListPeers(ctx)
	check(t, err)
	equal(t, len(peers), 1)
	equal(t, peers[0].ID, exchanged.DeviceID)

	check(t, hostClient.RevokePeer(ctx, exchanged.DeviceID))

	if _, err := peerBearer.Overview(ctx); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected revoked bearer token to fail with ErrUnauthorized, got %v", err)
	}
	if _, err := cookieClient.Overview(ctx); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected revoked cookie session to fail with ErrUnauthorized, got %v", err)
	}

	hostCookieJar, err := cookiejar.New(nil)
	check(t, err)
	hostCookieClient := api.NewRemoteClientWithHTTP(ts.URL, "", &http.Client{Jar: hostCookieJar})
	_, err = hostCookieClient.Login(ctx, "host-secret-token")
	check(t, err)
	afterLogout, err := hostCookieClient.Logout(ctx)
	check(t, err)
	equal(t, afterLogout.Authenticated, false)
	if _, err := hostCookieClient.Overview(ctx); !errors.Is(err, api.ErrUnauthorized) {
		t.Fatalf("expected logged-out cookie client to fail with 401, got %v", err)
	}
}

func TestDocsPluginsSearchHistoryAcrossLocalAndRemote(t *testing.T) {
	runSuite := func(t *testing.T, makeClient func(h core.Home) (*api.Client, func())) {
		ctx := context.Background()
		h := testHome(t)
		c, cleanup := makeClient(h)
		defer cleanup()

		info, err := c.Info(ctx)
		check(t, err)
		equal(t, info["home"].(string), h.Dir)

		bg, err := c.BuiltinGuides(ctx, "demo")
		check(t, err)
		if !strings.Contains(bg.DistillGuide, "demo") || bg.StartGuide == "" || bg.Setup == "" {
			t.Fatalf("unexpected builtin guides: %+v", bg)
		}

		helpRes, err := c.Help(ctx)
		check(t, err)
		equal(t, len(helpRes.Pages), 1)
		equal(t, len(helpRes.Plugins), 2)

		guides, err := c.Guides(ctx)
		check(t, err)
		equal(t, len(guides), 2)
		specGuide, err := c.Guide(ctx, "spec")
		check(t, err)
		if specGuide.Content == "" {
			t.Fatal("expected spec guide content")
		}
		if _, err := c.Guide(ctx, "nonexistent"); !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("expected ErrNotFound for unknown guide, got %v", err)
		}

		_, err = c.WriteDoc(ctx, "demo", "start.md", core.DocInput{
			Type:  core.Some("concept"),
			Title: core.Some("Demo Entry"),
			Body:  core.Some("시작 안내 본문"),
			By:    "agent:test",
		})
		check(t, err)

		startRes, err := c.Start(ctx, "demo")
		check(t, err)
		if !strings.Contains(startRes.Content, "워크스페이스: demo") || !strings.Contains(startRes.Content, "시작 안내 본문") {
			t.Fatalf("unexpected start content:\n%s", startRes.Content)
		}

		workspaces, err := c.Workspaces(ctx)
		check(t, err)
		equal(t, len(workspaces), 1)
		equal(t, workspaces[0], "demo")

		specDoc, err := c.CreateDoc(ctx, api.CreateDocRequest{
			Space:  "demo",
			Path:   "specs/auth/spec.md",
			Type:   "spec",
			Title:  "Auth Spec",
			Status: "active",
			Meta:   map[string]any{"x-id": "auth"},
			Body:   "# Auth Spec\n\n## 요구사항\n- **R1**: Login\n\n## 미정 사항\n- [ ] **Q1**: Session TTL?\n",
			By:     "agent:test",
		})
		check(t, err)

		taskDoc, err := c.WriteDoc(ctx, "demo", "tasks/t1.md", core.DocInput{
			Type:   core.Some("task"),
			Title:  core.Some("Implement Login"),
			Status: core.Some("todo"),
			Tags:   core.Some([]string{"auth", "backend"}),
			Meta:   map[string]any{"x-id": "t1", "x-spec": "auth", "x-covers": []string{"R1"}, "x-priority": "high"},
			Body:   core.Some("# Implement Login\n\n## 목표\n로그인 구현\n\n## 완료 조건\n- [ ] 테스트 통과\n"),
			By:     "agent:test",
		})
		check(t, err)

		secDoc, err := c.ReadDoc(ctx, taskDoc.Path, "", "목표")
		check(t, err)
		if !strings.Contains(secDoc.Body, "로그인 구현") || strings.Contains(secDoc.Body, "테스트 통과") {
			t.Fatalf("unexpected extracted section:\n%s", secDoc.Body)
		}

		det, err := c.ReadDetail(ctx, specDoc.Path, "")
		check(t, err)
		equal(t, det.Space, "demo")
		if len(det.Inspect) != 1 || det.Doc.Source == "" || det.Doc.Body == "" {
			t.Fatalf("expected full DocDetail with Source, Body, Inspect; got %+v", det)
		}

		_, err = c.UpdateDoc(ctx, taskDoc.Path, core.DocInput{
			Status: core.Some("done"),
			By:     "agent:test",
		})
		if !errors.Is(err, core.ErrWriteBlocked) || !errors.Is(err, api.ErrWriteBlocked) {
			t.Fatalf("expected ErrWriteBlocked when completing task with unchecked item, got %v", err)
		}
		var wb *core.WriteBlockedError
		if !errors.As(err, &wb) || len(wb.Issues) == 0 || wb.Issues[0].Code != "task_unchecked_item" {
			t.Fatalf("expected WriteBlockedError issues preserved over HTTP, got wb=%+v err=%v", wb, err)
		}

		nextRaw, err := c.PluginCall(ctx, "task", http.MethodGet, "next", url.Values{"space": {"demo"}}, nil)
		check(t, err)
		var nextResp struct {
			Choice struct {
				Task *struct {
					ID string `json:"id"`
				} `json:"task"`
			} `json:"choice"`
		}
		check(t, json.Unmarshal(nextRaw, &nextResp))
		if nextResp.Choice.Task == nil || nextResp.Choice.Task.ID != "t1" {
			t.Fatalf("expected frontier task t1, got %s", string(nextRaw))
		}

		_, err = c.PluginCall(ctx, "task", http.MethodPost, "check", nil, map[string]any{
			"path":    taskDoc.Path,
			"items":   []map[string]any{{"index": 1}},
			"checked": true,
			"by":      "agent:test",
		})
		check(t, err)

		_, err = c.UpdateDoc(ctx, taskDoc.Path, core.DocInput{
			Status: core.Some("done"),
			By:     "agent:test",
		})
		check(t, err)

		_, err = c.PluginCall(ctx, "spec", http.MethodPost, "resolve", nil, map[string]any{
			"path":   specDoc.Path,
			"qid":    "Q1",
			"answer": "24h",
			"by":     "human",
		})
		check(t, err)

		boardRaw, err := c.PluginCall(ctx, "spec", http.MethodGet, "board", url.Values{"space": {"demo"}}, nil)
		check(t, err)
		if !bytes.Contains(boardRaw, []byte(`"auth"`)) {
			t.Fatalf("unexpected spec board response: %s", string(boardRaw))
		}

		baseDoc, err := c.WriteDoc(ctx, "demo", "notes/merge.md", core.DocInput{
			Title:       core.Some("Merge Base"),
			Description: core.Some("초기 설명"),
			Body:        core.Some("초기 본문"),
			By:          "agent:a",
		})
		check(t, err)
		initialBase := baseDoc.Base

		_, err = c.UpdateDoc(ctx, baseDoc.Path, core.DocInput{
			Description: core.Some("A가 바꾼 설명"),
			Base:        initialBase,
			By:          "agent:a",
		})
		check(t, err)

		mergedDoc, err := c.UpdateDoc(ctx, baseDoc.Path, core.DocInput{
			Tags: core.Some([]string{"merged"}),
			Base: initialBase,
			By:   "agent:b",
		})
		check(t, err)
		equal(t, mergedDoc.Description, "A가 바꾼 설명")
		equal(t, len(mergedDoc.Tags), 1)

		_, err = c.UpdateDoc(ctx, baseDoc.Path, core.DocInput{
			Description: core.Some("B의 충돌 설명"),
			Base:        initialBase,
			By:          "agent:b",
		})
		if !errors.Is(err, core.ErrConflict) {
			t.Fatalf("expected ErrConflict on conflicting 3-way merge, got %v", err)
		}
		var ce *core.ConflictError
		if !errors.As(err, &ce) || len(ce.Conflicts) == 0 {
			t.Fatalf("expected ConflictError with Conflicts slice over HTTP, got ce=%+v err=%v", ce, err)
		}

		searchRes, err := c.Search(ctx, core.SearchOptions{
			Scope:       core.Scope{Spaces: []string{"demo"}},
			Types:       []string{"task"},
			Meta:        map[string][]string{"x-spec": {"auth"}, "x-priority": {"high"}},
			MetaExists:  []string{"x-covers"},
			IncludeDone: true,
		})
		check(t, err)
		equal(t, searchRes.Total, 1)
		equal(t, searchRes.Items[0].Path, taskDoc.Path)

		qSearch, err := c.SearchQuery(ctx, url.Values{
			"q":     {"[x-spec:auth] include:done"},
			"scope": {"demo"},
		})
		check(t, err)
		equal(t, qSearch.Total, 1)

		sug, err := c.Suggest(ctx, core.SuggestOptions{
			Scope: core.Scope{Spaces: []string{"demo"}},
			Field: "tag",
		})
		check(t, err)
		if len(sug) < 2 {
			t.Fatalf("expected tag suggestions, got %+v", sug)
		}

		verified, err := c.VerifyDoc(ctx, api.VerifyDocRequest{
			Path:   baseDoc.Path,
			By:     "human",
			Reason: "검토 완료",
		})
		check(t, err)
		equal(t, verified.Trust, core.TrustHumanReviewed)

		unverified, err := c.UnverifyDoc(ctx, api.TargetReasonRequest{Path: baseDoc.Path, Reason: "재검토"})
		check(t, err)
		equal(t, unverified.Trust, core.TrustUnverified)

		deprecated, err := c.DeprecateDoc(ctx, api.TargetReasonRequest{
			Path:         baseDoc.Path,
			SupersededBy: specDoc.Path,
			Reason:       "대체됨",
		})
		check(t, err)
		equal(t, deprecated.Status, "deprecated")

		nb, err := c.Neighbors(ctx, specDoc.Path, "", 1)
		check(t, err)
		equal(t, nb.Path, specDoc.Path)

		restored, err := c.RestoreDoc(ctx, api.TargetReasonRequest{Path: baseDoc.Path, Reason: "복구"})
		check(t, err)
		if strings.EqualFold(restored.Status, "deprecated") {
			t.Fatalf("expected restored doc not to be deprecated: %+v", restored)
		}

		rawSaved, err := c.SaveRawDoc(ctx, api.SaveRawDocRequest{
			Space:   "demo",
			Path:    "notes/raw.md",
			Content: "---\ntype: concept\ntitle: Raw Note\ncustom_key: keep\n---\n\nUse legacy-host.internal here.\n",
			By:      "agent:test",
		})
		check(t, err)

		dupDoc, err := c.WriteDoc(ctx, "demo", "notes/raw-copy.md", core.DocInput{
			Type:  core.Some("concept"),
			Title: core.Some("Raw Note"),
			Body:  core.Some("Extra paragraph with legacy-host.internal."),
			By:    "agent:test",
			Force: true,
		})
		check(t, err)

		corrPlan, err := c.Correct(ctx, core.CorrectRequest{
			Stale:       "legacy-host.internal",
			Replacement: "modern-host.internal",
			Target:      rawSaved.Path,
			Scope:       core.Scope{Spaces: []string{"demo"}},
			Apply:       true,
			By:          "agent:test",
		})
		check(t, err)
		if !corrPlan.Applied || len(corrPlan.Authoritative) != 1 || len(corrPlan.Restatements) != 1 {
			t.Fatalf("unexpected correct plan: %+v", corrPlan)
		}

		dedupPlan, err := c.Dedup(ctx, api.DedupRequest{
			Keep:   rawSaved.Path,
			Remove: dupDoc.Path,
			Apply:  true,
			By:     "agent:test",
		})
		check(t, err)
		equal(t, dedupPlan.Applied, true)

		attCnt, err := c.AttentionCount(ctx, core.Scope{All: true})
		check(t, err)
		if attCnt < 1 {
			t.Fatalf("expected attention count >= 1, got %d", attCnt)
		}
		att, err := c.Attention(ctx, core.Scope{All: true}, true)
		check(t, err)
		if len(att.Items) == 0 || len(att.History) == 0 {
			t.Fatalf("expected attention items and history, got %+v", att)
		}

		issues, err := c.Validate(ctx, core.Scope{All: true}, true, false)
		check(t, err)
		for _, iss := range issues {
			if iss.Severity == "error" {
				t.Fatalf("unexpected validation error: %+v", iss)
			}
		}

		_, err = c.SyncIndexes(ctx)
		check(t, err)

		hist, err := c.History(ctx, "", baseDoc.Path, 10)
		check(t, err)
		if len(hist) < 3 {
			t.Fatalf("expected >= 3 commits for baseDoc, got %d", len(hist))
		}
		cdiff, err := c.CommitDiff(ctx, hist[0].ID)
		check(t, err)
		if cdiff.Entry == nil {
			t.Fatal("expected CommitDiff entry")
		}
		ddiff, err := c.DocCommitDiff(ctx, baseDoc.Path, hist[0].ID)
		check(t, err)
		if ddiff.Entry == nil {
			t.Fatal("expected DocCommitDiff entry")
		}
		rdiff, err := c.DocRangeDiff(ctx, baseDoc.Path, hist[len(hist)-1].ID, hist[0].ID)
		check(t, err)
		if rdiff.From == nil || rdiff.To == nil {
			t.Fatal("expected DocRangeDiff from/to")
		}

		folderRel, err := c.CreateFolder(ctx, "demo", "scratch")
		check(t, err)
		equal(t, folderRel, "knowledge/workspaces/demo/scratch")
		tree, err := c.WorkspaceTree(ctx, "demo")
		check(t, err)
		if len(tree.Nodes) == 0 {
			t.Fatal("expected non-empty workspace tree")
		}
		listRes, err := c.ListDocs(ctx, core.ListOptions{
			Scope:     core.Scope{Spaces: []string{"demo"}},
			Recursive: true,
		}, "")
		check(t, err)
		if len(listRes.Docs) == 0 || listRes.Docs[0].Source != "" {
			t.Fatalf("expected lean list docs without inline Source, got %+v", listRes.Docs)
		}
		_, err = c.DeleteFolder(ctx, "demo", "scratch")
		check(t, err)
		_, err = c.DeleteDoc(ctx, "", baseDoc.Path)
		check(t, err)

		delHist, err := c.History(ctx, "", baseDoc.Path, 5)
		check(t, err)
		_, err = c.RevertCommit(ctx, delHist[0].ID, false)
		check(t, err)
		if _, err := c.ReadDoc(ctx, baseDoc.Path, "", ""); err != nil {
			t.Fatalf("expected baseDoc restored after RevertCommit, got %v", err)
		}
	}

	helpPages := []core.HelpPage{
		{Command: "ctm start", Group: "탐색 · 조회", Content: "start help"},
		{Command: "ctm spec", Group: "플러그인", Plugin: "spec", Content: "spec help"},
		{Command: "ctm task", Group: "플러그인", Plugin: "task", Content: "task help"},
	}

	t.Run("LocalInMemory", func(t *testing.T) {
		runSuite(t, func(h core.Home) (*api.Client, func()) {
			srv := api.NewServer(api.ServerOptions{
				Home:             h,
				Help:             helpPages,
				AllowLocalUnauth: true,
			})
			return api.NewLocalClient(srv), func() { _ = srv.Close() }
		})
	})

	t.Run("RemoteHTTP", func(t *testing.T) {
		runSuite(t, func(h core.Home) (*api.Client, func()) {
			srv := api.NewServer(api.ServerOptions{
				Home:             h,
				Help:             helpPages,
				AllowLocalUnauth: false,
				HostToken:        "test-host-token",
			})
			ts := httptest.NewServer(srv)
			return api.NewRemoteClient(ts.URL, "test-host-token"), func() {
				ts.Close()
				_ = srv.Close()
			}
		})
	})
}

func TestDeclarativeDeviceSkillsUploadBundleAndSSE(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	h := testHome(t)
	origin := gitRepo(t, map[string]string{
		"skills/alpha/SKILL.md": "---\nname: alpha\ndescription: Vendor alpha\n---\n\nVendor body\n",
		"skills/dup/SKILL.md":   "---\nname: dup\ndescription: Vendor dup\n---\n\nVendor dup\n",
	})

	srv := api.NewServer(api.ServerOptions{
		Home:             h,
		AllowLocalUnauth: true,
	})
	defer srv.Close()

	localClient := api.NewLocalClient(srv)

	eventsCh, err := localClient.SubscribeEvents(ctx)
	check(t, err)
	var initialRev string
	select {
	case initialRev = <-eventsCh:
	case <-ctx.Done():
		t.Fatal("timed out waiting for initial in-memory SSE revision")
	}

	_, err = localClient.SkillAdd(ctx, origin, "vendorpack")
	check(t, err)

	var afterAddRev string
	select {
	case afterAddRev = <-eventsCh:
		if afterAddRev == "" || afterAddRev == initialRev {
			t.Fatalf("expected new revision on SkillAdd, initial=%q next=%q", initialRev, afterAddRev)
		}
	case <-ctx.Done():
		t.Fatal("timed out waiting for SSE revision update after SkillAdd")
	}

	_, err = localClient.SkillNew(ctx, "dup", "Own dup")
	check(t, err)

	uploaded, err := localClient.SkillUpload(ctx, core.SkillUploadRequest{
		Name: "pushed-skill",
		Files: map[string][]byte{
			"SKILL.md":        []byte("---\nname: pushed-skill\ndescription: 수동 업로드 스킬\n---\n\n본문 v1\n"),
			"docs/guide.md":   []byte("# Guide\n"),
			"assets/icon.bin": {0x00, 0x01, 0x02, 0xff},
		},
	})
	check(t, err)
	equal(t, uploaded.ID, "own/pushed-skill")

	_, err = localClient.SkillUpload(ctx, core.SkillUploadRequest{
		Name: "pushed-skill",
		Files: map[string][]byte{
			"SKILL.md": []byte("---\nname: pushed-skill\ndescription: 충돌\n---\n"),
		},
		Replace: false,
	})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatalf("expected ErrConflict on duplicate SkillUpload without replace, got %v", err)
	}

	replaced, err := localClient.SkillUpload(ctx, core.SkillUploadRequest{
		Name: "pushed-skill",
		Files: map[string][]byte{
			"SKILL.md": []byte("---\nname: pushed-skill\ndescription: 덮어쓴 스킬\n---\n\n본문 v2\n"),
		},
		Replace: true,
	})
	check(t, err)
	equal(t, replaced.Description, "덮어쓴 스킬")

	manifest, err := localClient.SkillManifest(ctx)
	check(t, err)
	if len(manifest) < 3 {
		t.Fatalf("expected >= 3 manifest entries, got %+v", manifest)
	}

	bundle, err := localClient.SkillBundle(ctx, []string{"own/pushed-skill", "vendorpack/alpha"})
	check(t, err)
	equal(t, len(bundle), 2)

	check(t, localClient.SkillMkdir(ctx, "skills/own/group"))
	folders, err := localClient.SkillFolders(ctx)
	check(t, err)
	if len(folders) < 2 {
		t.Fatalf("expected created skill folder, got %+v", folders)
	}
	movedPath, err := localClient.SkillMove(ctx, "skills/own/pushed-skill", "skills/own/group")
	check(t, err)
	equal(t, movedPath, "skills/own/group/pushed-skill")
	sFile, err := localClient.ReadSkillFile(ctx, "skills/own/group/pushed-skill/SKILL.md")
	check(t, err)
	if !strings.Contains(sFile.Content, "본문 v2") {
		t.Fatalf("unexpected ReadSkillFile content: %+v", sFile)
	}
	browsed, err := localClient.SkillBrowse(ctx, "skills/own/group", "")
	check(t, err)
	equal(t, len(browsed.Entries), 1)
	_, err = localClient.SkillMove(ctx, "skills/own/group/pushed-skill", "skills/own")
	check(t, err)
	check(t, localClient.SkillRmdir(ctx, "skills/own/group"))

	ticket, err := localClient.IssuePairingTicket(ctx, time.Minute)
	check(t, err)
	peerPair, err := localClient.ExchangePairingTicket(ctx, ticket.Code, "OfflineWorkstation")
	check(t, err)

	toggleRes, err := localClient.ToggleDeviceSkills(ctx, api.DeviceSkillToggleRequest{
		DeviceID: peerPair.DeviceID,
		Patterns: []string{"own/pushed-skill", "vendorpack/alpha"},
		On:       true,
	})
	check(t, err)
	equal(t, len(toggleRes.Device.Skills.Selected), 2)

	_, err = localClient.ToggleDeviceSkills(ctx, api.DeviceSkillToggleRequest{
		DeviceID: peerPair.DeviceID,
		Patterns: []string{"own/dup", "vendorpack/dup"},
		On:       true,
	})
	if !errors.Is(err, core.ErrSkillConflict) {
		t.Fatalf("expected ErrSkillConflict for duplicate skill names on same target, got %v", err)
	}

	applyRes, err := localClient.ApplyDeviceSkills(ctx, peerPair.DeviceID, core.DeviceSkillsConfig{
		Selected: []string{"own/pushed-skill"},
		Targets: map[string]core.SkillTargetOverride{
			"claude": {Include: []string{"vendorpack/alpha"}},
		},
	})
	check(t, err)
	equal(t, len(applyRes.Device.Skills.Selected), 1)
	equal(t, len(applyRes.Device.Skills.Targets["claude"].Include), 1)

	copyRes, err := localClient.CopyDeviceSkills(ctx, peerPair.DeviceID, core.HostDeviceID)
	check(t, err)
	equal(t, len(copyRes.Device.Skills.Selected), 1)
	equal(t, copyRes.Device.Skills.Selected[0], "own/pushed-skill")

	ts := httptest.NewServer(api.NewServer(api.ServerOptions{
		Home:             h,
		Peers:            srv.Peers(),
		AllowLocalUnauth: false,
	}))
	defer ts.Close()

	peerRemote := api.NewRemoteClient(ts.URL, peerPair.Token)
	peerDev, err := peerRemote.DeviceSkills(ctx, "")
	check(t, err)
	equal(t, peerDev.ID, peerPair.DeviceID)
	equal(t, len(peerDev.Skills.Selected), 1)

	syncedTime := time.Date(2026, 6, 15, 9, 0, 0, 0, time.UTC)
	marked, err := peerRemote.MarkDeviceSynced(ctx, "", syncedTime)
	check(t, err)
	equal(t, marked.LastSyncedAt, "2026-06-15T09:00:00Z")

	forked, err := peerRemote.SkillFork(ctx, "vendorpack/alpha", "")
	check(t, err)
	equal(t, forked.Path, "skills/own/alpha")

	afterForkDev, err := peerRemote.DeviceSkills(ctx, "")
	check(t, err)
	equal(t, afterForkDev.LastSyncedAt, "2026-06-15T09:00:00Z")
	equal(t, afterForkDev.Skills.Targets["claude"].Include[0], "own/alpha")
}
