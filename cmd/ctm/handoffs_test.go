package main

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func checkHandoffProcesses(t *testing.T, f cliFixture, memory string) string {
	t.Helper()
	data := map[string]any{
		"title":      "검색 [정렬] 인계",
		"request":    "동점 순서만 수정한다. 배포는 승인되지 않았다.",
		"current":    "수정은 반영했고 경계 조건은 아직 확인하지 않았다.",
		"decisions":  []string{"기존 정렬 기준은 유지한다."},
		"blockers":   []string{},
		"remaining":  []string{"동점 결과를 검증한다."},
		"next":       "동점 입력으로 실행하고 실제 순서를 확인한다.",
		"references": []string{},
	}
	payload := func() string {
		t.Helper()
		encoded, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded)
	}
	contextPath := "workspaces/gamma/context.md"
	original := f.command(t, 0, "read", "--scope", "gamma", contextPath)
	original += "\n## 사용자 메모\n\n직접 편집한 내용을 보존한다.\n"
	writeFixture(t, memory, contextPath, original)
	f.json(t, "refresh")
	tasks := f.json(t, "task", "list", "--scope", "gamma")
	documents := f.json(t, "list", "--scope", "gamma")
	for _, target := range []string{"", " \t "} {
		f.command(t, 2, "handoff", "save", target, "--scope", "gamma", "--data", payload())
		f.command(t, 2, "handoff", "close", target, "--scope", "gamma")
	}
	f.command(t, 2, "handoff", "save", "--from", contextPath, "--scope", "gamma", "--data", payload())
	if !reflect.DeepEqual(documents, f.json(t, "list", "--scope", "gamma")) ||
		f.command(t, 0, "read", "--scope", "gamma", contextPath) != original {
		t.Fatal("invalid document arguments changed workspace memory")
	}
	first := object(t, f.json(t, "handoff", "save", "--scope", "gamma", "--data", payload()))
	firstPath := first["path"].(string)

	inherited := f
	inherited.env = environment(f.env, "CTM_SCOPE", "gamma")
	data["title"] = "배포 구성 검토"
	data["request"] = "대안 비교만 요청받았다. 적용은 승인되지 않았다."
	data["next"] = "비용 차이를 사용자에게 설명한다."
	second := object(t, inherited.json(t, "handoff", "save", "--data", payload()))
	secondPath := second["path"].(string)
	linked := func(path string) bool {
		t.Helper()
		for _, value := range list(t, f.json(t, "links", "--scope", "gamma", contextPath)) {
			resolution := object(t, object(t, value)["resolution"])
			if resolution["status"] == "resolved" && resolution["path"] == path {
				return true
			}
		}
		return false
	}
	if firstPath == secondPath || !linked(firstPath) || !linked(secondPath) {
		t.Fatal("distinct handoffs were not independently discoverable")
	}
	context := f.command(t, 0, "read", "--scope", "gamma", contextPath)
	if !strings.HasPrefix(context, original) {
		t.Fatal("save lost a direct context edit or the existing entry guidance")
	}
	inherited.command(t, 1, "handoff", "save", firstPath, "--scope", "beta", "--data", payload())
	data["title"] = "검색 정렬 재검증"
	data["request"] = "동점 순서만 수정한다. 배포는 승인되지 않았다."
	data["next"] = "동점 결과를 재검증하고 차이를 보고한다."
	firstFilename := filepath.Base(firstPath)
	resolved := object(t, f.json(t, "resolve", firstFilename, "--scope", "gamma"))
	if resolved["path"] != firstPath {
		t.Fatal("filename did not resolve to the saved handoff")
	}
	updated := object(t, f.json(t, "handoff", "save", firstFilename, "--scope", "gamma", "--data", payload()))
	if updated["path"] != firstPath || !linked(secondPath) {
		t.Fatal("updating a handoff changed identity or hid another handoff")
	}
	relativeTarget, err := filepath.Rel(filepath.Dir(contextPath), firstPath)
	if err != nil {
		t.Fatal(err)
	}
	relativeTarget = "./" + filepath.ToSlash(relativeTarget)
	resolved = object(t, f.json(t, "resolve", relativeTarget, "--from", contextPath, "--scope", "gamma"))
	if resolved["path"] != firstPath {
		t.Fatal("relative reference did not resolve to the saved handoff")
	}
	data["current"] = "파일 이름으로 수정한 기록을 기준 문서의 상대 링크로 다시 저장했다."
	updated = object(t, inherited.json(t, "handoff", "save", relativeTarget, "--from", contextPath, "--data", payload()))
	if updated["path"] != resolved["path"] || !linked(firstPath) || !linked(secondPath) {
		t.Fatal("relative update did not preserve the resolved document and active entries")
	}
	if !strings.Contains(f.command(t, 0, "read", relativeTarget, "--from", contextPath, "--scope", "gamma"), data["current"].(string)) {
		t.Fatal("relative update did not change the document selected by read")
	}
	beforeInvalid := f.command(t, 0, "read", "--scope", "gamma", contextPath)
	delete(data, "request")
	f.command(t, 1, "handoff", "save", "--scope", "gamma", "--data", payload())
	if f.command(t, 0, "read", "--scope", "gamma", contextPath) != beforeInvalid {
		t.Fatal("invalid input mutated context")
	}
	closed := object(t, f.json(t, "handoff", "close", relativeTarget, "--from", contextPath, "--scope", "gamma"))
	if closed["status"] != "closed" || linked(firstPath) || !linked(secondPath) {
		t.Fatal("close did not selectively remove the active handoff entry")
	}
	preserved := f.command(t, 0, "read", "--scope", "gamma", firstPath)
	if !strings.Contains(preserved, "배포는 승인되지 않았다") || !strings.Contains(preserved, "동점 결과를 재검증하고 차이를 보고한다") {
		t.Fatal("close discarded the authorization scope or next action")
	}
	data["request"] = "종료된 인계를 다시 열지 않는다."
	f.command(t, 1, "handoff", "save", firstPath, "--scope", "gamma", "--data", payload())
	if !reflect.DeepEqual(tasks, f.json(t, "task", "list", "--scope", "gamma")) {
		t.Fatal("handoff lifecycle changed the independent task board")
	}
	return secondPath
}
