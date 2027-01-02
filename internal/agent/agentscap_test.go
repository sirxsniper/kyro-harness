package agent

import (
	"strings"
	"testing"
)

// --agents on the command line holds the Kyro console's own number too
// (the review of SPEC-kyro-runner, S1: the agent runs with --agents 1, one
// helper at a time as pi-subagents did): Velo's 3 become 1, and a number
// above the console's changes nothing.
func TestAgentsFlagHoldsTheConsoleNumber(t *testing.T) {
	_, c := newSubConsole(t)
	a := subAgentOn(t, c, "velo", &recUI{})
	one, eight := 1, 8
	a.cfg.AgentsCap = &one
	n, why, ok := a.SubagentsFixed()
	if !ok || n != 1 || !strings.HasSuffix(why, "; this session runs at most 1 (--agents 1)") || a.HelpersAtOnce() != 1 {
		t.Fatalf("held to 1: %d %q %v", n, why, ok)
	}
	a.cfg.AgentsCap = &eight
	if n, why, _ := a.SubagentsFixed(); n != 3 || strings.Contains(why, "--agents") {
		t.Fatalf("more than the console runs: %d %q", n, why)
	}
	zero := 0
	a.cfg.AgentsCap = &zero
	if n, _, _ := a.SubagentsFixed(); n != 0 || a.HelpersAtOnce() != 0 {
		t.Fatalf("--agents 0: %d", n)
	}
}
