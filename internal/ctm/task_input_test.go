package ctm

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTaskCheckpointPreservesContextAndExplicitDelegation(t *testing.T) {
	l := testLayout(t)
	writeTest(t, l, "workspaces/alpha/context.md", contextTemplate)
	writeTest(t, l, "workspaces/alpha/decision.md", "# 결정\n승인된 범위.\n")
	path := "workspaces/alpha/tasks/resume.md"
	original := taskSource("resume", "todo", "high", "manual") + "\n## 결과\n아직 검증 전.\n\n## 사용자 메모\n이  공백은 보존한다.\n"
	original = strings.Replace(original, "status: todo", "aliases: [중단한 작업]\ncustom: keep\nstatus: todo", 1)
	writeTest(t, l, path, original)
	m := openTest(t, l)
	// The edit must use the latest file, not overwrite it with a stale snapshot.
	latest := strings.Replace(original, "이  공백은 보존한다.", "외부에서 고친  메모.", 1)
	latest = strings.ReplaceAll(latest, "\n", "\r\n")
	writeTest(t, l, path, latest)
	updated, err := m.UpdateTask("alpha", "resume", json.RawMessage(`{"current":"정렬 조건 반영 완료.","next":"동점 순서를 검증한다.","remaining":["동점 검증","결과 보고"],"blockers":[]}`))
	check(t, err)
	doc := updated.(Object)
	content := doc["content"].(string)
	for _, preserved := range []string{"문맥을 이어갈 수 있다.", "[결정](../decision.md)", "아직 검증 전.", "외부에서 고친  메모.\r\n"} {
		if !strings.Contains(content, preserved) {
			t.Fatalf("checkpoint lost untouched content %q: %s", preserved, content)
		}
	}
	if strings.Contains(content, "다음은 한글 문맥") || !strings.Contains(content, "동점 순서를 검증한다.") {
		t.Fatalf("checkpoint did not replace the selected sections: %s", content)
	}
	if strings.Contains(strings.ReplaceAll(content, "\r\n", ""), "\n") {
		t.Fatal("checkpoint introduced mixed line endings")
	}
	var metadata Object
	check(t, decodeJSON(doc["metadata"].(json.RawMessage), &metadata))
	equal(t, metadata["id"], "resume")
	equal(t, metadata["custom"], "keep")
	next := func() Object { return execute(t, m, Query{Kind: "TaskNext"}, "alpha").(Object) }
	equal(t, next()["state"], "none")
	_, err = m.UpdateTask("alpha", path, json.RawMessage(`{"title":"정렬 검증 재개","status":"doing","execution":"auto"}`))
	check(t, err)
	resumed := next()
	equal(t, resumed["state"], "resume")
	equal(t, resumed["task"].(*Task).ID, "resume")
	equal(t, resumed["task"].(*Task).Title, "정렬 검증 재개")
	resolved := execute(t, m, Query{Kind: "Resolve", Target: "중단한 작업"}, "alpha").(Resolution)
	equal(t, resolved.Path, ptr(path))
	if !strings.Contains(resumed["document"].(Object)["content"].(string), "동점 순서를 검증한다.") {
		t.Fatal("next omitted the saved checkpoint")
	}
	_, err = m.UpdateTask("alpha", "resume", json.RawMessage(`{"status":"done","result":"동점 순서 검증 통과."}`))
	check(t, err)
	equal(t, next()["state"], "none")
	context, err := os.ReadFile(filepath.Join(l.Home, "workspaces/alpha/context.md"))
	check(t, err)
	equal(t, string(context), contextTemplate)
}

func TestTaskStructuredInputRejectsWithoutMutation(t *testing.T) {
	l := testLayout(t)
	path := "workspaces/alpha/tasks/a.md"
	original := taskSource("a", "doing", "normal", "auto")
	writeTest(t, l, path, original)
	m := openTest(t, l)
	for _, raw := range []string{
		`{}`, `null`, `[]`, `{"next":null}`, `{"remaining":[null]}`,
		`{"next":7}`, `{"remaining":"text"}`, `{"remaining":[""]}`,
		`{"status":"active"}`, `{"execution":"yes"}`, `{"priority":"urgent"}`,
		`{"id":"changed"}`, `{"unknown":"x"}`, `{"Next":"x"}`,
		`{"next":"a","next":"b"}`, `{"title":""}`, `{"title":"bad\nline"}`,
		`{"next":"x"} {"next":"y"}`, `{"next":`,
	} {
		t.Run(raw, func(t *testing.T) {
			if _, err := m.UpdateTask("alpha", "a", json.RawMessage(raw)); err == nil {
				t.Fatalf("accepted invalid checkpoint %s", raw)
			}
			if _, err := m.CreateTask("alpha", "Invalid", json.RawMessage(raw)); err == nil {
				t.Fatalf("created task with invalid input %s", raw)
			}
			content, err := os.ReadFile(filepath.Join(l.Home, path))
			check(t, err)
			equal(t, string(content), original)
			items, err := m.files.List("workspaces/alpha/tasks")
			check(t, err)
			equal(t, len(items), 1)
		})
	}
	writeTest(t, l, "workspaces/beta/tasks/a.md", original)
	_, err := m.Refresh()
	check(t, err)
	if _, err := m.UpdateTask("alpha", "workspaces/beta/tasks/a.md", json.RawMessage(`{"next":"wrong workspace"}`)); err == nil {
		t.Fatal("update crossed workspace boundary")
	}
	writeTest(t, l, "workspaces/alpha/tasks/duplicate.md", original)
	_, err = m.Refresh()
	check(t, err)
	if _, err := m.UpdateTask("alpha", "a", json.RawMessage(`{"next":"ambiguous"}`)); err == nil {
		t.Fatal("update selected a duplicate ID")
	}
}

func TestTaskSectionUpdatesRespectMarkdownStructure(t *testing.T) {
	l := testLayout(t)
	path := "workspaces/alpha/tasks/a.md"
	source := "---\nkind: task\nid: a\ntitle: A\nstatus: todo\n---\n# A\n\n## 진행과 다음 행동\nOld progress.\n\n> ## 다음 행동\n> Quoted example, not a task section.\n\n### 세부 단계\nOld detail.\n\n## 사용자 메모\n```md\n## 다음 행동\nKeep this example.\n```\n"
	writeTest(t, l, path, source)
	m := openTest(t, l)
	value, err := m.UpdateTask("alpha", "a", json.RawMessage(`{"current":"New progress.","next":"Review the diff."}`))
	check(t, err)
	content := value.(Object)["content"].(string)
	if strings.Contains(content, "Old detail.") || strings.Contains(content, "Quoted example") {
		t.Fatalf("section replacement left nested content behind: %s", content)
	}
	if !strings.Contains(content, "## 사용자 메모\n```md\n## 다음 행동\nKeep this example.\n```\n") || !strings.Contains(content, "Review the diff.") {
		t.Fatalf("update damaged an unrelated example or hid the next action: %s", content)
	}
	// An ambiguous managed section must never be silently chosen or duplicated.
	duplicated := content + "\n## 다음 행동\nOther action.\n"
	writeTest(t, l, path, duplicated)
	if _, err := m.UpdateTask("alpha", "a", json.RawMessage(`{"next":"Ambiguous replacement."}`)); err == nil {
		t.Fatal("accepted duplicate next-action sections")
	}
	stored, err := os.ReadFile(filepath.Join(l.Home, path))
	check(t, err)
	equal(t, string(stored), duplicated)
}
