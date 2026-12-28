package agent

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// readableCheck is a check short and plain enough to show as it is.
func readableCheck(c string) bool {
	return len(c) <= 50 && !strings.ContainsAny(c, "\n;|$`'\"")
}

// pathArg is the argument naming the file or folder a tool works on.
var pathArg = map[string]string{"read_file": "file_path", "write_file": "file_path", "edit": "file_path", "lsp": "file_path", "grep_search": "path", "glob": "path", "approve_plan": "plan_file"}

// SummariseIn is Summarise as the screen shows it for the project at root:
// the path a tool works on in the form its result line gives it (see
// tools.ShowPath), so the line can show it once, and the project's own
// paths elsewhere in it relative to the project.
func SummariseIn(root, name string, args map[string]any) string {
	return summariseWith(root, name, args, tools.ShowPath)
}

// summariseTold is Summarise as the model is told it for the project at
// root: the path a tool works on in the form its results give it (see
// tools.Rel), which the shell reads as it is.
func summariseTold(root, name string, args map[string]any) string {
	return summariseWith(root, name, args, func(root, p string) string { return tools.Rel(root, tools.Resolve(root, p)) })
}

// summariseWith is Summarise with the path a tool works on in the form
// form gives it, and the project's own paths elsewhere in it relative to
// the project.
func summariseWith(root, name string, args map[string]any, form func(root, p string) string) string {
	if k := pathArg[name]; k != "" {
		if p, ok := args[k].(string); ok && strings.TrimSpace(p) != "" {
			given := maps.Clone(args)
			given[k] = form(root, p)
			args = given
		}
	}
	s := Summarise(name, args)
	if root != "" {
		s = strings.ReplaceAll(s, root+string(os.PathSeparator), "")
	}
	return s
}

// shownPath is the path a tool works on as the screen shows it, or ""
// for a tool that names none.
func shownPath(root, name string, args map[string]any) string {
	p, _ := args[pathArg[name]].(string)
	return tools.ShowPath(root, p)
}

// showArgPath gives the path a tool works on, where s names it as the
// model is told it (tools.Rel), in the form the screen shows it (see
// tools.ShowPath). The two differ only outside the project.
func showArgPath(root, name string, args map[string]any, s string) string {
	k := pathArg[name]
	if k == "" || s == "" {
		return s
	}
	p, _ := args[k].(string)
	if strings.TrimSpace(p) == "" {
		return s
	}
	rel, shown := tools.Rel(root, tools.Resolve(root, p)), tools.ShowPath(root, p)
	if rel == shown {
		return s
	}
	return strings.ReplaceAll(s, rel, shown)
}

