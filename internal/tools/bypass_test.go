package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bypassEnv puts env in Bypass with someone at the screen, and keeps the
// decisions it records and the questions it asks.
func bypassEnv(env *Env, words ...string) (decisions *[][2]string, asked *[]Question) {
	decisions, asked = &[][2]string{}, &[]Question{}
	env.Bypass = func() bool { return true }
	env.Ask = func(ctx context.Context, q Question) (string, error) {
		*asked = append(*asked, q)
		return "", nil
	}
	env.Decided = func(what, why string) { *decisions = append(*decisions, [2]string{what, why}) }
	env.UserWords = func() []string { return words }
	return decisions, asked
}

// In Bypass the main model decides what the user would: ask_user answers
// with the decide-yourself result, nothing asked, and records the decision
// once the model gives it with why, what was decided in the line; a
// question about who to commit as is left undone.
func TestAskUserInBypassDecides(t *testing.T) {
	env := newEnv(t)
	decisions, asked := bypassEnv(env, "add a notes file")
	q := map[string]any{"question": "Plain text or Markdown?", "options": []any{map[string]any{"label": "Markdown", "recommended": true}, "Plain text"}}
	r := run(t, env, AskUser{}, q)
	if !strings.HasPrefix(r.Content, DecideYourself+" Call ask_user again with this question, your decision and why") || len(*asked) != 0 || len(*decisions) != 0 {
		t.Fatalf("%+v, asked %+v, decided %q", r, *asked, *decisions)
	}
	q["decision"], q["why"] = "Markdown", "the notes need headings"
	r = run(t, env, AskUser{}, q)
	if r.IsError || r.Content != "Bypass: you decided it in the user's place: Markdown. Kyro showed the user your decision and why. Go on with it." || len(*asked) != 0 {
		t.Fatalf("%+v, asked %+v", r, *asked)
	}
	if len(*decisions) != 1 || (*decisions)[0] != [2]string{"Plain text or Markdown? Markdown", "the notes need headings"} {
		t.Fatalf("decisions: %q", *decisions)
	}
	if got := questionDecided("Which format.", "Markdown"); got != "Which format: Markdown" {
		t.Fatalf("%q", got)
	}
	if r := run(t, env, AskUser{}, map[string]any{"question": "What name and email should the git commit use?", "header": "Commit author"}); !r.IsError || !strings.HasPrefix(r.Content, "Leave the commit undone") {
		t.Fatalf("who to commit as: %+v", r)
	}
	// Asked to be asked, the user is asked.
	env.UserWords = func() []string { return []string{"ask me which format"} }
	if r := run(t, env, AskUser{}, map[string]any{"question": "Plain text or Markdown?", "options": []any{"Markdown", "Plain text"}}); len(*asked) != 1 || strings.Contains(r.Content, DecideYourself) {
		t.Fatalf("asked %+v: %+v", *asked, r)
	}
	// Not in Bypass, nothing changes.
	env.Bypass = func() bool { return false }
	env.UserWords = nil
	run(t, env, AskUser{}, map[string]any{"question": "Plain text or Markdown?", "options": []any{"Markdown", "Plain text"}, "decision": "Markdown", "why": "headings"})
	if len(*asked) != 2 || len(*decisions) != 1 {
		t.Fatalf("asked %d, decided %d", len(*asked), len(*decisions))
	}
}

// In Bypass a check that cannot work as written is changed by the model's
// decision: the change shows as a diff, goes into the closing summary and
// into the decisions, and nothing is asked.
func TestChecksChangeInBypassIsDecided(t *testing.T) {
	env := newEnv(t)
	startFrom(t, env, "x.md", "# X\n## Checks\n- `grep -q helo x.txt`: the greeting is there\n", nil)
	decisions, asked := bypassEnv(env, "go on")
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "checks", "checks": []any{"grep -q hello x.txt"}, "reason": "the check has a typo: helo"})
	if r.IsError || !strings.HasPrefix(r.Content, "Bypass: you decided to change the checks in the user's place (1 check now)") || !strings.Contains(r.Diff, "+1 grep -q hello x.txt") || len(*asked) != 0 {
		t.Fatalf("%+v", r)
	}
	if len(*decisions) != 1 || (*decisions)[0][1] != "the check has a typo: helo" {
		t.Fatalf("decisions: %q", *decisions)
	}
	if _, wf := env.State.Snapshot(); len(wf.CheckChanges) != 1 || strings.Join(wf.Checks, "|") != "grep -q hello x.txt" {
		t.Fatalf("%+v", wf)
	}
}

