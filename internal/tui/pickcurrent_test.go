package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// /effort opens on the level in use and marks it, so a reflex Enter keeps
// it instead of turning thinking off.
func TestEffortPickerOpensOnTheLevelInUse(t *testing.T) {
	info := provider.ModelInfo{ID: "m", Context: 262144, EffortLevels: []string{"none", "low", "high", "xhigh"}}
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "local", Client: provider.New("http://127.0.0.1:1", ""), Info: info}}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(120, 40))
	a.SetEffort("xhigh")
	m.slash("/effort")
	if m.pick == nil {
		t.Fatal("/effort opens the picker")
	}
	if it := m.pick.items[m.pick.sel]; it.Value != "xhigh" || m.pick.cur != m.pick.sel+1 {
		t.Fatalf("sel is on %v, cur %d", it.Value, m.pick.cur)
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "❯ xhigh  ● current") || strings.Count(v, "● current") != 1 {
		t.Fatalf("xhigh is marked as the level in use:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := a.Effort(); got != "xhigh" {
		t.Fatalf("a reflex Enter keeps the level: %q", got)
	}
}

// Settings opens again on the row just changed.
func TestSettingsReturnsToTheRowJustChanged(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := thinkingModel(t)
	m.cmdConfig()
	theme := -1
	for i, it := range m.pick.items {
		if it.Value == "theme" {
			theme = i
		}
	}
	if theme < 0 || m.pick.sel != 0 {
		t.Fatalf("Settings first opens on its first row: theme %d, sel %d", theme, m.pick.sel)
	}
	for m.pick.sel != theme {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.cur == 0 || m.pick.items[m.pick.cur-1].Value != activeTheme {
		t.Fatal("the theme picker marks the theme in use")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.title != "Settings" || m.pick.items[m.pick.sel].Value != "theme" {
		t.Fatalf("back on Settings, on the Theme row: %+v", m.pick)
	}
}

// Each settings picker opens on the value saved and marks it.
func TestSettingsPickersMarkTheSavedValue(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := thinkingModel(t)
	s := m.o.Settings
	s.ShowThinking, s.Updates, s.ContextLimit, s.IdleTimeoutSec, s.AllowDisasters, s.Alerts, s.Sandbox = "", "auto", 128000, 600, true, "bell", "on"
	for key, want := range map[string]any{"thinking": "collapsed", "updates": "auto", "ctxlimit": 128000, "idle": 10, "disasters": true, "sandbox": "on", "alerts": "bell", "screen": "full", "format": false, "mode": "ask"} {
		m.configItem(key)
		if m.pick == nil || m.pick.cur == 0 {
			t.Fatalf("%s: nothing marked", key)
		}
		if got := m.pick.items[m.pick.cur-1].Value; got != want || m.pick.sel != m.pick.cur-1 {
			t.Fatalf("%s: marked %v (sel %d), want %v", key, got, m.pick.sel, want)
		}
		m.pick = nil
	}
}

// A long name in use keeps its mark on the same row: no row of the list
// runs past the box, whichever item is selected, and the details still
// line up.
func TestPickerRowsFitWithALongNameInUse(t *testing.T) {
	for _, width := range []int{80, 60, 50, 160} {
		m := fullModel(t, width, 40)
		long := "Qwen3-Coder-30B-A3B-Instruct-FP8"
		m.pick = &picker{title: "Subagent model", items: []pickItem{
			{Label: "Same as main", Detail: "subagents use the main model"},
			{Label: long, Detail: "spark · 262k context · reasons · tools · images"},
			{Label: "short", Detail: "spark · 32k context"},
			{Label: strings.Repeat("a-very-long-model-name-", 6), Detail: "somewhere"},
		}}
		m.pick.markCurrent(func(it pickItem) bool { return it.Label == long })
		for _, sel := range []int{1, 0} {
			m.pick.sel = sel
			box := m.viewPicker()
			lines := strings.Split(box, "\n")
			// The border, the padding, the title and a blank row, the four
			// items, a blank row and the hint.
			if len(lines) != 12 {
				t.Fatalf("%d columns, sel %d: %d rows:\n%s", width, sel, len(lines), ansi.Strip(box))
			}
			w := max(width-4, 40)
			for _, l := range lines {
				if got := lipgloss.Width(l); got > w+3 {
					t.Fatalf("%d columns: a row %d wide in a box of %d:\n%s", width, got, w+3, ansi.Strip(box))
				}
			}
			v := ansi.Strip(box)
			if !strings.Contains(v, "● current") {
				t.Fatalf("%d columns: the mark shows:\n%s", width, v)
			}
			if width >= 80 && !strings.Contains(v, long+"  ● current") {
				t.Fatalf("%d columns: the name in use shows whole:\n%s", width, v)
			}
			if width >= 80 {
				var at []int
				for _, l := range strings.Split(v, "\n") {
					if i := strings.Index(l, "spark ·"); i >= 0 {
						at = append(at, len([]rune(l[:i])))
					}
				}
				if len(at) != 2 || at[0] != at[1] {
					t.Fatalf("%d columns: the details line up: %v\n%s", width, at, v)
				}
			}
		}
	}
}
