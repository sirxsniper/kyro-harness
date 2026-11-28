package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// workingRow is the row of the bottom area that says what Kyro is doing.
func workingRow(m *model) string {
	for _, row := range strings.Split(ansi.Strip(m.bottomArea()), "\n") {
		for _, f := range spinnerFrames {
			if strings.HasPrefix(strings.TrimSpace(row), f+" ") {
				return row
			}
		}
	}
	return ""
}

// The working line keeps whole parts on a narrow window: the plan review,
// then the turn's time, then "esc to stop", never one cut short.
func TestWorkingLineKeepsWholeParts(t *testing.T) {
	for _, w := range []int{60, 80, 100, 160} {
		m := buildScene(t, w, 24)
		wf := m.a.State().Workflow
		wf.Phase, wf.PhaseStart, wf.PhaseEnd = "plan", map[string]time.Time{"plan": wf.Started}, map[string]time.Time{}
		reviewer := agent.Run{ID: 1, Role: "reviewer", Phase: "plan", BgID: 12, State: "running", Started: time.Now()}
		m.fr.runs = func() []agent.Run { return []agent.Run{reviewer} }
		m.running, m.started = true, time.Now().Add(-(12*time.Minute + 33*time.Second))
		row, took := drawnSince(m.started, func() string { return workingRow(m) })
		if !strings.HasPrefix(row, " ") || strings.HasPrefix(row, "  ") {
			t.Errorf("%d: the spinner is not at column 1: %q", w, row)
		}
		if strings.Contains(row, "…") {
			t.Errorf("%d: a part is cut: %q", w, row)
		}
		if _, last := edges(row); last > w-2 {
			t.Errorf("%d: the line ends at %d: %q", w, last, row)
		}
		if !strings.Contains(row, "Reviewing the plan · reviewer (agent 12) · tab to watch") {
			t.Errorf("%d: %q", w, row)
		}
		if w >= 80 && !holdsOne(row, "turn ", took, "") {
			t.Errorf("%d: no turn time: %q", w, row)
		}
		if w >= 100 && !strings.HasSuffix(strings.TrimRight(row, " "), "esc to stop") {
			t.Errorf("%d: no way to stop: %q", w, row)
		}
	}
	// The thinking hint sits between the turn and "esc to stop".
	m := frameScene(t, 120, 40, t.TempDir())
	m.running, m.started, m.thinking = true, time.Now().Add(-(2*time.Minute + 5*time.Second)), true
	if row, took := drawnSince(m.started, func() string { return workingRow(m) }); !holdsOne(row, "Thinking · turn ", took, " · ctrl+t to show · esc to stop") {
		t.Errorf("thinking: %q", row)
	}
}

// While the server answers the builder's call first, the working line
// names it and how long this call has waited; a narrow window cuts the
// reason in brackets, never what comes first or the time.
func TestWorkingLineNamesWhatIsAhead(t *testing.T) {
	const waiting = "The builder's reply comes first · 1 min 45 s (the server runs one request at a time, then this conversation is read again)"
	for _, w := range []int{60, 80, 120, 160} {
		m := buildScene(t, w, 24)
		m.running, m.started = true, time.Now().Add(-3*time.Minute)
		m.onEvent(agent.Event{Kind: agent.EvStats, Stats: agent.Stats{Model: "kyro", Stage: "waiting", Waiting: waiting}})
		row := workingRow(m)
		if !strings.Contains(row, "The builder's reply comes first · 1 min 45 s") {
			t.Errorf("%d: what comes first and the wait show: %q", w, row)
		}
		if _, last := edges(row); last > w-2 {
			t.Errorf("%d: the line ends at %d: %q", w, last, row)
		}
		if w == 160 && !strings.Contains(row, waiting) {
			t.Errorf("%d: the whole line fits: %q", w, row)
		}
	}
}
