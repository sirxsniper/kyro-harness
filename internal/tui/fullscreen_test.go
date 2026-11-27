package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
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
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {60, 15}, {40, 10}, {200, 60}, {100, 8}} {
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
	for _, want := range []string{"Kyro Harness", "CPU", "Ryzen 9 7950X", "32 threads", "RAM", "14 / 64 GB", "GPU", "RTX 4090", "Ready when you are"} {
		if !strings.Contains(v, want) {
			t.Fatalf("header misses %q:\n%s", want, v)
		}
	}
	short := fullModel(t, 100, 18)
	if v := ansi.Strip(short.View()); strings.Contains(v, "█") || !strings.Contains(v, "Kyro") || !strings.Contains(v, "CPU 23%") {
		t.Fatalf("a short window gets the one-line header:\n%s", v)
	}
	// Printing the conversation must not reach the terminal itself.
	if cmd := m.emit(func(int) string { return "x" }); cmd != nil {
		t.Fatal("the full window prints nothing into the scrollback")
	}
}
