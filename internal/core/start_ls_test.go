package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStartEntryLifecycle(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "guide.md", DocInput{
		Type:        Some("concept"),
		Title:       Some("일반 문서"),
		Description: Some("목록에 덤프되면 안 되는 문서"),
		Status:      Some("active"),
		Body:        Some("일반 본문"),
		By:          "agent:test",
	})
	check(t, err)

	summary, err := h.Start("demo")
	check(t, err)
	equal(t, summary.Workspace, "demo")
	equal(t, summary.IndexPath, "knowledge/workspaces/demo/index.md")
	equal(t, summary.SharedIndexPath, "knowledge/shared/index.md")
	if summary.Entry != nil {
		t.Fatalf("expected nil Entry without start.md, got %+v", summary.Entry)
	}
	rendered := FormatStart(summary, Guide("start", "demo"))
	if !strings.Contains(rendered, "워크스페이스: demo") || !strings.Contains(rendered, "ctm -h") || !strings.Contains(rendered, "ctm read index.md") || !strings.Contains(rendered, "--scope shared") {
		t.Fatalf("unexpected start output:\n%s", rendered)
	}
	if strings.Contains(rendered, "guide.md") {
		t.Fatalf("start output must not dump guide.md:\n%s", rendered)
	}

	for _, bad := range []string{"", "shared", "all", "a,b", "bad space"} {
		if _, err := h.Start(bad); err == nil {
			t.Fatalf("Start(%q) should fail", bad)
		}
	}

	entry, err := h.WriteDoc("demo", "start.md", DocInput{
		Type:        Some("concept"),
		Title:       Some("세션 진입"),
		Description: Some("매 세션 읽는 핵심 맥락"),
		Status:      Some("active"),
		Body:        Some("# 핵심 맥락\n\n반드시 먼저 읽을 규칙이다."),
		By:          "agent:test",
	})
	check(t, err)
	summary, err = h.Start("demo")
	check(t, err)
	if summary.Entry == nil || summary.Entry.Path != entry.Path || !strings.Contains(summary.Entry.Body, "반드시 먼저 읽을 규칙이다.") {
		t.Fatalf("expected active start.md in Start, got %+v", summary.Entry)
	}
	rendered = FormatStart(summary, Guide("start", "demo"))
	if !strings.Contains(rendered, "반드시 먼저 읽을 규칙이다.") || strings.Contains(rendered, "unverified") {
		t.Fatalf("start output should include entry body without trust badge:\n%s", rendered)
	}

	verified, err := h.VerifyDoc(entry.Path, "", "human:reviewer", "", "검토 완료")
	check(t, err)
	equal(t, verified.Trust, TrustHumanReviewed)

	time.Sleep(1100 * time.Millisecond)
	updated, err := h.WriteDoc("demo", "start.md", DocInput{
		Body: Some("# 핵심 맥락\n\n수정된 규칙이다."),
		By:   "agent:test",
	})
	check(t, err)
	equal(t, updated.Demoted, true)
	attn, err := h.Attention(Scope{Spaces: []string{"demo"}})
	check(t, err)
	foundStartInAttn := false
	for _, item := range attn.Items {
		if item.Path == entry.Path {
			foundStartInAttn = true
		}
	}
	equal(t, foundStartInAttn, true)

	_, err = h.DeprecateDoc(entry.Path, "", "", "폐기")
	check(t, err)
	summary, err = h.Start("demo")
	check(t, err)
	if summary.Entry != nil {
		t.Fatalf("deprecated start.md must be omitted, got %+v", summary.Entry)
	}

	write(t, h, entry.Path, "---\ntitle: broken\n  bad: [unclosed\n---\n본문\n")
	if _, err := h.Start("demo"); err == nil {
		t.Fatal("broken frontmatter in start.md should fail Start")
	}

	write(t, h, entry.Path, "\xff\xfeinvalid")
	if _, err := h.Start("demo"); err == nil {
		t.Fatal("non-UTF-8 start.md should fail Start")
	}
}

