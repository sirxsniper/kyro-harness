package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/session"
)

// SessionSearch finds words in this project's earlier sessions, so the
// model can look up what was said or done before ("as we did last week").
type SessionSearch struct{}

func (SessionSearch) Name() string { return "session_search" }
func (SessionSearch) Description() string {
	return "Search this project's earlier sessions (what the user and you said) for words, newest first, with the lines that match. Use it when the user refers to earlier work."
}
func (SessionSearch) Schema() map[string]any {
	return schema([]string{"query"}, map[string]any{
		"query": prop("string", "Words that must all appear on a line."),
		"limit": prop("integer", "Most sessions shown (default 5)."),
	})
}

func (SessionSearch) Run(ctx context.Context, env *Env, args map[string]any) Result {
	q := strings.Fields(strings.ToLower(str(args, "query")))
	if len(q) == 0 {
		return errResult("give query: the words to look for")
	}
	if env.SessionsDir == "" {
		return errResult("earlier sessions are not saved here")
	}
	limit := max(1, min(num(args, "limit", 5), 20))
	var out strings.Builder
	found, sessions := 0, 0
	for _, s := range session.List(env.SessionsDir) {
		if s.Path == env.SessionPath {
			continue // this conversation is in the context already
		}
		var lines []string
		for _, line := range strings.Split(s.Text, "\n") {
			low := strings.ToLower(line)
			all := true
			for _, w := range q {
				if !strings.Contains(low, w) {
					all = false
					break
				}
			}
			if all && strings.TrimSpace(line) != "" {
				lines = append(lines, strings.TrimSpace(line))
			}
		}
		if len(lines) == 0 {
			continue
		}
		sessions++
		if sessions > limit {
			continue
		}
		found += len(lines)
		fmt.Fprintf(&out, "%q · %s · %s\n", s.Title, s.Started.Format("Mon 2 Jan 2006 15:04"), countText(s.Turns, "turn", "turns"))
		for i, l := range lines {
			if i == 3 {
				fmt.Fprintf(&out, "  … %d more lines\n", len(lines)-3)
				break
			}
			if r := []rune(l); len(r) > 240 {
				l = string(r[:240]) + "…"
			}
			out.WriteString("  " + l + "\n")
		}
		out.WriteString("\n")
	}
	if sessions == 0 {
		return Result{Content: "No earlier session in this project has all of: " + strings.Join(q, " ") + ".", Display: "no match"}
	}
	head := fmt.Sprintf("%s match", countText(sessions, "session", "sessions"))
	if sessions > limit {
		head += fmt.Sprintf(" (the newest %d shown)", limit)
	}
	return Result{Content: head + ":\n\n" + strings.TrimRight(out.String(), "\n"), Display: head}
}
