package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// talkingScreen is the owner's full window with n replies in the
// conversation and a piece of the next one being written.
func talkingScreen(t *testing.T, n int) *model {
	t.Helper()
	m := frameScene(t, 203, 52, t.TempDir())
	for i := 0; i < n; i++ {
		m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("game/src/f%d.js", i), Display: "120 lines"}))
		m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "The loop keeps the **score** and the `waves` → next step 漢字.\n\n- one\n- two\n"}))
		m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	}
	m.running = true
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "The renderer now draws "}))
	m.View()
	return m
}

// The full window lays the window out itself: a frame of it is not read
// again to follow how the renderer lays the classic screen out (track),
// which counts the rows of the whole frame.
func TestFullWindowFrameIsNotCountedForTheClassicLayout(t *testing.T) {
	m := talkingScreen(t, 20)
	m.viewTop, m.viewSeen = 7, 3
	m.View()
	if m.viewTop != 7 || m.viewSeen != 3 {
		t.Fatalf("the full window's frame was tracked: top %d, seen %d", m.viewTop, m.viewSeen)
	}
	m.full = false
	m.View()
	if m.viewTop == 7 && m.viewSeen == 3 {
		t.Fatal("the classic screen's frame is tracked")
	}
}

// A frame of the middle costs the same however long the conversation is:
// the live lines go after it without copying it, and its rows are measured
// when they are rendered, not on every frame. The frame is the rows a
// window of each row gives, so the sidebar and the scrollbar stay in their
// columns.
func TestMiddleFrameCostDoesNotGrowWithTheConversation(t *testing.T) {
	short, long := talkingScreen(t, 20), talkingScreen(t, 600)
	if long.fv.total < 10*short.fv.total {
		t.Fatalf("%d and %d lines", short.fv.total, long.fv.total)
	}
	cost := func(m *model) float64 { return testing.AllocsPerRun(20, func() { m.viewMiddle(203, 40) }) }
	a, b := cost(short), cost(long)
	if b > a+2 {
		t.Fatalf("a frame of %d lines allocates %.0f times, one of %d lines %.0f", short.fv.total, a, long.fv.total, b)
	}
	for _, m := range []*model{short, long} {
		rows := strings.Split(m.viewMiddle(203, 40), "\n")
		if len(rows) != 40 {
			t.Fatalf("%d rows", len(rows))
		}
		cw := m.contentWidth()
		for i, r := range rows {
			if ansi.StringWidth(r) != 203 {
				t.Fatalf("row %d is %d wide: %q", i, ansi.StringWidth(r), ansi.Strip(r))
			}
			if col := ansi.Strip(ansi.Cut(r, cw+1, cw+2)); col != "│" && col != "┃" {
				t.Fatalf("row %d: no rule in column %d: %q", i, cw+1, ansi.Strip(r))
			}
		}
		last := ansi.Strip(rows[39])
		if !strings.Contains(last, "The renderer now draws") {
			t.Fatalf("the live line is the last row: %q", last)
		}
	}
}
