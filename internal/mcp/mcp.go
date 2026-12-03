package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"ctm/internal/core"
)

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type mcpTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

func mcpTools() []mcpTool {
	prop := func(typ, desc string) map[string]any { return map[string]any{"type": typ, "description": desc} }
	strArr := func(desc string) map[string]any {
		return map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": desc}
	}
	schema := func(props map[string]any, required ...string) map[string]any {
		s := map[string]any{"type": "object", "properties": props}
		if len(required) > 0 {
			s["required"] = required
		}
		return s
	}
	return []mcpTool{
		{
			Name:        "start",
			Description: "Load workspace entry document (start.md) and index paths for session startup.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
			}, "scope"),
		},
		{
			Name:        "search",
			Description: "Search knowledge documents by keywords and inline filters (scope:, type:, trust:, status:, tag:/#tag, include:specs, include:tasks, include:deprecated, match:all).",
			InputSchema: schema(map[string]any{
				"query":              prop("string", "Search query (supports inline filters; optional if filter parameters are provided)"),
				"scope":              prop("string", "Workspace name, shared, or all (default: all)"),
				"type":               prop("string", "Filter by document type"),
				"trust":              prop("string", "Filter by verification state: human-reviewed, machine-confirmed, unverified, verified, demoted, stale"),
				"tag":                prop("string", "Filter by tag"),
				"status":             prop("string", "Filter by status (knowledge/spec: active, draft, deprecated; task: todo, doing, waiting, review, blocked, done, deprecated)"),
				"include_deprecated": prop("boolean", "Include deprecated documents"),
				"include_specs":      prop("boolean", "Include spec documents"),
				"include_tasks":      prop("boolean", "Include task documents"),
				"all_terms":          prop("boolean", "Require all query terms to match"),
				"limit":              prop("integer", "Maximum results (default 20)"),
			}),
		},
		{
			Name:        "read",
			Description: "Read a knowledge, spec, task, index.md, or log.md document along with verification state, sources, outgoing links, and backlinks.",
			InputSchema: schema(map[string]any{
				"path":  prop("string", "Path inside home or relative to workspace"),
				"scope": prop("string", "Optional workspace name to resolve relative paths"),
			}, "path"),
		},
		{
			Name:        "neighbors",
			Description: "Inspect outgoing relative Markdown links and incoming backlinks for a document.",
			InputSchema: schema(map[string]any{
				"path":  prop("string", "Document path"),
				"scope": prop("string", "Optional workspace name"),
			}, "path"),
		},
		{
			Name:        "write",
			Description: "Create or update a knowledge document. Editing a verified document marks it for re-verification; updates index.md and log.md.",
			InputSchema: schema(map[string]any{
				"scope":       prop("string", "Workspace name or shared"),
				"path":        prop("string", "Relative path such as auth.md or arch/auth.md"),
				"type":        prop("string", "Document type (default: concept)"),
				"title":       prop("string", "Human-readable title"),
				"description": prop("string", "Short summary of when this document is useful"),
				"body":        prop("string", "Markdown body"),
				"tags":        strArr("Categorization tags"),
				"resource":    prop("string", "Target resource URI or path"),
				"sources":     strArr("Source references (file path, commit, URL, etc.)"),
				"status":      prop("string", "Lifecycle status: active, draft, or deprecated"),
				"stale_after": prop("string", "Optional ISO 8601 expiration date or timestamp"),
				"by":          prop("string", "Actor identifier (default: agent:mcp)"),
				"verify":      prop("boolean", "Record verification entry together with write"),
				"base":        prop("string", "Optional base commit hash from read for 3-way merge conflict protection"),
			}, "scope", "path"),
		},
		{
			Name:        "verify",
			Description: "Record a verification entry on a knowledge document. Requires explicit actor in 'by' (e.g. agent:claude, process:ci, human).",
			InputSchema: schema(map[string]any{
				"path":        prop("string", "Document path"),
				"scope":       prop("string", "Optional workspace name"),
				"by":          prop("string", "Verifier identifier (human, agent:<name>, process:<name>)"),
				"stale_after": prop("string", "Optional new ISO 8601 stale_after timestamp"),
				"reason":      prop("string", "What was verified"),
			}, "path", "by"),
		},
		{
			Name:        "deprecate",
			Description: "Mark a knowledge document as deprecated with an optional superseded_by target.",
			InputSchema: schema(map[string]any{
				"path":          prop("string", "Document path"),
				"scope":         prop("string", "Optional workspace name"),
				"superseded_by": prop("string", "Optional replacement document path"),
				"reason":        prop("string", "Reason for deprecation"),
			}, "path"),
		},
		{
			Name:        "validate",
			Description: "Validate document format, relative links, expiration, re-verification state, and index sync.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name, shared, or all (default: all)"),
				"drift": prop("boolean", "Include expiration, re-verification, source drift, and index drift checks (default: true)"),
			}),
		},
		{
			Name:        "spec_list",
			Description: "List workspace specs with verification state, open questions, and task progress.",
			InputSchema: schema(map[string]any{
				"scope":          prop("string", "Workspace name"),
				"include_closed": prop("boolean", "Include done or deprecated specs"),
			}, "scope"),
		},
		{
			Name:        "spec_show",
			Description: "Read a workspace spec document along with requirement coverage and linked tasks.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"id":    prop("string", "Spec slug ID"),
			}, "scope", "id"),
		},
		{
			Name:        "spec_add",
			Description: "Create an OKF v0.3 spec document under specs/<workspace>/<slug>/spec.md. Read ctm:///guides/spec.md first; avoid one-line summaries—include out-of-scope boundaries, normal/edge/error conditions, decision rationale, and verification commands with prior-art test paths.",
			InputSchema: schema(map[string]any{
				"scope":        prop("string", "Workspace name"),
				"id":           prop("string", "Spec slug ID"),
				"title":        prop("string", "Spec title"),
				"description":  prop("string", "Short summary"),
				"status":       prop("string", "draft or active"),
				"intent":       prop("string", "Why this change is needed and explicit out-of-scope boundary"),
				"requirements": strArr("Requirements or stories with observable normal, edge, and error conditions (auto-assigned R1, R2... unless prefixed; see ctm:///guides/spec.md)"),
				"decisions":    strArr("Design decisions with rationale and trade-offs (auto-assigned D1, D2... unless prefixed; see ctm:///guides/spec.md)"),
				"questions":    strArr("Open questions for unresolved decisions rather than guessing (auto-assigned Q1, Q2... unless prefixed)"),
				"verification": prop("string", "Executable verification commands, external behavior criteria, and prior-art test paths (see ctm:///guides/spec.md)"),
				"sources":      strArr("Reference knowledge or source paths"),
				"body":         prop("string", "Optional full Markdown body following ctm:///guides/spec.md"),
				"by":           prop("string", "Actor identifier (default: agent:mcp)"),
				"verify":       prop("boolean", "Record verification entry together with creation"),
			}, "scope", "id", "title"),
		},
		{
			Name:        "spec_update",
			Description: "Update an existing workspace spec. Editing a verified spec demotes it for re-verification. Follow ctm:///guides/spec.md to keep normal/edge/error conditions, decision rationale, and verification criteria concrete.",
			InputSchema: schema(map[string]any{
				"scope":        prop("string", "Workspace name"),
				"id":           prop("string", "Spec slug ID"),
				"title":        prop("string", "Spec title"),
				"description":  prop("string", "Short summary"),
				"status":       prop("string", "draft, active, or deprecated"),
				"intent":       prop("string", "Why this change is needed and explicit out-of-scope boundary"),
				"requirements": strArr("Requirements or stories with observable normal, edge, and error conditions (see ctm:///guides/spec.md)"),
				"decisions":    strArr("Design decisions with rationale and trade-offs (see ctm:///guides/spec.md)"),
				"questions":    strArr("Open questions for unresolved decisions"),
				"verification": prop("string", "Executable verification commands, external behavior criteria, and prior-art test paths (see ctm:///guides/spec.md)"),
				"sources":      strArr("Reference knowledge or source paths"),
				"body":         prop("string", "Optional full Markdown body following ctm:///guides/spec.md"),
				"by":           prop("string", "Actor identifier (default: agent:mcp)"),
				"verify":       prop("boolean", "Record verification entry together with update"),
				"base":         prop("string", "Optional base commit hash from spec_show or read for 3-way merge conflict protection"),
			}, "scope", "id"),
		},
		{
			Name:        "spec_resolve",
			Description: "Mark an open question (e.g. Q1) in a spec as resolved.",
			InputSchema: schema(map[string]any{
				"scope":  prop("string", "Workspace name"),
				"id":     prop("string", "Spec slug ID"),
				"qid":    prop("string", "Question ID such as Q1"),
				"answer": prop("string", "Resolution answer"),
				"by":     prop("string", "Actor identifier (default: agent:mcp)"),
			}, "scope", "id", "qid"),
		},
		{
			Name:        "spec_done",
			Description: "Mark a spec as done after all open questions are resolved and all linked tasks are done.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"id":    prop("string", "Spec slug ID"),
			}, "scope", "id"),
		},
		{
			Name:        "task_list",
			Description: "List tasks in a workspace with frontier, dependency, and checklist status.",
			InputSchema: schema(map[string]any{
				"scope":        prop("string", "Workspace name"),
				"spec":         prop("string", "Optional spec ID filter"),
				"include_done": prop("boolean", "Include done or deprecated tasks"),
			}, "scope"),
		},
		{
			Name:        "task_show",
			Description: "Read a workspace task document and parsed metadata.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"id":    prop("string", "Task ID"),
			}, "scope", "id"),
		},
		{
			Name:        "task_next",
			Description: "Get the next task to resume or start from the ready frontier in a workspace.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"owner": prop("string", "Optional owner filter"),
			}, "scope"),
		},
		{
			Name:        "task_add",
			Description: "Add a new OKF v0.3 task (type: task) to a workspace. Read ctm:///guides/task.md first; split into independently verifiable vertical slices with concrete goal/decisions/out-of-scope, normal/edge/error done_when criteria, and entry files/prior-art tests/commands in next.",
			InputSchema: schema(map[string]any{
				"scope":       prop("string", "Workspace name"),
				"title":       prop("string", "Task title"),
				"id":          prop("string", "Optional readable slug ID (auto-generated from title if omitted)"),
				"description": prop("string", "Short summary"),
				"spec":        prop("string", "Optional spec ID"),
				"covers":      strArr("Spec item IDs covered by this task (e.g. R1, R3)"),
				"depends_on":  strArr("Blocking predecessor task IDs"),
				"goal":        prop("string", "Observable goal, applied spec decisions (D), and out-of-scope boundary (avoid file path lists; see ctm:///guides/task.md)"),
				"done_when":   strArr("Verifiable checklist covering normal, edge, and error cases plus verification commands (see ctm:///guides/task.md)"),
				"current":     prop("string", "Current factual state"),
				"next":        prop("string", "Immediate next action with concrete entry file paths, prior-art test patterns, and verification commands (see ctm:///guides/task.md)"),
				"owner":       prop("string", "Owner name"),
				"priority":    prop("string", "high, normal, or low"),
				"status":      prop("string", "todo, doing, waiting, review, or deprecated"),
				"by":          prop("string", "Actor identifier (default: agent:mcp)"),
			}, "scope", "title"),
		},
		{
			Name:        "task_update",
			Description: "Update an existing workspace task. Follow ctm:///guides/task.md so a fresh session can resume directly from goal, done_when, current, and next.",
			InputSchema: schema(map[string]any{
				"scope":       prop("string", "Workspace name"),
				"id":          prop("string", "Task ID"),
				"title":       prop("string", "Task title"),
				"description": prop("string", "Short summary"),
				"spec":        prop("string", "Optional spec ID"),
				"covers":      strArr("Spec item IDs covered by this task"),
				"depends_on":  strArr("Blocking predecessor task IDs"),
				"goal":        prop("string", "Observable goal, applied spec decisions (D), and out-of-scope boundary (see ctm:///guides/task.md)"),
				"done_when":   strArr("Verifiable checklist covering normal, edge, and error cases plus verification commands (see ctm:///guides/task.md)"),
				"current":     prop("string", "Current factual state"),
				"next":        prop("string", "Immediate next action with concrete entry file paths, prior-art test patterns, and verification commands (see ctm:///guides/task.md)"),
				"owner":       prop("string", "Owner name"),
				"priority":    prop("string", "high, normal, or low"),
				"status":      prop("string", "todo, doing, waiting, review, or deprecated"),
				"by":          prop("string", "Actor identifier (default: agent:mcp)"),
				"base":        prop("string", "Optional base commit hash from task_show, task_next, or read for 3-way merge conflict protection"),
			}, "scope", "id"),
		},
		{
			Name:        "task_check",
			Description: "Check or uncheck completion checklist items by 1-based index.",
			InputSchema: schema(map[string]any{
				"scope":   prop("string", "Workspace name"),
				"id":      prop("string", "Task ID"),
				"indices": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "1-based checklist item indices"},
				"texts":   strArr("Optional checklist item texts matching indices order"),
				"checked": prop("boolean", "true to check, false to uncheck (default: true)"),
				"by":      prop("string", "Actor identifier (default: agent:mcp)"),
			}, "scope", "id", "indices"),
		},
		{
			Name:        "task_done",
			Description: "Mark a task as done. Fails if any checklist item remains unchecked.",
			InputSchema: schema(map[string]any{
				"scope":   prop("string", "Workspace name"),
				"id":      prop("string", "Task ID"),
				"summary": prop("string", "Optional short result summary for dependent tasks"),
				"by":      prop("string", "Actor identifier (default: agent:mcp)"),
			}, "scope", "id"),
		},
	}
}

