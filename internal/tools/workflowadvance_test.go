package tools

import (
	"strings"
	"testing"
)

// advance with no phase goes to the one phase that can come next; where two
// can, it asks for one. A wrong action names every action there is.
func TestWorkflowAdvanceWithoutAPhase(t *testing.T) {
	env := newEnv(t)
	env.AutoApprove = true
	env.Checks = []string{"true"}
	wf := WorkflowTool{}
	run(t, env, wf, map[string]any{"action": "start", "goal": "g"})
	advance := map[string]any{"action": "advance", "result": "the plan"}
	if r := run(t, env, wf, advance); !r.IsError || !strings.Contains(r.Content, "Before the user sees the plan, review the plan below") {
		t.Fatalf("no phase from plan reaches the plan review: %s", r.Content)
	}
	if r := run(t, env, wf, advance); r.IsError || !strings.HasPrefix(r.Content, "Now in build.") {
		t.Fatalf("and then build: %s", r.Content)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	for _, next := range []string{"review", "critique"} {
		if r := run(t, env, wf, map[string]any{"action": "advance", "result": "done"}); r.IsError || !strings.HasPrefix(r.Content, "Now in "+next+".") {
			t.Fatalf("to %s: %s", next, r.Content)
		}
	}
	if r := run(t, env, wf, map[string]any{"action": "advance", "result": "no findings"}); !r.IsError || !strings.Contains(r.Content, "fix or final_checks") {
		t.Fatalf("two phases can follow the critique: %s", r.Content)
	}
	if r := run(t, env, wf, map[string]any{"action": "bogus"}); !r.IsError || r.Content != "action must be start, advance, status, checks or stop" {
		t.Fatalf("every action is named: %s", r.Content)
	}
	if d := wf.Description(); !strings.Contains(d, "checks (with checks and reason) changes the checks, with the user's approval") {
		t.Fatalf("the description names the checks action: %s", d)
	}
}

// When a builder reports, the main agent runs verify again only when Kyro
// has not said that the builder's verify passed after its last change; the
// final checks run verify once, with nothing the checks already run.
func TestStepHintsAvoidRepeatedVerifies(t *testing.T) {
	if h := delegatedHint["build"]; !strings.Contains(h, "If Kyro says its verify passed after its last change, advance to review; otherwise run the verify tool yourself") {
		t.Fatalf("build: %s", h)
	}
	if h := delegatedHint["fix"]; !strings.Contains(h, "if Kyro says its verify passed after its last change, advance to final_checks") || !strings.Contains(h, "otherwise run the verify tool yourself first") {
		t.Fatalf("fix: %s", h)
	}
	if h := phaseHint["final_checks"]; !strings.Contains(h, "do not list them again") || !strings.Contains(h, "the whole test suite if no check runs it") {
		t.Fatalf("final_checks: %s", h)
	}
	for _, c := range []struct{ desc, want string }{
		{RunShell{}.Description(), "$KYRO_TMP is Kyro's scratch folder, already set for every command and the programs it starts: put throwaway files there and never set it yourself."},
		{TryChecks{}.Description(), "head: a clean copy of the last commit at $KYRO_TMP/head, with the project's .kyro/checks/ scripts copied in"},
	} {
		if !strings.Contains(c.desc, c.want) {
			t.Fatalf("%q is not in: %s", c.want, c.desc)
		}
	}
}
