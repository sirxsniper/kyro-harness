package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

func agentEvent(task, display string) agent.Event {
	return agent.Event{Kind: agent.EvToolEnd, Tool: "agent", Summary: agent.Summarise("agent", map[string]any{"role": "reviewer", "task": task, "background": "true"}), Display: display}
}

// An agent's line draws its whole label when the label and the display fit
// side by side, and still cuts it when they do not.
func TestAgentLineUsesTheRoomItHas(t *testing.T) {
	task := "Review the new flags (e.g. --json) and report what breaks."
	label := "reviewer · Review the new flags (e.g. --json) and report what breaks"
	for _, sz := range [][2]int{{160, 45}, {200, 60}} {
		w := fullModel(t, sz[0], sz[1]).contentWidth()
		got := ansi.Strip(renderToolEnd(agentEvent(task, "agent 4 · background"), w, false))
		if !strings.Contains(got, label+" · agent 4 · background") || strings.Contains(got, "…") {
			t.Errorf("%dx%d at %d: %q", sz[0], sz[1], w, got)
		}
		if ansi.StringWidth(got) >= w {
			t.Errorf("%dx%d: %d cells at %d", sz[0], sz[1], ansi.StringWidth(got), w)
		}
	}
	// Too narrow for both: the label is cut and the display stays whole.
	for _, sz := range [][2]int{{120, 40}, {100, 30}} {
		w := fullModel(t, sz[0], sz[1]).contentWidth()
		got := ansi.Strip(renderToolEnd(agentEvent(task, "agent 4 · background"), w, false))
		if !strings.HasSuffix(got, "… · agent 4 · background") || ansi.StringWidth(got) >= w {
			t.Errorf("%dx%d at %d: %q", sz[0], sz[1], w, got)
		}
	}
	// At 80 columns the short display still stays whole and the label is
	// cut once.
	w := fullModel(t, 80, 24).contentWidth()
	got := ansi.Strip(renderToolEnd(agentEvent("Find uses of `*Store` and `*State` in agent.go.", "agent 4 · background"), w, false))
	if !strings.HasSuffix(got, "· agent 4 · background") || strings.Count(got, "…") != 1 || ansi.StringWidth(got) >= w {
		t.Errorf("80x24 at %d: %q", w, got)
	}
	// A cut that lands after a space leaves no gap before the "…".
	got = ansi.Strip(renderToolEnd(agentEvent("Fix the `__kwargs` handling in cli.py.", "agent 4 · background"), w, false))
	if !strings.Contains(got, "handling… · agent 4 · background") {
		t.Errorf("80x24 at %d: %q", w, got)
	}
	// A long display leaves the summary two thirds of the line, as before.
	long := strings.Repeat("background work ", 8)
	e := agentEvent(task, strings.TrimSpace(long))
	s := ansi.Strip(toolSummaryLine(e, 90))
	if head := s[:strings.Index(s, " · background work")]; ansi.StringWidth(head) != 60 || !strings.HasSuffix(head, "…") {
		t.Errorf("%q", s)
	}
}
