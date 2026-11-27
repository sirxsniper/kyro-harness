package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// endTurn ends a turn of calls tool calls with e and gives its closing
// block, drawn at width w.
func endTurn(m *model, e agent.Event, calls int, w int) string {
	e.Kind = agent.EvTurnEnd
	m.toolCount = calls
	m.turnStart = time.Now().Add(-41 * time.Second)
	m.onEvent(e)
	return m.printed[len(m.printed)-1](w)
}

func TestTurnFooterSaysWhereTheChecksStand(t *testing.T) {
	for _, c := range []struct {
		e          agent.Event
		want, foot string
	}{
		{agent.Event{Unverified: true, ChecksFailed: true}, "! Checks failing · the project's checks did not pass after the last change", "! Checks failing"},
		{agent.Event{Unverified: true}, "Not checked since the last change", "Not checked since the last change"},
		{agent.Event{Unverified: true, NoChecks: true}, "Not checked · Kyro has no checks it can run here", "Not checked"},
		{agent.Event{Evidence: []string{"go test ./... passed"}}, "✓ Checked · go test ./... passed", "✓ Checked"},
	} {
		m := memoryModel(t)
		out := ansi.Strip(endTurn(m, c.e, 3, 120))
		if !strings.Contains(out, c.want) {
			t.Errorf("%+v: missing %q in\n%s", c.e, c.want, out)
		}
		if !strings.HasPrefix(m.cv.lastFoot, c.foot+" · ") {
			t.Errorf("%+v: lastFoot %q, want it to start %q", c.e, m.cv.lastFoot, c.foot)
		}
		if strings.Contains(m.cv.lastFoot, "\x1b") {
			t.Errorf("lastFoot is plain: %q", m.cv.lastFoot)
		}
	}
	m := memoryModel(t)
	if out := ansi.Strip(endTurn(m, agent.Event{}, 2, 120)); strings.Contains(out, "Check") {
		t.Errorf("no word about checks when there is nothing to say:\n%s", out)
	}
}

func TestTurnFooterPlainLine(t *testing.T) {
	m := memoryModel(t)
	endTurn(m, agent.Event{Evidence: []string{"tests"}, Changed: []snapshot.Change{{Path: "a.go", Added: 1}, {Path: "b.go", Added: 2}, {Path: "c.go", Removed: 3}}}, 4, 120)
	if !strings.HasPrefix(m.cv.lastFoot, "✓ Checked · 3 files changed · ") {
		t.Fatalf("lastFoot: %q", m.cv.lastFoot)
	}
}

// A turn with no tool calls ends with its time alone.
func TestTurnMetaLeavesOutNoToolCalls(t *testing.T) {
	if got := turnMeta(0, 41*time.Second); got != tools.Took(41*time.Second) {
		t.Fatalf("turnMeta(0) = %q, the time alone, written as every other time is", got)
	}
	if got := turnMeta(2, 41*time.Second); !strings.HasPrefix(got, "2 tool calls · ") {
		t.Fatalf("turnMeta(2) = %q", got)
	}
}

// The closing lines are laid out for the column they are drawn in.
func TestTurnClosingLinesFitTheirColumn(t *testing.T) {
	m := memoryModel(t)
	var changed []snapshot.Change
	for _, p := range []string{"notes/store.py", "notes/cli.py", "test_notes.py", "README.md", ".kyro/checks/tags-smoke.sh", ".kyro/plans/notes-tags.md"} {
		changed = append(changed, snapshot.Change{Path: p, Added: 40, Removed: 2})
	}
	endTurn(m, agent.Event{Evidence: []string{"python3 -m unittest -q (111 tests)", "bash .kyro/checks/tags-smoke.sh", "a tag-only run of the new tests"}, Changed: changed}, 20, 160)
	closing := m.printed[len(m.printed)-1]
	for _, w := range []int{160, 115, 80, 60} {
		out := closing(w)
		for _, l := range strings.Split(out, "\n") {
			if lipgloss.Width(l) > w {
				t.Fatalf("width %d: %d wide: %q", w, lipgloss.Width(l), ansi.Strip(l))
			}
		}
		if !strings.Contains(ansi.Strip(out), "Changed 6 files") || !strings.Contains(ansi.Strip(out), "20 tool calls") {
			t.Fatalf("width %d:\n%s", w, ansi.Strip(out))
		}
	}
	if !strings.Contains(ansi.Strip(closing(60)), "more") {
		t.Fatalf("a narrow column lists fewer files:\n%s", ansi.Strip(closing(60)))
	}
}

// The turn's time reaches the footer as it was, for tools.Took to round:
// a 3.4 second turn is not written as a whole number of seconds.
func TestTurnTimeIsNotRoundedFirst(t *testing.T) {
	m := memoryModel(t)
	m.toolCount = 2
	m.turnStart = time.Now().Add(-3400 * time.Millisecond)
	lo := time.Since(m.turnStart)
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd})
	hi := time.Since(m.turnStart)
	out := ansi.Strip(m.printed[len(m.printed)-1](120))
	ok := false
	for d := lo; d <= hi && !ok; d += time.Millisecond {
		ok = strings.Contains(out, "2 tool calls · "+tools.Took(d)+"\n") && strings.HasSuffix(m.cv.lastFoot, tools.Took(d))
	}
	if !ok {
		t.Fatalf("the time as tools.Took writes %v to %v: %q, %q", lo, hi, out, m.cv.lastFoot)
	}
}
