package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Beside the sidebar, the one-row bar says when no model is connected, or
// while the saved one connects, as the header beside it does: never
// "ready".
func TestStatusBarBesideTheSidebarSaysWhenNoModel(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.full = true
	m.Update(teaSize(160, 45))
	m.stats.CtxMax = 262_144
	if m.sideW() == 0 {
		t.Fatal("160 columns have the sidebar")
	}
	words := func() string { return strings.Join(strings.Fields(ansi.Strip(m.statusBar())), " ") }
	if bar := words(); !strings.Contains(bar, "ASK no model connected") || strings.Contains(bar, "ready") {
		t.Fatalf("no model: %q", bar)
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "no model connected") {
		t.Fatalf("the header says so too:\n%s", v)
	}
	m.connecting = true
	if bar := words(); !strings.Contains(bar, "ASK connecting…") || strings.Contains(bar, "ready") {
		t.Fatalf("connecting: %q", bar)
	}
	// A box waiting for an answer still says so first.
	m.ask = newAsk(tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}}, make(chan string, 1))
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "waiting for your answer") {
		t.Fatalf("a box open: %q", bar)
	}
}

// The state beside the sidebar stays in one column whatever it says,
// however many digits the speed has and however full the context is. When
// the work in progress leaves the sidebar no room for the context, the
// gauge stays on the bar, and it too keeps its column.
func TestStatusBarGaugeStaysInOneColumn(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	col := func() (int, string) {
		bar := ansi.Strip(m.statusBar())
		i := strings.Index(bar, "━")
		if i < 0 {
			t.Fatalf("no gauge: %q", bar)
		}
		return ansi.StringWidth(bar[:i]), bar
	}
	at := func(word string) int {
		bar := ansi.Strip(m.statusBar())
		i := strings.Index(bar, word)
		if i < 0 {
			t.Fatalf("no %q: %q", word, bar)
		}
		return ansi.StringWidth(bar[:i])
	}
	for _, noRoom := range []bool{false, true} {
		m.sideNoCtx = noRoom
		m.running, m.thinking, m.ask, m.stats.LiveTPS, m.stats.CtxUsed = false, false, nil, 0, 21_600
		bar := ansi.Strip(m.statusBar())
		if strings.Contains(bar, "━") != noRoom {
			t.Fatalf("no room for the context in the sidebar %v: %q", noRoom, bar)
		}
		want := 0
		if noRoom {
			want, _ = col()
		}
		if !strings.Contains(bar, "ready") {
			t.Fatalf("ready: %q", bar)
		}
		state := at("ready")
		for _, used := range []int{0, 210_000, 1_048_576} {
			m.stats.CtxUsed = used
			if at("ready") != state {
				t.Fatalf("%d used: the state moved: %q", used, ansi.Strip(m.statusBar()))
			}
			if noRoom {
				if got, bar := col(); got != want {
					t.Fatalf("%d used: the gauge moved: %q", used, bar)
				}
			}
		}
		m.stats.CtxUsed = 21_600
		for _, st := range []struct {
			name string
			set  func()
		}{
			{"working", func() { m.running = true }},
			{"writing 9.8 tok/s", func() { m.stats.LiveTPS = 9.8 }},
			{"writing 102.4 tok/s", func() { m.stats.LiveTPS = 102.4 }},
			{"thinking 1024.0 tok/s", func() { m.thinking, m.stats.LiveTPS = true, 1024 }},
			{"waiting for your answer", func() {
				m.ask = newAsk(tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}}, make(chan string, 1))
			}},
		} {
			st.set()
			bar := ansi.Strip(m.statusBar())
			if !strings.Contains(bar, st.name) || at(st.name) != state {
				t.Fatalf("%s: the state is not at %d: %q", st.name, state, bar)
			}
			if noRoom {
				if got, _ := col(); got != want {
					t.Fatalf("%s: the gauge is at %d, at %d for ready: %q", st.name, got, want, bar)
				}
			}
		}
	}
}

// The sidebar's context gauge has the status bar's colours: the accent
// below 60 %, then amber, then red from 85 %.
func TestContextGaugesShareTheirColours(t *testing.T) {
	withProfile(t, termenv.TrueColor, true)
	m := frameScene(t, 160, 45, t.TempDir())
	for _, sc := range []struct {
		used int
		hex  string
	}{{21_600, "#7FA5FF"}, {700_000, "#F5B547"}, {950_000, "#FF6B5E"}} {
		m.stats.CtxUsed = sc.used
		side := ""
		for _, l := range m.sideSession(41) {
			if strings.Contains(ansi.Strip(l), "Context") {
				side = l
			}
		}
		bar := ctxBar(sc.used, m.stats.CtxMax, 0, 12)
		if !hasRGB(side, sc.hex) || !hasRGB(bar, sc.hex) {
			t.Fatalf("%d used: the sidebar %q and the status bar %q are both %s", sc.used, side, bar, sc.hex)
		}
	}
	// The load meters keep their own rule.
	if loadColour(20).GetForeground() != lipgloss.TerminalColor(cOK) {
		t.Fatal("a light load is green")
	}
}
