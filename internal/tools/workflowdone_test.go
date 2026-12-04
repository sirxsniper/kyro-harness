package tools

import (
	"strings"
	"testing"
	"time"
)

// Reaching done says how long the whole workflow took, after the phases.
func TestDoneSaysHowLongTheWorkflowTook(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"true"}
	wf := WorkflowTool{}
	startBuild(t, env, map[string]any{"goal": "g"})
	run(t, env, WriteFile{}, map[string]any{"file_path": "a.txt", "content": "a"})
	run(t, env, Verify{}, nil)
	for _, p := range []string{"critique", "review", "final_checks"} {
		if r := run(t, env, wf, map[string]any{"action": "advance", "phase": p, "result": p + " done", "confirmed": []any{}}); r.IsError || r.Display != map[string]string{"critique": "build", "review": "critique", "final_checks": "review"}[p]+" → "+p {
			t.Fatalf("%s: %+v", p, r)
		}
	}
	run(t, env, Verify{}, nil)
	started := time.Now().Add(-9*time.Minute - 52*time.Second)
	env.State.Workflow.Started = started
	lo := Took(time.Since(started))
	r := run(t, env, wf, map[string]any{"action": "advance", "phase": "done"})
	hi := Took(time.Since(started))
	took, ok := strings.CutPrefix(r.Display, "final_checks → done · ")
	if r.IsError || !ok || took != lo && took != hi {
		t.Fatalf("%+v (between %q and %q)", r, lo, hi)
	}
}
