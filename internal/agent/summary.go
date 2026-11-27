package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// readableCheck is a check short and plain enough to show as it is.
func readableCheck(c string) bool {
	return len(c) <= 50 && !strings.ContainsAny(c, "\n;|$`'\"")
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
	case "save_memory":
		return "" // its line says it: saved, updated or deleted, with the text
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
	}
	b, _ := json.Marshal(args)
	return firstLine(string(b), 80)
}
