package ctm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testHome(t *testing.T) Home {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CTM_SKILL_TARGETS", strings.Join([]string{
		filepath.Join(root, ".agents", "skills"),
		filepath.Join(root, ".claude", "skills"),
		filepath.Join(root, ".gemini", "config", "skills"),
	}, string(os.PathListSeparator)))
	h := Home{Dir: filepath.Join(root, "home")}
	check(t, h.Open())
	return h
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fails(t *testing.T, err error, part string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), part) {
		t.Fatalf("got error %v, want one containing %q", err, part)
	}
}

func equal[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func write(t *testing.T, h Home, path, content string) {
	t.Helper()
	check(t, writeFile(h.path(path), content))
}

func exists(h Home, path string) bool {
	_, err := os.Lstat(h.path(path))
	return err == nil
}

func note(description, body string) string {
	return "---\ndescription: " + description + "\nsource: 테스트\nverified: 2026-11-15\n---\n" + body + "\n"
}

func approveAll(t *testing.T, h Home) int {
	t.Helper()
	count, err := h.ReviewApprove(nil, "")
	check(t, err)
	return count
}

func TestScopesAndPaths(t *testing.T) {
	scope, err := ParseScope("demo")
	check(t, err)
	if !scope.includes("demo") || !scope.includes("") || scope.includes("other") {
		t.Fatalf("a lone workspace should include shared memory only: %+v", scope)
	}
	scope, err = ParseScope("a,b")
	check(t, err)
	if scope.includes("") {
		t.Fatal("an explicit list should not add shared memory")
	}
	_, err = ParseScope("bad name")
	fails(t, err, "워크스페이스 이름")
	_, err = ParseSpace("all")
	fails(t, err, "하나")
	for path, want := range map[string]bool{
		"shared/notes/a.md":                true,
		"workspaces/demo/tasks/t1.md":      true,
		"workspaces/demo/notes/sub/a.md":   true,
		"shared/tasks/a.md":                false,
		"workspaces/demo/a.md":             false,
		"workspaces/demo/notes/a.txt":      false,
		"workspaces/demo/notes/../x.md":    false,
		"workspaces/demo/notes/.hidden.md": false,
	} {
		equal(t, documentPath(path), want)
	}
	if !reviewed("skills/own/x/SKILL.md") || !reviewed("shared/memos/a.md") || reviewed("workspaces/demo/tasks/a.md") || reviewed("skills/vendor/x/SKILL.md") {
		t.Fatal("reviewed paths are notes, memos, and own skills")
	}
}

func TestMemoAndSearch(t *testing.T) {
	h := testHome(t)
	_, err := h.Memo("demo", "내용", "")
	fails(t, err, "--source")
	_, err = h.Memo("demo", strings.Repeat("가", memoMaxRunes+1), "근거")
	fails(t, err, "이내")
	memo, err := h.Memo("demo", "staging DB는 매일 03:00에 초기화된다.", "사용자 발언")
	check(t, err)
	equal(t, memo.Layer, LayerMemos)
	equal(t, memo.Title, "staging DB는 매일 03:00에 초기화된다.")
	shared, err := h.Memo("", "모든 저장소는 main에서 배포한다.", "docs/deploy.md")
	check(t, err)
	if pending, _ := h.Pending(); len(pending) != 0 {
		t.Fatalf("memos added by command need no review: %v", pending)
	}
	scope, _ := ParseScope("demo")
	hits, err := h.Search("초기화 STAGING", scope, nil, 10, false)
	check(t, err)
	equal(t, len(hits), 1)
	equal(t, hits[0].Path, memo.Path)
	hits, err = h.Search("배포", scope, nil, 10, false)
	check(t, err)
	equal(t, hits[0].Path, shared.Path)
	hits, err = h.Search("초기화 없는낱말", scope, nil, 10, true)
	check(t, err)
	equal(t, len(hits), 0)
	hits, err = h.Search("초기화", scope, []string{LayerNotes}, 10, false)
	check(t, err)
	equal(t, len(hits), 0)
	_, err = h.Search("  ", scope, nil, 10, false)
	fails(t, err, "검색어")
}

func TestReviewedLayersShowOnlyApprovedContent(t *testing.T) {
	h := testHome(t)
	check(t, h.ensureSpace("demo"))
	path := "workspaces/demo/notes/staging.md"
	write(t, h, path, note("staging 초기화 시각", "03:00에 초기화된다."))

	view, err := h.Load(Scope{All: true})
	check(t, err)
	if view.find(path) != nil {
		t.Fatal("an unapproved new note must not be visible")
	}
	review, err := h.Review()
	check(t, err)
	equal(t, len(review.Items), 1)
	equal(t, review.Items[0].Kind, "added")
	equal(t, review.Items[0].Type, "note")
	diff, err := h.ReviewDiff(path)
	check(t, err)
	if !strings.Contains(diff, "+03:00에 초기화된다.") {
		t.Fatalf("diff of a new file should show its content:\n%s", diff)
	}
	equal(t, approveAll(t, h), 1)

	write(t, h, path, note("staging 초기화 시각", "04:00에 초기화된다."))
	doc, err := h.Read(path, "")
	check(t, err)
	equal(t, doc.Pending, "modified")
	if !strings.Contains(doc.Source, "03:00") {
		t.Fatal("a pending edit must not replace the approved content")
	}
	count, err := h.ReviewReject([]string{path}, "")
	check(t, err)
	equal(t, count, 1)
	raw, _ := os.ReadFile(h.path(path))
	if !strings.Contains(string(raw), "03:00") {
		t.Fatal("reject should restore the approved file")
	}

	check(t, os.Remove(h.path(path)))
	doc, err = h.Read(path, "")
	check(t, err)
	equal(t, doc.Pending, "deleted")
	equal(t, approveAll(t, h), 1)
	if _, err = h.Read(path, ""); err == nil {
		t.Fatal("an approved deletion removes the note")
	}

	write(t, h, "workspaces/demo/notes/new.md", note("새 노트", "본문"))
	_, err = h.ReviewReject(nil, "")
	check(t, err)
	if exists(h, "workspaces/demo/notes/new.md") {
		t.Fatal("rejecting an added file removes it")
	}
	_, err = h.ReviewApprove([]string{"workspaces/demo/notes/none.md"}, "")
	fails(t, err, "검토를 기다리는 변경이 아닙니다")

	write(t, h, "workspaces/demo/notes/a.md", note("A", "승인된 A"))
	write(t, h, "workspaces/demo/notes/b.md", note("B", "승인된 B"))
	approveAll(t, h)
	write(t, h, "workspaces/demo/notes/a.md", note("A", "고친 A"))
	check(t, os.Remove(h.path("workspaces/demo/notes/b.md")))
	write(t, h, "workspaces/demo/notes/c.md", note("C", "새 C"))
	view, err = h.Load(Scope{Spaces: []string{"demo"}})
	check(t, err)
	notes := view.layer("demo", LayerNotes)
	equal(t, len(notes), 2)
	if !strings.Contains(notes[0].Source, "승인된 A") || !strings.Contains(notes[1].Source, "승인된 B") {
		t.Fatalf("lists show approved versions: %+v", notes)
	}
	counts, pending, err := h.Counts()
	check(t, err)
	equal(t, counts["demo"][LayerNotes], 2)
	equal(t, len(pending), 3)
}

func TestTasks(t *testing.T) {
	h := testHome(t)
	_, err := h.TaskAdd("demo", " ", TaskInput{})
	fails(t, err, "제목")
	goal, next := "동점 순서가 일정해야 한다", "정렬 함수 확인"
	conditions := []string{"테스트 통과", "문서 갱신"}
	task, err := h.TaskAdd("demo", "검색 정렬 수정", TaskInput{Goal: &goal, Next: &next, DoneWhen: &conditions})
	check(t, err)
	equal(t, task.Status, "todo")
	equal(t, task.Next, next)

	status, owner, current := "doing", "claude", "본문에 제목처럼 보이는 줄이 있다\n```\n## 다음 행동\n```"
	task, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: &status, Owner: &owner, Current: &current})
	check(t, err)
	equal(t, task.Owner, "claude")
	equal(t, task.Next, next)
	_, doc, err := h.TaskShow("demo", task.ID)
	check(t, err)
	equal(t, section(doc.Body, sectionCurrent), current)
	equal(t, section(doc.Body, sectionDone), "- 테스트 통과\n- 문서 갱신")

	replaced := "새 상황"
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Current: &replaced})
	check(t, err)
	_, doc, _ = h.TaskShow("demo", task.ID)
	equal(t, section(doc.Body, sectionCurrent), replaced)
	equal(t, section(doc.Body, sectionNext), next)

	bad := "done"
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{Status: &bad})
	fails(t, err, "ctm task done")
	_, err = h.TaskUpdate("demo", task.ID, TaskInput{})
	fails(t, err, "바꿀 항목")

	second, err := h.TaskAdd("demo", "두 번째", TaskInput{})
	check(t, err)
	choice, _, err := h.TaskNext("demo", "")
	check(t, err)
	equal(t, choice.State, "resume")
	equal(t, choice.Task.ID, task.ID)
	choice, _, _ = h.TaskNext("demo", "codex")
	equal(t, choice.State, "start")
	equal(t, choice.Task.ID, second.ID)
	_, err = h.TaskUpdate("demo", second.ID, TaskInput{Status: &status})
	check(t, err)
	choice, _, _ = h.TaskNext("demo", "")
	equal(t, choice.State, "choose")
	equal(t, len(choice.Candidates), 2)

	done, err := h.TaskDone("demo", task.ID)
	check(t, err)
	if exists(h, done.Path) {
		t.Fatal("a finished task is removed")
	}
	if changes, _ := h.status(); len(changes) != 0 {
		t.Fatalf("task changes are recorded without review: %v", changes)
	}
	_, err = h.TaskAdd("", "공용 작업", TaskInput{})
	fails(t, err, "워크스페이스")
}

