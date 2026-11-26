package ctm

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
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
			Description: "Load workspace tasks and knowledge index summary for session startup.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
			}, "scope"),
		},
		{
			Name:        "search",
			Description: "Search knowledge documents by keywords with optional type, trust, tag, and status filters.",
			InputSchema: schema(map[string]any{
				"query":              prop("string", "Search query"),
				"scope":              prop("string", "Workspace name, shared, or all (default: all)"),
				"type":               prop("string", "Filter by document type"),
				"trust":              prop("string", "Filter by verification state: human-reviewed, machine-confirmed, unverified, verified, demoted, stale"),
				"tag":                prop("string", "Filter by tag"),
				"status":             prop("string", "Filter by status: active, draft, deprecated"),
				"include_deprecated": prop("boolean", "Include deprecated documents"),
				"limit":              prop("integer", "Maximum results (default 10)"),
			}, "query"),
		},
		{
			Name:        "read",
			Description: "Read a knowledge document, index.md, or log.md along with verification state, sources, outgoing links, and backlinks.",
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
				"sources":     strArr("Source references (file path, commit, URL, etc.)"),
				"status":      prop("string", "Lifecycle status: active or draft"),
				"stale_after": prop("string", "Optional ISO 8601 expiration date or timestamp"),
				"by":          prop("string", "Actor identifier (default: agent:mcp)"),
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
			Name:        "task_list",
			Description: "List active tasks in a workspace.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
			}, "scope"),
		},
		{
			Name:        "task_next",
			Description: "Get the next task to resume or start in a workspace.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"owner": prop("string", "Optional owner filter"),
			}, "scope"),
		},
		{
			Name:        "task_add",
			Description: "Add a new task to a workspace.",
			InputSchema: schema(map[string]any{
				"scope":     prop("string", "Workspace name"),
				"title":     prop("string", "Task title"),
				"goal":      prop("string", "Goal and constraints"),
				"done_when": strArr("Completion criteria"),
				"current":   prop("string", "Current state"),
				"next":      prop("string", "Next action"),
				"owner":     prop("string", "Owner name"),
				"priority":  prop("string", "high, normal, or low"),
				"status":    prop("string", "todo, doing, blocked, or review"),
			}, "scope", "title"),
		},
		{
			Name:        "task_update",
			Description: "Update an existing workspace task.",
			InputSchema: schema(map[string]any{
				"scope":     prop("string", "Workspace name"),
				"id":        prop("string", "Task ID"),
				"title":     prop("string", "Task title"),
				"goal":      prop("string", "Goal and constraints"),
				"done_when": strArr("Completion criteria"),
				"current":   prop("string", "Current state"),
				"next":      prop("string", "Next action"),
				"owner":     prop("string", "Owner name"),
				"priority":  prop("string", "high, normal, or low"),
				"status":    prop("string", "todo, doing, blocked, or review"),
			}, "scope", "id"),
		},
		{
			Name:        "task_done",
			Description: "Complete and remove a finished workspace task.",
			InputSchema: schema(map[string]any{
				"scope": prop("string", "Workspace name"),
				"id":    prop("string", "Task ID"),
			}, "scope", "id"),
		},
	}
}

