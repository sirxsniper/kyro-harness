package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote/remotetest"
)

// The screen keeps the transcript only while remote control is on (Run
// turns the keeping off): off, a session's tool outputs are not held;
// turned on, the console gets what comes from then, and off again drops
// it.
func TestRemoteControlKeepsTheTranscriptOnlyWhileOn(t *testing.T) {
	c := remotetest.New(t, rcToken)
	m, b := rcModel(t, c)
	m.mirror().Keep(false) // as Run does
	m.say("Hello from before remote control", "info")
	m.Update(evMsg(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", CallID: "call_0", Summary: "make"}))
	m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", CallID: "call_0", Summary: "make", Output: strings.Repeat("x", 100000)}))
	if n := len(m.mirror().Items()); n != 0 {
		t.Fatalf("held while off: %d items", n)
	}
	m.slash("/remote-control")
	if !m.rcOn() || !m.mirror().Keeping() {
		t.Fatalf("not on and keeping: %q", printedPlain(m))
	}
	pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
	snap := stripJSON(c.Next("snapshot", 5*time.Second))
	if strings.Contains(snap, "Hello from before") || strings.Contains(snap, "call_0") {
		t.Fatalf("the snapshot holds what came while off: %s", snap)
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvNotice, Text: "After turning on", Level: "warn"}))
	pump(t, m, b, "the notice on the console", func() bool { return strings.Contains(stripJSON(c.All()), "After turning on") })
	old := m.rc.link
	m.slash("/remote-control off")
	if m.rcOn() || m.mirror().Keeping() || len(m.mirror().Items()) != 0 {
		t.Fatalf("off again: keeping %v, %d items", m.mirror().Keeping(), len(m.mirror().Items()))
	}
	go old.Stop("off") // the bye of the link turned off, in the background as rcStop sends it
	pump(t, m, b, "the old link ended", func() bool { return isClosed(old.Done()) })
	until := time.Now().Add(200 * time.Millisecond)
	pump(t, m, b, "its lock given back", func() bool { return time.Now().After(until) })
}

// Turned on in the middle of a reply, the items being written start
// afresh: the rest of the reply is a new item, not appended to one the
// mirror never held.
func TestRemoteControlOnInTheMiddleOfAReply(t *testing.T) {
	m, _ := rcModel(t, nil)
	m.mirror().Keep(false)
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "The first half, "}))
	if m.rc.items.text == "" {
		t.Fatal("the reply item is written, though not held")
	}
	m.rcKeep()
	if m.rc.items.text != "" || !m.mirror().Keeping() {
		t.Fatal("the items being written start afresh")
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "the second half."}))
	var texts []string
	for _, it := range m.mirror().Items() {
		if it.Kind == "assistant_message" {
			texts = append(texts, it.Fields["text"].(string))
		}
	}
	if len(texts) != 1 || texts[0] != "the second half." {
		t.Fatalf("replies: %q", texts)
	}
}

// Ended by the console (the page's End, idle, replaced) or by a sign-out,
// remote control lets the transcript go as /remote-control off does: a
// screen session holds nothing for a page that is gone, and the next start
// begins in brief again.
func TestRemoteControlEndedElsewhereLetsTheTranscriptGo(t *testing.T) {
	for _, how := range []string{"console", "signed_out"} {
		t.Run(how, func(t *testing.T) {
			c := remotetest.New(t, rcToken)
			m, b := rcModel(t, c)
			m.mirror().Keep(false)
			m.slash("/remote-control")
			pump(t, m, b, "connected", func() bool { return m.rc.shownAt != "" })
			m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", CallID: "call_1", Summary: "make", Output: strings.Repeat("y", 50000)}))
			if !m.mirror().Keeping() || len(m.mirror().Items()) == 0 {
				t.Fatal("on: the transcript is kept")
			}
			old := m.rc.link
			if how == "console" {
				c.CloseWith(4000, "")
				pump(t, m, b, "ended by the console", func() bool { return !m.rcOn() })
			} else {
				if l := m.rcSignedOut(m.rc.server); l == nil {
					t.Fatal("no link handed back")
				}
				go old.Stop("signed_out")
			}
			if m.mirror().Keeping() || len(m.mirror().Items()) != 0 {
				t.Fatalf("ended: keeping %v, %d items", m.mirror().Keeping(), len(m.mirror().Items()))
			}
			pump(t, m, b, "the old link ended", func() bool { return isClosed(old.Done()) })
			until := time.Now().Add(200 * time.Millisecond)
			pump(t, m, b, "its lock given back", func() bool { return time.Now().After(until) })
		})
	}
}
