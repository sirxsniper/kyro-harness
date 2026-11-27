package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// Beside the sidebar the status bar is one line: the mode, what Kyro is
// doing, the context bar and its percent. The model, the cache, the branch
// and what is loaded are in the header and the sidebar.
func TestStatusBarIsOneLineBesideTheSidebar(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	m.git = gitState{branch: "main", dirty: 3, read: true}
	bar := ansi.Strip(m.statusBar())
	if strings.Contains(bar, "\n") {
		t.Fatalf("two lines beside the sidebar:\n%s", bar)
	}
	for _, want := range []string{"ASK", "ready", "2%", "shift+tab mode"} {
		if !strings.Contains(bar, want) {
			t.Errorf("%q missing: %q", want, bar)
		}
	}
	for _, gone := range []string{"kyro", "cache", "⎇", "KYRO.md", "MCP", "skills", "tok/s"} {
		if strings.Contains(bar, gone) {
			t.Errorf("%q repeats what the header or the sidebar shows: %q", gone, bar)
		}
	}
	if w := ansi.StringWidth(bar); w > 159 {
		t.Errorf("the bar is %d wide", w)
	}
	if rows := strings.Split(m.View(), "\n"); len(rows) != 45 {
		t.Errorf("the window is %d rows", len(rows))
	}
}

// The sidebar and the status bar give the same context figure, measured or
// estimated.
func TestContextFigureAgrees(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	if side := ansi.Strip(strings.Join(m.sideSession(41), "\n")); !strings.Contains(side, "22k / 1.0M") {
		t.Fatalf("the sidebar's figure:\n%s", side)
	}
	m.Update(teaSize(100, 30))
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "22k / 1.0M") {
		t.Fatalf("the status bar's figure: %q", bar)
	}
	// Nothing measured yet: both show what /context estimates.
	m.stats.CtxUsed = 0
	est := m.a.Context().Used
	if est == 0 || m.ctxUsed() != est {
		t.Fatalf("ctxUsed = %d, the estimate %d", m.ctxUsed(), est)
	}
	fig := kTokens(est) + " / " + kTokens(m.stats.CtxMax)
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, fig) {
		t.Errorf("the status bar does not show %q: %q", fig, bar)
	}
	if side := ansi.Strip(strings.Join(m.sideSession(41), "\n")); !strings.Contains(side, fig) {
		t.Errorf("the sidebar does not show %q:\n%s", fig, side)
	}
}

// With no sidebar the bar keeps its two lines, and leaves out what there is
// none of.
func TestTwoLineBarLeavesOutZeroCounts(t *testing.T) {
	m := frameScene(t, 100, 30, t.TempDir())
	bar := ansi.Strip(m.statusBar())
	if strings.Count(bar, "\n") != 1 {
		t.Fatalf("two lines with no sidebar:\n%s", bar)
	}
	for _, gone := range []string{"MCP 0", "skills 0", "memory 0"} {
		if strings.Contains(bar, gone) {
			t.Errorf("%q shows: %q", gone, bar)
		}
	}
	m.o.MemoryCount, m.o.MCPCount = 2, 1
	m.Update(teaSize(117, 30)) // the widest window with no sidebar
	bar = ansi.Strip(m.statusBar())
	for _, want := range []string{"memory 2", "MCP 1", "KYRO.md", "cache 99%"} {
		if !strings.Contains(bar, want) {
			t.Errorf("%q missing: %q", want, bar)
		}
	}
}

func TestTokenFiguresRound(t *testing.T) {
	for n, want := range map[int]string{950: "950", 4_200: "4.2k", 21_400: "21k", 21_600: "22k", 336_400: "336k", 999_600: "1.0M", 1_048_576: "1.0M", 9_949: "9.9k", 9_950: "10k", 9_999: "10k", 10_000: "10k", 10_499: "10k", 10_500: "11k"} {
		if got := kTokens(n); got != want {
			t.Errorf("kTokens(%d) = %q, want %q", n, got, want)
		}
	}
}

// The sidebar's Speed row has the writing and reading speeds, and the
// cache when it fits; a Loaded row lists only what there is.
func TestSidebarSpeedAndLoaded(t *testing.T) {
	m := frameScene(t, 160, 45, t.TempDir())
	narrow := ansi.Strip(strings.Join(m.sideSession(41), "\n"))
	for _, want := range []string{"Speed    313 tok/s · read 8.8k/s", "Cache    99% of the last prompt", "Loaded   KYRO.md"} {
		if !strings.Contains(narrow, want) {
			t.Errorf("%q missing:\n%s", want, narrow)
		}
	}
	wide := ansi.Strip(strings.Join(m.sideSession(46), "\n"))
	if !strings.Contains(wide, "Speed    313 tok/s · read 8.8k/s · cache 99%") || strings.Contains(wide, "Cache ") {
		t.Errorf("the cache goes on the Speed row when it fits:\n%s", wide)
	}
	m.o.MCPCount = 1
	if s := ansi.Strip(strings.Join(m.sideSession(46), "\n")); !strings.Contains(s, "Loaded   MCP 1 · KYRO.md") || strings.Contains(s, "skills") {
		t.Errorf("the Loaded row:\n%s", s)
	}
	for _, l := range m.sideSession(41) {
		if strings.Contains(ansi.Strip(l), "…") || ansi.StringWidth(l) > 41 {
			t.Errorf("a cut row: %q", ansi.Strip(l))
		}
	}
}
