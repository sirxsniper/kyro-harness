package agent

import (
	"path/filepath"
	"regexp"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A helper's events feed its progress view (tools.AgentProgress): each
// tool call in a few words with its outcome, the files it changed with
// their lines, and the last words it wrote.

// follow takes one of a helper's events into its progress view.
func (s *bgUI) follow(e Event) {
	switch e.Kind {
	case EvToolStart:
		s.p.DoingShown(e.toldStep(), e.shownStep())
		if e.ModelSummary != "" && e.ModelSummary != e.Summary {
			s.mu.Lock()
			if s.told == nil {
				s.told = map[string]string{}
			}
			s.told[e.Tool+"\x00"+e.Summary] = e.ModelSummary
			s.mu.Unlock()
		}
	case EvToolEnd:
		key := e.Tool + "\x00" + e.Summary
		s.mu.Lock()
		told, ok := s.told[key]
		delete(s.told, key)
		s.mu.Unlock()
		if !ok {
			told = e.Summary
		}
		s.p.Ended(actLine(e.Tool, told, e.Summary, e.Display, e.Output, e.IsError))
		if e.ChangedFile != "" {
			s.p.Changed(e.ChangedFile, e.Added, e.Removed)
		}
	case EvText:
		s.p.Wrote(e.Text, false)
	case EvReasoning:
		s.p.Wrote(e.Text, true)
	}
}

// changedFile is the file a change made, as the model is told it, with
// the lines added and removed; "" for a file outside the project, such as
// a throwaway one under $KYRO_TMP.
func changedFile(root string, c *tools.FileChange) (string, int, int) {
	p := tools.Rel(root, c.Path)
	if filepath.IsAbs(filepath.FromSlash(p)) {
		return "", 0, 0
	}
	add, del := tools.DiffCounts(c.Old, c.New)
	return p, add, del
}

// actMax is the most an action of the progress view takes, in characters.
const actMax = 140

// actLine is one tool call of a helper in a few words with its outcome:
// "read index.html, 1240 lines", "edited style.css +12 -3", "ran npm
// test: 2 failed". told is the call's summary as the model is told it,
// shown as the screen draws it (the display goes with that one).
func actLine(tool, told, shown, display, output string, isError bool) string {
	what := AfterPath(tool, shown, display)
	if isError && what != "" && !strings.HasPrefix(what, "exit ") {
		what = "failed: " + what
	}
	told = firstLine(told, 70)
	var s string
	switch tool {
	case "read_file":
		s = joinAct("read "+told, ", ", what)
	case "write_file":
		s = joinAct("wrote "+told, ", ", what)
	case "edit":
		s = joinAct("edited "+told, " ", what)
	case "run_shell_command":
		s = joinAct("ran "+told, ": ", shellOutcome(display, output))
	case "verify", "try_checks":
		s = joinAct("ran "+tool+" ("+told+")", ": ", what)
	case "grep_search":
		s = joinAct("searched "+told, ": ", what)
	case "repo_map":
		s = joinAct("mapped "+told, ": ", what)
	case "glob":
		s = joinAct("listed "+told, ": ", what)
	case "web_search":
		s = joinAct("searched the web for "+strings.TrimPrefix(told, "search "), ": ", what)
	case "web_fetch":
		s = joinAct("fetched "+told, ": ", what)
	case "todo_write":
		s = joinAct("updated its task list", ": ", what)
	default:
		s = joinAct(strings.TrimSpace(tool+" "+told), ": ", what)
	}
	return firstLine(s, actMax)
}

// joinAct puts an action and its outcome together ("read a.go, 3 lines"),
// or the action alone when there is no outcome.
func joinAct(act, sep, outcome string) string {
	if strings.TrimSpace(outcome) == "" {
		return act
	}
	return act + sep + outcome
}

// shellOutcome is how a command ended, in a few words: its tests' tally
// when its output has one ("2 failed, 10 passed"), else its exit as the
// screen says it ("exit 1").
func shellOutcome(display, output string) string {
	exit, _, _ := strings.Cut(display, " · ")
	tally := testTally(output)
	switch {
	case tally == "":
		return exit
	case exit != "exit 0" && strings.HasPrefix(exit, "exit "):
		return tally + ", " + exit
	}
	return tally
}

var (
	reTally  = regexp.MustCompile(`(?i)\b(\d+)\s+(failed|failing|failures?|passed|passing|errors?|skipped)\b`)
	reGoFail = regexp.MustCompile(`(?m)^\s*--- FAIL: `)
)

// testTally finds a test run's counts in a command's output: the last
// line that counts passed or failed tests ("Tests: 2 failed, 10 passed"),
// or Go's failed tests; "" when there is none.
func testTally(output string) string {
	lines := strings.Split(output, "\n")
	for i := len(lines) - 1; i >= 0 && i >= len(lines)-200; i-- {
		ms := reTally.FindAllStringSubmatch(lines[i], -1)
		if len(ms) == 0 {
			continue
		}
		var parts []string
		for _, m := range ms {
			parts = append(parts, m[1]+" "+strings.ToLower(m[2]))
		}
		return strings.Join(parts, ", ")
	}
	if n := len(reGoFail.FindAllString(output, -1)); n > 0 {
		return plural(n, "test") + " failed"
	}
	return ""
}
