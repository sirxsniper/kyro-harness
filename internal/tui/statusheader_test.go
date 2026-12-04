package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// barRows are the status bar's rows in a drawn window: the last n.
func barRows(m *model, n int) []string {
	rows := strings.Split(ansi.Strip(m.View()), "\n")
	return rows[len(rows)-n:]
}

// The two-row status bar never says ready while no model is connected or
// while connecting: its first row names the state.
func TestTwoRowStatusBarSaysNoModel(t *testing.T) {
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.full = true
	m.Update(teaSize(100, 30))
	m.stats.CtxMax = 262_144
	if m.sideW() != 0 {
		t.Fatal("100 columns have no sidebar")
	}
	for _, c := range []struct {
		name, state string
		set         func()
	}{
		{"no model", "no model connected", func() {}},
		{"connecting", "connecting…", func() { m.connecting = true }},
	} {
		c.set()
		m.dirty()
		rows := barRows(m, 2)
		if !strings.Contains(rows[0], "ASK  "+c.state) {
			t.Fatalf("%s: the first row: %q", c.name, rows[0])
		}
		if strings.Contains(rows[1], "ready") {
			t.Fatalf("%s: the second row: %q", c.name, rows[1])
		}
	}
}

// Under the tall header, which shows the model and its reasoning, the
// two-row status bar does not say them again; with no header above it
// (the classic layout) it keeps them.
func TestStatusBarLeavesOutWhatTheHeaderShows(t *testing.T) {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Effort: "xhigh", Main: agent.Model{Provider: "local", Client: c,
		Info: provider.ModelInfo{ID: "qwen3.8-35b-a3b", Context: 1 << 20, EffortLevels: []string{"low", "high", "xhigh"}}}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.full = true
	m.Update(teaSize(100, 30))
	m.stats.Model = "qwen3.8-35b-a3b"
	m.stats.CtxUsed, m.stats.CtxMax, m.stats.LastTPS = 22_000, 1<<20, 313.4
	m.dirty()
	v := ansi.Strip(m.View())
	head := strings.Join(strings.Split(v, "\n")[:6], "\n")
	if !strings.Contains(head, "qwen3.8-35b-a3b · ") || !strings.Contains(head, " · xhigh") {
		t.Fatalf("the header shows the model:\n%s", v)
	}
	rows := barRows(m, 2)
	if strings.Contains(rows[0], "qwen3.8") || strings.Contains(rows[1], "reasoning") {
		t.Fatalf("the bar says them again:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[0], "ASK  "+ctxBlock) || !strings.Contains(rows[0], "22k / 1.0M") || !strings.Contains(rows[1], "last reply 313.4 tok/s") {
		t.Fatalf("the bar keeps the pill, the gauge and the speed:\n%s", strings.Join(rows, "\n"))
	}

	// A permission box leaves the header one line, which still shows them.
	m.Update(teaSize(100, 16))
	m.dirty()
	v = ansi.Strip(m.View())
	lines := strings.Split(v, "\n")
	if !strings.Contains(lines[0], "qwen3.8-35b-a3b") || !strings.Contains(lines[0], "xhigh") {
		t.Fatalf("the one-line header:\n%s", v)
	}
	if rows := barRows(m, 2); strings.Contains(rows[0], "qwen3.8") || strings.Contains(rows[1], "reasoning") {
		t.Fatalf("the bar under the one-line header:\n%s", strings.Join(rows, "\n"))
	}

	m.full = false
	m.Update(teaSize(100, 30))
	m.dirty()
	bar := ansi.Strip(m.cachedStatus())
	if !strings.Contains(bar, "ASK  qwen3.8-35b-a3b") || !strings.Contains(bar, "reasoning xhigh") {
		t.Fatalf("with no header above it the bar keeps them:\n%s", bar)
	}
}
