package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// edges is the first and last column of a plain row that hold anything.
func edges(row string) (first, last int) {
	cells := []rune(row)
	first, last = -1, -1
	for i, r := range cells {
		if r != ' ' {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	return first, last
}

// Every box of the frame spans columns 1 to w-2: the input box, the pinned
// panel, and the compaction's bar ends there too.
func TestFrameHasOneLeftAndOneRightEdge(t *testing.T) {
	for _, sz := range [][2]int{{160, 45}, {110, 30}, {80, 24}} {
		w, h := sz[0], sz[1]
		m := frameScene(t, w, h, t.TempDir())
		m.ta.SetWidth(max(w-8, 20)) // the text's width inside the box
		check := func(state string) {
			t.Helper()
			for _, row := range strings.Split(ansi.Strip(m.View()), "\n") {
				if !strings.ContainsAny(row, "╭╰") {
					continue
				}
				if first, last := edges(row); first != 1 || last != w-2 {
					t.Errorf("%dx%d %s: a border from %d to %d: %q", w, h, state, first, last, row)
				}
			}
		}
		check("empty")
		if w < 118 { // the panel is pinned above the input when there is no sidebar
			m.a.State().Todos = []tools.Todo{{Content: "Store tags", Status: "completed"}, {Content: "Add the commands", Status: "in_progress", Started: time.Now()}, {Content: "List by tag", Status: "pending"}}
			m.dirty()
			check("panel")
			if p := ansi.Strip(m.flowPanel()); !strings.Contains(p, "Add the commands") {
				t.Errorf("%dx%d: no panel:\n%s", w, h, p)
			}
		}
		m.compact = &compactState{started: time.Now(), shown: 0.4}
		m.compact.p.Phase, m.compact.p.Tokens = "thinking", 182_000
		bar := strings.Split(ansi.Strip(m.compactBar(w)), "\n")
		for i, row := range bar {
			if _, last := edges(row); last > w-2 || i < 2 && last != w-2 {
				t.Errorf("%dx%d compaction row %d ends at %d: %q", w, h, i, last, row)
			}
		}
		m.compact = nil
		// The working line starts at the frame's left edge, as the box
		// under it, and ends inside the right one.
		m.running, m.started = true, time.Now().Add(-93*time.Second)
		working := ""
		view, took := drawnSince(m.started, func() string { return ansi.Strip(m.View()) })
		for _, row := range strings.Split(view, "\n") {
			if holdsOne(row, "turn ", took, "") {
				working = row
			}
		}
		if first, last := edges(working); first != 1 || last > w-2 {
			t.Errorf("%dx%d: the working line from %d to %d: %q", w, h, first, last, working)
		}
		m.running = false
		// The header's rule and the status bar keep to the same edges.
		rows := strings.Split(ansi.Strip(m.View()), "\n")
		for _, row := range rows {
			if first, last := edges(row); last > w-2 || first == 0 && strings.HasPrefix(strings.TrimSpace(row), "─") {
				t.Errorf("%dx%d: a row from %d to %d: %q", w, h, first, last, row)
			}
		}
	}
}

// The one-line header's machine ends at the frame's right edge, as the rule
// under it does.
func TestOneLineHeaderEndsAtTheRightEdge(t *testing.T) {
	t.Setenv("HOME", "/home/sam") // the folder reads ~/code/notes
	for _, sz := range [][2]int{{80, 24}, {100, 16}, {160, 16}} {
		w, h := sz[0], sz[1]
		rows := strings.Split(ansi.Strip(frameScene(t, w, h, "/home/sam/code/notes").View()), "\n")
		if !strings.Contains(rows[0], "CPU") {
			t.Fatalf("%dx%d: no machine in row 1: %q", w, h, rows[0])
		}
		if _, last := edges(rows[0]); last != w-2 {
			t.Errorf("%dx%d: row 1 ends at %d: %q", w, h, last, rows[0])
		}
		if _, last := edges(rows[1]); last != w-2 {
			t.Errorf("%dx%d: the rule ends at %d: %q", w, h, last, rows[1])
		}
	}
}

// The input box keeps its text on one row when the text area is wider than
// the box's inside, as it is until the window's size sets it.
func TestInputBoxNeverWraps(t *testing.T) {
	m := frameScene(t, 100, 30, t.TempDir())
	m.ta.SetWidth(94)
	m.ta.SetValue(strings.Repeat("word ", 18))
	rows := 0
	for _, row := range strings.Split(ansi.Strip(m.bottomArea()), "\n") {
		if strings.HasPrefix(strings.TrimSpace(row), "│") {
			rows++
		}
	}
	if rows != 1 {
		t.Fatalf("the input takes %d rows:\n%s", rows, ansi.Strip(m.bottomArea()))
	}
}
