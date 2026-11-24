package tools

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/lsp"
)

// ---- lsp ------------------------------------------------------------------------

// LSP asks the project's language server about code.
type LSP struct{}

func (LSP) Name() string { return "lsp" }
func (LSP) Description() string {
	return "Ask the language server about code: diagnostics (errors and warnings in a file), definition, references, hover (type and docs) or symbols (outline of a file). Point at code with line and column, or with symbol."
}
func (LSP) Schema() map[string]any {
	return schema([]string{"action", "file_path"}, map[string]any{
		"action":    map[string]any{"type": "string", "enum": codeActions, "description": "What to ask."},
		"file_path": prop("string", "File to ask about, absolute or relative to the project."),
		"line":      prop("integer", "1-based line, for definition, references and hover."),
		"column":    prop("integer", "1-based column on that line (default: its first non-blank character)."),
		"symbol":    prop("string", "A name to use instead of line and column, e.g. parseConfig or Server.Run: its declaration in the file, else its first appearance."),
	})
}

var codeActions = []string{"diagnostics", "definition", "references", "hover", "symbols"}

func (LSP) Run(ctx context.Context, env *Env, args map[string]any) Result {
	if env.Code == nil {
		return errResult("no language server is available here")
	}
	action := strings.ToLower(strings.TrimSpace(str(args, "action")))
	known := false
	for _, a := range codeActions {
		known = known || a == action
	}
	if !known {
		return errResult("action must be one of: %s", strings.Join(codeActions, ", "))
	}
	if strings.TrimSpace(str(args, "file_path")) == "" {
		return errResult("file_path is required")
	}
	p := Resolve(env.Root, str(args, "file_path"))
	fi, err := os.Stat(p)
	if err != nil {
		return errResult("cannot read %s: %v", Rel(env.Root, p), err)
	}
	if fi.IsDir() {
		return errResult("%s is a folder; give a file", Rel(env.Root, p))
	}
	line, col := num(args, "line", 0), num(args, "column", 0)
	symbol := strings.TrimSpace(str(args, "symbol"))
	if line < 0 || col < 0 {
		return errResult("line and column are 1-based")
	}
	if symbol == "" && line == 0 && (action == "definition" || action == "references" || action == "hover") {
		return errResult("%s needs line and column (1-based), or symbol", action)
	}
	ans, err := env.Code(ctx, lsp.Query{Action: action, Path: p, Line: line, Column: col, Symbol: symbol})
	if err != nil {
		return errResult("%v", err)
	}
	text, _ := Cap(ans.Text, 20000)
	return Result{Content: text, Display: Rel(env.Root, p) + " · " + codeCount(action, ans.Count)}
}

func codeCount(action string, n int) string {
	switch action {
	case "diagnostics":
		if n == 0 {
			return "no problems"
		}
		return fmt.Sprintf("%d problem%s", n, plural(n))
	case "hover":
		if n == 0 {
			return "nothing to show"
		}
		return "hover"
	case "symbols":
		return fmt.Sprintf("%d symbol%s", n, plural(n))
	}
	if n == 0 {
		return "none found"
	}
	return fmt.Sprintf("%d location%s", n, plural(n))
}
