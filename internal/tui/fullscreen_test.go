package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func fullModel(t *testing.T, w, h int) *model {
	m := memoryModel(t)
	m.full = true
	m.fv.follow = true
	m.hw = hwInfo{Host: "box", OS: "Linux", CPU: "AMD Ryzen 9 7950X", Threads: 32, CPUPct: 23, MemUsed: 14 << 30, MemTotal: 64 << 30, GPU: "RTX 4090", GPUMemUsed: 3 << 30, GPUMemTotal: 24 << 30, GPUPct: 7}
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

// Every frame fills the window exactly, no line wider than it, at any size.
func TestFullWindowFillsTheWindowExactly(t *testing.T) {
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {60, 15}, {40, 10}, {200, 60}, {100, 8}, {160, 45}, {118, 30}, {300, 80}} {
		m := fullModel(t, sz[0], sz[1])
		check := func(what string) {
			v := m.View()
			lines := strings.Split(v, "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%dx%d %s: %d rows", sz[0], sz[1], what, len(lines))
			}
			for i, l := range lines {
				if ansi.StringWidth(l) > sz[0] {
					t.Fatalf("%dx%d %s: row %d is %d wide: %q", sz[0], sz[1], what, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
		}
		check("empty")
		for i := 0; i < 80; i++ {
			n := i
			m.emit(func(w int) string { return fmt.Sprintf("  line %d of the conversation", n) })
		}
		check("long")
		m.ta.SetValue("/")
		check("menu open")
		m.ta.SetValue("")
	}
}

func TestFullWindowScrollsAndFollows(t *testing.T) {
	m := fullModel(t, 100, 30)
	for i := 0; i < 100; i++ {
		n := i
		m.emit(func(w int) string { return fmt.Sprintf("  row %03d", n) })
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "row 099") || strings.Contains(v, "below") {
		t.Fatal("following: the last row shows, no marker")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	v = ansi.Strip(m.View())
	if strings.Contains(v, "row 099") || !strings.Contains(v, "lines below") {
		t.Fatalf("PgUp scrolls up and says what is below:\n%s", v)
	}
	// New rows while scrolled up do not move the view.
	before := ansi.Strip(m.viewMiddle(100, m.fv.shown))
	m.emit(func(w int) string { return "  row 100" })
	if after := ansi.Strip(m.viewMiddle(100, m.fv.shown)); strings.Split(after, "\n")[0] != strings.Split(before, "\n")[0] {
		t.Fatal("the view moved while scrolled up")
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	top := m.fv.top
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
	if m.fv.top != top+3 {
		t.Fatalf("the wheel scrolls three rows: %d then %d", top, m.fv.top)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlEnd})
	if v = ansi.Strip(m.View()); !strings.Contains(v, "row 100") || !m.fv.follow {
		t.Fatal("ctrl+end follows the end again")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m.sendText("hello")
	if !m.fv.follow {
		t.Fatal("sending a message goes back to the end")
	}
}

func TestFullWindowHeader(t *testing.T) {
	m := fullModel(t, 140, 40)
	v := ansi.Strip(m.View())
	for _, want := range []string{"Kyro Code", "CPU", "Ryzen 9 7950X", "32 threads", "RAM", "14 / 64 GB", "GPU", "RTX 4090", "Ready when you are"} {
		if !strings.Contains(v, want) {
			t.Fatalf("header misses %q:\n%s", want, v)
		}
	}
	short := fullModel(t, 100, 18)
	if v := ansi.Strip(short.View()); strings.Contains(v, "█") || !strings.HasPrefix(v, "  KYRO · ") || !strings.Contains(v, "CPU 23%") {
		t.Fatalf("a short window gets the one-line header:\n%s", v)
	}
	// Printing the conversation must not reach the terminal itself.
	if cmd := m.emit(func(int) string { return "x" }); cmd != nil {
		t.Fatal("the full window prints nothing into the scrollback")
	}
}

// A wide window has the sidebar: the work in progress, or the session when
// there is none; a narrow one has none, and its panel stays above the input.
func TestFullWindowSidebar(t *testing.T) {
	m := fullModel(t, 160, 45)
	v := ansi.Strip(m.View())
	for _, want := range []string{"SESSION", "Context", "Turns", "TIP", "Ready when you are"} {
		if !strings.Contains(v, want) {
			t.Fatalf("empty sidebar misses %q:\n%s", want, v)
		}
	}
	st := m.a.State()
	st.Todos = []tools.Todo{{Content: "Read the parser", Status: "completed"}, {Content: "Reject bad ports", Status: "in_progress"}, {Content: "Add tests", Status: "pending"}}
	m.addChanges([]snapshot.Change{{Path: "internal/settings/settings.go", Added: 3}, {Path: "internal/settings/settings_test.go", Added: 9, Removed: 1}})
	m.git = gitState{branch: "main", dirty: 2}
	m.sideAt = time.Time{}
	for i := 0; i < 60; i++ {
		n := i
		m.emit(func(w int) string { return fmt.Sprintf("  conversation row %02d %s", n, strings.Repeat("x", w-30)) })
	}
	v = m.View()
	lines := strings.Split(v, "\n")
	if len(lines) != 45 {
		t.Fatalf("%d rows", len(lines))
	}
	for i, l := range lines {
		if ansi.StringWidth(l) > 160 {
			t.Fatalf("row %d is %d wide", i, ansi.StringWidth(l))
		}
	}
	for i, l := range lines[7:40] { // under the header: a blank row, four (the logo with CODE down its chip), a blank row, the rule
		if ansi.StringWidth(l) != 160 {
			t.Fatalf("middle row %d is %d wide, not the window's 160", i, ansi.StringWidth(l))
		}
	}
	plain := ansi.Strip(v)
	for _, want := range []string{"TASKS", "1 of 3", "Reject bad ports", "CHANGED", "settings_test.go", "+9", "GIT", "⎇ main", "2 files not committed", "conversation row 59"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("sidebar misses %q:\n%s", want, plain)
		}
	}
	// The conversation is drawn beside the sidebar, never under it.
	for _, l := range strings.Split(plain, "\n") {
		if i := strings.Index(l, "conversation row"); i >= 0 && strings.Contains(l, "TASKS") && strings.Index(l, "TASKS") < i {
			t.Fatalf("overlap: %q", l)
		}
	}
	if strings.Count(plain, "Reject bad ports") != 1 {
		t.Fatal("the task list shows once: in the sidebar, not above the input too")
	}
	narrow := fullModel(t, 100, 40)
	narrow.a.State().Todos = st.Todos
	narrow.dirty()
	if nv := ansi.Strip(narrow.View()); strings.Contains(nv, "SESSION") || !strings.Contains(nv, "Reject bad ports") {
		t.Fatalf("narrow: no sidebar, the tasks above the input:\n%s", nv)
	}
}

// The header's and the bottom area's rows are fitted to the window as
// fitRow fits them: kept from the frame before while they stay the same,
// fitted again where they change and when the window does.
func TestFittedRowsKeptBetweenFrames(t *testing.T) {
	var f fitted
	long := strings.Repeat("─", 30) + " 漢字 👍🏽"
	check := func(rows []string, w int) {
		t.Helper()
		got := f.rows(rows, w)
		if len(got) != len(rows) {
			t.Fatalf("%d rows for %d", len(got), len(rows))
		}
		for i, r := range rows {
			if want := fitRow(r, w); got[i] != want {
				t.Fatalf("row %d at %d cells: %q, want %q", i, w, got[i], want)
			}
		}
	}
	rows := []string{"short", long, "two\nlines"}
	check(rows, 20)
	check(rows, 20)
	check(rows, 40)
	check(rows, 20)
	check([]string{"short", "changed " + long, "two\nlines", "one more"}, 20)
	check([]string{long}, 20)
}
