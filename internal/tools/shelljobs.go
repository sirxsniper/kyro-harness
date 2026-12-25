package tools

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"strconv"
	"strings"
)

// Kyro's jobs are reached with the jobs tool. A model sometimes types a
// call of it as a shell command ("jobs stop 13", as Kyro's own words name
// it), and the shell's own jobs, which knows only the shell's jobs, does
// nothing with it: the server it meant to stop runs on. Kyro calls the
// jobs tool for such calls at the start of a command, then runs the rest;
// one further on is refused with the call to make instead.

// jobsActions are the jobs tool's actions, as a call written as a shell
// command names them: the shell's own jobs takes none of them.
const jobsActions = `(stop_all|stop|wait|list|output|tell)`

var (
	// reLeadJobs is such a call at the start of a command: its action,
	// what follows it, and the ; && or newline after it.
	reLeadJobs = regexp.MustCompile(`^\s*jobs[ \t]+` + jobsActions + `\b([^;|\n]*?)[ \t]*(&&|;|\n|$)`)
	// reLaterJobs is one after another command.
	reLaterJobs = regexp.MustCompile(`(?:[;&|\n(]|&&|\|\|)\s*jobs[ \t]+` + jobsActions + `\b([^;&|\n)]*)`)
	// reRedirect is where a command's output or errors go (2>/dev/null).
	reRedirect = regexp.MustCompile(`\d*(?:>>?|&>)&?[ \t]*\S+`)
)

// shellJob is one call of the jobs tool written as a shell command.
type shellJob struct {
	text string         // as written
	args map[string]any // the jobs tool's arguments; nil when they cannot be read from it
	sep  string         // what comes after it: "&&", ";", "\n", or "" at the end
}

// shellJobs splits off the calls of the jobs tool a command starts with
// ("jobs stop 5; git status") from the rest of it. refuse is set instead
// when one cannot be read as a call (jobs tell, a number missing), or
// when one comes after another command, where it would run out of turn.
func shellJobs(command string) (calls []shellJob, rest, refuse string) {
	rest = command
	for {
		m := reLeadJobs.FindStringSubmatchIndex(rest)
		if m == nil {
			break
		}
		c := shellJob{text: strings.TrimSpace(rest[m[0]:m[5]]), sep: rest[m[6]:m[7]]}
		c.args = jobsArgs(rest[m[2]:m[3]], rest[m[4]:m[5]])
		calls = append(calls, c)
		rest = rest[m[1]:]
	}
	var bad []shellJob
	for _, c := range calls {
		if c.args == nil {
			bad = append(bad, c)
		}
	}
	for _, m := range reLaterJobs.FindAllStringSubmatch(rest, -1) {
		bad = append(bad, shellJob{text: strings.TrimSpace("jobs " + m[1] + " " + strings.TrimSpace(m[2])), args: jobsArgs(m[1], m[2])})
	}
	if len(bad) > 0 {
		return nil, command, jobsRefusal(bad)
	}
	return calls, strings.TrimSpace(rest), ""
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
		if action == "tell" {
			return "action tell, the agent's number and the message"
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
		return Result{Content: head + out.String(), Display: strings.Join(shown, " · "), IsError: failed}
	}
	more := maps.Clone(args)
	more["command"] = rest
	r := shell.Run(ctx, env, more)
	r.Content = head + out.String() + "\n" + r.Content
	return r
}