func TestUsageCountsOnlyLaterReads(t *testing.T) {
	h := testHome(t)
	memo, err := h.Memo("demo", "다시 찾을 사실", "근거")
	check(t, err)
	_, err = h.ReadTracked(memo.Path, "")
	check(t, err)
	view, _ := h.Load(Scope{All: true})
	usage, err := h.usage(view)
	check(t, err)
	equal(t, usage[memo.Path].Reads, 0)
	later, _ := json.Marshal(usageEntry{time.Now().Add(time.Hour).Unix(), memo.Path})
	file, err := os.OpenFile(h.state("usage.jsonl"), os.O_APPEND|os.O_WRONLY, 0644)
	check(t, err)
	_, _ = file.Write(append(later, '\n'))
	check(t, file.Close())
	usage, _ = h.usage(view)
	equal(t, usage[memo.Path].Reads, 1)
	summary, err := h.Start("demo")
	check(t, err)
	equal(t, summary.Memos, 1)
	equal(t, summary.ReusedMemos, 1)
}

func TestTidy(t *testing.T) {
	h := testHome(t)
	_, err := h.TidyStart("demo")
	fails(t, err, "정리할 메모와 노트가 없습니다")
	first, _ := h.Memo("demo", "staging DB는 03:00에 초기화된다.", "사용자 발언")
	second, _ := h.Memo("demo", "배포는 태그로 시작한다.", "docs/deploy.md")
	third, _ := h.Memo("demo", "아직 모르겠는 사실", "추측")

	work, err := h.TidyStart("demo")
	check(t, err)
	equal(t, len(work.Memos), 3)
	equal(t, work.Baseline, 3)
	_, err = h.TidyFinish("demo")
	fails(t, err, "결정하지 않은 메모가 3개")

	_, err = h.TidyResolve("demo", first.Path, "promoted", "notes/staging.md", "")
	fails(t, err, "노트를 먼저 작성")
	write(t, h, "workspaces/demo/notes/staging.md", "staging DB는 03:00에 초기화된다.\n")
	_, err = h.TidyResolve("demo", first.Path, "promoted", "notes/staging.md", "")
	check(t, err)
	_, err = h.TidyResolve("demo", second.Path, "dropped", "", "")
	fails(t, err, "--reason")
	_, err = h.TidyResolve("demo", second.Path, "dropped", "", "문서에 이미 있음")
	check(t, err)
	_, err = h.TidyResolve("demo", third.Path, "kept", "", "")
	check(t, err)
	_, err = h.TidyFinish("demo")
	fails(t, err, "description")

	write(t, h, "workspaces/demo/notes/staging.md", note("staging 초기화 시각", "staging DB는 03:00에 초기화된다.\n함정 하나.\n함정 둘.\n함정 셋."))
	_, err = h.TidyFinish("demo")
	fails(t, err, "전체 분량이 3줄에서 5줄로")
	write(t, h, "workspaces/demo/notes/staging.md", note("staging 초기화 시각", "staging DB는 03:00에 초기화된다."))

	resumed, err := h.TidyStart("demo")
	check(t, err)
	if !resumed.Resumed || resumed.Memos[0].Decision == nil {
		t.Fatal("starting again resumes the same pass with its decisions")
	}
	summary, err := h.TidyFinish("demo")
	check(t, err)
	equal(t, *summary, TidySummary{Promoted: 1, Dropped: 1, Kept: 1, NotesAdded: 1, LinesBefore: 3, LinesAfter: 2})
	_, err = h.TidyStart("demo")
	fails(t, err, "검토를 기다리고")

	view, _ := h.Load(Scope{All: true})
	if view.find(first.Path) == nil || view.find("workspaces/demo/notes/staging.md") != nil {
		t.Fatal("until approval the view keeps the memos and hides the new note")
	}
	review, err := h.Review()
	check(t, err)
	equal(t, len(review.Items), 3)
	equal(t, review.Tidy[0].Finished, true)
	for _, item := range review.Items {
		if item.Path == second.Path && (item.Decision == nil || item.Decision.Reason != "문서에 이미 있음") {
			t.Fatalf("a dropped memo should carry its reason: %+v", item)
		}
	}
	equal(t, approveAll(t, h), 3)
	view, _ = h.Load(Scope{All: true})
	if view.find(first.Path) != nil || view.find(third.Path) == nil || view.find("workspaces/demo/notes/staging.md") == nil {
		t.Fatal("approval applies the tidy result")
	}
	if state, _ := h.tidyState("demo"); state != nil {
		t.Fatal("a reviewed tidy pass is closed")
	}

	_, err = h.TidyStart("demo")
	check(t, err)
	_, err = h.TidyResolve("demo", third.Path, "dropped", "", "근거 없음")
	check(t, err)
	count, err := h.TidyCancel("demo")
	check(t, err)
	equal(t, count, 1)
	if !exists(h, third.Path) {
		t.Fatal("cancel restores removed memos")
	}
	summaryStart, _ := h.Start("demo")
	equal(t, summaryStart.Tidy, "")
	equal(t, len(summaryStart.Notes), 1)
	equal(t, summaryStart.Notes[0].Description, "staging 초기화 시각")
}

