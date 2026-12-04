package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"time"
)

// With plan_review on, before the user sees a plan Kyro has it reviewed: a
// fresh reviewer goes through it against the code, and the model deals with
// what it found. That one review is all a version of the plan gets before
// the user is asked, told what the review noted and whether the plan
// changed after it.
// A change made once the user approved it is reviewed again, afresh. A
// plan is reviewed and fixed, not critiqued: the critic tries to break the
// built work, once there is something to break.

// maxPlanRounds is how many reviews a plan gets in all: one before the user
// first sees it, and one for each change made after they approved it; a
// change after the last goes to the user without a review.
const maxPlanRounds = 3

// planReview is where one plan is in its review.
type planReview struct {
	round    int    // reviews run
	final    bool   // this version had its review: the user is asked next
	self     bool   // the model made that review itself (no subagent could start)
	approved bool   // the user approved an earlier version: this one changes it
	sum      string // the plan's content when a review found it ready ("" until one does)
	last     string // this version's findings
	lastSum  string // the plan's content those findings are about
	// shown is the plan's content when the user last saw it and did not
	// approve it: a change they asked for comes back to them as it is.
	shown string

	// A round still running when the user wrote: its agents, their roles,
	// and the plan they review. The next call waits for them again.
	pending      []BackgroundItem
	pendingRoles []string
	pendingSum   string
}

var planReviewsMu sync.Mutex

func (s *State) planReview(key string) *planReview {
	planReviewsMu.Lock()
	defer planReviewsMu.Unlock()
	if s.planReviews == nil {
		s.planReviews = map[string]*planReview{}
	}
	if s.planReviews[key] == nil {
		s.planReviews[key] = &planReview{}
	}
	return s.planReviews[key]
}

func textSum(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// reviewPlan reviews a plan before the user is asked to approve it. where
// names it for the subagents ("the plan file .kyro/plans/x.md") and text is
// its content. It returns ready with a line for the approval question, or
// not ready with the result to give the model: the findings to deal with.
func reviewPlan(ctx context.Context, env *Env, key, where, text, again string) (ready bool, note string, res Result) {
	rv := env.State.planReview(key)
	sum := textSum(text)
	if rv.sum == sum {
		return true, "Reviewed before you see it: the last review found it ready.", Result{}
	}
	if rv.shown != "" && rv.shown != sum && len(rv.pending) == 0 {
		rv.sum = sum
		return true, "Changed since you last saw it, as you asked; not reviewed again.", Result{}
	}
	resuming := len(rv.pending) > 0 && rv.pendingSum == sum
	if !resuming && (rv.round >= maxPlanRounds || rv.final) {
		return true, reviewedNote(rv, sum), Result{}
	}
	var started []BackgroundItem
	var roles []string
	round := rv.round
	if resuming {
		// The round the user interrupted: wait for the same agents again.
		started, roles = rv.pending, rv.pendingRoles
	} else {
		if len(rv.pending) > 0 { // the plan changed while it was reviewed: that round is void
			for _, it := range rv.pending {
				env.bg().Stop(it.ID, "Kyro")
			}
			for _, it := range rv.pending {
				// Its agents end before the new round starts, and bring no
				// report: the plan they read is gone.
				env.bg().Wait(context.Background(), it.ID, 5*time.Second)
				env.bg().MarkSeen(it.ID)
			}
			rv.round--
		}
		rv.pending, rv.pendingRoles, rv.pendingSum = nil, nil, ""
		rv.round++
		round = rv.round
		if env.StartAgent == nil {
			return selfReview(rv, where, again)
		}
		roles = []string{"reviewer"}
		tasks := []string{planReviewerTask(where)}
		for i, role := range roles {
			it, err := env.StartAgent(role, tasks[i], "")
			if err != nil {
				for _, s := range started {
					env.bg().Stop(s.ID, "Kyro")
				}
				if strings.Contains(err.Error(), "turned off") {
					return selfReview(rv, where, again)
				}
				rv.round--
				return false, "", errResult("could not start the plan's %s: %v", role, err)
			}
			started = append(started, it)
		}
	}
	type out struct {
		role, report string
		id           int
	}
	var signal <-chan struct{}
	if env.UserSignal != nil {
		signal = env.UserSignal()
	}
	results := make([]out, len(started))
	for i, it := range started {
		got, why, err := env.bg().WaitFor(ctx, it.ID, 0, signal)
		if err != nil { // the turn was stopped: so is the review
			for _, s := range started {
				env.bg().Stop(s.ID, "the user")
				env.bg().MarkSeen(s.ID)
			}
			rv.pending, rv.pendingRoles, rv.pendingSum = nil, nil, ""
			rv.round--
			return false, "", errResult("the plan review was stopped")
		}
		if why == "signal" {
			// The user wrote: the review goes on in the background while
			// the model answers them.
			rv.pending, rv.pendingRoles, rv.pendingSum = started, roles, sum
			for _, s := range started {
				env.bg().Detach(s.ID)
			}
			var who []string
			for j, s := range started {
				who = append(who, fmt.Sprintf("%s (agent %d)", roles[j], s.ID))
			}
			msg := fmt.Sprintf("The plan review (round %d) is still running: %s. The user wrote while you waited: answer them first, in a short reply. Then, if the plan is unchanged, %s to go on waiting for this review (it is not started again). If they asked to stop, stop: workflow action stop for a workflow, or jobs stop with these agents' numbers.", round, strings.Join(who, ", "), again)
			return false, "", Result{Content: msg, Display: fmt.Sprintf("plan review round %d still running · the user wrote", round), IsError: true}
		}
		env.bg().MarkSeen(it.ID)
		results[i] = out{role: roles[i], id: it.ID, report: strings.TrimSpace(got.Report)}
		if got.State != "finished" {
			results[i].report = fmt.Sprintf("(%s: %s)", got.State, strings.TrimSpace(got.Report))
		}
	}
	rv.pending, rv.pendingRoles, rv.pendingSum = nil, nil, ""
	clean := reviewerReady(results[0].report)
	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "%s (agent %d):\n%s\n\n", capital(r.role), r.id, r.report)
	}
	findings := strings.TrimSpace(b.String())
	if clean {
		rv.sum, rv.last = sum, ""
		if rv.approved {
			return true, "Changed since you approved it and reviewed again: a fresh reviewer found nothing to fix.", Result{}
		}
		return true, "Reviewed before you see it: a fresh reviewer found nothing to fix.", Result{}
	}
	// One review for each version: the model deals with it, and the user,
	// who approves the plan, sees the result. A change after they approved
	// it is reviewed again (askShown).
	rv.last, rv.lastSum, rv.final = findings, sum, true
	decide := "Ask the user (ask_user) about anything only they can decide."
	if DecidesItself(env) {
		decide = "Bypass: what only the user would decide is yours to decide: give each to ask_user with your decision and why, so Kyro shows it to the user and keeps it, and write it in the plan."
	}
	msg := fmt.Sprintf("Before the user sees the plan, Kyro had it reviewed (round %d: a fresh reviewer).\n\n%s\n\nDeal with every finding in the plan: fix it, or write in the plan why it is rejected. %s Then %s. The user sees the plan next, without another review round.", round, findings, decide, again)
	return false, "", Result{Content: msg, Display: fmt.Sprintf("plan review round %d · %s", round, findingWord(findings)), IsError: true}
}

