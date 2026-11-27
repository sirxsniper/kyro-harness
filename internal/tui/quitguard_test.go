package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// quits reports whether a command is Kyro quitting.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

// printed is everything the conversation holds, as text, its words on one
// line.
func printed(m *model) string {
	var b strings.Builder
	for _, p := range m.printed {
		b.WriteString(ansi.Strip(p(m.width)) + "\n")
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Ctrl+D while Kyro works says what quitting would stop; the same key again
// soon after quits.
func TestCtrlDWhileWorkingWarnsFirst(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	if _, cmd := m.Update(press1(tea.KeyCtrlD)); quits(cmd) {
		t.Fatal("ctrl+d quit at once while Kyro worked")
	}
	if p := printed(m); !strings.Contains(p, "Kyro is working: this turn. Quitting stops it. Press ctrl+d again to quit.") {
		t.Fatalf("no warning:\n%s", p)
	}
	if _, cmd := m.Update(press1(tea.KeyCtrlD)); !quits(cmd) {
		t.Fatal("a second ctrl+d within 3 s quits")
	}
}

// A warning holds for 3 s and for its own key only.
func TestQuitWarningHoldsForItsKeyAndTime(t *testing.T) {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	m.Update(press1(tea.KeyCtrlD))
	m.quitWarnAt = time.Now().Add(-4 * time.Second)
	if _, cmd := m.Update(press1(tea.KeyCtrlD)); quits(cmd) {
		t.Fatal("ctrl+d 4 s after the warning warns again")
	}
	if cmd := m.slash("/exit"); quits(cmd) {
		t.Fatal("/exit after a ctrl+d warning warns for itself")
	}
	if p := printed(m); !strings.Contains(p, "Type /exit again to quit.") {
		t.Fatalf("no /exit warning:\n%s", p)
	}
	if cmd := m.slash("/exit"); !quits(cmd) {
		t.Fatal("/exit twice quits")
	}
}

// The warning names the workflow's step, its agents and the jobs.
func TestQuitWarningNamesTheWork(t *testing.T) {
	m := memoryModel(t)
	m.a.State().Workflow = &tools.Workflow{Goal: "tags", Phase: "review"}
	runningWork(t,
		tools.BackgroundItem{ID: 3, Kind: tools.KindAgent, Role: "reviewer", Running: true},
		tools.BackgroundItem{ID: 4, Kind: tools.KindShell, Label: "npm run dev", Running: true},
		tools.BackgroundItem{ID: 5, Kind: tools.KindShell, Label: "make watch", Running: false},
	)
	m.Update(press1(tea.KeyCtrlC))
	want := "Kyro is working: workflow in Review (agent 3, reviewer), 1 job (npm run dev). Quitting stops them. Press ctrl+c again to quit."
	if p := printed(m); !strings.Contains(p, want) {
		t.Fatalf("want %q in:\n%s", want, p)
	}
	if _, cmd := m.Update(press1(tea.KeyCtrlC)); !quits(cmd) {
		t.Fatal("ctrl+c again quits")
	}
}

// One agent at work outside a workflow is named on its own.
func TestQuitWarningForOneAgent(t *testing.T) {
	m := memoryModel(t)
	runningWork(t, tools.BackgroundItem{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true})
	if cmd := m.slash("/exit"); quits(cmd) {
		t.Fatal("/exit quit while an agent worked")
	}
	if p := printed(m); !strings.Contains(p, "Kyro is working: agent 2 (builder). Quitting stops it. Type /exit again to quit.") {
		t.Fatalf("no warning:\n%s", p)
	}
}

// With nothing running, the keys quit as before: ctrl+d on an empty box at
// once, ctrl+c on the second press.
func TestQuitWithNothingRunning(t *testing.T) {
	m := memoryModel(t)
	if _, cmd := m.Update(press1(tea.KeyCtrlD)); !quits(cmd) {
		t.Fatal("ctrl+d on an empty box quits")
	}
	m = memoryModel(t)
	if _, cmd := m.Update(press1(tea.KeyCtrlC)); quits(cmd) {
		t.Fatal("one ctrl+c only arms quitting")
	}
	if _, cmd := m.Update(press1(tea.KeyCtrlC)); !quits(cmd) {
		t.Fatal("the second ctrl+c quits")
	}
	// Ctrl+C while stopping still quits at once.
	m = memoryModel(t)
	m.running, m.stopping = true, true
	if _, cmd := m.Update(press1(tea.KeyCtrlC)); !quits(cmd) {
		t.Fatal("ctrl+c while stopping quits")
	}
}

// The warning names what runs in front: a compaction, or a command the
// person ran with !, not a turn.
func TestQuitWarningNamesTheCompactionAndYourCommand(t *testing.T) {
	m := memoryModel(t)
	m.running, m.compacting = true, true
	m.Update(press1(tea.KeyCtrlD))
	if p := printed(m); !strings.Contains(p, "Kyro is working: the compaction. Quitting stops it. Press ctrl+d again to quit.") {
		t.Fatalf("no warning for the compaction:\n%s", p)
	}
	m = memoryModel(t)
	m.startShellAs("npm test -- --watch=false\necho done", false)
	if cmd := m.slash("/exit"); quits(cmd) {
		t.Fatal("/exit quit while your command ran")
	}
	if p := printed(m); !strings.Contains(p, "Kyro is working: your command (npm test -- --watch=false). Quitting stops it. Type /exit again to quit.") {
		t.Fatalf("no warning for your command:\n%s", p)
	}
	m = memoryModel(t)
	m.running, m.agentTurn = true, true
	m.activeTool = &agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "go test ./..."}
	if what, _ := m.workRunning(); what != "this turn" {
		t.Fatalf("Kyro's own command is its turn: %q", what)
	}
}
