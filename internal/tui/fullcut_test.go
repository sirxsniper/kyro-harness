package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// cappedModel is a full window whose conversation holds as many blocks as
// it keeps, so the next block printed drops the oldest: a user's message
// every 40 blocks, a tool's line every 40, and plain lines between. drawn
// counts how many times a block was drawn.
func cappedModel(t *testing.T) (m *model, drawn *int) {
	t.Helper()
	m = fullModel(t, 100, 30)
	n := 0
	drawn = &n
	for i := 0; m.dropped == 0; i++ {
		k := i
		switch {
		case i%40 == 0:
			m.emit(func(w int) string { n++; return renderUser(fmt.Sprintf("message %d", k), w) })
		case i%40 == 20:
			ev := agent.Event{Kind: agent.EvToolEnd, Tool: "run_shell_command", Summary: fmt.Sprintf("ls run%d", k), Output: strings.Repeat("a line\n", 40)}
			m.onEvent(ev)
		default:
			m.emit(func(int) string { n++; return fmt.Sprintf("  line %d", k) })
		}
	}
	m.View()
	return m, drawn
}

// Once the conversation holds as many blocks as it keeps, a block printed
// drops the oldest, and the frame after it draws the new block alone: the
// lines of the dropped block go from the front of the view, and the view is
// what drawing the whole conversation again gives.
func TestCappedConversationDrawsOnlyTheNewBlock(t *testing.T) {
	m, drawn := cappedModel(t)
	cw := m.contentWidth()
	before := *drawn
	for i := 0; i < 50; i++ {
		k := i
		m.emit(func(int) string { return fmt.Sprintf("  after %d", k) })
		m.View()
	}
	if got := *drawn - before; got != 0 {
		t.Fatalf("50 blocks printed past the cap drew %d old blocks again", got)
	}
	kept := append([]string(nil), m.fullLines(cw)...)
	marks := append([]int(nil), m.fv.marks...)
	m.fullRedraw()
	fresh := m.fullLines(cw)
	if strings.Join(kept, "\n") != strings.Join(fresh, "\n") {
		t.Fatalf("the view kept between frames is not the conversation drawn afresh:\n%d lines kept, %d drawn\nfirst kept %q\nfirst drawn %q", len(kept), len(fresh), ansi.Strip(kept[0]), ansi.Strip(fresh[0]))
	}
	if fmt.Sprint(marks) != fmt.Sprint(m.fv.marks) {
		t.Fatalf("the marks: %v kept, %v drawn afresh", marks, m.fv.marks)
	}
	if len(m.fv.heights) != len(m.printed) || len(m.fv.heights) != m.fv.blocks {
		t.Fatalf("%d heights for %d blocks (%d rendered)", len(m.fv.heights), len(m.printed), m.fv.blocks)
	}
}

// Everything that names a line of the view moves up with the lines when the
// front is cut: a view scrolled up keeps the same row at its top, ctrl+o
// still finds the tool's block where it is, the band /search left and the
// selection stay on their lines, and a record of a line that is gone ends.
func TestCappedConversationKeepsItsPlaces(t *testing.T) {
	m, _ := cappedModel(t)
	cw := m.contentWidth()
	lines := m.fullLines(cw)

	// Scrolled up to a line well inside the conversation.
	m.scroll(-(len(lines) - 200))
	m.View()
	top := ansi.Strip(lines[m.fv.top])
	var ent *toolEntry
	for _, e := range m.cv.toolHist {
		if e.pass == m.cv.pass && e.line > m.fv.top {
			ent = e
			break
		}
	}
	if ent == nil {
		t.Fatal("no tool block drawn below the top")
	}
	tool := ansi.Strip(lines[ent.line])
	m.cv.flashLine, m.cv.flashUntil = m.fv.top+3, time.Now().Add(time.Minute)
	flash := ansi.Strip(lines[m.cv.flashLine])
	m.fv.sel = selection{shown: true, pass: m.cv.pass, from: selPoint{line: m.fv.top + 5}, to: selPoint{line: m.fv.top + 6, col: 4}}
	sel := ansi.Strip(lines[m.fv.top+5])

	for i := 0; i < 90; i++ { // past two user messages and two tool blocks
		k := i
		m.emit(func(int) string { return fmt.Sprintf("  after %d", k) })
		m.View()
	}
	lines = m.fullLines(cw)
	if got := ansi.Strip(lines[m.fv.top]); got != top {
		t.Fatalf("the top row moved: %q, was %q", got, top)
	}
	if got := ansi.Strip(lines[ent.line]); got != tool {
		t.Fatalf("the tool block moved: %q, was %q", got, tool)
	}
	if got := ansi.Strip(lines[m.cv.flashLine]); got != flash {
		t.Fatalf("the band moved: %q, was %q", got, flash)
	}
	a, b, on := m.selRange()
	if !on || ansi.Strip(lines[a.line]) != sel || b.line != a.line+1 || b.col != 4 {
		t.Fatalf("the selection moved: %v to %v (%v), %q", a, b, on, ansi.Strip(lines[a.line]))
	}
	if !strings.Contains(ansi.Strip(m.View()), top) {
		t.Fatal("the row at the top is on the screen")
	}

	// The lines named are cut: the view starts at the first line, the band
	// is over, the selection starts at the first cell, and the tool block is
	// not in view.
	m.scroll(-m.fv.total)
	m.View()
	m.cv.flashLine, m.cv.flashUntil = 2, time.Now().Add(time.Minute)
	m.fv.sel = selection{shown: true, pass: m.cv.pass, from: selPoint{line: 1, col: 3}, to: selPoint{line: 40, col: 4}}
	for i := 0; i < 10; i++ {
		m.emit(func(int) string { return "  more" })
		m.View()
	}
	if m.fv.top != 0 || time.Now().Before(m.cv.flashUntil) {
		t.Fatalf("top %d, band until %v", m.fv.top, m.cv.flashUntil)
	}
	if a, _, on := m.selRange(); !on || a != (selPoint{}) {
		t.Fatalf("the selection starts at %v", a)
	}
	if i := m.visibleCut(m.cv.toolHist); i >= 0 && m.cv.toolHist[i].line < 0 {
		t.Fatalf("a tool block cut off the front is in view: %+v", m.cv.toolHist[i])
	}
}
