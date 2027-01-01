package host

import (
	"encoding/json"

	"ctm/internal/core"
	"ctm/internal/protocol"
)

func toProtocolDoc(d *core.Doc) *protocol.Doc {
	if d == nil {
		return nil
	}
	var gen *protocol.ActorTime
	if d.Generated != nil {
		gen = &protocol.ActorTime{By: d.Generated.By, At: d.Generated.At}
	}
	ver := make([]protocol.ActorTime, len(d.Verified))
	for i, v := range d.Verified {
		ver[i] = protocol.ActorTime{By: v.By, At: v.At}
	}
	sources := make([]protocol.SourceRef, len(d.Sources))
	for i, s := range d.Sources {
		sources[i] = protocol.SourceRef{
			ID:           s.ID,
			Title:        s.Title,
			Resource:     s.Resource,
			LastModified: s.LastModified,
			Author:       s.Author,
		}
	}
	warnings := toProtocolIssues(d.Warnings)
	return &protocol.Doc{
		Path:         d.Path,
		Space:        d.Space,
		IsIndex:      d.IsIndex,
		Title:        d.Title,
		Links:        d.Links,
		Meta:         d.Meta,
		Lines:        d.Lines,
		Base:         d.Base,
		MetaErr:      d.MetaErr,
		Type:         d.Type,
		Description:  d.Description,
		Tags:         d.Tags,
		Resource:     d.Resource,
		Status:       d.Status,
		StaleAfter:   d.StaleAfter,
		SupersededBy: d.SupersededBy,
		Generated:    gen,
		Verified:     ver,
		Sources:      sources,
		Trust:        d.Trust,
		Demoted:      d.Demoted,
		Stale:        d.Stale,
		Warnings:     warnings,
		Source:       d.Source,
		Body:         d.Body,
	}
}

func toProtocolIssues(in []core.ValidationIssue) []protocol.ValidationIssue {
	if len(in) == 0 {
		return nil
	}
	out := make([]protocol.ValidationIssue, len(in))
	for i, iss := range in {
		out[i] = protocol.ValidationIssue{
			Path:     iss.Path,
			Code:     iss.Code,
			Severity: iss.Severity,
			Message:  iss.Message,
		}
	}
	return out
}

func toCoreScope(s protocol.Scope) core.Scope {
	return core.Scope{All: s.All, Spaces: s.Spaces}
}

func toCoreOpt[T any](o protocol.Optional[T]) core.Optional[T] {
	return core.Optional[T]{Set: o.Set, Value: o.Value}
}

func toCoreDocInput(in protocol.DocInput) core.DocInput {
	out := core.DocInput{
		Type:        toCoreOpt(in.Type),
		Title:       toCoreOpt(in.Title),
		Description: toCoreOpt(in.Description),
		Body:        toCoreOpt(in.Body),
		Tags:        toCoreOpt(in.Tags),
		Resource:    toCoreOpt(in.Resource),
		Status:      toCoreOpt(in.Status),
		StaleAfter:  toCoreOpt(in.StaleAfter),
		Meta:        in.Meta,
		UnsetMeta:   in.UnsetMeta,
		By:          in.By,
		Verify:      in.Verify,
		Base:        in.Base,
		Force:       in.Force,
	}
	if in.Sources.Set {
		refs := make([]core.SourceRef, len(in.Sources.Value))
		for i, s := range in.Sources.Value {
			refs[i] = core.SourceRef{
				ID:           s.ID,
				Title:        s.Title,
				Resource:     s.Resource,
				LastModified: s.LastModified,
				Author:       s.Author,
			}
		}
		out.Sources = core.Some(refs)
	}
	return out
}

func toProtocolNeighbors(in []core.Neighbor) []protocol.Neighbor {
	out := make([]protocol.Neighbor, len(in))
	for i, n := range in {
		out[i] = protocol.Neighbor{
			Path:        n.Path,
			Title:       n.Title,
			Type:        n.Type,
			Trust:       n.Trust,
			Description: n.Description,
		}
	}
	return out
}

func toProtocolTreeNodes(in []*core.TreeNode) []*protocol.TreeNode {
	if in == nil {
		return nil
	}
	out := make([]*protocol.TreeNode, len(in))
	for i, n := range in {
		out[i] = &protocol.TreeNode{
			Name:     n.Name,
			Path:     n.Path,
			Kind:     n.Kind,
			Title:    n.Title,
			Type:     n.Type,
			Status:   n.Status,
			Trust:    n.Trust,
			Demoted:  n.Demoted,
			DocCount: n.DocCount,
			Children: toProtocolTreeNodes(n.Children),
		}
	}
	return out
}

