package tools

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A workflow's critique proposes changes and its review decides which
// hold: the review ends with one confirmed list, each item with its
// evidence, and the fix applies that list and nothing else. Kyro reads
// the list from the reviewer's report itself, so a proposal the review
// rejected never reaches the fix; the workflow's checks seen failing in
// the review go on the list too.

// confirmedHead is the heading a reviewer's report puts its confirmed
// list under; anyHead is any heading, which ends the list; listMark starts
// an item; noneWords start a first line that says the list is empty, in
// brackets or after a list mark, alone or followed by punctuation and why
// ("None: every proposal was rejected.", "Nothing holds.", "- None found").
var (
	confirmedHead = regexp.MustCompile(`(?i)^\s*(#+\s*|\*\*)?confirmed( list)?\b[^a-z]*$`)
	anyHead       = regexp.MustCompile(`^\s*(#+\s+\S|\*\*[^*]+\*\*\s*:?\s*$)`)
	listMark      = regexp.MustCompile(`^\s*([-*•]|\d+[.)])\s+`)
	noneWords     = regexp.MustCompile(`(?i)^\s*(([-*•]|\d+[.)])\s*)?[(\[]?\s*(none|nothing|empty|no (confirmed )?(items?|findings?|issues?|defects?|problems?))(\s+((is|are|was|were)\s+)?(found|holds?|confirmed|survived?|stands?|remains?|left))?\s*($|[)\].,:;!]|\s[-\x{2013}\x{2014}]\s)`)
)

// ParseConfirmed reads the confirmed list from a reviewer's report: the
// items under its last "## Confirmed" heading, up to the next heading,
// each item with the lines that carry on from it and the points listed
// under it (more indented). found is false when the report has no such
// heading; a first line that says there is none ("None", "Nothing holds.")
// is an empty list.
func ParseConfirmed(report string) (items []string, found bool) {
	lines := strings.Split(strings.ReplaceAll(report, "\r\n", "\n"), "\n")
	at := -1
	for i, l := range lines {
		if confirmedHead.MatchString(l) {
			at = i
		}
	}
	if at < 0 {
		return nil, false
	}
	itemAt := 0 // how far the current item is indented
	for _, l := range lines[at+1:] {
		if anyHead.MatchString(l) {
			break
		}
		t := strings.TrimSpace(l)
		switch {
		case t == "":
		case len(items) == 0 && noneWords.MatchString(t):
			return nil, true
		case listMark.MatchString(l) && len(items) > 0 && indentOf(l) > itemAt:
			// A point under the item above, such as its evidence: part of it.
			last := items[len(items)-1]
			sep := "; "
			if strings.HasSuffix(last, ":") || strings.HasSuffix(last, ".") || strings.HasSuffix(last, ";") || strings.HasSuffix(last, ",") {
				sep = " "
			}
			items[len(items)-1] = last + sep + strings.TrimSpace(listMark.ReplaceAllString(l, ""))
		case listMark.MatchString(l):
			items = append(items, strings.TrimSpace(listMark.ReplaceAllString(l, "")))
			itemAt = indentOf(l)
		case len(items) > 0:
			items[len(items)-1] += " " + t
		default:
			items = append(items, t)
			itemAt = indentOf(l)
		}
	}
	return items, true
}

// indentOf is how far a line is indented, a tab as four spaces.
func indentOf(l string) int {
	n := 0
	for _, r := range l {
		switch r {
		case ' ':
			n++
		case '\t':
			n += 4
		default:
			return n
		}
	}
	return n
}

// stepReport is the report of the last agent of role that finished in the
// workflow's phase since that phase began ("" when none did).
func stepReport(env *Env, wf *Workflow, role, phase string) string {
	since := wf.PhaseStart[phase]
	report := ""
	var at time.Time
	for _, it := range env.bg().List() {
		if it.Kind != KindAgent || it.Role != role || it.Phase != phase || it.Running || it.State != "finished" || it.Started.Before(since) {
			continue
		}
		if report == "" || it.Ended.After(at) {
			report, at = it.Report, it.Ended
		}
	}
	return report
}

// reviewerReport is the report of the last reviewer that finished in the
// workflow's review phase since it began ("" when none did).
func reviewerReport(env *Env, wf *Workflow) string {
	return stepReport(env, wf, "reviewer", "review")
}

