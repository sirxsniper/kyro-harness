package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/codemode"
)

// ScriptTools are the tools a codemode script may call: they only read and
// search, so a script changes nothing and runs no command.
var ScriptTools = []string{"read_file", "glob", "grep_search", "repo_map", "lsp", "web_search", "web_fetch", "session_search"}

// IsScriptTool reports whether a codemode script may call a tool.
func IsScriptTool(name string) bool {
	for _, n := range ScriptTools {
		if n == name {
			return true
		}
	}
	return false
}

// scriptSingle is the argument a lone string fills in a script's call.
var scriptSingle = map[string]string{
	"read_file": "file_path", "glob": "pattern", "grep_search": "pattern", "repo_map": "focus",
	"web_search": "query", "web_fetch": "url", "session_search": "query",
}

// scriptOutputCap is how much of a script's output the model sees; the rest
// is kept whole in a file it can read in parts.
const scriptOutputCap = 16000

// NestedFunc runs one tool a script calls, with the same checks as a call
// from the model. refused says why it did not run ("" when it ran).
type NestedFunc func(ctx context.Context, name string, args map[string]any) (res Result, refused string)

// CodeMode runs a short JavaScript script that calls the read-only tools and
// returns one combined result: ten reads and searches take one step. It is
// listed only when the codemode setting is on (off by default).
type CodeMode struct{}

func (CodeMode) Name() string { return "codemode" }
func (CodeMode) Description() string {
	return "Run a short JavaScript script that calls read-only tools and returns one combined result, so many reads and searches take one step. " +
		"Call tools.read_file, tools.glob, tools.grep_search, tools.lsp, tools.web_search, tools.web_fetch or tools.session_search with the tool's usual arguments as one object; " +
		"each returns the tool's text at once and throws an Error when it fails. Show results with text(value), console.log or return. " +
		"No writes, commands, network or timers; at most 30 tool calls and 2 minutes. " +
		`Example: const hits = tools.grep_search({pattern: "TODO", glob: "*.go"}); return hits.split("\n").slice(0, 20).join("\n")`
}
func (CodeMode) Schema() map[string]any {
	return schema([]string{"code"}, map[string]any{
		"code": prop("string", "JavaScript; top-level return and await work."),
	})
}

func (CodeMode) Run(ctx context.Context, env *Env, args map[string]any) Result {
	code := str(args, "code")
	if strings.TrimSpace(code) == "" {
		code = str(args, "script") // a name models reach for
	}
	if strings.TrimSpace(code) == "" {
		return errResult("give code: the JavaScript to run")
	}
	if env.Nested == nil {
		return errResult("scripts cannot call tools here")
	}
	refused := map[string]string{"codemode": "a script cannot start another script"}
	for _, t := range All() {
		if n := t.Name(); !IsScriptTool(n) {
			refused[n] = "scripts only read and search; call it directly"
		}
	}
	call := func(ctx context.Context, name string, args map[string]any) (string, error) {
		res, why := env.Nested(ctx, name, args)
		if why != "" {
			return "", errors.New(why)
		}
		if res.IsError {
			return "", errors.New(strings.TrimSpace(res.Content))
		}
		return res.Content, nil
	}
	r := codemode.Run(ctx, code, codemode.Tools{Allowed: ScriptTools, Refused: refused, Single: scriptSingle}, call, codemode.Limits{})
	return scriptResult(env, r)
}

// scriptResult is how a script ended, as the model reads it: one line on how
// it went, then what it showed.
func scriptResult(env *Env, r codemode.Result) Result {
	took := fmt.Sprintf("%s in %s", countText(r.Calls, "tool call", "tool calls"), secondsText(r.Elapsed))
	out := r.Output
	if len(out) > scriptOutputCap {
		out, _ = Cap(out, scriptOutputCap)
		out += "\n[output was long; the full text is in " + SaveOutput(env, r.Output) + "]"
	}
	if r.Failed() {
		msg := "Script failed on " + r.Message() + " (" + took + ")."
		if r.Line == 0 {
			msg = "Script failed: " + r.Message() + " (" + took + ")."
		}
		if strings.TrimSpace(out) != "" {
			msg += "\nOutput before it stopped:\n" + out
		}
		return Result{Content: msg, Display: "failed: " + firstLine(r.Message(), 70), IsError: true}
	}
	if strings.TrimSpace(out) == "" {
		return Result{Content: "Script completed: " + took + ". It showed nothing: show results with text(value), console.log or return.", Display: took + " · no output"}
	}
	return Result{Content: "Script completed: " + took + ".\n" + out, Display: took}
}

func secondsText(d time.Duration) string {
	if d < 100*time.Millisecond {
		return fmt.Sprintf("%d ms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1f s", d.Seconds())
}