// Summarise makes the one-line description of a tool call shown on screen.
func Summarise(name string, args map[string]any) string {
	g := func(k string) string {
		v, ok := args[k]
		if !ok || v == nil {
			return ""
		}
		return fmt.Sprint(v)
	}
	switch name {
	case "read_file", "write_file", "edit":
		return g("file_path")
	case "glob":
		return g("pattern")
	case "repo_map":
		if focus := g("focus"); focus != "" {
			return focus
		}
		return "the project"
	case "grep_search":
		s := "“" + g("pattern") + "”"
		if p := g("path"); p != "" {
			s += " in " + p
		}
		return s
	case "run_shell_command":
		return firstLine(g("command"), 100)
	case "web_search":
		return "search “" + g("query") + "”"
	case "browser":
		return tools.BrowserWords(args, nil)
	case "web_fetch", "screenshot":
		return g("url")
	case "todo_write":
		return "task list"
	case "workflow":
		if g("action") == "advance" {
			if p := g("phase"); p != "" {
				return "→ " + p
			}
			return "advance" // to the one phase that can come next
		}
		return strings.TrimSpace(g("action") + " " + firstLine(g("goal"), 60))
	case "ask_user":
		return firstLine(g("question"), 80)
	case "approve_plan":
		return g("plan_file")
	case "memory", "save_memory":
		return "" // its line says it: saved, updated, forgot or searched, with the text
	case "session_search":
		return "“" + firstLine(g("query"), 60) + "” in earlier sessions"
	case "verify":
		var checks []string
		if list, ok := args["checks"].([]any); ok {
			for _, c := range list {
				if t := strings.TrimSpace(fmt.Sprint(c)); t != "" {
					checks = append(checks, t)
				}
			}
		}
		switch {
		case len(checks) == 0:
			return "the project's checks"
		case len(checks) == 1 && readableCheck(checks[0]):
			return "the project's checks + " + checks[0]
		}
		return fmt.Sprintf("the project's checks + %d given", len(checks))
	case "try_checks":
		n := len(tools.TryChecksList(args))
		where := g("where")
		if v, _ := tools.TryVariantsList(args); len(v) > 0 {
			where = "fresh copies" // planted bugs never run in the project
		} else if where == "" {
			where = "project"
		}
		return fmt.Sprintf("%s in %s", plural(n, "check"), where)
	case "agent":
		return tools.AgentLabel(g("role"), g("task"), g("title"), "") // the result's line says when it runs in the background
	case "jobs":
		return strings.TrimSpace(g("action") + " " + g("id"))
	case "lsp":
		s := g("action") + " " + g("file_path")
		if sym := g("symbol"); sym != "" {
			return s + " " + sym
		}
		if l := g("line"); l != "" {
			s += ":" + l
			if c := g("column"); c != "" {
				s += ":" + c
			}
		}
		return s
	case "skill":
		return g("name")
	case "codemode":
		return codemodeSummary(g("code"))
	case "make_picture", "make_song": // Kyro Cloud's: what it makes, in the words asked
		if g("prompt") == "" && g("song_id") != "" {
			return "song " + g("song_id")
		}
		return "“" + firstLine(g("prompt"), 70) + "”"
	case "retouch_picture":
		return strings.TrimSpace(strings.ReplaceAll(g("action"), "_", " ") + " " + g("image"))
	}
	b, _ := json.Marshal(args)
	return firstLine(string(b), 80)
}

// AfterPath is what a tool's display adds to its summary when the two are
// read together, on a tool line or a progress line: a display that repeats
// the summary ("calc.go · 16 lines"), or starts with the path it names
// ("~/notes/a.js · new, +2 lines"), gives only the rest, so the file is
// named once, and one cut short inside the summary's own words gives
// nothing.
func AfterPath(tool, summary, display string) string {
	if display == "" || display == summary {
		return ""
	}
	if _, rest, ok := LeadPath(tool, summary, display); ok {
		return strings.TrimSpace(rest)
	}
	if cut, ok := strings.CutSuffix(display, "…"); ok && strings.HasPrefix(summary, cut) {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(display, summary), " · "))
}

// LeadPath splits off the start of text, a file tool's display or the
// reason it failed, when that start is the path its summary names already:
// "src/sim.js cannot be read: …" after "src/sim.js", "~/notes does not
// exist; …" after "“tick” in ~/notes", "src/sim.go is a folder; …" after
// "hover src/sim.go:3". It gives the path and the rest of text, without
// what parted them.
func LeadPath(tool, summary, text string) (path, rest string, ok bool) {
	named, more := "", false // more: the summary goes on after the path
	switch tool {
	case "read_file", "write_file", "edit", "approve_plan":
		named = summary
	case "grep_search":
		if i := strings.LastIndex(summary, "” in "); i >= 0 {
			named = summary[i+len("” in "):]
		}
	case "lsp":
		_, named, _ = strings.Cut(summary, " ") // after the action
		more = true                             // with its line or symbol
	}
	if named == "" {
		return "", text, false
	}
	// The longest start of text, up to a space, that is the whole path: a
	// path may hold spaces of its own.
	n := 0
	for i := 0; i < len(text) && i <= len(named)+1; i++ {
		if text[i] != ' ' {
			continue
		}
		p := strings.TrimSuffix(text[:i], ":")
		if p == "" || !strings.HasPrefix(named, p) {
			continue
		}
		if after := named[len(p):]; after == "" || (more && (after[0] == ':' || after[0] == ' ')) {
			path, n = p, i+1
		}
	}
	if n == 0 {
		return "", text, false
	}
	return path, strings.TrimLeft(text[n:], " ·"), true
}