// stepPart is what Kyro adds to the brief of a workflow step's agent for
// its own part: the critic proposes, the reviewer judges the critique's
// proposals and ends with one confirmed list, and the fix's builder gets
// that list and nothing else.
func stepPart(env *Env, role string) string {
	_, wf := env.State.Snapshot()
	if wf == nil {
		return ""
	}
	switch {
	case role == "critic" && wf.Phase == "critique":
		return "- Your part: compare the result with the plan and propose changes (approach, design, gaps, quality, and what breaks it), each with its reason and, where you can, its evidence (a failing input, an exact trace, a plan item not met). Change nothing: the review that follows decides which proposals hold.\n"
	case role == "reviewer" && wf.Phase == "review":
		var b strings.Builder
		proposals := strings.TrimSpace(stepReport(env, wf, "critic", "critique"))
		if proposals == "" {
			proposals = strings.TrimSpace(wf.Results["critique"])
		}
		switch {
		case proposals == "":
			b.WriteString("- The critique proposed nothing.\n")
		case len(proposals) > 3000 && env.TmpDir != "":
			os.MkdirAll(env.TmpDir, 0o700)
			path := filepath.Join(env.TmpDir, fmt.Sprintf("workflow-critique-%d.md", time.Now().UnixNano()))
			if os.WriteFile(path, []byte(env.Secrets.Scrub(proposals)+"\n"), 0o600) == nil {
				b.WriteString("- The critique's proposals to judge: " + path + " (read it with read_file).\n")
				break
			}
			fallthrough
		default:
			b.WriteString("- The critique's proposals to judge:\n" + indentLines(env.Secrets.Scrub(proposals), "  ") + "\n")
		}
		b.WriteString("- Your part: judge every proposal: confirmed only with evidence (a failing test, an exact trace, a plan item not met), else rejected with its reason. Add the real defects you find yourself (correctness, regressions). Run the workflow's checks and the tests with try_checks on the project: every failing check is confirmed. Change nothing.\n")
		b.WriteString("- End your report with a line \"## Confirmed\" and under it each confirmed item on its own line starting with \"- \", with its evidence (\"None\" when nothing holds), then \"## Rejected\" with each rejected proposal and why. Nothing unconfirmed goes under Confirmed: the fix applies that list and nothing else.\n")
		return b.String()
	case role == "builder" && wf.Phase == "fix":
		part := "- " + confirmedText(wf.Confirmed) + "\n- Fix only these. What the review rejected or did not confirm stays as it is.\n"
		if scripts := slices.Sorted(maps.Keys(wf.CheckFiles)); len(scripts) > 0 {
			// Said before the builder tries: a locked script is refused
			// however it is written to.
			part += "- The check scripts " + strings.Join(scripts, ", ") + " stay as agreed: every change to them is refused. A check a fix needs beyond them goes in a copy of the script it extends, named as " + nextCheckName(env.Root, scripts[0]) + " for " + scripts[0] + "; " + correctedThen(env, "the script it extends") + ".\n"
		}
		return part
	}
	return ""
}

// indentLines puts pad before each line of s.
func indentLines(s, pad string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = pad + l
	}
	return strings.Join(lines, "\n")
}

// reviewConfirmed is the confirmed list the review ends with: the one in
// the reviewer's report when it has one (Kyro's own reading, whatever the
// model passes), else the confirmed argument; with the workflow's checks
// seen failing in the review, and a change to files made while nothing
// may change them. ok is false when there is neither a list nor anything
// Kyro adds.
func reviewConfirmed(env *Env, wf *Workflow, args map[string]any) (list []string, ok bool) {
	if items, found := ParseConfirmed(reviewerReport(env, wf)); found {
		list, ok = items, true
	} else if raw, given := args["confirmed"]; given && raw != nil {
		ok = true
		switch v := raw.(type) {
		case []any:
			for _, x := range v {
				if t := strings.TrimSpace(fmt.Sprint(x)); t != "" {
					list = append(list, t)
				}
			}
		case string:
			// A list sent as text: JSON, or one item a line.
			var arr []string
			if json.Unmarshal([]byte(v), &arr) == nil {
				for _, x := range arr {
					if t := strings.TrimSpace(x); t != "" {
						list = append(list, t)
					}
				}
			} else if items, _ := ParseConfirmed("## Confirmed\n" + v); len(items) > 0 {
				list = items
			}
		}
	}
	for _, f := range wf.ReviewFails {
		if !containsString(list, f) {
			list = append(list, f)
		}
	}
	if st := wf.PhaseStart["critique"]; !st.IsZero() && env.State.ChangedSince(st) {
		list = append(list, "Files changed during the critique or the review, which change nothing: keep each change only with a test that proves it, else undo it.")
	}
	return list, ok || len(list) > 0
}

