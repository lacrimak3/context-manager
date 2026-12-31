package core

import (
	"embed"
	"strings"
)

//go:embed builtin
var builtin embed.FS

func Guide(name, workspace string) string {
	raw, _ := builtin.ReadFile("builtin/" + name + ".md")
	if workspace == "" {
		workspace = "<워크스페이스>"
	}
	return strings.ReplaceAll(string(raw), "<WS>", workspace)
}

func SetupGlobal() string                  { return Guide("setup-global", "") }
func SetupWorkspace() string               { return Guide("setup-workspace", "") }
func DistillGuide(workspace string) string { return Guide("distill", workspace) }
func CurateGuide(workspace string) string  { return Guide("curate", workspace) }
func CorrectGuide(workspace string) string { return Guide("correct", workspace) }

func Setup() string {
	return strings.TrimSpace(SetupGlobal()) + "\n\n---\n\n" + strings.TrimSpace(SetupWorkspace()) + "\n"
}
