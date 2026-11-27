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
type LSP struct {
	// Langs names the languages whose server is installed, e.g.
	// "Go (.go, gopls)". It is fixed for the session, so the tool list
	// stays the same from call to call.
	Langs string
}

func (LSP) Name() string { return "lsp" }
func (l LSP) Description() string {
	about := "Ask the language server"
	if l.Langs != "" {
		about = fmt.Sprintf("Ask the language server about %s files only", l.Langs)
	}
	return about + ": diagnostics (a file's errors and warnings), definition, references, hover (type and docs) or symbols (a file's outline). Point at code by line and column, or by symbol. edit and write_file already list a changed file's problems."
}
func (LSP) Schema() map[string]any {
	return schema([]string{"action", "file_path"}, map[string]any{
		"action":    map[string]any{"type": "string", "enum": codeActions},
		"file_path": prop("string", "Absolute, or relative to the project."),
		"line":      prop("integer", "1-based, for definition, references, hover."),
		"column":    prop("integer", "1-based (default: first non-blank)."),
		"symbol":    prop("string", "Instead of line and column, e.g. parseConfig or Server.Run."),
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