func Serve(ctx context.Context, h core.Home, in io.Reader, out io.Writer) error {
	if err := h.Open(); err != nil {
		return err
	}
	reader := bufio.NewReader(in)
	encoder := json.NewEncoder(out)
	encoder.SetEscapeHTML(false)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		line, err := reader.ReadBytes('\n')
		if len(strings.TrimSpace(string(line))) == 0 {
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			continue
		}
		var req rpcRequest
		if jErr := json.Unmarshal(line, &req); jErr != nil {
			_ = encoder.Encode(rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
			if err == io.EOF {
				return nil
			}
			continue
		}
		if len(req.ID) == 0 || string(req.ID) == "null" {
			if err == io.EOF {
				return nil
			}
			continue
		}
		resp := handleMCPRequest(h, req)
		if wErr := encoder.Encode(resp); wErr != nil {
			return wErr
		}
		if err == io.EOF {
			return nil
		}
	}
}

func handleMCPRequest(h core.Home, req rpcRequest) rpcResponse {
	ok := func(result any) rpcResponse {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Result: result}
	}
	fail := func(code int, msg string) rpcResponse {
		return rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: code, Message: msg}}
	}
	switch req.Method {
	case "initialize":
		return ok(map[string]any{
			"protocolVersion": "2024-11-05",
			"capabilities": map[string]any{
				"tools":     map[string]any{},
				"resources": map[string]any{},
			},
			"serverInfo": map[string]any{
				"name":    "ctm",
				"version": core.Version,
			},
		})
	case "ping":
		return ok(map[string]any{})
	case "tools/list":
		return ok(map[string]any{"tools": mcpTools()})
	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return fail(-32602, "invalid params")
		}
		if params.Arguments == nil {
			params.Arguments = map[string]any{}
		}
		result, err := callMCPTool(h, params.Name, params.Arguments)
		if err != nil {
			return ok(map[string]any{
				"isError": true,
				"content": []map[string]any{{"type": "text", "text": err.Error()}},
			})
		}
		encoded, _ := json.MarshalIndent(result, "", "  ")
		return ok(map[string]any{
			"content": []map[string]any{{"type": "text", "text": string(encoded)}},
		})
	case "resources/list":
		resources := []map[string]any{}
		for _, g := range core.BuiltinGuides() {
			resources = append(resources, map[string]any{
				"uri":         g.URI,
				"name":        g.Title,
				"description": g.Description,
				"mimeType":    "text/markdown",
			})
		}
		items, _ := h.Resources()
		for _, item := range items {
			entry := map[string]any{
				"uri":      "ctm:///" + item.Path,
				"name":     item.Name,
				"mimeType": "text/markdown",
			}
			if item.Description != "" {
				entry["description"] = item.Description
			}
			resources = append(resources, entry)
		}
		return ok(map[string]any{"resources": resources})
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return fail(-32602, "invalid params")
		}
		if strings.HasPrefix(params.URI, "ctm:///guides/") {
			text, found := core.GuideByURI(params.URI)
			if !found {
				return fail(-32002, "가이드를 찾을 수 없습니다: "+params.URI)
			}
			return ok(map[string]any{
				"contents": []map[string]any{{
					"uri":      params.URI,
					"mimeType": "text/markdown",
					"text":     text,
				}},
			})
		}
		rel := strings.TrimPrefix(params.URI, "ctm:///")
		doc, err := h.Read(rel, "")
		if err != nil {
			return fail(-32002, err.Error())
		}
		return ok(map[string]any{
			"contents": []map[string]any{{
				"uri":      params.URI,
				"mimeType": "text/markdown",
				"text":     doc.Source,
			}},
		})
	default:
		return fail(-32601, "method not found: "+req.Method)
	}
}