func TestAgentReviewIsRecordedAndCanBeUndone(t *testing.T) {
	h := testHome(t)
	memo, err := h.Memo("demo", "staging DB는 03:00에 초기화된다.", "사용자 발언")
	check(t, err)
	other, err := h.Memo("demo", "배포는 금요일에 하지 않는다.", "사용자 발언")
	check(t, err)
	notePath := "workspaces/demo/notes/staging.md"
	tidy := func() {
		t.Helper()
		_, err := h.TidyStart("demo")
		check(t, err)

		write(t, h, notePath, "---\ncreated: \"2026-11-15T10:00:00+09:00\"\nsource: 사용자 발언\ndescription: staging 초기화 시각\nverified: 2026-11-15\n---\n\nstaging DB는 매일 03:00에 초기화된다.\n")
		_, err = h.TidyResolve("demo", memo.Path, "promoted", "notes/staging.md", "")
		check(t, err)
		_, err = h.TidyResolve("demo", other.Path, "kept", "", "")
		check(t, err)
		_, err = h.TidyFinish("demo")
		check(t, err)
	}
	tidy()

	write(t, h, "shared/notes/unrelated.md", note("관계없는 노트", "본문"))

	_, err = h.ReviewApprove([]string{memo.Path}, "확인")
	fails(t, err, "노트와 함께 승인하세요")

	count, err := h.ReviewReject([]string{notePath}, "근거에는 03:00이라고만 있고 매일이라는 말은 없음")
	check(t, err)
	equal(t, count, 2)
	if exists(h, notePath) || !exists(h, memo.Path) || !exists(h, "shared/notes/unrelated.md") {
		t.Fatal("rejecting a note removes it and returns the memo promoted into it")
	}
	if state, _ := h.tidyState("demo"); state != nil {
		t.Fatal("a fully reviewed tidy pass is closed")
	}
	decisions, err := h.Decisions(10)
	check(t, err)
	equal(t, len(decisions), 1)
	equal(t, decisions[0].Kind, "rejected")
	equal(t, decisions[0].Reason, "근거에는 03:00이라고만 있고 매일이라는 말은 없음")
	equal(t, strings.Join(decisions[0].Paths, " "), memo.Path+" "+notePath)
	_, diff, err := h.ReviewDecision(decisions[0].ID[:10])
	check(t, err)
	if !strings.Contains(diff, "-staging DB는 매일 03:00에 초기화된다.") {
		t.Fatalf("a rejection keeps what was proposed:\n%s", diff)
	}
	work, err := h.TidyStart("demo")
	check(t, err)
	equal(t, len(work.Rejected), 1)
	_, err = h.TidyCancel("demo")
	check(t, err)

	tidy()
	count, err = h.ReviewApprove([]string{notePath, memo.Path}, "메모와 대조함")
	check(t, err)
	equal(t, count, 2)
	view, _ := h.Load(Scope{All: true})
	if view.find(notePath) == nil || view.find(memo.Path) != nil || view.find("shared/notes/unrelated.md") != nil {
		t.Fatal("approval applies the selected changes only")
	}
	decisions, _ = h.Decisions(10)
	equal(t, len(decisions), 2)
	equal(t, decisions[0].Kind, "approved")

	_, err = h.ReviewUndo("zzz")
	fails(t, err, "결정 ID")
	undone, err := h.ReviewUndo(decisions[0].ID)
	check(t, err)
	equal(t, undone.Kind, "approved")
	view, _ = h.Load(Scope{All: true})
	if view.find(notePath) != nil || view.find(memo.Path) == nil || !exists(h, "shared/notes/unrelated.md") {
		t.Fatal("undoing an approval removes the note and returns the memo")
	}
	_, err = h.ReviewUndo(decisions[0].ID)
	fails(t, err, "이미 번복한")
	decisions, _ = h.Decisions(10)
	equal(t, len(decisions), 3)
	equal(t, decisions[0].Kind, "undone")
	equal(t, decisions[1].Undone, true)

	rejection := decisions[2]
	write(t, h, notePath, note("다른 내용", "그 사이에 생긴 노트"))
	_, err = h.ReviewUndo(rejection.ID)
	fails(t, err, "검토를 기다리는 변경을 먼저")
	_, err = h.ReviewApprove([]string{notePath}, "")
	check(t, err)
	_, err = h.ReviewUndo(rejection.ID)
	fails(t, err, "번복할 수 없습니다")
	raw, _ := os.ReadFile(h.path(notePath))
	if !strings.Contains(string(raw), "그 사이에 생긴 노트") || strings.Contains(string(raw), "<<<<") {
		t.Fatalf("a failed undo leaves the documents as they were:\n%s", raw)
	}
	if pending, _ := h.Pending(); len(pending) != 1 {
		t.Fatalf("a failed undo leaves only the unrelated change pending: %v", pending)
	}
}

