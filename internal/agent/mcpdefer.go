package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// MCP tools on demand. Every declared tool sits at the start of each
// request: many MCP tools fill a small context window, and a server that
// connects mid-conversation would change that start (the server would read
// the whole conversation again). Such tools stay off the list; the model
// finds them with mcp_search and runs them with mcp_call, with the same
// permission checks as a direct call.

const (
	mcpDirectMax    = 12   // more MCP tools than this go on demand
	mcpDirectSchema = 8000 // or more schema text than this
)

func isMCPTool(name string) bool { return strings.Contains(name, "__") }

// hideMCP decides whether a newly ready MCP tool stays off the list.
func (a *Agent) hideMCP(incoming []tools.Tool) bool {
	switch a.cfg.MCPTools {
	case "direct":
		return false
	case "on_demand":
		return true
	}
	a.mu.Lock()
	started := len(a.msgs) > 0
	a.mu.Unlock()
	if started {
		return true // its tools would change the start of every request
	}
	n, size := 0, 0
	for _, t := range append(a.reg.All(), incoming...) {
		if isMCPTool(t.Name()) {
			n++
			b, _ := json.Marshal(tools.Def(t))
			size += len(b)
		}
	}
	return n > mcpDirectMax || size > mcpDirectSchema
}

// mcpSearch finds MCP tools by words, with their parameters.
type mcpSearch struct{ reg *tools.Registry }

func (mcpSearch) Name() string { return "mcp_search" }
func (mcpSearch) Description() string {
	return "Find tools of the connected MCP servers that are not in your list: by words in their name or description (empty: all). Run one with mcp_call."
}
func (mcpSearch) Schema() map[string]any {
	return map[string]any{"type": "object", "properties": map[string]any{
		"query": map[string]any{"type": "string", "description": "Words to look for; empty lists them all."},
	}}
}

func (s mcpSearch) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	q, _ := args["query"].(string)
	words := strings.Fields(strings.ToLower(q))
	var b strings.Builder
	n := 0
	for _, t := range s.reg.All() {
		if !isMCPTool(t.Name()) {
			continue
		}
		hay := strings.ToLower(t.Name() + " " + t.Description())
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
			}
		}
		if !ok {
			continue
		}
		n++
		if n > 20 {
			continue
		}
		params, _ := json.Marshal(t.Schema())
		fmt.Fprintf(&b, "%s: %s\n  parameters: %s\n", t.Name(), strings.TrimSpace(t.Description()), params)
	}
	if n == 0 {
		return tools.Result{Content: "No MCP tool matches; mcp_search with an empty query lists them all.", Display: "no match"}
	}
	head := fmt.Sprintf("%d MCP tools match. Run one with mcp_call {\"tool\": \"<name>\", \"arguments\": {...}}.", n)
	if n > 20 {
		head += " The first 20:"
	}
	return tools.Result{Content: head + "\n\n" + b.String(), Display: fmt.Sprintf("%d found", n)}
}

// mcpCall is only a name and a schema: execTool runs the tool it names.
type mcpCall struct{}

func (mcpCall) Name() string { return "mcp_call" }
func (mcpCall) Description() string {
	return "Run a tool of a connected MCP server found with mcp_search, by its full name, with its arguments."
}
func (mcpCall) Schema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"tool"}, "properties": map[string]any{
		"tool":      map[string]any{"type": "string", "description": "The tool's full name, as mcp_search gives it."},
		"arguments": map[string]any{"type": "object", "description": "Its arguments."},
	}}
}
func (mcpCall) Run(ctx context.Context, env *tools.Env, args map[string]any) tools.Result {
	return tools.Result{Content: "mcp_call runs through the agent", IsError: true}
}

// unwrapMCPCall turns an mcp_call into the call of the tool it names.
func unwrapMCPCall(args map[string]any) (string, map[string]any, error) {
	name, _ := args["tool"].(string)
	name = strings.TrimSpace(name)
	if name == "" || !isMCPTool(name) {
		return "", nil, fmt.Errorf("mcp_call needs tool: the full name of an MCP tool, as mcp_search gives it")
	}
	var inner map[string]any
	switch v := args["arguments"].(type) {
	case map[string]any:
		inner = v
	case string:
		if strings.TrimSpace(v) != "" {
			if err := json.Unmarshal([]byte(v), &inner); err != nil {
				return "", nil, fmt.Errorf("arguments must be a JSON object: %v", err)
			}
		}
	}
	if inner == nil {
		inner = map[string]any{}
	}
	return name, inner, nil
}
