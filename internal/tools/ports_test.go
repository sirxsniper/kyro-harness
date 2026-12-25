package tools

import (
	"strings"
	"testing"
)

// A check that leaves a program running has it ended: it is not a job,
// and the check's output says so.
func TestCheckLeftRunningIsEnded(t *testing.T) {
	env, serve := shellEnv(t, 0)
	r := run(t, env, Verify{}, map[string]any{"checks": []any{serve + " & sleep 1"}})
	if r.IsError || !strings.Contains(r.Content, "Kyro ended what the check left running: ") {
		t.Fatalf("verify: %+v", r)
	}
	if l := env.BG.List(); len(l) != 0 {
		t.Fatalf("it became a job: %+v", l)
	}
}