func TestTidyRefusesWhileChangesWait(t *testing.T) {
	h := testHome(t)
	_, _ = h.Memo("demo", "사실", "근거")
	write(t, h, "workspaces/demo/notes/direct.md", note("직접 쓴 노트", "본문"))
	_, err := h.TidyStart("demo")
	fails(t, err, "검토를 기다리는 변경이 1건")
	problems, err := h.Check(Scope{All: true})
	check(t, err)
	equal(t, len(problems), 0)
	approveAll(t, h)
	write(t, h, "workspaces/demo/notes/direct.md", "속성 없는 노트\n")
	approveAll(t, h)
	problems, _ = h.Check(Scope{All: true})
	equal(t, len(problems), 1)
}

func gitRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		check(t, writeFile(filepath.Join(dir, filepath.FromSlash(name)), content))
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "-A"}, {"commit", "-q", "-m", "first"}} {
		if _, _, err := runGit(dir, nil, args...); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func skillFile(name, description string) string {
	return "---\nname: " + name + "\ndescription: " + description + "\n---\n\n본문\n"
}

func linked(target, name string) bool {
	info, err := os.Lstat(filepath.Join(target, name))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		return false
	}
	_, err = os.Stat(filepath.Join(target, name, "SKILL.md"))
	return err == nil
}

