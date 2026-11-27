package tui

import (
	"errors"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// runningWork has the agent seem to have these background items, for the
// length of the test.
func runningWork(t *testing.T, items ...tools.BackgroundItem) {
	t.Helper()
	old := backgroundOf
	backgroundOf = func(*agent.Agent) []tools.BackgroundItem { return items }
	t.Cleanup(func() { backgroundOf = old })
}

// A permission box calls you between turns too, once.
func TestAlertForAPermissionBetweenTurns(t *testing.T) {
	m, got := alertModel(t, "")
	m.running = false
	m.lastInput = time.Now().Add(-2 * time.Minute)
	_, cmd := m.Update(permMsg{req: agent.PermissionRequest{Summary: "npm install"}, reply: make(chan agent.PermissionAnswer, 1)})
	if cmd != nil {
		cmd()
	}
	_, cmd = m.Update(permMsg{req: agent.PermissionRequest{Summary: "npm test"}, reply: make(chan agent.PermissionAnswer, 1)})
	if cmd != nil {
		cmd()
	}
	if n := len(*got); n != 1 {
		t.Fatalf("%d alerts, want 1: %+v", n, *got)
	}
	if (*got)[0].title != "Kyro needs you · "+m.folderName() {
		t.Fatalf("title %q", (*got)[0].title)
	}
}

// The end of the work counts from the message that started it: a short
// last turn, Kyro carrying on when background work ended, still calls you.
func TestAlertWhenAShortWakeTurnEndsLongWork(t *testing.T) {
	m, _ := alertModel(t, "")
	m.workStart = time.Now().Add(-10 * time.Minute)
	m.lastInput = m.workStart
	m.running, m.agentTurn = true, true
	m.turnStart = time.Now().Add(-19 * time.Second)
	m.turnID++
	m.Update(evMsg(agent.Event{Kind: agent.EvTurnEnd, Evidence: []string{"go test ./..."}, Changed: []snapshot.Change{{Path: "a.go"}, {Path: "b.go"}}}))
	m.Update(turnDoneMsg{id: m.turnID})
	want := "Kyro finished · " + m.folderName() + ": " + glyphOK + " Checked · 2 files changed · 10m"
	if len(m.lastAlertText) < len(want) || m.lastAlertText[:len(want)] != want {
		t.Fatalf("alert %q, want %q…", m.lastAlertText, want)
	}
	// A named session is named.
	m.lastAlert, m.lastAlertText, m.sessName = time.Time{}, "", "tags feature"
	m.running = true
	m.turnID++
	m.Update(turnDoneMsg{id: m.turnID})
	if want := "Kyro finished · tags feature: "; len(m.lastAlertText) < len(want) || m.lastAlertText[:len(want)] != want {
		t.Fatalf("named session: %q", m.lastAlertText)
	}
}

// While an agent is still on the work, the end of a turn is not the end of
// the work; a dev server left running does not hold the alert back.
func TestNoAlertWhileAnAgentStillWorks(t *testing.T) {
	m, _ := alertModel(t, "")
	end := func() string {
		m.lastAlert, m.lastAlertText = time.Time{}, ""
		m.workStart = time.Now().Add(-10 * time.Minute)
		m.running, m.agentTurn = true, true
		m.turnID++
		m.Update(turnDoneMsg{id: m.turnID})
		return m.lastAlertText
	}
	runningWork(t, tools.BackgroundItem{ID: 2, Kind: tools.KindAgent, Role: "builder", Running: true})
	if a := end(); a != "" {
		t.Fatalf("an agent is still working: %q", a)
	}
	runningWork(t, tools.BackgroundItem{ID: 3, Kind: tools.KindAgent, Role: "reviewer", Running: true, Inline: true, Owner: "builder"})
	if a := end(); a != "" {
		t.Fatalf("a workflow step's agent is still working: %q", a)
	}
	runningWork(t, tools.BackgroundItem{ID: 4, Kind: tools.KindShell, Command: "npm run dev", Label: "npm run dev", Running: true})
	if a := end(); a == "" {
		t.Fatal("a dev server left running does not hold the alert back")
	}
}

// A turn that ends on an error says so, with the error's first line.
func TestAlertForAnErrorTurn(t *testing.T) {
	m, _ := alertModel(t, "")
	m.workStart = time.Now().Add(-5 * time.Second)
	m.running, m.agentTurn = true, true
	m.turnID++
	m.Update(turnDoneMsg{id: m.turnID, err: errors.New("the model server did not answer\nretried 3 times")})
	if want := "Kyro stopped on an error · " + m.folderName() + ": the model server did not answer"; m.lastAlertText != want {
		t.Fatalf("alert %q, want %q", m.lastAlertText, want)
	}
}

// A message kept for after a turn carries the same work on: the work is
// timed from the first message, and only its last turn's end calls you.
func TestKeptMessageCarriesTheWorkOn(t *testing.T) {
	m, _ := alertModel(t, "")
	start := time.Now().Add(-10 * time.Minute)
	m.workStart = start
	m.running, m.agentTurn = true, true
	m.queued = []string{"then update the README"}
	m.turnID++
	m.Update(turnDoneMsg{id: m.turnID})
	if m.lastAlertText != "" {
		t.Fatalf("work goes on with the kept message, yet: %q", m.lastAlertText)
	}
	if !m.running || !m.workStart.Equal(start) {
		t.Fatalf("the kept message started a new piece of work: running %v, start %v", m.running, m.workStart)
	}
	// A message the person sends afresh starts a new piece of work.
	m.endRun()
	m.startWork()
	if m.workStart.Equal(start) {
		t.Fatal("a new message starts the clock again")
	}
}
