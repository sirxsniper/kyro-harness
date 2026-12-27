package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// Remote control ended by the console (the page's End, a sign-out, an
// account disabled): Kyro Desktop's window, which draws the conversation's
// items and never the terminal's lines, says why in the conversation, and
// Settings' switch says it too (the desktop part keeps the ended state
// with its reason). Before, the window's "1 watching" went without a word.
func TestDesktopSaysWhyTheConsoleEndedRemoteControl(t *testing.T) {
	m, v := deskModel(t)
	m.rc.link = &remote.Link{}
	m.rc.status = remote.Status{State: remote.Connected, URL: "http://localhost:8094/remote/x", Viewers: 1}
	v.Take()
	why := "Remote control was ended on the console."
	m.Update(rcStatusMsg{gen: m.rc.gen, st: remote.Status{State: remote.Ended, EndedBy: "console", Why: why}})
	if m.rcLinked() {
		t.Fatal("remote control is still on")
	}
	said := false
	for _, ev := range v.Take() {
		if ev["type"] == "item_add" && ev["kind"] == "notice" && strings.Contains(fmt.Sprint(ev["fields"]), why) {
			said = true
		}
	}
	if !said {
		t.Fatal("the window was not told why remote control ended")
	}
	m.Update(rcTickMsg{})
	m.rcStateNow()
	r, _ := asJSON(m.deskPart())["remote"].(map[string]any)
	if r["state"] != "ended" || r["why"] != why {
		t.Fatalf("the desktop part's remote = %v", r)
	}
	// Turned off with the window's own switch: no reason kept, no notice.
	m2, v2 := deskModel(t)
	m2.rc.link = &remote.Link{}
	m2.rc.status = remote.Status{State: remote.Connected}
	v2.Take()
	m2.rcStop("off", "")
	for _, ev := range v2.Take() {
		if ev["type"] == "item_add" && ev["kind"] == "notice" && strings.Contains(fmt.Sprint(ev["fields"]), "Remote control") {
			t.Fatalf("a notice for the user's own off: %v", ev)
		}
	}
	if r, ok := asJSON(m2.deskPart())["remote"]; ok {
		t.Fatalf("the desktop part keeps %v after the user's own off", r)
	}
}

// A page's Stop on a Kyro Desktop session: "Stopping…" is neither a
// notice (the window's activity strip says it) nor a line of the Stop's
// result, which the console's page kept for a minute under a turn that
// had long said Stopped. In Kyro Code the line goes with the result as
// before (the notice is in the conversation until the turn ends).
func TestAPagesStopOnKyroDesktopHasNoStoppingLine(t *testing.T) {
	m, _ := deskModel(t)
	m.running, m.agentTurn = true, true
	m.cancel = func() {}
	res := &rcResult{id: "page-stop-1"}
	m.rc.cmd.res = res
	m.stop()
	m.rc.cmd.res = nil
	for _, l := range res.lines {
		if strings.Contains(l.Text, "Stopping") {
			t.Fatalf("the Stop's result says %q", l.Text)
		}
	}
	m.desk = nil // the same session as Kyro Code's terminal
	m.stopping = false
	res = &rcResult{id: "page-stop-2"}
	m.rc.cmd.res = res
	m.say("Stopping…", "warn")
	m.rc.cmd.res = nil
	if len(res.lines) != 1 || res.lines[0].Text != "Stopping…" {
		t.Fatalf("Kyro Code's Stop result = %+v", res.lines)
	}
}