func TestDefaultSkillTargets(t *testing.T) {
	if prev, ok := os.LookupEnv("CTM_SKILL_TARGETS"); ok {
		t.Cleanup(func() { _ = os.Setenv("CTM_SKILL_TARGETS", prev) })
		check(t, os.Unsetenv("CTM_SKILL_TARGETS"))
	}
	user, err := os.UserHomeDir()
	check(t, err)
	targets, err := skillTargets()
	check(t, err)
	want := []string{
		filepath.Join(user, ".agents", "skills"),
		filepath.Join(user, ".claude", "skills"),
		filepath.Join(user, ".gemini", "config", "skills"),
	}
	equal(t, strings.Join(targets, "\n"), strings.Join(want, "\n"))
}

func TestSkills(t *testing.T) {
	h := testHome(t)
	targets, _ := skillTargets()
	agents, claude, gemini := targets[0], targets[1], targets[2]
	_, err := h.SkillSync(false)
	check(t, err)
	if entries, _ := os.ReadDir(agents); len(entries) != 0 {
		t.Fatalf("nothing is exposed until a person turns a skill on: %v", entries)
	}

	_, err = h.SkillNew("Bad Name", "설명")
	fails(t, err, "스킬 이름")
	_, err = h.SkillNew("deploy", "배포 절차. 배포할 때 사용한다.")
	check(t, err)
	if pending, _ := h.Pending(); len(pending) != 0 {
		t.Fatalf("a skill created by a person needs no review: %v", pending)
	}
	_, err = h.SkillSet([]string{"deploy"}, true, false)
	check(t, err)
	if !linked(claude, "deploy") || !linked(gemini, "deploy") {
		t.Fatal("an enabled own skill is linked")
	}
	write(t, h, "skills/own/deploy/SKILL.md", skillFile("deploy", "에이전트가 고친 설명"))
	review, _ := h.Review()
	equal(t, len(review.Items), 1)
	equal(t, review.Items[0].Type, "skill")
	_, err = h.ReviewReject(nil, "")
	check(t, err)

	write(t, h, "skills/own/colon/SKILL.md", "---\nname: colon\ndescription: Shared language: terms to use\nkeep: true\n---\n")
	write(t, h, "skills/own/empty/SKILL.md", "---\nname: empty\n---\n")
	if sources, _ := h.Skills(); sources[0].Skills[0].Problem != "" || sources[0].Skills[0].Description != "Shared language: terms to use" || sources[0].Skills[2].Problem == "" {
		t.Fatalf("a colon in a description is read like agents read it; a missing one is a problem: %+v", sources[0].Skills)
	}
	_, err = h.SkillSet([]string{"own/empty"}, true, false)
	fails(t, err, "description이 없습니다")
	check(t, os.RemoveAll(h.path("skills/own/colon")))
	check(t, os.RemoveAll(h.path("skills/own/empty")))

	origin := gitRepo(t, map[string]string{
		"skills/engineering/tdd/SKILL.md":    skillFile("tdd", "테스트 먼저 작성한다."),
		"skills/engineering/deploy/SKILL.md": skillFile("deploy", "받아 온 배포 절차."),
		"README.md":                          "readme\n",
	})
	source, err := h.SkillAdd(origin, "pack")
	check(t, err)
	equal(t, len(source.Skills), 2)
	if linked(agents, "tdd") {
		t.Fatal("received skills stay off until turned on")
	}
	_, err = h.SkillAdd(origin, "pack")
	fails(t, err, "이미 있습니다")
	_, err = h.SkillSet([]string{"deploy"}, true, false)
	fails(t, err, "묶음 이름을 붙여")
	_, err = h.SkillSet([]string{"pack/deploy"}, true, false)
	fails(t, err, "같은 이름의 스킬이 둘")
	if sources, _ := h.Skills(); !sources[0].Skills[0].Enabled {
		t.Fatal("a failed change leaves the settings as they were")
	}

	check(t, os.MkdirAll(filepath.Join(agents, "tdd"), 0755))
	check(t, os.WriteFile(filepath.Join(agents, "tdd", "SKILL.md"), []byte("existing"), 0644))
	check(t, os.MkdirAll(filepath.Join(gemini, "tdd"), 0755))
	check(t, os.WriteFile(filepath.Join(gemini, "tdd", "SKILL.md"), []byte("existing-gemini"), 0644))
	_, err = h.SkillSet([]string{"pack/tdd"}, true, false)
	fails(t, err, "--replace")
	if linked(claude, "tdd") || linked(gemini, "tdd") {
		t.Fatal("a conflict must not leave the skill half enabled")
	}
	_, err = h.SkillSet([]string{"pack/*"}, false, false)
	check(t, err)
	_, err = h.SkillSet([]string{"pack/tdd"}, true, true)
	check(t, err)
	if !linked(agents, "tdd") || !linked(claude, "tdd") || !linked(gemini, "tdd") {
		t.Fatal("replace moves the existing folder aside and links the skill")
	}
	moved, _ := filepath.Glob(h.state("replaced/*-tdd/SKILL.md"))
	equal(t, len(moved), 2)
	geminiMoved, _ := filepath.Glob(h.state("replaced/*-.gemini-config-tdd/SKILL.md"))
	equal(t, len(geminiMoved), 1)

	check(t, writeFile(filepath.Join(origin, "skills/engineering/tdd/SKILL.md"), skillFile("tdd", "새 설명.")))
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "tdd 설명 변경"}} {
		_, _, err := runGit(origin, nil, args...)
		check(t, err)
	}
	updates, err := h.SkillFetch("pack")
	check(t, err)
	equal(t, len(updates), 1)
	equal(t, updates[0].Behind, 1)
	diff, err := h.SkillDiff("pack")
	check(t, err)
	if !strings.Contains(diff, "+description: 새 설명.") {
		t.Fatalf("update diff:\n%s", diff)
	}
	check(t, h.SkillResolve("pack", "dismiss"))
	if updates, _ = h.SkillUpdates(); len(updates) != 0 {
		t.Fatal("a skipped version is not offered again")
	}
	check(t, h.SkillResolve("pack", "apply"))
	if sources, _ := h.Skills(); sources[1].Skills[1].Description != "새 설명." {
		t.Fatalf("apply should bring the new version: %+v", sources[1].Skills)
	}

	write(t, h, "skills/vendor/pack/skills/engineering/tdd/SKILL.md", skillFile("tdd", "직접 고침"))
	if updates, _ = h.SkillUpdates(); len(updates) != 0 {
		t.Fatal("reading updates reuses the last check instead of running Git")
	}
	updates, _ = h.CheckSkillUpdates()
	equal(t, updates[0].Kind, "modified")
	if updates, _ = h.SkillUpdates(); len(updates) != 1 {
		t.Fatal("a check is kept for later reads")
	}
	fails(t, h.SkillResolve("pack", "apply"), "직접 수정")
	check(t, h.SkillResolve("pack", "restore"))
	if updates, _ = h.SkillUpdates(); len(updates) != 0 {
		t.Fatal("restore discards in-place edits")
	}

	dir, err := h.SkillFork("pack/tdd")
	check(t, err)
	equal(t, dir, h.path("skills/own/tdd"))
	destination, _ := os.Readlink(filepath.Join(claude, "tdd"))
	equal(t, destination, h.path("skills/own/tdd"))

	check(t, h.SkillRemove("pack"))
	if exists(h, "skills/vendor/pack") || !linked(agents, "tdd") || !linked(agents, "deploy") {
		t.Fatal("removing a source keeps own skills")
	}
	if changes, _ := h.status(); len(changes) != 0 {
		t.Fatalf("skill settings are recorded: %v", changes)
	}
}