func ServeMCP(ctx context.Context, h Home, in io.Reader, out io.Writer) error {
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

func handleMCPRequest(h Home, req rpcRequest) rpcResponse {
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
				"version": Version,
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
		for _, reserved := range []string{knowledgeRoot + "/index.md", knowledgeRoot + "/log.md"} {
			if _, err := os.Stat(h.path(reserved)); err == nil {
				resources = append(resources, map[string]any{
					"uri":      "ctm:///" + reserved,
					"name":     reserved,
					"mimeType": "text/markdown",
				})
			}
		}
		if view, err := h.Load(Scope{All: true}); err == nil {
			for _, doc := range view.Docs {
				if doc.Layer != LayerKnowledge {
					continue
				}
				resources = append(resources, map[string]any{
					"uri":         "ctm:///" + doc.Path,
					"name":        doc.Title,
					"description": doc.Description,
					"mimeType":    "text/markdown",
				})
			}
		}
		return ok(map[string]any{"resources": resources})
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			return fail(-32602, "invalid params")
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

func argStrings(args map[string]any, key string) []string {
	raw, ok := args[key].([]any)
	if !ok {
		return nil
	}
	out := []string{}
	for _, item := range raw {
		if text, ok := item.(string); ok {
			if text = strings.TrimSpace(text); text != "" {
				out = append(out, text)
			}
		}
	}
	return out
}

func argStringPtr(args map[string]any, key string) *string {
	raw, ok := args[key]
	if !ok || raw == nil {
		return nil
	}
	if text, ok := raw.(string); ok {
		return &text
	}
	return nil
}

func parseMCPScope(raw string) (Scope, error) {
	if raw == "" || raw == "all" {
		return Scope{All: true}, nil
	}
	return ParseScope(raw)
}

func callMCPTool(h Home, name string, args map[string]any) (any, error) {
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
		return h.Search(SearchOptions{
			Query:             argString(args, "query"),
			Scope:             scope,
			Types:             types,
			Trust:             argString(args, "trust"),
			Tags:              tags,
			Status:            argString(args, "status"),
			IncludeDeprecated: argBool(args, "include_deprecated", false),
			Limit:             argInt(args, "limit", 10),
		})
	case "read":
		space, _ := ParseSpace(argString(args, "scope"))
		doc, err := h.Read(argString(args, "path"), space)
		if err != nil {
			return nil, err
		}
		backlinks := []string{}
		if doc.Layer == LayerKnowledge {
			if view, err := h.Load(Scope{All: true}); err == nil {
				for _, b := range view.Backlinks(doc.Path) {
					backlinks = append(backlinks, b.Path)
				}
			}
		}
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
			"backlinks":     backlinks,
			"content":       doc.Source,
		}, nil
	case "neighbors":
		space, _ := ParseSpace(argString(args, "scope"))
		return h.Neighbors(argString(args, "path"), space)
	case "write":
		space, err := ParseSpace(argString(args, "scope"))
		if err != nil {
			return nil, err
		}
		sources := []SourceRef{}
		for _, s := range argStrings(args, "sources") {
			sources = append(sources, SourceRef{Resource: s})
		}
		by := argString(args, "by")
		if by == "" {
			by = "agent:mcp"
		}
		return h.WriteConcept(space, argString(args, "path"), ConceptInput{
			Type:        argString(args, "type"),
			Title:       argString(args, "title"),
			Description: argString(args, "description"),
			Body:        argString(args, "body"),
			Tags:        argStrings(args, "tags"),
			Status:      argString(args, "status"),
			StaleAfter:  argString(args, "stale_after"),
			Sources:     sources,
			By:          by,
		})
	case "verify":
		space, _ := ParseSpace(argString(args, "scope"))
		return h.VerifyDoc(argString(args, "path"), space, argString(args, "by"), argString(args, "stale_after"), argString(args, "reason"))
	case "deprecate":
		space, _ := ParseSpace(argString(args, "scope"))
		return h.DeprecateDoc(argString(args, "path"), space, argString(args, "superseded_by"), argString(args, "reason"))
	case "validate":
		scope, err := parseMCPScope(argString(args, "scope"))
		if err != nil {
			return nil, err
		}
		return h.Validate(scope, argBool(args, "drift", true))
	case "task_list":
		return h.Tasks(argString(args, "scope"))
	case "task_next":
		choice, doc, err := h.TaskNext(argString(args, "scope"), argString(args, "owner"))
		if err != nil {
			return nil, err
		}
		content := ""
		if doc != nil {
			content = doc.Source
		}
		return map[string]any{"choice": choice, "content": content}, nil
	case "task_add":
		in := TaskInput{
			Goal:     argStringPtr(args, "goal"),
			Current:  argStringPtr(args, "current"),
			Next:     argStringPtr(args, "next"),
			Owner:    argStringPtr(args, "owner"),
			Priority: argStringPtr(args, "priority"),
			Status:   argStringPtr(args, "status"),
		}
		if dw := argStrings(args, "done_when"); len(dw) > 0 {
			in.DoneWhen = &dw
		}
		return h.TaskAdd(argString(args, "scope"), argString(args, "title"), in)
	case "task_update":
		in := TaskInput{
			Title:    argStringPtr(args, "title"),
			Goal:     argStringPtr(args, "goal"),
			Current:  argStringPtr(args, "current"),
			Next:     argStringPtr(args, "next"),
			Owner:    argStringPtr(args, "owner"),
			Priority: argStringPtr(args, "priority"),
			Status:   argStringPtr(args, "status"),
		}
		if _, ok := args["done_when"]; ok {
			dw := argStrings(args, "done_when")
			in.DoneWhen = &dw
		}
		return h.TaskUpdate(argString(args, "scope"), argString(args, "id"), in)
	case "task_done":
		return h.TaskDone(argString(args, "scope"), argString(args, "id"))
	default:
		return nil, errf("알 수 없는 도구입니다: %s", name)
	}
}