// confirmedText is the confirmed list as the fix is given it, numbered.
func confirmedText(list []string) string {
	if len(list) == 0 {
		return "Confirmed by the review: nothing."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The confirmed list (%s), the only things this fix changes, each with a test that proves it:", countText(len(list), "item", "items"))
	for i, c := range list {
		fmt.Fprintf(&b, "\n%d. %s", i+1, oneLine(c))
	}
	return b.String()
}

// untestedConfirmed is the review's confirmed list when the fix wrote no
// test file and no check script, so nothing Kyro runs proves any item of
// it but a check seen failing in the review; none when it wrote one, or
// there was no fix.
func untestedConfirmed(env *Env, wf *Workflow) []string {
	from, to := wf.PhaseStart["fix"], wf.PhaseEnd["fix"]
	if len(wf.Confirmed) == 0 || from.IsZero() {
		return nil
	}
	if to.Before(from) {
		to = time.Now() // the fix is under way
	}
	s := env.State
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, at := range s.changedAt {
		if !at.Before(from) && !at.After(to) && (testFile(filepath.ToSlash(Rel(env.Root, p))) || IsCheckFile(env.Root, p)) {
			return nil
		}
	}
	return slices.DeleteFunc(slices.Clone(wf.Confirmed), func(c string) bool { return containsString(wf.ReviewFails, c) })
}

// numbered lists items on one line, each numbered, cut to n runes and
// without its full stop.
func numbered(items []string, n int) string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = fmt.Sprintf("%d. %s", i+1, strings.TrimRight(shortLine(it, n), "."))
	}
	return strings.Join(out, "; ")
}

// NoteReviewFails records the workflow's checks a try_checks run in the
// review found failing, each with how it ended: they go on the confirmed
// list. Only a run on the project as it is counts (in it, or in a fresh
// copy of it), and only the checks the workflow runs.
func NoteReviewFails(env *Env, where string, failed map[string]string) {
	switch where {
	case "", "project", ".", CopyName:
	default:
		return
	}
	s := env.State
	s.mu.Lock()
	defer s.mu.Unlock()
	wf := s.Workflow
	if wf == nil || wf.Phase != "review" || len(failed) == 0 {
		return
	}
	for _, c := range wf.Checks {
		how, ok := failed[c]
		if !ok {
			continue
		}
		item := fmt.Sprintf("The check `%s` fails on the project as it is (%s): make it pass without changing the check.", c, how)
		dup := false
		for _, have := range wf.ReviewFails {
			if strings.HasPrefix(have, fmt.Sprintf("The check `%s` fails", c)) {
				dup = true
			}
		}
		if !dup {
			wf.ReviewFails = append(wf.ReviewFails, item)
		}
	}
}

// FinalChecksFailedDisplay is the line a verify shows when the final checks
// failed and the workflow stopped.
const FinalChecksFailedDisplay = "checks failed · workflow stopped"

// finalChecksFailed ends a workflow whose final checks failed: they only
// verify, so nothing is fixed after them and nothing runs again. It is
// kept as stopped in final_checks with why, the agents and jobs it started
// are stopped, the files stay as they are, and its goal is not met. The
// model is told to show the user exactly what failed and to fix nothing.
func finalChecksFailed(env *Env, what string) Result {
	return stopFinalChecks(env, what, "Show the user exactly what failed: each failing check and the lines of its output that say why, in a few lines.")
}

// stopFinalChecks is finalChecksFailed with what the model shows the user
// (tell).
func stopFinalChecks(env *Env, what, tell string) Result {
	s := env.State
	_, wf := s.Snapshot()
	if wf == nil || wf.Phase != "final_checks" {
		return errResult("no workflow is in its final checks")
	}
	running := workflowWork(env, wf)
	names := stopWork(env, running, "Kyro")
	now := time.Now()
	s.mu.Lock()
	if s.Workflow.Results == nil {
		s.Workflow.Results = map[string]string{}
	}
	if s.Workflow.PhaseEnd == nil {
		s.Workflow.PhaseEnd = map[string]time.Time{}
	}
	s.Workflow.Results["final_checks"] = what
	s.Workflow.Stopped, s.Workflow.StoppedIn = FinalChecksFailed, "final_checks"
	s.Workflow.PhaseEnd["final_checks"] = now
	s.Workflow.PhaseEnd["done"] = now
	s.Workflow.Phase = "done"
	s.mu.Unlock()
	if GoalOwns(s.GoalSnapshot(), wf) {
		s.EndGoal("not_met", "the final checks failed: "+what)
	}
	settleWork(env, running)
	msg := "The final checks failed (" + what + "), so Kyro has stopped the workflow as checks failed. The final checks only verify: nothing is fixed after them and nothing runs again."
	if len(names) > 0 {
		msg += " Stopped with it: " + strings.Join(names, ", ") + "."
	}
	msg += " " + tell + " Fix nothing and do not carry on with the workflow's work: the user decides what comes next."
	return Result{Content: msg, Display: FinalChecksFailedDisplay, IsError: true}
}
