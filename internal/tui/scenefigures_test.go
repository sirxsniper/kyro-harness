package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// The sidebar's session row counts the whole session's tokens, and the
// workflow scenes behind the README screenshots agree with themselves: the
// session is older than its turn, holds that one turn and has used at
// least what its workflow used.
func TestWorkflowScenesAgree(t *testing.T) {
	for name, scene := range map[string]func(*testing.T, int, int) *model{"build": buildScene, "review": reviewScene} {
		m := scene(t, 120, 40)
		if !m.sessStart.Before(m.sentAt) || !m.started.Equal(m.sentAt) || len(m.a.Turns()) != 1 || m.sessionTokens() <= m.workflowTokens() {
			t.Fatalf("%s: session from %v, turn from %v, %d turns, %d session tokens, %d workflow tokens",
				name, m.sessStart, m.sentAt, len(m.a.Turns()), m.sessionTokens(), m.workflowTokens())
		}
		side := ansi.Strip(strings.Join(m.sideSession(44), "\n"))
		if !strings.Contains(side, "Turns    1 · "+kTokens(int(m.sessionTokens()))+" tokens") || !strings.Contains(side, "SESSION") || strings.Contains(side, " 38s") {
			t.Fatalf("%s: the session rows:\n%s", name, side)
		}
	}
	// Without a stand-in, the row reads the agent's session tokens.
	m := fullModel(t, 120, 40)
	if side := ansi.Strip(strings.Join(m.sideSession(44), "\n")); !strings.Contains(side, "Turns    0 · 0 tokens") {
		t.Fatalf("a new session:\n%s", side)
	}
}