// A builder told a locked check script is not its to change hears, in
// Bypass, that the main agent decides the switch; the main agent hears the
// decision is its own.
func TestCheckScriptCorrectionInBypass(t *testing.T) {
	env, script := lockedGreeting(t)
	bypassEnv(env, "go on")
	step := *env
	step.Sub = "builder"
	r := run(t, &step, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"})
	if !r.IsError || !strings.Contains(r.Content, "only the main agent can change it, in Bypass") || !strings.HasSuffix(r.Content, "the main agent decides whether to switch to the new check.") {
		t.Fatalf("the builder: %s", r.Content)
	}
	r = run(t, env, WriteFile{}, map[string]any{"file_path": script, "content": "true\n"})
	if !r.IsError || !strings.Contains(r.Content, "(in Bypass you decide it, and the user sees it)") {
		t.Fatalf("the main agent: %s", r.Content)
	}
}

// A plan approved in Bypass is Kyro's approval, kept apart from the user's:
// it holds while Bypass is on and not after.
func TestApprovalInBypassHoldsInBypassOnly(t *testing.T) {
	env := newEnv(t)
	env.Approvals = NewApprovals("")
	p := writePlan(t, env, "x.md", "# X\n## Checks\n- `true`: it runs\n")
	decisions, asked := bypassEnv(env, "build x")
	r := run(t, env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md", "then": "now", "why": "a one-file change"})
	if r.IsError || r.Display != "approved · build now" || !strings.Contains(r.Content, "kept as approved by Kyro: it holds in Bypass only") || len(*asked) != 0 {
		t.Fatalf("%+v", r)
	}
	if env.Approvals.Approved(p) || !env.Approvals.ApprovedInBypass(p) || !planApproved(env, p) {
		t.Fatal("Kyro's approval, not the user's")
	}
	if len(*decisions) != 1 || (*decisions)[0][0] != "approved .kyro/plans/x.md, build now" || (*decisions)[0][1] != "a one-file change" {
		t.Fatalf("decisions: %q", *decisions)
	}
	env.Bypass = func() bool { return false }
	if planApproved(env, p) {
		t.Fatal("out of Bypass the user approves it")
	}
}

// The user's latest message decides, not the words of a turn Kyro starts
// itself: their "ask me" holds through it. A plan Kyro approved in Bypass
// does not start a workflow when their latest message asks to see the plan
// first.
func TestAskMeOutlivesKyrosOwnTurn(t *testing.T) {
	env := newEnv(t)
	env.Approvals = NewApprovals("")
	p := writePlan(t, env, "x.md", "# X\n## Checks\n- `true`: it runs\n")
	if err := env.Approvals.RecordInBypass(p); err != nil {
		t.Fatal(err)
	}
	_, asked := bypassEnv(env, "(background work ended)")
	env.LastTyped = func() string { return "ask me before you change the checks" }
	if DecidesItself(env) {
		t.Fatal("their ask holds in Kyro's own turn")
	}
	env.LastTyped = func() string { return "show me the plan first before you build anything" }
	r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"})
	if !r.IsError || !strings.Contains(r.Content, "is not approved as it is now") || len(*asked) != 0 {
		t.Fatalf("%+v, asked %d", r, len(*asked))
	}
	if _, wf := env.State.Snapshot(); wf != nil {
		t.Fatalf("no workflow: %+v", wf)
	}
	env.LastTyped = func() string { return "build it" }
	if r := run(t, env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatalf("in Bypass Kyro's approval holds: %s", r.Content)
	}
}

// A workflow started from a plan Kyro approved in Bypass does not go on
// once the session leaves Bypass: advancing it and starting its step's
// agent are refused until the user approves the plan, which approve_plan
// asks them.
func TestBypassApprovedWorkflowStopsInAsk(t *testing.T) {
	h := newHelperEnv(t, map[string]string{"critic": "No proposals."})
	h.Approvals = NewApprovals("")
	p := writePlan(t, h.Env, "x.md", "# X\n## Checks\n- `true`: it runs\n")
	_, asked := bypassEnv(h.Env, "build x with a workflow")
	if r := run(t, h.Env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md", "then": "workflow"}); r.IsError {
		t.Fatal(r.Content)
	}
	if r := run(t, h.Env, WorkflowTool{}, map[string]any{"action": "start", "plan_file": ".kyro/plans/x.md"}); r.IsError {
		t.Fatal(r.Content)
	}
	run(t, h.Env, WriteFile{}, map[string]any{"file_path": "x.txt", "content": "x\n"})
	run(t, h.Env, Verify{}, nil)
	h.Bypass = func() bool { return false } // the user switches to Ask
	if r := h.advance(t, nil); !r.IsError || !strings.Contains(r.Content, ".kyro/plans/x.md was approved by Kyro in Bypass, which counts in Bypass only") || !strings.Contains(r.Content, "call approve_plan with plan_file .kyro/plans/x.md") {
		t.Fatalf("advance: %+v", r)
	}
	if r := run(t, h.Env, AgentTool{}, map[string]any{"role": "builder", "task": "build x"}); !r.IsError || !strings.HasPrefix(r.Content, "Not started: .kyro/plans/x.md was approved by Kyro in Bypass") {
		t.Fatalf("a step's agent: %+v", r)
	}
	if _, wf := h.State.Snapshot(); wf.Phase != "build" || len(*asked) != 0 {
		t.Fatalf("%+v, asked %d", wf, len(*asked))
	}
	h.Ask = func(ctx context.Context, q Question) (string, error) {
		*asked = append(*asked, q)
		return "Approve", nil
	}
	if r := run(t, h.Env, ApprovePlan{}, map[string]any{"plan_file": ".kyro/plans/x.md"}); r.IsError || len(*asked) != 1 || (*asked)[0].Header != "Plan" || !h.Approvals.Approved(p) {
		t.Fatalf("the user is asked: %+v, asked %+v", r, *asked)
	}
	if r := h.advance(t, nil); r.IsError || !strings.HasPrefix(r.Content, "Now in critique.") {
		t.Fatalf("the workflow goes on once they approved: %s", r.Content)
	}
}

// In Bypass the decisions a plan review or a phase leaves to the user go
// through ask_user with the decision and why, so each is shown and kept,
// not only written in the plan or the reply.
func TestBypassDecisionsGoThroughAskUser(t *testing.T) {
	env, asked, _ := reviewEnv(t, map[string][]string{"reviewer": {"Verdict: Not ready\n- Blocking, Design: the store format is not decided."}})
	bypassEnv(env, "plan the notes")
	plan := filepath.Join(env.Root, PlansDir, "x.md")
	os.WriteFile(plan, []byte("# X\n## Goal\nNotes.\n"), 0o644)
	r := approve(env)
	if !r.IsError || len(*asked) != 0 || !strings.Contains(r.Content, "Bypass: what only the user would decide is yours to decide: give each to ask_user with your decision and why, so Kyro shows it to the user and keeps it, and write it in the plan.") {
		t.Fatalf("plan review: %+v", r)
	}
	h := hintFor(env, "build")
	if !strings.HasSuffix(h, "is yours to decide in their place: give each decision to ask_user with your decision and why (a change of the checks to workflow action checks, with its reason), so Kyro shows it to the user and keeps it, and carry on.") {
		t.Fatalf("the phase: %s", h)
	}
}

// The words that ask to be asked, and those that do not.
func TestAsksToBeAsked(t *testing.T) {
	for _, s := range []string{"ask me first", "Tell me if you have any questions.", "show me the plan before you build", "plan first", "just a plan, do not build", "only the plan please", "check with me before the schema", "let me decide the colours", "wait for my approval", "Don’t build it yet",
		"let me review it before you build", "do not build anything yet", "don't build without my approval", "show me first what you plan to change"} {
		if !AsksToBeAsked(s) {
			t.Errorf("%q asks to be asked", s)
		}
	}
	for _, s := range []string{"build the notes app", "don't ask me, just do it", "no need to ask me anything", "do not build the docs, only the code", "fix the test", "show me the diff when done",
		"go ahead without my approval", "you don't need my approval for this", "no need to wait for me, just build it", "Don't wait for me.",
		"do not build anything that touches prod; build the rest", "let me review the PR afterwards", "build the site; show me the result when the plan is done"} {
		if AsksToBeAsked(s) {
			t.Errorf("%q does not ask to be asked", s)
		}
	}
}
