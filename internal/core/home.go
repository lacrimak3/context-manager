package core

import (
	"fmt"
	"sort"

	"ctm/internal/okf"
	"ctm/internal/store"
	"go.yaml.in/yaml/v3"
)

const (
	Version               = "0.3.0"
	OKFVersion            = okf.Version
	KnowledgeRoot         = store.KnowledgeRoot
	DefaultSearchLimit    = store.DefaultSearchLimit
	TrustUnverified       = okf.TrustUnverified
	TrustMachineConfirmed = okf.TrustMachineConfirmed
	TrustHumanReviewed    = okf.TrustHumanReviewed
)

var (
	errf           = fmt.Errorf
	ErrNotFound    = store.ErrNotFound
	ErrInvalidPath = store.ErrInvalidPath
	ErrConflict    = store.ErrConflict
)

type (
	ConflictError   = store.ConflictError
	Scope           = store.Scope
	ActorTime       = okf.ActorTime
	SourceRef       = okf.SourceRef
	ValidationIssue = okf.Issue
	CommitEntry     = store.CommitEntry
	SearchOptions   = store.SearchOptions
	SearchResult    = store.SearchResult
	ParsedSearch    = store.ParsedSearch
	SuggestItem     = store.SuggestItem
	SuggestOptions  = store.SuggestOptions
	Hit             = store.Hit
	ListOptions     = store.ListOptions
	FolderEntry     = store.FolderEntry
	TreeNode        = store.TreeNode
	Optional[T any] = store.Optional[T]
)

func Some[T any](v T) Optional[T]         { return store.Some(v) }
func ValidateWorkspace(name string) error { return store.ValidateWorkspace(name) }
func ParseScope(text string) (Scope, error) {
	return store.ParseScope(text)
}
func ParseSpace(text string) (string, error) { return store.ParseSpace(text) }
func SpaceName(space string) string          { return store.SpaceName(space) }
func SpaceRoot(space string) string          { return store.SpaceRoot(space) }
func TrustBadge(trust string, demoted, stale bool) string {
	return okf.TrustBadge(trust, demoted, stale)
}

var (
	runGit           = store.RunGit
	writeFile        = store.WriteFile
	expandHome       = store.ExpandHome
	splitFrontmatter = store.SplitFrontmatter
	parseMeta        = store.ParseMeta
	metaText         = store.MetaText
	shorten          = store.Shorten
	cleanRelative    = store.CleanRelative
	isMarkdown       = store.IsMarkdown
	locate           = store.Locate
	isReservedOKF    = store.IsReservedIndex
	documentPath     = store.DocumentPath
)

func contains(items []string, value string) bool {
	for _, item := range items {
		if item == value {
			return true
		}
	}
	return false
}

func appendUnique(items []string, value string) []string {
	if contains(items, value) {
		return items
	}
	return append(items, value)
}

func header(fields ...[2]string) string {
	node := &yaml.Node{Kind: yaml.MappingNode}
	for _, field := range fields {
		value := &yaml.Node{}
		value.SetString(field[1])
		node.Content = append(node.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: field[0]}, value)
	}
	encoded, _ := yaml.Marshal(node)
	return "---\n" + string(encoded) + "---\n"
}

type Home struct {
	Dir     string
	Plugins *Registry
}

func (h Home) WithPlugins(reg *Registry) Home {
	h.Plugins = reg
	return h
}

func (h Home) Store() store.Store {
	return store.Store{Dir: h.Dir}
}

func Discover(explicit string) (Home, error) {
	s, err := store.Discover(explicit)
	return Home{Dir: s.Dir}, err
}

func (h Home) path(rel string) string   { return h.Store().Path(rel) }
func (h Home) state(name string) string { return h.Store().State(name) }
func (h Home) Lock() (func(), error)    { return h.Store().Lock() }
func (h Home) git(input []byte, args ...string) (string, error) {
	return h.Store().Git(input, args...)
}
func (h Home) commit(message string, paths ...string) error {
	return h.Store().Commit(message, paths...)
}
func (h Home) Pending(paths ...string) ([]store.Change, error) {
	all, err := h.Store().Status(paths...)
	if err != nil {
		return nil, err
	}
	out := []store.Change{}
	for _, change := range all {
		if cleanRelative(change.Path) && len(change.Path) > len("skills/own/") && change.Path[:len("skills/own/")] == "skills/own/" {
			out = append(out, change)
		}
	}
	return out, nil
}
func (h Home) Revision() string              { return h.Store().Revision() }
func (h Home) Workspaces() ([]string, error) { return h.Store().Workspaces() }

func (h Home) Open() error {
	return h.Store().Open(func(s store.Store) error {
		rootIndex := KnowledgeRoot + "/index.md"
		if err := writeFile(s.Path(rootIndex), okf.RenderRootIndex("", nil)); err != nil {
			return err
		}
		sharedIndex := KnowledgeRoot + "/shared/index.md"
		return writeFile(s.Path(sharedIndex), okf.RenderDirIndex("Shared", nil, nil))
	})
}

func (h Home) ensureSpace(space string) error {
	return h.Store().EnsureSpace(space)
}

func (h Home) Info() map[string]any {
	return map[string]any{
		"version":     Version,
		"okf_version": OKFVersion,
		"home":        h.Dir,
		"knowledge":   h.path(KnowledgeRoot),
		"shared":      h.path(KnowledgeRoot + "/shared"),
		"workspaces":  h.path(KnowledgeRoot + "/workspaces"),
		"skills":      h.path("skills"),
	}
}

func sortIssues(issues []ValidationIssue) {
	sort.Slice(issues, func(i, j int) bool {
		if issues[i].Severity != issues[j].Severity {
			return issues[i].Severity == "error"
		}
		if issues[i].Path != issues[j].Path {
			return issues[i].Path < issues[j].Path
		}
		return issues[i].Code < issues[j].Code
	})
}
