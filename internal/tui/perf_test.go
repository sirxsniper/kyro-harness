package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The cost of one streamed piece of reasoning on screen, as in a long chat
// with a workflow running: the event and the screen drawn after it.
func BenchmarkStreamedEventLongChat(b *testing.B) {
	m := thinkingModel(&testing.T{})
	m.Update(teaSize(140, 45))
	for i := 0; i < 3000; i++ {
		ev := agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("notes/f%d.py", i), Display: "120 lines"}
		m.emit(func(w int) string { return renderToolEnd(ev, w, false) })
	}
	now := time.Now()
	m.a.State().Workflow = &tools.Workflow{Goal: "Rebuild the landing page", Phase: "build", Started: now.Add(-10 * time.Minute), Results: map[string]string{},
		PhaseStart: map[string]time.Time{"build": now.Add(-5 * time.Minute)}, PhaseEnd: map[string]time.Time{}}
	m.running = true
	m.lastReflow = now.Add(-time.Minute)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		m.Update(evMsg(agent.Event{Kind: agent.EvReasoning, Text: "thinking about the hero section and its motion "}))
		_ = m.View()
	}
}

// busyScreen is the owner's screen: the full window at 203x52, a workflow
// running in Bypass with an agent in the sidebar, a long conversation and a
// reply streaming. With emoji its lines hold the characters terminals draw
// at different widths.
func busyScreen(t *testing.T, emoji bool) *model {
	m := frameScene(t, 203, 52, "/Users/sam/Downloads/NexusOS")
	now := time.Now()
	start := now.Add(-5 * time.Minute)
	m.a.State().Workflow = &tools.Workflow{Goal: "Build a double-clickable browser game in game/ that plays the Zombies loop", Phase: "build",
		Started: start, PhaseStart: map[string]time.Time{"build": start}, PhaseEnd: map[string]time.Time{}, Results: map[string]string{}}
	m.fr.runs = func() []agent.Run {
		return []agent.Run{{ID: 2, Role: "builder", Phase: "build", Background: true, BgID: 2, State: "running", Started: start, Tokens: 336_400, Activity: "Shell python3 -m unittest -q", StepCount: 14}}
	}
	m.fr.bgItems = func() []tools.BackgroundItem {
		return []tools.BackgroundItem{{ID: 2, Kind: tools.KindAgent, Label: "builder · Build step", Role: "builder", Phase: "build", Started: start, Running: true, State: "running", Activity: "Shell python3 -m unittest -q", Tools: 14}}
	}
	m.a.State().Todos = []tools.Todo{{Content: "Write the game loop", Status: "in_progress", Started: now}, {Content: "Check the tests", Status: "pending"}}
	m.running, m.agentTurn, m.started, m.turnStart = true, true, now.Add(-6*time.Minute), now
	m.mainTool = "workflow"
	m.setMode(permission.Full)
	extra := ""
	if emoji {
		extra = " ✅ 🚀 漢字 ⚠️ 👍🏽"
	}
	for i := 0; i < 300; i++ {
		m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("game/src/f%d.js", i), Display: "120 lines" + extra}))
		m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "The loop now keeps the **score** and the `waves` → next step" + extra + ".\n\n- one\n- two\n"}))
		m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	}
	m.running = true
	m.lastReflow = now.Add(-time.Minute)
	_ = m.View()
	return m
}

// busyPieces are the pieces of a reply streamed onto the busy screen.
var busyPieces = []string{"The ", "renderer ", "now draws ", "each row ", "as the ", "terminal ", "does, and ", "the **sidebar** ", "keeps its ", "`rows` → ", "steady.\n"}

// streamBusy streams piece i of a reply onto the busy screen and draws it.
// A reply ends after its last piece, so the one being written stays short
// however many frames are drawn.
func streamBusy(m *model, i int, emoji bool) string {
	text := busyPieces[i%len(busyPieces)]
	if emoji && i%3 == 0 {
		text = "✅ 🚀 漢字 " + text
	}
	m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: text}))
	if i%len(busyPieces) == len(busyPieces)-1 {
		m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	}
	return m.View()
}

// The cost of one streamed piece of a reply on the owner's full window, in
// colour: the event and the frame drawn after it. The screen starts again
// every 1,100 pieces, outside the time, so the conversation stays well
// under the blocks it keeps however long the benchmark runs.
func BenchmarkStreamedPieceBusyScreen(b *testing.B) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	b.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	for _, emoji := range []bool{false, true} {
		b.Run(fmt.Sprintf("emoji=%v", emoji), func(b *testing.B) {
			m := busyScreen(&testing.T{}, emoji)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if i > 0 && i%1100 == 0 {
					b.StopTimer()
					m = busyScreen(&testing.T{}, emoji)
					b.StartTimer()
				}
				streamBusy(m, i, emoji)
			}
		})
	}
}

// cappedScreen is the busy screen hours into a session: the conversation
// holds as many blocks as it keeps, so every block printed from now on drops
// the oldest.
func cappedScreen(t *testing.T) *model {
	m := busyScreen(t, false)
	for i := 0; m.dropped == 0; i++ {
		m.Update(evMsg(agent.Event{Kind: agent.EvToolEnd, Tool: "read_file", Summary: fmt.Sprintf("game/src/g%d.js", i), Display: "80 lines"}))
		m.Update(evMsg(agent.Event{Kind: agent.EvText, Text: "The loop now keeps the **score** and the `waves` → next step.\n\n- one\n- two\n"}))
		m.Update(evMsg(agent.Event{Kind: agent.EvReplyDone}))
	}
	m.running = true
	_ = m.View()
	return m
}

// The cost of one streamed piece of a reply on the owner's full window once
// the conversation holds as many blocks as it keeps: each finished line
// prints a block and drops the oldest, and the frame after it must not draw
// the whole conversation again.
func BenchmarkStreamedPieceCappedScreen(b *testing.B) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	b.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m := cappedScreen(&testing.T{})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		streamBusy(m, i, false)
	}
}

// Each row of the conversation is measured once a frame, and again only
// when it is cut: of what a frame costs, its rows' measure counts once.
// Two conversations alike but for what their rows hold, one in box
// drawing characters and one in ASCII, which costs next to nothing to
// measure, differ in what a frame costs by about one measure of the rows,
// where they differed by three.
func TestConversationRowsMeasuredOnce(t *testing.T) {
	const rows = 40
	type scene struct {
		m     *model
		shown []string
	}
	make := func(row string) scene {
		m := frameScene(t, 203, 52, t.TempDir())
		m.emit(static(strings.Repeat(row+"\n", 3*rows)))
		m.View()
		lines := m.fullLines(m.contentWidth())
		return scene{m, lines[len(lines)-rows:]}
	}
	costly, cheap := make(strings.Repeat("─", 140)), make(strings.Repeat("-", 140))
	best := func(f func()) time.Duration {
		b := time.Hour
		for range 8 {
			start := time.Now()
			for range 100 { // long against the half millisecond the clock of Windows steps in
				f()
			}
			b = min(b, time.Since(start))
		}
		return b
	}
	drawn := func(s scene) time.Duration { return best(func() { s.m.viewMiddle(203, rows) }) }
	measured := func(s scene) time.Duration {
		return best(func() {
			for _, l := range s.shown {
				tea.CellRange(l)
			}
		})
	}
	passes := float64(drawn(costly)-drawn(cheap)) / float64(measured(costly)-measured(cheap))
	if passes > 2 {
		t.Fatalf("a frame measures each row of the conversation %.1f times", passes)
	}
}