// reviewedNote is the approval question's line for a version that had its
// review, or for a change after approval once no reviews are left.
func reviewedNote(rv *planReview, sum string) string {
	lead := "Reviewed once"
	if rv.approved {
		lead = "Changed since you approved it and reviewed again"
	}
	switch {
	case !rv.final:
		if !rv.approved {
			return ""
		}
		return fmt.Sprintf("Changed since you approved it; not reviewed again: a plan gets at most %d reviews.", maxPlanRounds)
	case rv.self:
		if rv.approved {
			return "Changed since you approved it and reviewed again by Kyro's own checklist (no subagent could start)."
		}
		return "Reviewed before you see it by Kyro's own checklist (no subagent could start)."
	case rv.last == "":
		return ""
	}
	said := findingWord(rv.last)
	if v := lastVerdict(rv.last); v != "" {
		said = v + ", " + said
	}
	if sum != rv.lastSum {
		return fmt.Sprintf("%s. The review (%s) was dealt with in the plan after it; no review has checked those changes.", lead, said)
	}
	return fmt.Sprintf("%s. The plan has not changed since the review (%s), which still notes:\n%s", lead, said, findingLines(rv.last, 4))
}

// askShown asks the user about a plan with ask, which reports whether they
// approved it, and else their answer ("(no answer)" when they gave none).
// Until they approve, Kyro notes the plan as they saw it, so the change they
// ask for comes straight back to them, not through another review; a change
// made after they approved is reviewed again. A box closed without a choice
// asks for no change, so the note stays as it was.
func askShown(env *Env, key, text string, ask func() (bool, string, error)) (bool, string, error) {
	rv := env.State.planReview(key)
	before := rv.shown
	if env.Ask != nil && !DecidesItself(env) { // in Bypass the user does not see it
		rv.shown = textSum(text)
	}
	approved, ans, err := ask()
	if err != nil {
		rv.shown = before
		return false, "", err
	}
	if approved {
		// A change from here on is a new version: reviewed afresh, with no
		// earlier findings to check.
		rv.shown, rv.final, rv.self, rv.last, rv.lastSum = "", false, false, "", ""
		rv.approved = true
		return true, "", nil
	}
	if a := strings.TrimSpace(ans); a == "" || a == NoAnswer {
		rv.shown = before
	}
	if strings.TrimSpace(ans) == "" {
		ans = "(no answer)"
	}
	return false, ans, nil
}

// isApprove reports an answer that approves a plan.
func isApprove(ans string) bool { return strings.EqualFold(strings.TrimSpace(ans), "Approve") }

