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

// The work view offers c only where it copies something: on the task list
// it says what c is for, and on an agent it copies the report.
func TestWorkViewOffersCopyOnlyWhereThereIsSomething(t *testing.T) {
	copied := ""
	old := copyText
	copyText = func(s string) string { copied = s; return "terminal" }
	defer func() { copyText = old }()
	m := reportedModel(t, longReport(10))
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	onAltScreen(m)
	if m.work == nil || m.workItems()[m.work.sel].kind != "tasks" {
		t.Fatal("the work view opens on the task list")
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "c copies") {
		t.Fatalf("the task list has nothing c copies, and the hint does not offer it:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "c copies an agent's report or a job's output: choose one in the list.") || strings.Contains(v, "yet") {
		t.Fatalf("c on the task list says what it is for:\n%s", v)
	}
	if copied != "" {
		t.Fatalf("nothing is copied: %q", copied)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "c copies") {
		t.Fatalf("on the agent the hint offers c:\n%s", v)
	}
}

// "yet" only where something may still come: a running agent with no
// report so far, or a running job that has printed nothing.
func TestWorkViewNothingToCopyYet(t *testing.T) {
	m := memoryModel(t)
	m.openWork()
	onAltScreen(m)
	cases := []struct {
		it   workItem
		want string
	}{
		{workItem{kind: "agent", run: agent.Run{ID: 1, Role: "builder", State: "running", Started: time.Now()}}, "Nothing to copy yet: this agent has not reported."},
		{workItem{kind: "agent", run: agent.Run{ID: 2, Role: "critic", State: "failed", Started: time.Now(), Ended: time.Now()}}, "Nothing to copy: this agent ended without a report."},
		{workItem{kind: "job", job: tools.BackgroundItem{ID: 3, Kind: tools.KindShell, Running: true, State: "running"}}, "Nothing to copy yet: this job has printed nothing so far."},
		{workItem{kind: "job", job: tools.BackgroundItem{ID: 4, Kind: tools.KindShell, State: "exited 0"}}, "Nothing to copy: this job printed nothing."},
		{workItem{kind: "workflow"}, "c copies an agent's report or a job's output: choose one in the list."},
	}
	for _, c := range cases {
		m.copyWork(c.it)
		if m.work.note != c.want {
			t.Errorf("%s %s: %q, want %q", c.it.kind, c.it.run.State+c.it.job.State, m.work.note, c.want)
		}
	}
}
