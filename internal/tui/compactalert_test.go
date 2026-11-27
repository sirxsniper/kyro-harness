package tui

import (
	"errors"
	"testing"
	"time"
)

// compactingNow has the model run a compaction as startIdleCompact (idle)
// or /compact does, after work that began 20 minutes ago.
func compactingNow(m *model, idle bool) {
	m.workStart = time.Now().Add(-20 * time.Minute)
	m.lastInput = time.Now().Add(-15 * time.Minute)
	m.lastAlert = time.Now().Add(-14 * time.Minute)
	m.lastAlertText = ""
	m.running, m.compacting, m.idleCompact = true, true, idle
	m.started = time.Now().Add(-2 * time.Minute)
	m.turnID++
}

// A compaction is not the end of a piece of work: neither the one Kyro
// starts on its own while you are away nor a long /compact calls you.
func TestNoAlertWhenACompactionEnds(t *testing.T) {
	for _, idle := range []bool{true, false} {
		m, _ := alertModel(t, "")
		compactingNow(m, idle)
		m.Update(turnDoneMsg{id: m.turnID})
		if m.lastAlertText != "" {
			t.Fatalf("idle %v: a compaction alerted: %q", idle, m.lastAlertText)
		}
	}
}

// A compaction that fails still says so.
func TestAlertWhenACompactionFails(t *testing.T) {
	m, _ := alertModel(t, "")
	compactingNow(m, true)
	m.Update(turnDoneMsg{id: m.turnID, err: errors.New("the model server did not answer")})
	if want := "Kyro stopped on an error · " + m.folderName() + ": the model server did not answer"; m.lastAlertText != want {
		t.Fatalf("alert %q, want %q", m.lastAlertText, want)
	}
}

// The title shows Kyro working through a compaction it started on its own,
// and goes back to plain after it, not to done; one you asked for with
// /compact ends as done.
func TestTitleAfterACompaction(t *testing.T) {
	m, _ := signalModel(t, termCaps{title: true})
	m.lastInput = time.Now().Add(-15 * time.Minute)
	signalTitles(m)
	compactingNow(m, true)
	if got := signalTitles(m); len(got) != 1 || got[0] != "◐ kyro · notes · working" {
		t.Fatalf("while compacting: %q", got)
	}
	m.Update(turnDoneMsg{id: m.turnID})
	if m.lastTitle != "kyro · notes" {
		t.Fatalf("after the idle compaction: %q", m.lastTitle)
	}
	compactingNow(m, false)
	signalTitles(m)
	m.Update(turnDoneMsg{id: m.turnID})
	if m.lastTitle != "✓ kyro · notes · done" {
		t.Fatalf("after /compact: %q", m.lastTitle)
	}
}

// A message sent while a compaction runs waits for it, then starts a new
// piece of work, timed from then.
func TestMessageAfterACompactionIsNewWork(t *testing.T) {
	m, _ := alertModel(t, "")
	compactingNow(m, false)
	before := m.workStart
	m.queued = []string{"now add the tests"}
	m.Update(turnDoneMsg{id: m.turnID})
	if !m.running || !m.workStart.After(before.Add(time.Minute)) {
		t.Fatalf("running %v, work timed from %v", m.running, time.Since(m.workStart))
	}
}
