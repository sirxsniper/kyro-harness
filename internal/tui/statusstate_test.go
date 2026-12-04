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
		i := strings.Index(bar, ctxBlock)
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
		if strings.Contains(bar, ctxBlock) != noRoom {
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

// The context meter is blocks coloured on the way to the compaction point,
// Kyro's blue first and red past it, with one tick at the point and none
// where Kyro never compacts; it is as wide whatever it holds, the sidebar
// draws this same meter, and the line under it says the room left.
func TestContextMeter(t *testing.T) {
	withProfile(t, termenv.TrueColor, true)
	const window, at = 1_000_000, 900_000
	for _, used := range []int{0, 21_600, 450_000, 899_000, 950_000, window} {
		bar := ctxMeter(used, window, at, 36)
		if w := ansi.StringWidth(bar); w != 36 {
			t.Fatalf("%d used: %d wide", used, w)
		}
		plain := []rune(ansi.Strip(bar))
		if string(plain[28]) != "┃" || strings.Count(string(plain), "┃") != 1 {
			t.Fatalf("%d used: the tick is not alone at the compaction point: %q", used, string(plain))
		}
	}
	if strings.Contains(ansi.Strip(ctxMeter(500_000, window, 0, 36)), "┃") {
		t.Fatal("a tick where Kyro never compacts")
	}
	if bar := ctxMeter(21_600, window, at, 36); !hasRGB(bar, "#7FA5FF") {
		t.Fatalf("the first block is Kyro's blue: %q", bar)
	}
	if bar := ctxMeter(950_000, window, at, 36); !hasRGB(bar, "#FF6B5E") {
		t.Fatalf("past the point the blocks are red: %q", bar)
	}
	m := frameScene(t, 160, 45, t.TempDir())
	m.stats.CtxMax, m.stats.CompactAt, m.stats.CtxUsed = window, at, 450_000
	var meter, left bool
	for _, l := range m.sideSession(41) {
		meter = meter || l == ctxMeter(m.ctxUsed(), window, at, 41)
		left = left || strings.Contains(ansi.Strip(l), kTokens(at-m.ctxUsed())+" left until compaction")
	}
	if !meter || !left {
		t.Fatalf("the sidebar's meter %v and room left %v", meter, left)
	}
	for _, c := range []struct {
		used, at int
		want     string
	}{{950_000, at, "compacts at its next step"}, {100_000, 0, "900k left of the window"}, {600_000, at, "300k left until compaction"}} {
		if got := ansi.Strip(ctxLeftText(c.used, window, c.at)); got != c.want {
			t.Errorf("%d used: %q, want %q", c.used, got, c.want)
		}
	}
	// With 16 colours each stretch has its stop's own colour.
	withProfile(t, termenv.ANSI, true)
	for _, c := range []struct {
		t    float64
		want lipgloss.TerminalColor
	}{{0.1, cAccent}, {0.6, cCyan}, {0.8, cWarn}, {0.99, cBad}} {
		if got := ctxShade(c.t); got != c.want {
			t.Errorf("16 colours at %.2f: %v", c.t, got)
		}
	}
	// The load meters keep their own rule.
	if loadColour(20).GetForeground() != lipgloss.TerminalColor(cOK) {
		t.Fatal("a light load is green")
	}
}

// A compaction point near the end of a large window (1,024,000 of
// 1,048,576) still has a block of reserve after its tick, so the tick reads
// as the point where Kyro compacts, not as the meter's end.
func TestTickNeverAtTheEnd(t *testing.T) {
	withProfile(t, termenv.TrueColor, true)
	plain := []rune(ansi.Strip(ctxMeter(40_000, 1_048_576, 1_024_000, 36)))
	tick := strings.IndexRune(string(plain), '┃')
	if tick < 0 {
		t.Fatal("no tick")
	}
	if i := len([]rune(string(plain)[:tick])); i != 31-2 {
		t.Fatalf("the tick is at block %d of 31: %q", i, string(plain))
	}
}
