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

type HelpPage struct {
	Command string `json:"command"`
	Title   string `json:"title,omitempty"`
	Group   string `json:"group,omitempty"`
	Parent  string `json:"parent,omitempty"`
	Plugin  string `json:"plugin,omitempty"`
	Guide   string `json:"-"`
	Content string `json:"content"`
}

type BuiltinGuidesResult struct {
	Setup          string `json:"setup"`
	SetupGlobal    string `json:"setup_global"`
	SetupWorkspace string `json:"setup_workspace"`
	StartGuide     string `json:"start_guide"`
	CorrectGuide   string `json:"correct_guide"`
	DistillGuide   string `json:"distill_guide"`
	CurateGuide    string `json:"curate_guide"`
}

func (h Home) BuiltinGuides(workspace string) BuiltinGuidesResult {
	return BuiltinGuidesResult{
		Setup:          Setup(),
		SetupGlobal:    SetupGlobal(),
		SetupWorkspace: SetupWorkspace(),
		StartGuide:     Guide("start", workspace),
		CorrectGuide:   CorrectGuide(workspace),
		DistillGuide:   DistillGuide(workspace),
		CurateGuide:    CurateGuide(workspace),
	}
}
