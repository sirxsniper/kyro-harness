package tools

import (
	"strings"
	"testing"
)

// Where no one can be asked, checks that only add to those verify runs are
// taken, and said in the closing summary; a list that drops one is not.
func TestAddedChecksWithoutAsking(t *testing.T) {
	env := newEnv(t)
	env.Checks = []string{"test -f a"}
	startBuild(t, env, map[string]any{"goal": "g"})
	wf := WorkflowTool{}
	if r := run(t, env, wf, map[string]any{"action": "checks", "checks": []any{"test -f b"}, "reason": "a is wrong"}); !r.IsError || !strings.Contains(r.Content, "checks are only added") || !strings.Contains(r.Content, "`test -f a`") {
		t.Fatalf("a check dropped needs the user: %s", r.Content)
	}
	r := run(t, env, wf, map[string]any{"action": "checks", "checks": []any{"test -f a", "test -f .kyro/checks/a-2.sh"}, "reason": "stricter copy of a"})
	if r.IsError || r.Display != "checks added" {
		t.Fatalf("%+v", r)
	}
	if got := ProjectChecks(env); strings.Join(got, ",") != "test -f a,test -f .kyro/checks/a-2.sh" {
		t.Fatalf("checks: %v", got)
	}
	if w := env.State.Workflow; len(w.CheckChanges) != 1 || !strings.Contains(w.CheckChanges[0], "stricter copy of a: added test -f .kyro/checks/a-2.sh") {
		t.Fatalf("for the summary: %v", w.CheckChanges)
	}
}