func toProtocolCommits(in []core.CommitEntry) []protocol.CommitEntry {
	out := make([]protocol.CommitEntry, len(in))
	for i, c := range in {
		out[i] = protocol.CommitEntry{
			ID:      c.ID,
			At:      c.At,
			Subject: c.Subject,
			Body:    c.Body,
			Paths:   c.Paths,
		}
	}
	return out
}

func toProtocolCommit(c *core.CommitEntry) *protocol.CommitEntry {
	if c == nil {
		return nil
	}
	return &protocol.CommitEntry{
		ID:      c.ID,
		At:      c.At,
		Subject: c.Subject,
		Body:    c.Body,
		Paths:   c.Paths,
	}
}

func toProtocolSkill(s core.Skill) protocol.Skill {
	return protocol.Skill{
		ID:          s.ID,
		Name:        s.Name,
		Source:      s.Source,
		Description: s.Description,
		Path:        s.Path,
		Enabled:     s.Enabled,
		Problem:     s.Problem,
	}
}

func toProtocolDeviceSkills(cfg core.DeviceSkillsConfig) protocol.DeviceSkillsConfig {
	norm := core.NormalizeDeviceSkillsConfig(cfg)
	out := protocol.DeviceSkillsConfig{
		Selected: append([]string{}, norm.Selected...),
		Targets:  map[string]protocol.SkillTargetOverride{},
	}
	for k, ov := range norm.Targets {
		out.Targets[k] = protocol.SkillTargetOverride{
			Include: append([]string{}, ov.Include...),
			Exclude: append([]string{}, ov.Exclude...),
		}
	}
	return out
}

func toCoreDeviceSkills(cfg protocol.DeviceSkillsConfig) core.DeviceSkillsConfig {
	out := core.DeviceSkillsConfig{
		Selected: append([]string{}, cfg.Selected...),
		Targets:  map[string]core.SkillTargetOverride{},
	}
	for k, ov := range cfg.Targets {
		out.Targets[k] = core.SkillTargetOverride{
			Include: append([]string{}, ov.Include...),
			Exclude: append([]string{}, ov.Exclude...),
		}
	}
	return core.NormalizeDeviceSkillsConfig(out)
}

func toProtocolSkillUpdates(in []core.SkillUpdate) []protocol.SkillUpdate {
	out := make([]protocol.SkillUpdate, len(in))
	for i, u := range in {
		out[i] = protocol.SkillUpdate{
			Source: u.Source,
			Kind:   u.Kind,
			Behind: u.Behind,
			Log:    u.Log,
			Stat:   u.Stat,
		}
	}
	return out
}

func toProtocolError(err error) error {
	if err == nil {
		return nil
	}
	var pe *protocol.Error
	if errorsAs(err, &pe) {
		return pe
	}
	switch {
	case errorsIs(err, core.ErrNotFound):
		return &protocol.Error{Code: protocol.CodeNotFound, Message: err.Error()}
	case errorsIs(err, core.ErrInvalidPath):
		return &protocol.Error{Code: protocol.CodeInvalidPath, Message: err.Error()}
	case errorsIs(err, core.ErrConflict):
		var ce *core.ConflictError
		pe := &protocol.Error{Code: protocol.CodeConflict, Message: err.Error()}
		if errorsAs(err, &ce) {
			pe.Conflicts = ce.Conflicts
		}
		return pe
	case errorsIs(err, core.ErrWriteBlocked):
		var we *core.WriteBlockedError
		pe := &protocol.Error{Code: protocol.CodeWriteBlocked, Message: err.Error()}
		if errorsAs(err, &we) {
			pe.Path = we.Path
			pe.Issues = toProtocolIssues(we.Issues)
		}
		return pe
	case errorsIs(err, core.ErrSkillConflict):
		return &protocol.Error{Code: protocol.CodeSkillConflict, Message: err.Error()}
	default:
		return &protocol.Error{Code: protocol.CodeFailed, Message: err.Error()}
	}
}

func jsonClone[T any](v any) (T, error) {
	var out T
	raw, err := json.Marshal(v)
	if err != nil {
		return out, err
	}
	err = json.Unmarshal(raw, &out)
	return out, err
}
