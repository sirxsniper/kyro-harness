package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// keepColours puts the colour profile and background back after a test
// that changes them through the settings.
func keepColours(t *testing.T) {
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
		buildStyles()
	})
}

// Settings comes in sections; the arrows step over the headings.
func TestSettingsInSections(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := fullModel(t, 160, 56)
	m.cmdConfig()
	v := ansi.Strip(m.View())
	heads := []string{"MODEL", "BEHAVIOUR", "SCREEN", "CONNECTIONS", "MEMORY", "SAFETY"}
	at := -1
	for _, h := range heads {
		i := strings.Index(v, "  "+h+"\n")
		if i < 0 {
			i = strings.Index(v, "  "+h+" ")
		}
		if i < at {
			t.Fatalf("heading %s missing or out of order:\n%s", h, v)
		}
		at = i
	}
	order := []string{}
	for _, it := range m.pick.items {
		order = append(order, it.Label)
	}
	if got := strings.Join(order, ", "); got != "Model, Vision model, Subagent model, Subagents at once, Reasoning effort, Context window, "+
		"Default mode, Thinking, Alerts, Compact when idle, Format after edits, Review plans before approval, Locked checklist for big tasks, Open bench results in the browser, Wait for a silent server, Updates, "+
		"Screen layout, Theme, Colours, Status line, Pictures in the conversation, Motion, "+
		"Servers and keys, Web search key (Exa), SearXNG address (optional), MCP servers, Skills, Other apps' skill folders, Hooks, Plugins, "+
		"Memory, Automatic saving, Notes, "+
		"Permission rules, Trusted folders, Disaster block in Bypass mode, Sandbox" {
		t.Fatalf("rows: %s", got)
	}
	for range 6 {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	if got := m.pick.items[m.pick.sel].Label; got != "Default mode" {
		t.Fatalf("down from the last MODEL row lands on the next row, not a heading: %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if got := m.pick.items[m.pick.sel].Label; got != "Context window" {
		t.Fatalf("up steps back over the heading: %q", got)
	}
}

// A long list with headings keeps the choice in its window and counts the
// headings' rows.
func TestPickerWindowCountsHeadings(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := fullModel(t, 120, 30)
	m.cmdConfig()
	for range 25 {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		box := m.viewPicker()
		if h := lipgloss.Height(box); h > 30-4 {
			t.Fatalf("the picker is %d rows in a 30-row window", h)
		}
		if !strings.Contains(ansi.Strip(box), "❯ "+m.pick.items[m.pick.sel].Label) {
			t.Fatalf("the choice is in the window:\n%s", ansi.Strip(box))
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.pick.sel == 25 || m.pick.sel < 0 {
		t.Fatalf("pgup moves the choice a window up: %d", m.pick.sel)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	if m.pick.sel != 0 {
		t.Fatalf("pgup stops at the top: %d", m.pick.sel)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	if m.pick.sel == 0 {
		t.Fatal("pgdn moves the choice down")
	}
}

// Colours sits under SCREEN, and the theme picker sets the background.
func TestColoursAndBackgroundRows(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	keepColours(t)
	m := thinkingModel(t)
	m.cmdConfig()
	for i, it := range m.pick.items {
		if it.Value == "colours" {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.items[m.pick.sel].Value != "auto" || m.pick.cur != m.pick.sel+1 {
		t.Fatal("Colours opens on auto, marked")
	}
	m.pick.sel = 2
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.colourChoice() != "256" || m.pick == nil || m.pick.items[m.pick.sel].Value != "colours" {
		t.Fatalf("256 colours is chosen and Settings is back on its row: %q", m.colourChoice())
	}
	if !strings.Contains(ansi.Strip(m.viewPicker()), "256 colours") {
		t.Fatal("the row says the choice")
	}
	if saved, err := config.Load(); err != nil || saved.Colours != "256" {
		t.Fatalf("the choice is saved: %+v %v", saved, err)
	}

	m.themePicker()
	last := m.pick.items[len(m.pick.items)-1]
	if last.Label != "Background" || m.pick.groups[len(m.pick.items)-1] == "" {
		t.Fatalf("the theme picker ends with Background under its own heading: %+v", last)
	}
	m.pick.sel = len(m.pick.items) - 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.items[m.pick.cur-1].Value != "auto" {
		t.Fatal("Background opens on auto, marked")
	}
	m.pick.sel = 2
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.backgroundChoice() != "light" {
		t.Fatalf("light is chosen: %q", m.backgroundChoice())
	}
	m.themePicker()
	if d := m.pick.items[len(m.pick.items)-1].Detail; !strings.HasPrefix(d, "light: ") {
		t.Fatalf("the row says the choice: %q", d)
	}
	if saved, err := config.Load(); err != nil || saved.Background != "light" || saved.Colours != "256" {
		t.Fatalf("the choice is saved: %+v %v", saved, err)
	}
	// Auto, the default, is saved as no choice, and read back as auto.
	m.backgroundPicker()
	m.pick.sel = 0
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if saved, err := config.Load(); err != nil || saved.Background != "" || m.backgroundChoice() != "auto" {
		t.Fatalf("auto is saved as the default: %+v %v", saved, err)
	}
}

// Review plans before approval is off by default; turned on, it is saved
// as plan_review.
func TestSettingsPlanReview(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := fullModel(t, 160, 45)
	m.cmdConfig()
	detail := ""
	for _, it := range m.pick.items {
		if it.Label == "Review plans before approval" {
			detail = it.Detail
		}
	}
	if detail != "off" {
		t.Fatalf("off by default: %q", detail)
	}
	m.configItem("planreview")
	if m.pick == nil || m.pick.title != "Review each plan before you are asked to approve it" || len(m.pick.items) != 2 || m.pick.items[0].Label != "On" {
		t.Fatalf("the choice: %+v", m.pick)
	}
	m.pick.onPick(m.pick.items[0])
	if !m.o.Settings.PlanReview {
		t.Fatal("turned on")
	}
	s, err := config.Load()
	if err != nil || !s.PlanReview {
		t.Fatalf("saved: %+v %v", s, err)
	}
}