func TestListFoldersAndFilters(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteDoc("demo", "start.md", DocInput{
		Type: Some("concept"), Title: Some("진입"), Status: Some("active"), Body: Some("진입 본문"),
		By: "agent:test",
	})
	check(t, err)
	_, err = h.WriteDoc("demo", "arch/auth.md", DocInput{
		Type: Some("decision"), Title: Some("인증"), Tags: Some([]string{"sec"}), Status: Some("active"), Body: Some("인증 본문"),
		By: "human:lee", Verify: true,
	})
	check(t, err)
	_, err = h.WriteDoc("demo", "drafts/wip.md", DocInput{
		Type: Some("concept"), Title: Some("초안"), Status: Some("draft"), Body: Some("초안 본문"),
		By: "agent:test",
	})
	check(t, err)
	_, err = h.WriteDoc("demo", "old/legacy.md", DocInput{
		Type: Some("concept"), Title: Some("구버전"), Status: Some("deprecated"), Body: Some("구버전 본문"),
		By: "agent:test",
	})
	check(t, err)
	_, err = h.WriteDoc("", "rules.md", DocInput{
		Type: Some("policy"), Title: Some("공용 규칙"), Status: Some("active"), Body: Some("공용 본문"),
		By: "agent:test",
	})
	check(t, err)
	_, err = h.WriteDoc("other", "note.md", DocInput{
		Type: Some("concept"), Title: Some("다른 워크스페이스"), Status: Some("active"), Body: Some("다른 본문"),
		By: "agent:test",
	})
	check(t, err)

	rootList, err := h.List(ListOptions{Scope: Scope{All: true}})
	check(t, err)
	equal(t, rootList.Path, "knowledge")
	equal(t, len(rootList.Folders), 2)
	equal(t, rootList.Folders[0].Name, "shared")
	equal(t, rootList.Folders[0].Docs, 1)
	equal(t, rootList.Folders[1].Name, "workspaces")
	equal(t, rootList.Folders[1].Docs, 5)
	equal(t, len(rootList.Docs), 1)
	equal(t, rootList.Docs[0].Path, "knowledge/index.md")
	equal(t, rootList.Docs[0].IsIndex, true)

	wsOpen, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "open"})
	check(t, err)
	equal(t, wsOpen.Path, "knowledge/workspaces/demo")
	equal(t, len(wsOpen.Folders), 2)
	equal(t, len(wsOpen.Docs), 2)

	wsDep, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "deprecated"})
	check(t, err)
	equal(t, len(wsDep.Folders), 1)
	equal(t, wsDep.Folders[0].Name, "old")

	wsSub, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: "arch"})
	check(t, err)
	equal(t, wsSub.Path, "knowledge/workspaces/demo/arch")
	equal(t, len(wsSub.Docs), 2)

	recList, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Recursive: true, Status: "open"})
	check(t, err)
	equal(t, len(recList.Docs), 3)

	trustRes, err := h.Search(SearchOptions{Query: "trust:human-reviewed", Scope: Scope{All: true}})
	check(t, err)
	equal(t, trustRes.Total, 1)
	equal(t, trustRes.Items[0].Path, "knowledge/workspaces/demo/arch/auth.md")

	attn, err := h.Attention(Scope{All: true})
	check(t, err)
	for _, item := range attn.Items {
		if strings.HasSuffix(item.Path, "/index.md") {
			t.Fatalf("index.md must not appear in Attention: %s", item.Path)
		}
	}

	ov, err := h.Overview()
	check(t, err)
	foundDemo := false
	for _, sp := range ov.Spaces {
		if sp.ID == "demo" {
			foundDemo = true
			equal(t, sp.Docs, 3)
			equal(t, sp.ByType["decision"], 1)
		}
	}
	equal(t, foundDemo, true)

	for _, badDir := range []string{"..", "../other", "/abs", ".hidden", "arch/.hidden", `arch\sub`} {
		_, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: badDir})
		if !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Dir %q: got %v, want ErrInvalidPath", badDir, err)
		}
	}
	if _, err := h.List(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: "nonexistent"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing dir: got %v, want ErrNotFound", err)
	}
}

func TestIndexFolderSummaryAndHeadings(t *testing.T) {
	h := testHome(t)
	for _, item := range []struct {
		path  string
		title string
	}{
		{"arch/a.md", "인증 설계"},
		{"arch/b.md", "DB 스키마"},
		{"arch/c.md", "배포 구조"},
		{"arch/nested/d.md", "캐시 전략"},
		{"guide.md", "기본 가이드"},
	} {
		_, err := h.WriteDoc("demo", item.path, DocInput{
			Type: Some("concept"), Title: Some(item.title), Status: Some("active"), Body: Some("본문"),
			By: "agent:test",
		})
		check(t, err)
	}

	wsIdx, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
	equal(t, wsIdx.Space, "demo")
	for _, want := range []string{
		"## 폴더",
		"- [arch](./arch/index.md) (문서 4건) — 인증 설계, DB 스키마, 배포 구조 외 1건",
		"## 문서",
		"- [기본 가이드](./guide.md)",
	} {
		if !strings.Contains(wsIdx.Source, want) {
			t.Fatalf("missing %q in workspace index.md:\n%s", want, wsIdx.Source)
		}
	}

	rootIdx, err := h.Read("knowledge/index.md", "")
	check(t, err)
	if !strings.Contains(rootIdx.Source, "## 워크스페이스") || !strings.Contains(rootIdx.Source, "- [demo](./workspaces/demo/index.md) (문서 5건) —") {
		t.Fatalf("unexpected root index.md:\n%s", rootIdx.Source)
	}
}