func TestSkillLibraryFolders(t *testing.T) {
	h := testHome(t)
	targets, _ := skillTargets()
	claude := targets[1]
	_, err := h.SkillNew("deploy", "배포 절차. 배포할 때 사용한다.")
	check(t, err)
	write(t, h, "skills/own/deploy/references/steps.md", "# 단계\n")
	check(t, h.commit("참고 추가", "skills/own/deploy"))
	_, err = h.SkillSet([]string{"own/deploy"}, true, false)
	check(t, err)

	fails(t, h.SkillMkdir("skills/own/.hidden"), "폴더 이름")
	fails(t, h.SkillMkdir("skills/own/deploy/inner"), "내 스킬의 폴더")
	fails(t, h.SkillMkdir("skills/vendor/pack/x"), "내 스킬의 폴더")
	check(t, h.SkillMkdir("skills/own/운영"))
	fails(t, h.SkillMkdir("skills/own/운영"), "이미 있습니다")
	check(t, h.SkillMkdir("skills/own/운영/배포"))
	folders, _ := h.SkillFolders()
	equal(t, strings.Join(folders, ","), "skills/own,skills/own/운영,skills/own/운영/배포")

	_, err = h.SkillMove("skills/own/운영", "skills/own/운영/배포")
	fails(t, err, "그 안으로")
	_, err = h.SkillMove("skills/own/deploy/references", "skills/own/운영")
	fails(t, err, "스킬 안의 파일")
	_, err = h.SkillMove("skills/own/deploy", "skills/own")
	fails(t, err, "이미 그 폴더")
	write(t, h, "skills/own/deploy/SKILL.md", skillFile("deploy", "에이전트가 고친 설명"))
	_, err = h.SkillMove("skills/own/deploy", "skills/own/운영/배포")
	fails(t, err, "검토를 기다리는")
	_, err = h.ReviewReject(nil, "")
	check(t, err)

	moved, err := h.SkillMove("skills/own/deploy", "skills/own/운영/배포")
	check(t, err)
	equal(t, moved, "skills/own/운영/배포/deploy")
	if changes, _ := h.status(); len(changes) != 0 {
		t.Fatalf("a move made by a person is recorded at once: %v", changes)
	}
	destination, _ := os.Readlink(filepath.Join(claude, "deploy"))
	equal(t, destination, h.path(moved))
	sources, _ := h.Skills()
	if len(sources[0].Skills) != 1 || !sources[0].Skills[0].Enabled || sources[0].Skills[0].ID != "own/deploy" {
		t.Fatalf("a moved skill keeps its name and state: %+v", sources[0].Skills)
	}
	_, err = h.SkillNew("deploy", "또 다른 배포")
	fails(t, err, "이미 있습니다")
	fails(t, h.SkillRmdir("skills/own/운영"), "비어 있는 폴더만")
	_, err = h.SkillMove("skills/own/운영/배포", "skills/own")
	check(t, err)
	check(t, h.SkillRmdir("skills/own/운영"))
	fails(t, h.SkillRmdir("skills/own"), "지울 수 없습니다")

	origin := gitRepo(t, map[string]string{
		"skills/engineering/tdd/SKILL.md": skillFile("tdd", "테스트 먼저 작성한다."),
		"README.md":                       "readme\n",
		"image.bin":                       "a\x00b",
	})
	check(t, os.Symlink("/etc", filepath.Join(origin, "outside")))
	for _, args := range [][]string{{"add", "-A"}, {"commit", "-q", "-m", "link"}} {
		_, _, err := runGit(origin, nil, args...)
		check(t, err)
	}
	_, err = h.SkillAdd(origin, "pack")
	check(t, err)
	_, err = h.SkillSet([]string{"pack/tdd"}, true, false)
	check(t, err)

	library, err := h.SkillBrowse("skills")
	check(t, err)
	equal(t, len(library.Entries), 2)
	equal(t, library.Entries[1].Kind, "source")
	equal(t, library.Entries[1].Enabled, 1)
	folder, err := h.SkillBrowse("skills/vendor/pack")
	check(t, err)
	names := []string{}
	for _, entry := range folder.Entries {
		names = append(names, entry.Kind+":"+entry.Name)
	}
	equal(t, strings.Join(names, ","), "folder:skills,file:image.bin,file:README.md")
	equal(t, folder.Entries[0].Skills, 1)
	skill, err := h.SkillBrowse("skills/vendor/pack/skills/engineering/tdd")
	check(t, err)
	if skill.Skill == nil || !skill.Skill.Enabled || skill.Own {
		t.Fatalf("a skill folder carries the skill: %+v", skill)
	}
	file, err := h.ReadSkillFile("skills/vendor/pack/skills/engineering/tdd/SKILL.md")
	check(t, err)
	if !strings.Contains(file.Content, "테스트 먼저") {
		t.Fatalf("skill file: %+v", file)
	}
	file, err = h.ReadSkillFile("skills/vendor/pack/image.bin")
	check(t, err)
	equal(t, file.Binary, true)
	for _, bad := range []string{"skills/vendor/pack/outside/hostname", "skills/vendor/pack/../../.git/config", "skills/vendor/pack/.git/config", "shared/notes/a.md"} {
		if _, err := h.ReadSkillFile(bad); err == nil {
			t.Fatalf("%s must not be readable", bad)
		}
	}
	_, err = h.SkillMove("skills/vendor/pack/skills", "skills/own")
	fails(t, err, "내 스킬이나")
}