// selfReview stands in when no subagent can start: the model reviews this
// version of the plan itself against the reviewer's checklist, and the user
// sees what it puts up next.
func selfReview(rv *planReview, where, again string) (bool, string, Result) {
	rv.final, rv.self = true, true
	msg := "Before the user sees the plan, review " + where + " yourself (no subagent can start here), as a fresh reviewer would:\n" + planChecklist + "\nFix what you find in the plan, then " + again + "."
	return false, "", Result{Content: msg, Display: "plan review: by the model itself", IsError: true}
}

const planChecklist = `- the goal says exactly what will be true when it is done, and matches what the user asked;
- every decision is made: nothing marked TBD, open or to decide; each fact it looked up names its source;
- every change names real files and functions that exist and work as the plan says (check them), or for a new project the files it makes;
- nothing the change needs is missing: callers, tests, docs, configuration, data migration, error handling;
- the tests it names would fail without the change and cover the edge cases (judge by reading them: the build writes and runs them);
- each check under Checks is an exact command that exits 0 only when the work is done (run them with try_checks: they should fail now, where: project or head), says after it what it proves, and anything longer than a short command is a script under .kyro/checks/ that its line names: the builder writes it first in build, so judge what the line says it proves (read the script when it already exists);
- the risks are real.`

func planReviewerTask(where string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review %s before it is built. Read it in full, then the code, tests and docs it touches. Change nothing, and judge the plan by reading: never write the change or a copy of it to try it out (the build does that, with its tests). Run only the plan's checks, with try_checks, and short commands that read.\nCheck that:\n%s\n", where, planChecklist)
	b.WriteString("\nStart with one line: \"Verdict: Ready\", \"Verdict: Ready after fixes\" or \"Verdict: Not ready\". Then each finding: severity (blocking, should fix, minor), the plan section, what is wrong, and what the plan should say instead. With no findings, say \"No findings\" and what you checked.")
	return b.String()
}

var verdictLine = regexp.MustCompile(`(?im)^[\s*#_>-]*verdict\W*\s*(.*)$`)

// reviewerReady reports a review whose verdict is plainly Ready (not "Ready
// after fixes", not "Not ready").
func reviewerReady(report string) bool {
	m := verdictLine.FindStringSubmatch(report)
	if m == nil {
		return false
	}
	v := strings.ToLower(strings.Trim(m[1], " *_`.:"))
	return strings.HasPrefix(v, "ready") && !strings.Contains(v, "after") && !strings.Contains(v, "not ready")
}

func findingWord(findings string) string {
	n := 0
	for _, l := range strings.Split(findings, "\n") {
		t := strings.ToLower(strings.TrimLeft(strings.TrimSpace(l), "-*0123456789. "))
		if strings.HasPrefix(t, "blocking") || strings.HasPrefix(t, "should fix") || strings.HasPrefix(t, "minor") ||
			strings.HasPrefix(t, "**blocking") || strings.HasPrefix(t, "**should fix") || strings.HasPrefix(t, "**minor") ||
			strings.HasPrefix(t, "high") || strings.HasPrefix(t, "medium") || strings.HasPrefix(t, "low") {
			n++
		}
	}
	if n == 0 {
		return "findings to deal with"
	}
	return countText(n, "finding", "findings")
}

// lastVerdict is the reviewer's verdict in a report, in a few words:
// "Ready after fixes", "Not ready".
func lastVerdict(report string) string {
	m := verdictLine.FindStringSubmatch(report)
	if m == nil {
		return ""
	}
	v := strings.Trim(m[1], " *_`.:")
	for _, cut := range []string{" — ", " – ", " - ", ": ", ". ", "; ", " ("} {
		if i := strings.Index(v, cut); i > 0 {
			v = v[:i]
		}
	}
	return strings.TrimSpace(strings.Trim(v, " *_`.:"))
}

// findingLines are a report's findings as short plain lines: the first
// line of each, without Markdown marks, at most n.
func findingLines(report string, n int) string {
	var out []string
	for _, l := range strings.Split(report, "\n") {
		t := strings.TrimSpace(l)
		low := strings.ToLower(strings.TrimLeft(t, "-*0123456789. "))
		low = strings.TrimLeft(low, "*")
		if !(strings.HasPrefix(low, "blocking") || strings.HasPrefix(low, "should fix") || strings.HasPrefix(low, "minor") ||
			strings.HasPrefix(low, "high") || strings.HasPrefix(low, "medium") || strings.HasPrefix(low, "low")) {
			continue
		}
		t = strings.NewReplacer("**", "", "__", "").Replace(strings.TrimLeft(t, "-*0123456789. "))
		if len([]rune(t)) > 110 {
			t = string([]rune(t)[:109]) + "…"
		}
		out = append(out, "- "+t)
		if len(out) == n {
			break
		}
	}
	if len(out) == 0 {
		return firstLines(strings.NewReplacer("**", "", "__", "").Replace(report), 4)
	}
	return strings.Join(out, "\n")
}

func firstLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = append(lines[:n], "…")
	}
	return strings.Join(lines, "\n")
}
