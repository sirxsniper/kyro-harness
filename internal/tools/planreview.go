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

// Before the user sees a plan, Kyro has it reviewed: a fresh reviewer goes
// through it against the code; the model fixes what it found and puts it up
// again; the reviewer checks each finding was dealt with and nothing is
// still missing (up to 3 rounds). Then the user is asked, with anything
// still open said. A plan is reviewed and fixed, not critiqued: the critic
// tries to break the built work, once there is something to break.

// maxPlanRounds is how many review rounds a plan gets before the user sees
// it whatever the last review says.
const maxPlanRounds = 3

// planReview is where one plan is in its review.
type planReview struct {
	round   int    // rounds run
	final   bool   // no more rounds: the last one found nothing blocking
	sum     string // the plan's content when it passed ("" until it does)
	last    string // the latest findings, for the next round to check
	lastSum string // the plan's content those findings are about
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
// names it for the subagents ("the plan file .kyro/plans/x.md", or "the plan
// below" with text). It returns ready with a line for the approval question,
// or not ready with the result to give the model: the findings to deal with.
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
		if rv.last == "" {
			return true, "", Result{}
		}
		said := findingWord(rv.last)
		if v := lastVerdict(rv.last); v != "" {
			said = v + ", " + said
		}
		times := map[bool]string{true: "Reviewed once", false: fmt.Sprintf("Reviewed %d times", rv.round)}[rv.round == 1]
		if sum != rv.lastSum {
			return true, fmt.Sprintf("%s. The last review (%s) was dealt with in the plan after it; no review has checked those changes.", times, said), Result{}
		}
		return true, fmt.Sprintf("%s. The plan has not changed since the last review (%s), which still notes:\n%s", times, said, findingLines(rv.last, 4)), Result{}
	}
	var started []BackgroundItem
	var roles []string
	round := rv.round
	checking := rv.last != "" // this round checks the fixes made for the last one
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
			return selfReview(rv, round, where, again, sum)
		}
		plan := where
		if strings.HasPrefix(where, "the plan below") {
			plan = "the plan below"
		}
		roles = []string{"reviewer"}
		tasks := []string{planReviewerTask(plan, text, where, rv.last, round)}
		for i, role := range roles {
			it, err := env.StartAgent(role, tasks[i], "")
			if err != nil {
				for _, s := range started {
					env.bg().Stop(s.ID, "Kyro")
				}
				if strings.Contains(err.Error(), "turned off") {
					return selfReview(rv, round, where, again, sum)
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
			msg := fmt.Sprintf("The plan review (round %d of %d) is still running: %s. The user wrote while you waited: answer them first, in a short reply. Then, if the plan is unchanged, %s to go on waiting for this review (it is not started again). If they asked to stop, stop: workflow action stop for a workflow, or jobs stop with these agents' numbers.", round, maxPlanRounds, strings.Join(who, ", "), again)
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
		if round == 1 {
			return true, "Reviewed before you see it: a fresh reviewer found nothing to fix.", Result{}
		}
		return true, fmt.Sprintf("Reviewed before you see it: %d rounds; the final review found it ready.", round), Result{}
	}
	rv.last, rv.lastSum = findings, sum
	who := "a fresh reviewer"
	if round > 1 && checking {
		who = "the reviewer again, checking your fixes"
	}
	next := "Kyro reviews it once more before it asks the user."
	switch {
	case round >= maxPlanRounds:
		next = "This was the last review round: the user is asked next, and told what the review still notes."
	case !blockingFindings(findings):
		// Nothing blocking: the fixes are the model's to make, and the user
		// sees the plan next, without another round to confirm small points.
		rv.final = true
		next = "Nothing in it was blocking, so the user is asked next, without another review round."
	}
	msg := fmt.Sprintf("Before the user sees the plan, Kyro had it reviewed (round %d of %d: %s).\n\n%s\n\nDeal with every finding in the plan: fix it, or write in the plan why it is rejected. Ask the user (ask_user) about anything only they can decide. Then %s. %s", round, maxPlanRounds, who, findings, again, next)
	return false, "", Result{Content: msg, Display: fmt.Sprintf("plan review round %d · %s", round, findingWord(findings)), IsError: true}
}

// askShown asks the user about a plan with ask, which reports whether they
// approved it, and else their answer ("(no answer)" when they gave none).
// Until they approve, Kyro notes the plan as they saw it, so the change they
// ask for comes straight back to them, not through another review; a change
// made after they approved is reviewed again.
func askShown(env *Env, key, text string, ask func() (bool, string, error)) (bool, string, error) {
	rv := env.State.planReview(key)
	if !env.AutoApprove && env.Ask != nil {
		rv.shown = textSum(text)
	}
	approved, ans, err := ask()
	if err != nil {
		return false, "", err
	}
	if approved {
		rv.shown = ""
		return true, "", nil
	}
	if strings.TrimSpace(ans) == "" {
		ans = "(no answer)"
	}
	return false, ans, nil
}

// isApprove reports an answer that approves a plan.
func isApprove(ans string) bool { return strings.EqualFold(strings.TrimSpace(ans), "Approve") }

// selfReview stands in when no subagent can start: the model reviews the
// plan itself against the reviewer's checklist, once.
func selfReview(rv *planReview, round int, where, again, sum string) (bool, string, Result) {
	if round > 1 {
		rv.sum = sum // the model reviewed it itself
		return true, "Reviewed before you see it by Kyro's own checklist (no subagent could start).", Result{}
	}
	msg := "Before the user sees the plan, review " + where + " yourself (no subagent can start here), as a fresh reviewer would:\n" + planChecklist + "\nFix what you find in the plan, then " + again + "."
	return false, "", Result{Content: msg, Display: "plan review: by the model itself", IsError: true}
}

const planChecklist = `- the goal says exactly what will be true when it is done, and matches what the user asked;
- every decision is made: nothing marked TBD, open or to decide;
- every change names real files and functions that exist and work as the plan says (check them);
- nothing the change needs is missing: callers, tests, docs, configuration, data migration, error handling;
- the tests it names would fail without the change and cover the edge cases (judge by reading them: the build writes and runs them);
- each check under Checks is an exact command that exits 0 only when the work is done (run them with try_checks: they should fail now, where: project or head), says after it what it proves, and anything longer than a short command is a script under .kyro/checks/ that its line names: the builder writes it first in build, so judge what the line says it proves (read the script when it already exists);
- the steps are in a workable order, and the risks are real.`

func planReviewerTask(plan, text, where, last string, round int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Review %s before it is built. Read it in full, then the code, tests and docs it touches. Change nothing, and judge the plan by reading: never write the change or a copy of it to try it out (the build does that, with its tests). Run only the plan's checks, with try_checks, and short commands that read.\nCheck that:\n%s\n", where, planChecklist)
	if round > 1 && last != "" {
		fmt.Fprintf(&b, "\nThe plan was revised after an earlier review, which found:\n%s\n\nCheck only that each of those findings was dealt with (fixed in the plan, or rejected there with a reason) and that the fixes broke nothing else in the plan. Do not raise new minor points: this round confirms the fixes.\n", last)
	}
	b.WriteString("\nStart with one line: \"Verdict: Ready\", \"Verdict: Ready after fixes\" or \"Verdict: Not ready\". Then each finding: severity (blocking, should fix, minor), the plan section, what is wrong, and what the plan should say instead. With no findings, say \"No findings\" and what you checked.")
	if plan == "the plan below" {
		b.WriteString("\n\nThe plan:\n" + text)
	}
	return b.String()
}

// blockingFindings reports a review that found the plan not ready, or a
// finding marked blocking: worth another round once fixed.
func blockingFindings(report string) bool {
	if strings.Contains(strings.ToLower(lastVerdict(report)), "not ready") {
		return true
	}
	for _, l := range strings.Split(report, "\n") {
		t := strings.ToLower(strings.TrimLeft(strings.TrimSpace(l), "-*0123456789.#> "))
		t = strings.TrimLeft(t, "*_`[(")
		if strings.HasPrefix(t, "blocking") || strings.HasPrefix(t, "severity: blocking") || strings.HasPrefix(t, "high") {
			return true
		}
	}
	return false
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