func TestWeb(t *testing.T) {
	h := testHome(t)
	memo, _ := h.Memo("demo", "웹에서 볼 메모", "근거")
	write(t, h, "workspaces/demo/notes/a.md", note("웹 노트", "# 제목\n\n본문"))
	server := httptest.NewServer(&Web{Home: h})
	defer server.Close()
	call := func(method, path, body string, header bool) (int, map[string]any) {
		request, _ := http.NewRequest(method, server.URL+path, strings.NewReader(body))
		if header {
			request.Header.Set("X-CTM", "1")
		}
		response, err := http.DefaultClient.Do(request)
		check(t, err)
		defer response.Body.Close()
		value := map[string]any{}
		_ = json.NewDecoder(response.Body).Decode(&value)
		return response.StatusCode, value
	}
	status, overview := call("GET", "/api/overview", "", false)
	equal(t, status, 200)
	equal(t, overview["review"].(float64), 1)
	status, _ = call("POST", "/api/review-approve", `{"paths":[]}`, false)
	equal(t, status, 403)
	status, _ = call("GET", "/api/doc?path=workspaces/demo/notes/a.md", "", false)
	equal(t, status, 404)
	status, result := call("POST", "/api/review-approve", `{"paths":[]}`, true)
	equal(t, status, 200)
	equal(t, result["count"].(float64), 1)
	status, doc := call("GET", "/api/doc?path=workspaces/demo/notes/a.md", "", false)
	equal(t, status, 200)
	if !strings.Contains(doc["html"].(string), "<h1>제목</h1>") {
		t.Fatalf("rendered note: %v", doc["html"])
	}
	body, _ := json.Marshal(map[string]string{"path": "workspaces/demo/notes/a.md", "content": note("웹 노트", "고친 본문"), "base": doc["source"].(string)})
	status, _ = call("POST", "/api/doc", string(body), true)
	equal(t, status, 200)
	if pending, _ := h.Pending(); len(pending) != 0 {
		t.Fatal("an edit made in the viewer is approved by the person making it")
	}
	status, _ = call("POST", "/api/doc", string(body), true)
	equal(t, status, 409)
	status, space := call("GET", "/api/space?id=demo", "", false)
	equal(t, status, 200)
	equal(t, len(space["memos"].([]any)), 1)
	status, _ = call("POST", "/api/doc-delete", fmt.Sprintf(`{"path":%q}`, memo.Path), true)
	equal(t, status, 200)
	if exists(h, memo.Path) {
		t.Fatal("delete removes the document")
	}
	status, search := call("GET", "/api/search?q=고친", "", false)
	equal(t, status, 200)
	equal(t, len(search["items"].([]any)), 1)
	status, _ = call("GET", "/", "", false)
	equal(t, status, 200)

	_, err := h.SkillNew("deploy", "배포 절차. 배포할 때 사용한다.")
	check(t, err)
	status, library := call("GET", "/api/skill-browse", "", false)
	equal(t, status, 200)
	equal(t, len(library["entries"].([]any)), 1)
	status, file := call("GET", "/api/skill-file?path=skills/own/deploy/SKILL.md", "", false)
	equal(t, status, 200)
	equal(t, file["meta"].([]any)[0].(map[string]any)["key"].(string), "name")
	status, _ = call("POST", "/api/skill-mkdir", `{"path":"skills/own/ops"}`, true)
	equal(t, status, 200)
	status, result = call("POST", "/api/skill-move", `{"from":"skills/own/deploy","to":"skills/own/ops"}`, true)
	equal(t, status, 200)
	equal(t, result["path"].(string), "skills/own/ops/deploy")
	status, _ = call("GET", "/api/skill-file?path=skills/own/deploy/SKILL.md", "", false)
	equal(t, status, 404)
}
