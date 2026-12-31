package core

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDuplicateBlockingAcrossScopesAndForce(t *testing.T) {
	h := testHome(t)
	if _, err := h.WriteDoc("ws-a", "auth-flow.md", DocInput{
		Title: Some("OAuth2 Token Refresh Architecture"),
		Body:  Some("Access tokens expire every fifteen minutes and refresh tokens rotate on each exchange."),
		By:    "agent:test",
	}); err != nil {
		t.Fatalf("seed write failed: %v", err)
	}

	_, err := h.WriteDoc("ws-b", "oauth-refresh.md", DocInput{
		Title: Some("OAuth2 Token Refresh Architecture"),
		Body:  Some("Access tokens expire every fifteen minutes and refresh tokens rotate on each exchange."),
		By:    "agent:test",
	})
	if !errors.Is(err, ErrWriteBlocked) {
		t.Fatalf("expected ErrWriteBlocked on cross-workspace duplicate, got %v", err)
	}
	var we *WriteBlockedError
	if !errors.As(err, &we) || len(we.Issues) == 0 || we.Issues[0].Code != "duplicate_doc" {
		t.Fatalf("expected duplicate_doc issue, got %+v", err)
	}

	if _, err := h.WriteDoc("ws-b", "oauth-refresh.md", DocInput{
		Title: Some("OAuth2 Token Refresh Architecture"),
		Body:  Some("Access tokens expire every fifteen minutes and refresh tokens rotate on each exchange."),
		By:    "agent:test",
		Force: true,
	}); err != nil {
		t.Fatalf("force write should succeed: %v", err)
	}

	if _, err := h.WriteDoc("ws-a", "auth-flow.md", DocInput{
		Title: Some("OAuth2 Token Refresh Architecture"),
		Body:  Some("Access tokens expire every fifteen minutes and refresh tokens rotate on each exchange. Updated."),
		By:    "agent:test",
	}); err != nil {
		t.Fatalf("editing existing doc should bypass duplicate check: %v", err)
	}
}