func argString(args map[string]any, key string) string {
	val, _ := args[key].(string)
	return strings.TrimSpace(val)
}

func argBool(args map[string]any, key string, fallback bool) bool {
	val, ok := args[key].(bool)
	if !ok {
		return fallback
	}
	return val
}

func argInt(args map[string]any, key string, fallback int) int {
	val, ok := args[key].(float64)
	if !ok {
		return fallback
	}
	return int(val)
}

func argOptString(args map[string]any, key string) core.Optional[string] {
	raw, ok := args[key]
	if !ok || raw == nil {
		return core.Optional[string]{}
	}
	if text, ok := raw.(string); ok {
		return core.Some(text)
	}
	return core.Optional[string]{}
}

func argOptStrings(args map[string]any, key string) core.Optional[[]string] {
	raw, ok := args[key]
	if !ok || raw == nil {
		return core.Optional[[]string]{}
	}
	list, ok := raw.([]any)
	if !ok {
		return core.Optional[[]string]{}
	}
	out := make([]string, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return core.Some(out)
}

func argOptSources(args map[string]any, key string) core.Optional[[]core.SourceRef] {
	raw, ok := args[key]
	if !ok || raw == nil {
		return core.Optional[[]core.SourceRef]{}
	}
	list, ok := raw.([]any)
	if !ok {
		return core.Optional[[]core.SourceRef]{}
	}
	out := make([]core.SourceRef, 0, len(list))
	for _, item := range list {
		switch entry := item.(type) {
		case string:
			if trimmed := strings.TrimSpace(entry); trimmed != "" {
				out = append(out, core.SourceRef{Resource: trimmed})
			}
		case map[string]any:
			out = append(out, core.SourceRef{
				ID:           argString(entry, "id"),
				Title:        argString(entry, "title"),
				Resource:     argString(entry, "resource"),
				LastModified: argString(entry, "last_modified"),
				Author:       argString(entry, "author"),
			})
		}
	}
	return core.Some(out)
}

func argRawStrings(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func argInts(args map[string]any, key string) []int {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := []int{}
	for _, item := range raw {
		if n, ok := item.(float64); ok {
			out = append(out, int(n))
		}
	}
	return out
}

func parseMCPScope(raw string) (core.Scope, error) {
	if raw == "" || raw == "all" {
		return core.Scope{All: true}, nil
	}
	return core.ParseScope(raw)
}

func callMCPTool(h core.Home, name string, args map[string]any) (any, error) {
	switch name {
	case "start":
		return h.Start(argString(args, "scope"))
	case "search":
		scope, err := parseMCPScope(argString(args, "scope"))
		if err != nil {
			return nil, err
		}
		var types, tags []string
		if t := argString(args, "type"); t != "" {
			types = []string{t}
		}
		if tag := argString(args, "tag"); tag != "" {
			tags = []string{tag}
		}
		return h.Search(core.SearchOptions{
			Query:             argString(args, "query"),
			Scope:             scope,
			Types:             types,
			Trust:             argString(args, "trust"),
			Tags:              tags,
			Status:            argString(args, "status"),
			IncludeDeprecated: argBool(args, "include_deprecated", false),
			IncludeSpecs:      argBool(args, "include_specs", false),
			IncludeTasks:      argBool(args, "include_tasks", false),
			AllTerms:          argBool(args, "all_terms", false),
			Limit:             argInt(args, "limit", core.DefaultSearchLimit),
		})
	case "read":
		space, _ := core.ParseSpace(argString(args, "scope"))
		detail, err := h.ReadDetail(argString(args, "path"), space)
		if err != nil {
			return nil, err
		}
		doc := detail.Doc
		return map[string]any{
			"path":          doc.Path,
			"type":          doc.Type,
			"title":         doc.Title,
			"description":   doc.Description,
			"status":        doc.Status,
			"trust":         doc.Trust,
			"demoted":       doc.Demoted,
			"stale":         doc.Stale,
			"stale_after":   doc.StaleAfter,
			"superseded_by": doc.SupersededBy,
			"sources":       doc.Sources,
			"generated":     doc.Generated,
			"verified":      doc.Verified,
			"links":         doc.Links,
			"backlinks":     detail.BacklinkPaths(),
			"base":          doc.Base,
			"content":       doc.Source,
		}, nil
	case "neighbors":
		space, _ := core.ParseSpace(argString(args, "scope"))
		return h.Neighbors(argString(args, "path"), space)
	case "write":
		space, err := core.ParseSpace(argString(args, "scope"))
		if err != nil {
			return nil, err
		}
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		return h.WriteConcept(space, argString(args, "path"), core.ConceptInput{
			Type:        argOptString(args, "type"),
			Title:       argOptString(args, "title"),
			Description: argOptString(args, "description"),
			Body:        argOptString(args, "body"),
			Tags:        argOptStrings(args, "tags"),
			Resource:    argOptString(args, "resource"),
			Status:      argOptString(args, "status"),
			StaleAfter:  argOptString(args, "stale_after"),
			Sources:     argOptSources(args, "sources"),
			By:          by,
			Verify:      argBool(args, "verify", false),
			Base:        argString(args, "base"),
		})
	case "verify":
		space, _ := core.ParseSpace(argString(args, "scope"))
		return h.VerifyDoc(argString(args, "path"), space, argString(args, "by"), argString(args, "stale_after"), argString(args, "reason"))
	case "deprecate":
		space, _ := core.ParseSpace(argString(args, "scope"))
		return h.DeprecateDoc(argString(args, "path"), space, argString(args, "superseded_by"), argString(args, "reason"))
	case "validate":
		scope, err := parseMCPScope(argString(args, "scope"))
		if err != nil {
			return nil, err
		}
		return h.Validate(scope, argBool(args, "drift", true))
	case "spec_list":
		return h.Specs(argString(args, "scope"), argBool(args, "include_closed", false))
	case "spec_show":
		spec, doc, tasks, err := h.SpecShow(argString(args, "scope"), argString(args, "id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"spec": spec, "base": doc.Base, "content": doc.Source, "tasks": tasks}, nil
	case "spec_add":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		in := core.SpecInput{
			Description:  argOptString(args, "description"),
			Status:       argOptString(args, "status"),
			Intent:       argOptString(args, "intent"),
			Verification: argOptString(args, "verification"),
			Requirements: argOptStrings(args, "requirements"),
			Decisions:    argOptStrings(args, "decisions"),
			Questions:    argOptStrings(args, "questions"),
			Sources:      argOptSources(args, "sources"),
			Body:         argOptString(args, "body"),
			By:           by,
			Verify:       argBool(args, "verify", false),
		}
		return h.SpecAdd(argString(args, "scope"), argString(args, "id"), argString(args, "title"), in)
	case "spec_update":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		in := core.SpecInput{
			Title:        argOptString(args, "title"),
			Description:  argOptString(args, "description"),
			Status:       argOptString(args, "status"),
			Intent:       argOptString(args, "intent"),
			Verification: argOptString(args, "verification"),
			Requirements: argOptStrings(args, "requirements"),
			Decisions:    argOptStrings(args, "decisions"),
			Questions:    argOptStrings(args, "questions"),
			Sources:      argOptSources(args, "sources"),
			Body:         argOptString(args, "body"),
			By:           by,
			Verify:       argBool(args, "verify", false),
			Base:         argString(args, "base"),
		}
		return h.SpecUpdate(argString(args, "scope"), argString(args, "id"), in)
	case "spec_resolve":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		return h.SpecResolveQuestion(argString(args, "scope"), argString(args, "id"), argString(args, "qid"), argString(args, "answer"), by)
	case "spec_done":
		return h.SpecDone(argString(args, "scope"), argString(args, "id"))
	case "task_list":
		return h.TasksFiltered(argString(args, "scope"), argString(args, "spec"), argBool(args, "include_done", false))
	case "task_show":
		task, doc, err := h.TaskShow(argString(args, "scope"), argString(args, "id"))
		if err != nil {
			return nil, err
		}
		return map[string]any{"task": task, "base": doc.Base, "content": doc.Source}, nil
	case "task_next":
		choice, doc, err := h.TaskNext(argString(args, "scope"), argString(args, "owner"))
		if err != nil {
			return nil, err
		}
		content := ""
		base := ""
		if doc != nil {
			content = doc.Source
			base = doc.Base
		}
		return map[string]any{"choice": choice, "base": base, "content": content}, nil
	case "task_add":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		in := core.TaskInput{
			ID:          argOptString(args, "id"),
			Description: argOptString(args, "description"),
			Spec:        argOptString(args, "spec"),
			Covers:      argOptStrings(args, "covers"),
			DependsOn:   argOptStrings(args, "depends_on"),
			Goal:        argOptString(args, "goal"),
			Current:     argOptString(args, "current"),
			Next:        argOptString(args, "next"),
			DoneWhen:    argOptStrings(args, "done_when"),
			Owner:       argOptString(args, "owner"),
			Priority:    argOptString(args, "priority"),
			Status:      argOptString(args, "status"),
			By:          by,
		}
		return h.TaskAdd(argString(args, "scope"), argString(args, "title"), in)
	case "task_update":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		in := core.TaskInput{
			Title:       argOptString(args, "title"),
			Description: argOptString(args, "description"),
			Spec:        argOptString(args, "spec"),
			Covers:      argOptStrings(args, "covers"),
			DependsOn:   argOptStrings(args, "depends_on"),
			Goal:        argOptString(args, "goal"),
			Current:     argOptString(args, "current"),
			Next:        argOptString(args, "next"),
			DoneWhen:    argOptStrings(args, "done_when"),
			Owner:       argOptString(args, "owner"),
			Priority:    argOptString(args, "priority"),
			Status:      argOptString(args, "status"),
			By:          by,
			Base:        argString(args, "base"),
		}
		return h.TaskUpdate(argString(args, "scope"), argString(args, "id"), in)
	case "task_check":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		indices := argInts(args, "indices")
		texts := argRawStrings(args, "texts")
		if len(texts) != 0 && len(texts) != len(indices) {
			return nil, fmt.Errorf("texts 개수는 indices 개수와 같아야 합니다")
		}
		items := make([]core.CheckItem, len(indices))
		for i, idx := range indices {
			text := ""
			if i < len(texts) {
				text = texts[i]
			}
			items[i] = core.CheckItem{Index: idx, Text: text}
		}
		return h.TaskCheck(argString(args, "scope"), argString(args, "id"), items, argBool(args, "checked", true), by)
	case "task_done":
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		return h.TaskDone(argString(args, "scope"), argString(args, "id"), argString(args, "summary"), by)
	default:
		return nil, fmt.Errorf("알 수 없는 도구입니다: %s", name)
	}
}
