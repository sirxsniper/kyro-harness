package tools

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"

	"mvdan.cc/sh/v3/syntax"
)

// Kyro's jobs are reached with the jobs tool. A model sometimes types a
// call of it as a shell command ("jobs stop 13", as Kyro's own words name
// it), and the shell's own jobs, which knows only the shell's jobs, does
// nothing with it: the server it meant to stop runs on. Kyro calls the
// jobs tool for such calls at the start of a command (with || true after
// one, too), then runs the rest; one further on, or piped, is refused with
// the call to make instead. The command is read as bash reads it, so the
// words in quoted text or a here-document are no call.

// jobsActions are the jobs tool's actions, as a call written as a shell
// command names them: the shell's own jobs takes none of them.
const jobsActions = `(stop_all|stop|wait|list|output|tell)`

var (
	// reJobsAction is one of jobsActions alone.
	reJobsAction = regexp.MustCompile(`^` + jobsActions + `$`)
	// reLeadJobs is such a call at the start of a command bash cannot
	// read: its action and what follows it.
	reLeadJobs = regexp.MustCompile(`^\s*jobs[ \t]+` + jobsActions + `\b([^;&|\n]*)`)
	// reRedirect is where a command's output or errors go (2>/dev/null).
	reRedirect = regexp.MustCompile(`\d*(?:>>?|&>)&?[ \t]*\S+`)
)

// shellJob is one call of the jobs tool written as a shell command.
type shellJob struct {
	text string         // as written
	args map[string]any // the jobs tool's arguments; nil when they cannot be read from it
	sep  string         // what comes after it: "&&", ";", or "" at the end
}

// shellJobs splits off the calls of the jobs tool a command starts with
// ("jobs stop 5; git status", "jobs stop 5 || true") from the rest of it.
// refuse is set instead when one cannot be read as a call (jobs tell, a
// number missing), or when one comes after another command or is piped,
// where it would run out of turn. A command bash cannot read is refused
// when it starts with a call, and else left whole.
func shellJobs(command string) (calls []shellJob, rest, refuse string) {
	f, ok := readBash(command)
	if !ok {
		if m := reLeadJobs.FindStringSubmatch(command); m != nil {
			return nil, command, jobsRefusal([]shellJob{{text: strings.TrimSpace(m[0]), args: jobsArgs(m[1], m[2])}})
		}
		return nil, command, ""
	}
	// The command's statements in order, each with the && ; or || before it.
	type step struct {
		s  *syntax.Stmt
		op string
	}
	var steps []step
	var flat func(s *syntax.Stmt, op string)
	flat = func(s *syntax.Stmt, op string) {
		if b, ok := s.Cmd.(*syntax.BinaryCmd); ok && b.Op != syntax.Pipe && b.Op != syntax.PipeAll && !s.Negated && !s.Background && len(s.Redirs) == 0 {
			flat(b.X, op)
			flat(b.Y, b.Op.String())
			return
		}
		steps = append(steps, step{s, op})
	}
	for _, s := range f.Stmts {
		flat(s, ";")
	}
	text := func(n syntax.Node) string { return command[n.Pos().Offset():n.End().Offset()] }
	lead := map[*syntax.CallExpr]bool{}
	var bad []shellJob
	i := 0
	for i < len(steps) {
		ce, action, ok := jobsCallIn(steps[i].s.Cmd)
		if !ok || steps[i].s.Negated || steps[i].s.Background {
			break
		}
		next := i + 1
		if next < len(steps) && steps[next].op == "||" {
			if !trueOnly(steps[next].s) {
				break
			}
			next++ // jobs stop 3 || true: on whatever it gives
		}
		end := ce.End().Offset()
		for _, r := range steps[i].s.Redirs {
			end = max(end, r.End().Offset())
		}
		c := shellJob{text: command[ce.Pos().Offset():end], args: callArgs(command, ce, action)}
		if c.args == nil {
			bad = append(bad, c)
		}
		if next < len(steps) {
			c.sep = steps[next].op
		}
		calls, lead[ce] = append(calls, c), true
		i = next
	}
	if i < len(steps) {
		rest = strings.TrimSpace(command[steps[i].s.Pos().Offset():])
	}
	syntax.Walk(f, func(n syntax.Node) bool {
		if ce, action, ok := jobsCallIn(n); ok && !lead[ce] {
			bad = append(bad, shellJob{text: text(ce), args: callArgs(command, ce, action)})
		}
		return true
	})
	if len(bad) > 0 {
		return nil, command, jobsRefusal(bad)
	}
	return calls, rest, ""
}

// readBash reads a command as bash does; false when it cannot, or the
// command is too long to read (the parser nests as deep as the brackets).
func readBash(command string) (*syntax.File, bool) {
	if len(command) > maxNulSource {
		return nil, false
	}
	f, err := syntax.NewParser(syntax.Variant(syntax.LangBash)).Parse(strings.NewReader(command), "")
	return f, err == nil
}

