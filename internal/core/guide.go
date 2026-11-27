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

func Setup() string { return Guide("setup", "") }
