package core

import (
	"errors"
	"strings"
)

var ErrWriteBlocked = errors.New("플러그인 검사에서 저장이 차단되었습니다")

type WriteBlockedError struct {
	Path   string            `json:"path"`
	Issues []ValidationIssue `json:"issues"`
}

func (e *WriteBlockedError) Error() string {
	lines := make([]string, 0, len(e.Issues))
	for _, iss := range e.Issues {
		lines = append(lines, "- "+iss.Message)
	}
	if len(lines) == 0 {
		return ErrWriteBlocked.Error()
	}
	return ErrWriteBlocked.Error() + ":\n" + strings.Join(lines, "\n")
}

func (e *WriteBlockedError) Unwrap() error {
	return ErrWriteBlocked
}

type GuideDoc struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
	Content     string `json:"content,omitempty"`
}

type InspectResult struct {
	Plugin  string `json:"plugin"`
	Summary string `json:"summary,omitempty"`
	Data    any    `json:"data,omitempty"`
}

type WebRequest struct {
	Method string
	Action string
	Query  func(string) string
	Body   []byte
}

type Plugin interface {
	Name() string
	Match(doc *Doc) bool
	Guide() GuideDoc
	Inspect(doc *Doc, all []*Doc) *InspectResult
	Validate(doc *Doc, all []*Doc) []ValidationIssue
}

type WriteChecker interface {
	CheckWrite(prev, next *Doc, all []*Doc) []ValidationIssue
}

type WebPlugin interface {
	HandleWeb(h Home, req WebRequest) (any, error)
}

type Registry struct {
	plugins []Plugin
}

func NewRegistry(plugins ...Plugin) *Registry {
	r := &Registry{}
	for _, p := range plugins {
		r.Register(p)
	}
	return r
}

func (r *Registry) Register(p Plugin) {
	if r == nil || p == nil {
		return
	}
	r.plugins = append(r.plugins, p)
}

func (r *Registry) Plugins() []Plugin {
	if r == nil {
		return nil
	}
	out := make([]Plugin, len(r.plugins))
	copy(out, r.plugins)
	return out
}

func (r *Registry) ByName(name string) Plugin {
	if r == nil {
		return nil
	}
	for _, p := range r.plugins {
		if p.Name() == name {
			return p
		}
	}
	return nil
}

func (r *Registry) Match(doc *Doc) []Plugin {
	if r == nil || doc == nil {
		return nil
	}
	out := []Plugin{}
	for _, p := range r.plugins {
		if p.Match(doc) {
			out = append(out, p)
		}
	}
	return out
}

func (r *Registry) Guides() []GuideDoc {
	if r == nil {
		return []GuideDoc{}
	}
	out := make([]GuideDoc, 0, len(r.plugins))
	for _, p := range r.plugins {
		g := p.Guide()
		if g.Name == "" {
			g.Name = p.Name()
		}
		if g.Content != "" || g.Title != "" {
			out = append(out, g)
		}
	}
	return out
}

func (r *Registry) Guide(name string) (GuideDoc, bool) {
	if r == nil {
		return GuideDoc{}, false
	}
	for _, g := range r.Guides() {
		if g.Name == name {
			return g, true
		}
	}
	return GuideDoc{}, false
}

func (r *Registry) Inspect(doc *Doc, all []*Doc) []InspectResult {
	if r == nil || doc == nil {
		return nil
	}
	out := []InspectResult{}
	for _, p := range r.Match(doc) {
		if res := p.Inspect(doc, all); res != nil {
			if res.Plugin == "" {
				res.Plugin = p.Name()
			}
			out = append(out, *res)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func (r *Registry) CheckWrite(prev, next *Doc, all []*Doc) []ValidationIssue {
	if r == nil || next == nil {
		return nil
	}
	matched := []WriteChecker{}
	for _, p := range r.plugins {
		if wc, ok := p.(WriteChecker); ok && (p.Match(next) || (prev != nil && p.Match(prev))) {
			matched = append(matched, wc)
		}
	}
	if len(matched) == 0 {
		return nil
	}
	out := []ValidationIssue{}
	for _, wc := range matched {
		out = append(out, wc.CheckWrite(prev, next, all)...)
	}
	return out
}

func (r *Registry) Validate(all []*Doc) []ValidationIssue {
	if r == nil {
		return nil
	}
	out := []ValidationIssue{}
	for _, doc := range all {
		for _, p := range r.Match(doc) {
			out = append(out, p.Validate(doc, all)...)
		}
	}
	return out
}