// callArgs are the jobs tool's arguments for a call of it written as a
// shell command, with its action (jobsArgs).
func callArgs(command string, ce *syntax.CallExpr, action string) map[string]any {
	var tail []string
	for _, w := range ce.Args[2:] {
		tail = append(tail, command[w.Pos().Offset():w.End().Offset()])
	}
	return jobsArgs(action, strings.Join(tail, " "))
}

// jobsCallIn is the call of the jobs tool a command of the shell is, with
// its action: "jobs" then one of jobsActions, as plain words.
func jobsCallIn(n syntax.Node) (*syntax.CallExpr, string, bool) {
	ce, ok := n.(*syntax.CallExpr)
	if !ok || len(ce.Args) < 2 || ce.Args[0].Lit() != "jobs" || !reJobsAction.MatchString(ce.Args[1].Lit()) {
		return nil, "", false
	}
	return ce, ce.Args[1].Lit(), true
}

// trueOnly reports whether a statement is true or : alone, which does
// nothing.
func trueOnly(s *syntax.Stmt) bool {
	ce, ok := s.Cmd.(*syntax.CallExpr)
	return ok && len(ce.Args) == 1 && len(s.Redirs) == 0 && (ce.Args[0].Lit() == "true" || ce.Args[0].Lit() == ":")
}

// jobsArgs are the jobs tool's arguments for action with the words after
// it (the job's number, a redirect of its output): nil when they are not
// a call it takes as written.
func jobsArgs(action, tail string) map[string]any {
	words := strings.Fields(reRedirect.ReplaceAllString(tail, " "))
	switch action {
	case "list", "stop_all":
		if len(words) == 0 {
			return map[string]any{"action": action}
		}
	case "stop", "wait", "output":
		if len(words) == 2 && (words[0] == "job" || words[0] == "agent") {
			words = words[1:]
		}
		if len(words) != 1 {
			return nil
		}
		n, err := strconv.Atoi(strings.TrimLeft(words[0], "%#"))
		if err == nil && n > 0 {
			return map[string]any{"action": action, "id": float64(n)}
		}
	}
	return nil
}

// jobsCall names a call of the jobs tool: "action stop, id 5".
func jobsCall(text string, args map[string]any) string {
	if args == nil {
		action := strings.Fields(text)[1]
		switch action {
		case "tell":
			return "action tell, the agent's number and the message"
		case "list", "stop_all":
			return "action " + action
		}
		return "action " + action + " and the job's number"
	}
	s := "action " + args["action"].(string)
	if id, ok := args["id"].(float64); ok {
		s += fmt.Sprintf(", id %d", int(id))
	}
	return s
}

// jobsRefusal refuses a command with calls of the jobs tool written in it
// that Kyro does not call for it.
func jobsRefusal(calls []shellJob) string {
	var texts, tools []string
	for _, c := range calls {
		texts = append(texts, "`"+c.text+"`")
		tools = append(tools, "("+jobsCall(c.text, c.args)+")")
	}
	is := "is a call"
	if len(calls) > 1 {
		is = "are calls"
	}
	return fmt.Sprintf("Not run: %s %s of Kyro's jobs tool, not a shell command: the shell's own jobs knows nothing of Kyro's jobs and would do nothing. Call the jobs tool %s, and run the rest of the command without it.",
		strings.Join(texts, " and "), is, strings.Join(tools, " and "))
}

// runShellJobs calls the jobs tool for each of calls, then runs the rest
// of the command with the shell tool's arguments: only the calls when
// nothing is left, or when one before && failed.
func runShellJobs(ctx context.Context, env *Env, shell RunShell, args map[string]any, calls []shellJob, rest string) Result {
	var out strings.Builder
	var named, shown []string
	failed, stop := false, false
	for _, c := range calls {
		r := Result{Content: ReviewFirst(env, (JobsTool{}).Name(), c.args), Display: "the pictures' review first", IsError: true}
		if r.Content == "" { // a stop waits for the review of the pictures, as the tool's does
			r = JobsTool{}.Run(ctx, env, c.args)
		}
		named = append(named, "`"+c.text+"` ("+jobsCall(c.text, c.args)+")")
		shown = append(shown, r.Display)
		out.WriteString(strings.TrimSpace(r.Content) + "\n")
		if r.IsError {
			failed = true
			if stop = c.sep == "&&"; stop {
				break
			}
		}
	}
	head := fmt.Sprintf("[Kyro] jobs is Kyro's tool, not a shell command, so Kyro called the jobs tool for %s: call it as a tool next time.\n", strings.Join(named, " and "))
	if stop && rest != "" {
		out.WriteString("The rest of the command was not run, as it came after &&.\n")
	}
	if rest == "" || stop {
		// The jobs tool ran; no shell command did.
		return Result{Content: head + out.String(), Display: strings.Join(shown, " · "), IsError: failed, Exit: -1}
	}
	more := maps.Clone(args)
	more["command"] = rest
	r := shell.Run(ctx, env, more)
	r.Content = head + out.String() + "\n" + r.Content
	return r
}
