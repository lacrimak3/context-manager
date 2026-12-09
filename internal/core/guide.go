package core

import (
	"embed"
	"strings"
)

//go:embed builtin
var builtin embed.FS

type BuiltinGuide struct {
	Name        string
	URI         string
	Title       string
	Description string
}

var authoringGuides = []BuiltinGuide{
	{
		Name:        "spec-guide",
		URI:         "ctm:///guides/spec.md",
		Title:       "스펙 작성 기준",
		Description: "스펙 문서의 요구사항·설계 결정·검증 기준 작성 밀도와 체크리스트",
	},
	{
		Name:        "task-guide",
		URI:         "ctm:///guides/task.md",
		Title:       "작업 분할 및 작성 기준",
		Description: "수직 슬라이스 분할 점검, 목표·완료 조건·다음 행동 작성 밀도와 체크리스트",
	},
}

func Guide(name, workspace string) string {
	raw, _ := builtin.ReadFile("builtin/" + name + ".md")
	if workspace == "" {
		workspace = "<워크스페이스>"
	}
	return strings.ReplaceAll(string(raw), "<WS>", workspace)
}

func BuiltinGuides() []BuiltinGuide {
	out := make([]BuiltinGuide, len(authoringGuides))
	copy(out, authoringGuides)
	return out
}

func GuideByURI(uri string) (string, bool) {
	for _, g := range authoringGuides {
		if g.URI == uri {
			return Guide(g.Name, ""), true
		}
	}
	return "", false
}

func SetupGlobal() string    { return Guide("setup-global", "") }
func SetupWorkspace() string { return Guide("setup-workspace", "") }

func Setup() string {
	return strings.TrimSpace(SetupGlobal()) + "\n\n---\n\n" + strings.TrimSpace(SetupWorkspace()) + "\n"
}