func TestSearchOneHopExpansionAndEpistemicAlerts(t *testing.T) {
	h := testHome(t)
	if _, err := h.WriteDoc("demo", "v2-gateway.md", DocInput{
		Title: Some("Edge Gateway v2"),
		Body:  Some("New unified routing plane with automatic TLS."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "legacy-proxy.md", DocInput{
		Title: Some("Legacy Reverse Proxy"),
		Body:  Some("Deprecated reverse proxy with zyxlegacytoken configuration."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.DeprecateDoc("legacy-proxy.md", "demo", "v2-gateway.md", "replaced"); err != nil {
		t.Fatal(err)
	}

	res, err := h.Search(SearchOptions{
		Query:             "zyxlegacytoken",
		Scope:             Scope{All: true},
		IncludeDeprecated: true,
		ExpandHops:        1,
	})
	if err != nil {
		t.Fatal(err)
	}
	foundNew := false
	for _, item := range res.Items {
		if strings.HasSuffix(item.Path, "v2-gateway.md") && item.GraphExpanded {
			foundNew = true
		}
	}
	if !foundNew {
		t.Fatalf("expected v2-gateway.md via 1-hop SUPERSEDES expansion, got %+v", res.Items)
	}
	if len(res.EpistemicAlerts) == 0 || res.EpistemicAlerts[0].Type != "SUPERSEDES" {
		t.Fatalf("expected SUPERSEDES epistemic alert, got %+v", res.EpistemicAlerts)
	}
}

func TestValidateDriftOrphanAndMentions(t *testing.T) {
	h := testHome(t)
	if _, err := h.WriteDoc("demo", "base.md", DocInput{
		Title: Some("Payment Ledger"),
		Body:  Some("Ledger design details."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "summary.md", DocInput{
		Title:   Some("Billing Overview"),
		Body:    Some("Summarizes ledger rules."),
		Sources: Some([]SourceRef{{Resource: "base.md"}}),
		By:      "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "linker.md", DocInput{
		Title: Some("Related Linker"),
		Body:  Some("See [Ledger](base.md) for details."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "mentioner.md", DocInput{
		Title: Some("Ops Notes"),
		Body:  Some("Check Payment Ledger before running settlements."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := h.WriteDoc("demo", "base.md", DocInput{
		Body: Some("Ledger design details updated."),
		By:   "agent:test",
	}); err != nil {
		t.Fatal(err)
	}

	issues, err := h.ValidateWithOptions(Scope{All: true}, true, true)
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	stalePaths := map[string]bool{}
	for _, iss := range issues {
		codes[iss.Code] = true
		if iss.Code == "stale_synthesis" {
			stalePaths[iss.Path] = true
		}
	}
	for _, want := range []string{"stale_synthesis", "unlinked_mention"} {
		if !codes[want] {
			t.Fatalf("expected validation issue %q, got %+v", want, issues)
		}
	}
	if codes["orphan_doc"] {
		t.Fatalf("orphan_doc should not be reported, got %+v", issues)
	}
	if !stalePaths["knowledge/workspaces/demo/summary.md"] {
		t.Fatalf("expected stale_synthesis on summary.md, got %+v", stalePaths)
	}
	if stalePaths["knowledge/workspaces/demo/linker.md"] {
		t.Fatalf("plain markdown link should not trigger stale_synthesis, got %+v", stalePaths)
	}

	if _, err := h.VerifyDoc("summary.md", "demo", "agent:test", "", ""); err != nil {
		t.Fatal(err)
	}
	afterVerify, err := h.ValidateWithOptions(Scope{All: true}, true, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, iss := range afterVerify {
		if iss.Code == "stale_synthesis" && iss.Path == "knowledge/workspaces/demo/summary.md" {
			t.Fatalf("verify should clear stale_synthesis, got %+v", iss)
		}
	}
}

func TestCorrectThreeStateAndCodeProtection(t *testing.T) {
	h := testHome(t)
	if _, err := h.WriteDoc("demo", "api.md", DocInput{
		Title: Some("API Endpoint Guide"),
		Body:  Some("Current endpoint is api-v1.internal."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "deploy.md", DocInput{
		Title: Some("Deploy Guide"),
		Body:  Some("Call api-v1.internal in prod.\n\nInline `api-v1.internal` stays.\n\n```\ncurl https://api-v1.internal\n```\n"),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "old-task.md", DocInput{
		Title:  Some("Old Migration"),
		Status: Some("done"),
		Body:   Some("Migrated from api-v1.internal previously."),
		By:     "agent:test",
	}); err != nil {
		t.Fatal(err)
	}

	preview, err := h.Correct(CorrectRequest{
		Stale:       "api-v1.internal",
		Replacement: "api-v2.internal",
		Target:      "api.md",
		Space:       "demo",
		Scope:       Scope{All: true},
		Apply:       false,
		By:          "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if preview.Applied || len(preview.Authoritative) != 1 || len(preview.Restatements) != 1 || len(preview.Historical) != 1 {
		t.Fatalf("unexpected dry-run plan: %+v", preview)
	}

	applied, err := h.Correct(CorrectRequest{
		Stale:       "api-v1.internal",
		Replacement: "api-v2.internal",
		Target:      "api.md",
		Space:       "demo",
		Scope:       Scope{All: true},
		Apply:       true,
		By:          "agent:test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !applied.Applied {
		t.Fatal("expected Applied=true")
	}

	apiDoc, err := h.Read("api.md", "demo")
	if err != nil || !strings.Contains(apiDoc.Body, "api-v2.internal") {
		t.Fatalf("authoritative doc not updated: %v %q", err, apiDoc.Body)
	}
	deployDoc, err := h.Read("deploy.md", "demo")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(deployDoc.Body, "[api-v2.internal](/workspaces/demo/api.md)") {
		t.Fatalf("restatement prose should link to authoritative doc: %q", deployDoc.Body)
	}
	if !strings.Contains(deployDoc.Body, "`api-v1.internal`") || !strings.Contains(deployDoc.Body, "curl https://api-v1.internal") {
		t.Fatalf("code spans/blocks must remain untouched: %q", deployDoc.Body)
	}
	oldDoc, err := h.Read("old-task.md", "demo")
	if err != nil || !strings.Contains(oldDoc.Body, "api-v1.internal") {
		t.Fatalf("historical doc must remain untouched: %q", oldDoc.Body)
	}
}

func TestDedupMergeAndLinkRewrite(t *testing.T) {
	h := testHome(t)
	if _, err := h.WriteDoc("", "auth.md", DocInput{
		Title: Some("Shared Auth Policy"),
		Tags:  Some([]string{"security"}),
		Body:  Some("Canonical auth rules."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "auth-copy.md", DocInput{
		Title: Some("Shared Auth Policy"),
		Tags:  Some([]string{"oauth"}),
		Body:  Some("Extra detail from workspace copy."),
		By:    "agent:test",
		Force: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := h.WriteDoc("demo", "service.md", DocInput{
		Title: Some("Service Setup"),
		Body:  Some("Follow [Auth](auth-copy.md) before deploy."),
		By:    "agent:test",
	}); err != nil {
		t.Fatal(err)
	}

	preview, err := h.Dedup("knowledge/shared/auth.md", "knowledge/workspaces/demo/auth-copy.md", "", false, "agent:test")
	if err != nil {
		t.Fatal(err)
	}
	if preview.Applied || len(preview.LinkRewrites) != 1 {
		t.Fatalf("unexpected dedup preview: %+v", preview)
	}

	applied, err := h.Dedup("knowledge/shared/auth.md", "knowledge/workspaces/demo/auth-copy.md", "", true, "agent:test")
	if err != nil {
		t.Fatal(err)
	}
	if !applied.Applied {
		t.Fatal("expected dedup applied")
	}
	if _, err := os.Stat(h.path("knowledge/workspaces/demo/auth-copy.md")); !os.IsNotExist(err) {
		t.Fatalf("expected removed duplicate to be deleted, stat err=%v", err)
	}
	keepDoc, err := h.Read("knowledge/shared/auth.md", "")
	if err != nil || !strings.Contains(keepDoc.Body, "Extra detail from workspace copy.") {
		t.Fatalf("merged body missing: %v %q", err, keepDoc.Body)
	}
	refDoc, err := h.Read("service.md", "demo")
	if err != nil || !strings.Contains(refDoc.Body, "/shared/auth.md") {
		t.Fatalf("backlink not rewritten: %v %q", err, refDoc.Body)
	}
}

func TestBuiltinGuides(t *testing.T) {
	distill := DistillGuide("demo")
	curate := CurateGuide("demo")
	correct := CorrectGuide("demo")
	if distill == "" || curate == "" || correct == "" {
		t.Fatal("guides must not be empty")
	}
	for _, g := range []string{distill, curate, correct} {
		if !strings.Contains(g, "ctm") {
			t.Fatalf("guide missing ctm command reference: %s", g)
		}
	}
}
