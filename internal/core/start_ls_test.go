package core

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestStartEntryLifecycle(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "guide.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("일반 문서"),
		Description: Some("목록에 덤프되면 안 되는 문서"),
		Body:        Some("일반 본문"),
	})
	check(t, err)
	_, err = h.SpecAdd("demo", "sp-a", "스펙 A", SpecInput{Requirements: Some([]string{"요구 1"})})
	check(t, err)
	_, err = h.TaskAdd("demo", "작업 A", TaskInput{Spec: Some("sp-a"), DoneWhen: Some([]string{"조건 1"})})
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
	for _, forbidden := range []string{"guide.md", "스펙 A", "작업 A", "sp-a"} {
		if strings.Contains(rendered, forbidden) {
			t.Fatalf("start output must not dump %q:\n%s", forbidden, rendered)
		}
	}

	for _, bad := range []string{"", "shared", "all", "a,b", "bad space"} {
		if _, err := h.Start(bad); err == nil {
			t.Fatalf("Start(%q) should fail", bad)
		}
	}

	entry, err := h.WriteConcept("demo", "start.md", ConceptInput{
		Type:        Some("concept"),
		Title:       Some("세션 진입"),
		Description: Some("매 세션 읽는 핵심 맥락"),
		Body:        Some("# 핵심 맥락\n\n반드시 먼저 읽을 규칙이다."),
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
	if strings.Index(rendered, "필수 지침") > strings.Index(rendered, "반드시 먼저 읽을 규칙이다.") {
		t.Fatalf("start output should place guide before entry body:\n%s", rendered)
	}

	verified, err := h.VerifyDoc(entry.Path, "", "human:reviewer", "", "검토 완료")
	check(t, err)
	equal(t, verified.Trust, TrustHumanReviewed)

	time.Sleep(1100 * time.Millisecond)
	updated, err := h.WriteConcept("demo", "start.md", ConceptInput{
		Body: Some("# 핵심 맥락\n\n수정된 규칙이다."),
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

	write(t, h, entry.Path, "---\ntitle: no type\n---\n본문\n")
	if _, err := h.Start("demo"); err == nil {
		t.Fatal("missing type in start.md should fail Start")
	}

	write(t, h, entry.Path, "\xff\xfeinvalid")
	if _, err := h.Start("demo"); err == nil {
		t.Fatal("non-UTF-8 start.md should fail Start")
	}
}

func TestListKnowledgeFoldersAndFilters(t *testing.T) {
	h := testHome(t)
	_, err := h.WriteConcept("demo", "start.md", ConceptInput{
		Type: Some("concept"), Title: Some("진입"), Body: Some("진입 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "arch/auth.md", ConceptInput{
		Type: Some("decision"), Title: Some("인증"), Tags: Some([]string{"sec"}), Body: Some("인증 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "drafts/wip.md", ConceptInput{
		Type: Some("concept"), Title: Some("초안"), Status: Some("draft"), Body: Some("초안 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("demo", "old/legacy.md", ConceptInput{
		Type: Some("concept"), Title: Some("구버전"), Status: Some("deprecated"), Body: Some("구버전 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("", "rules.md", ConceptInput{
		Type: Some("policy"), Title: Some("공용 규칙"), Body: Some("공용 본문"),
	})
	check(t, err)
	_, err = h.WriteConcept("other", "note.md", ConceptInput{
		Type: Some("concept"), Title: Some("다른 워크스페이스"), Body: Some("다른 본문"),
	})
	check(t, err)

	rootList, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}})
	check(t, err)
	equal(t, rootList.Path, "knowledge")
	equal(t, len(rootList.Folders), 2)
	equal(t, rootList.Folders[0].Name, "shared")
	equal(t, rootList.Folders[0].Docs, 1)
	equal(t, rootList.Folders[1].Name, "workspaces")
	equal(t, rootList.Folders[1].Docs, 5)
	equal(t, len(rootList.Docs), 1)
	equal(t, rootList.Docs[0].Path, "knowledge/index.md")
	equal(t, rootList.Docs[0].Layer, "okf")
	equal(t, rootList.Docs[0].Trust, "")

	wsOpen, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "open"})
	check(t, err)
	equal(t, wsOpen.Path, "knowledge/workspaces/demo")
	equal(t, len(wsOpen.Folders), 2)
	equal(t, wsOpen.Folders[0].Name, "arch")
	equal(t, wsOpen.Folders[0].Docs, 1)
	equal(t, wsOpen.Folders[1].Name, "drafts")
	equal(t, wsOpen.Folders[1].Docs, 1)
	equal(t, len(wsOpen.Docs), 2)
	equal(t, wsOpen.Docs[0].Path, "knowledge/workspaces/demo/index.md")
	equal(t, wsOpen.Docs[1].Path, "knowledge/workspaces/demo/start.md")

	wsDep, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "deprecated"})
	check(t, err)
	equal(t, len(wsDep.Folders), 1)
	equal(t, wsDep.Folders[0].Name, "old")
	equal(t, wsDep.Folders[0].Docs, 1)
	equal(t, len(wsDep.Docs), 0)

	wsDraft, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "draft"})
	check(t, err)
	equal(t, len(wsDraft.Folders), 1)
	equal(t, wsDraft.Folders[0].Name, "drafts")
	equal(t, len(wsDraft.Docs), 0)

	wsSub, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: "arch"})
	check(t, err)
	equal(t, wsSub.Path, "knowledge/workspaces/demo/arch")
	equal(t, len(wsSub.Folders), 0)
	equal(t, len(wsSub.Docs), 2)
	equal(t, wsSub.Docs[0].Path, "knowledge/workspaces/demo/arch/auth.md")
	equal(t, wsSub.Docs[1].Path, "knowledge/workspaces/demo/arch/index.md")

	rootSub, err := h.ListKnowledge(ListOptions{Scope: Scope{All: true}, Dir: "workspaces/demo/arch"})
	check(t, err)
	equal(t, rootSub.Path, "knowledge/workspaces/demo/arch")
	equal(t, len(rootSub.Docs), 2)

	sharedList, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{""}}})
	check(t, err)
	equal(t, sharedList.Path, "knowledge/shared")
	equal(t, len(sharedList.Docs), 2)

	recList, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Recursive: true, Status: "open"})
	check(t, err)
	equal(t, len(recList.Folders), 0)
	equal(t, len(recList.Docs), 3)

	multiList, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo", "other"}}, Status: "active"})
	check(t, err)
	equal(t, len(multiList.Folders), 0)
	equal(t, len(multiList.Docs), 3)

	if _, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo", "other"}}, Dir: "nonexistent"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("multiScope missing dir: got %v, want ErrNotFound", err)
	}
	if _, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Status: "typo"}); err == nil {
		t.Fatal("invalid status should fail")
	}

	attn, err := h.Attention(Scope{All: true})
	check(t, err)
	for _, item := range attn.Items {
		if strings.HasSuffix(item.Path, "/index.md") || strings.HasSuffix(item.Path, "/log.md") {
			t.Fatalf("reserved file must not appear in Attention: %s", item.Path)
		}
	}
	stats, err := h.Stats()
	check(t, err)
	equal(t, stats["demo"].Concepts, 3)
	searchRes, err := h.Search(SearchOptions{Query: "demo", Scope: Scope{All: true}})
	check(t, err)
	for _, hit := range searchRes.Items {
		if strings.HasSuffix(hit.Path, "/index.md") || strings.HasSuffix(hit.Path, "/log.md") {
			t.Fatalf("reserved file must not appear in Search: %s", hit.Path)
		}
	}

	for _, badDir := range []string{"..", "../specs", "/abs", ".hidden", "arch/.hidden", `arch\sub`} {
		_, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: badDir})
		if !errors.Is(err, ErrInvalidPath) {
			t.Fatalf("Dir %q: got %v, want ErrInvalidPath", badDir, err)
		}
	}
	if _, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: "nonexistent"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing dir: got %v, want ErrNotFound", err)
	}
	if _, err := h.ListKnowledge(ListOptions{Scope: Scope{Spaces: []string{"demo"}}, Dir: "start.md"}); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("file as dir: got %v, want ErrInvalidPath", err)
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
		_, err := h.WriteConcept("demo", item.path, ConceptInput{
			Type: Some("concept"), Title: Some(item.title), Body: Some("본문"),
		})
		check(t, err)
	}

	wsIdx, err := h.Read("knowledge/workspaces/demo/index.md", "")
	check(t, err)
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
