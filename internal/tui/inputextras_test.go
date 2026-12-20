package tui

import (
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// alt+enter (what Shift+Enter and Ctrl+Enter arrive as, where the terminal
// tells them apart) makes a new line; it never sends.
func TestAltEnterMakesANewLine(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "first")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	typeIn(m, "second")
	if m.running || m.ta.Value() != "first\nsecond" {
		t.Fatalf("running %v, box %q", m.running, m.ta.Value())
	}
}

// The empty box names the new-line key, and the first backslash-Enter
// tells once how to make Shift+Enter do it, in a terminal /terminal-setup
// has the settings for.
func TestNewLineHints(t *testing.T) {
	for _, k := range []string{"TERM_PROGRAM", "LC_TERMINAL", "KITTY_WINDOW_ID", "WT_SESSION"} {
		t.Setenv(k, "")
	}
	t.Setenv("TERM", "xterm-256color")
	tip := "Tip: /terminal-setup makes Shift+Enter a new line in this terminal."
	for _, c := range []struct {
		prog string
		want int
	}{
		{"WezTerm", 1},
		{"Apple_Terminal", 0}, // it cannot tell Shift+Return apart
		{"", 0},               // a terminal Kyro does not know
	} {
		t.Setenv("TERM_PROGRAM", c.prog)
		m := memoryModel(t)
		if m.ta.Placeholder != "Ask Kyro to do something · / commands · @ files · ctrl+j new line" {
			t.Fatalf("placeholder %q", m.ta.Placeholder)
		}
		for range 2 {
			typeIn(m, "line\\")
			m.Update(press1(tea.KeyEnter))
		}
		if m.ta.Value() != "line\nline\n" {
			t.Fatalf("backslash-Enter: %q", m.ta.Value())
		}
		want := c.want
		if runtime.GOOS == "windows" {
			want = 0 // Shift+Enter already makes a new line there
		}
		if n := strings.Count(printed(m), tip); n != want {
			t.Fatalf("%q: the tip shows %d times, want %d", c.prog, n, want)
		}
	}
}

// The tip is for the terminals /terminal-setup has settings for, and never
// on Windows.
func TestShiftEnterSettableTerminals(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		want bool
	}{
		{"linux", map[string]string{"TERM_PROGRAM": "vscode"}, true},
		{"darwin", map[string]string{"TERM_PROGRAM": "iTerm.app"}, true},
		{"linux", map[string]string{"LC_TERMINAL": "iTerm2", "TERM_PROGRAM": "tmux"}, true},
		{"darwin", map[string]string{"TERM_PROGRAM": "WezTerm"}, true},
		{"darwin", map[string]string{"TERM_PROGRAM": "ghostty"}, true},
		{"linux", map[string]string{"TERM": "xterm-ghostty"}, true},
		{"linux", map[string]string{"TERM": "xterm-kitty"}, true},
		{"darwin", map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, false},
		{"linux", map[string]string{"TERM": "xterm-256color"}, false},
		{"windows", map[string]string{"TERM_PROGRAM": "vscode"}, false},
		{"windows", map[string]string{"WT_SESSION": "f00d"}, false},
	} {
		if got := shiftEnterSettable(c.goos, envOf(c.env)); got != c.want {
			t.Errorf("%s %v: %v", c.goos, c.env, got)
		}
	}
}

// The note that a message was queued is drawn for the width it is shown
// at, so it fits the column and follows a resize.
func TestQueuedNoteFitsItsWidth(t *testing.T) {
	m := memoryModel(t)
	m.running = true // a shell command, not the agent's turn: the message waits
	text := strings.Repeat("then run the whole test suite again ", 6)
	typeIn(m, text)
	m.Update(press1(tea.KeyEnter))
	b := m.printed[len(m.printed)-1]
	for _, w := range []int{160, 100, 60} {
		line := b(w)
		if !strings.Contains(ansi.Strip(line), "Queued for when this step finishes: then run") {
			t.Fatalf("width %d: %q", w, ansi.Strip(line))
		}
		if lw := ansi.StringWidth(line); lw >= w {
			t.Fatalf("width %d: the note is %d wide", w, lw)
		}
	}
	if ansi.StringWidth(b(160)) <= ansi.StringWidth(b(60)) {
		t.Fatal("the note does not follow the width")
	}
}

// The classic header writes the context as the model rows do: 1M, and
// 256K of 1M when capped.
func TestClassicHeaderContextFigures(t *testing.T) {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 1_048_576}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 40))
	if h := ansi.Strip(m.header(120)); !strings.Contains(h, "m · 1M context") || strings.Contains(h, "1048k") {
		t.Fatalf("header:\n%s", h)
	}
	a.SetContextLimit(262_144)
	if h := ansi.Strip(m.header(120)); !strings.Contains(h, "256K of 1M context") {
		t.Fatalf("header with a limit:\n%s", h)
	}
}
