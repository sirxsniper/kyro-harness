package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Not checks: scenes of boxes, pickers, the header and the input drawn
// into recordings for screenshots (KYRO_SHOTS_FIT=dir), at the usual sizes
// and at the narrow ones where they give way. Each writes name.log, the
// frame, and name.size, its columns and rows.

func fitShotDir(t *testing.T) string {
	dir := os.Getenv("KYRO_SHOTS_FIT")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_FIT")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("HOME", "/home/sam")
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	return dir
}

var fitSizes = [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}}

func fitShot(t *testing.T, dir, name string, sizes [][2]int, scene func(m *model)) {
	for _, sz := range sizes {
		m := shotModel(t, sz[0], sz[1])
		for i := range 40 {
			m.emit(static(fmt.Sprintf("  conversation line %d", i)))
		}
		scene(m)
		shotWrite(t, dir, fmt.Sprintf("%s_%dx%d", name, sz[0], sz[1]), m)
	}
}

func TestShotsFit(t *testing.T) {
	dir := fitShotDir(t)
	fitShot(t, dir, "permfull", append(fitSizes, [2]int{50, 14}, [2]int{56, 12}, [2]int{44, 12}), func(m *model) {
		askPerm(m, shellReq(longScript(100, 0, "")))
		m.View()
		m.Update(boxKey("ctrl+o"))
	})
	fitShot(t, dir, "sessions", append(fitSizes, [2]int{50, 30}, [2]int{40, 30}), func(m *model) {
		m.pick = &picker{title: "Open an earlier session", filter: true, labelMax: 60, items: []pickItem{
			{Label: "tags feature", Detail: "Fri 27 Nov 09:12 · 14 turns", Value: "a"},
			{Label: "search command", Detail: "Thu 26 Nov 16:40 · 9 turns", Value: "b"},
		}, keys: []pickKey{{key: "ctrl+r", label: "rename"}, {key: "ctrl+d", label: "delete"}}}
	})
	plan := tools.Question{Text: "Approve the plan in .kyro/plans/notes-tags.md?", Header: "Plan", Options: []string{"Approve", "Change it"},
		Details: []string{"build it as written", "say what to change"}, Recommended: 0}
	fitShot(t, dir, "planask", append(fitSizes, [2]int{40, 45}, [2]int{46, 45}), func(m *model) {
		m.ask = newAsk(plan, make(chan string, 1))
	})
	fitShot(t, dir, "offer", append(fitSizes, [2]int{40, 45}, [2]int{46, 45}), func(m *model) {
		m.ask = newAsk(tools.Question{Text: "Which storage should tags use?", Options: []string{"A list on each note", "A separate index"}, Recommended: 0}, nil)
		m.ask.offer = true
	})
	fitShot(t, dir, "header", fitSizes, func(m *model) {
		m.o.Root = "/home/sam/work/clients/acme/services/billing-api"
		m.sessName = "tags feature"
		m.fv.headAt = time.Time{}
	})
	fitShot(t, dir, "settings", fitSizes, func(m *model) {
		m.o.Settings.Colours = "256"
		m.bx.settingsKey = "colours"
		m.cmdConfig()
	})
	fitShot(t, dir, "themes", fitSizes, func(m *model) {
		m.o.Settings.Background = "light"
		m.themePicker()
	})
	fitShot(t, dir, "tabsecret", fitSizes, func(m *model) {
		m.running, m.agentTurn = true, true
		typeIn(m, "my token is ")
		m.Update(pasted(longSecret))
		m.Update(press1(tea.KeyTab))
	})
	fitShot(t, dir, "thought", fitSizes, func(m *model) {
		m.running = true
		m.reason.open = true
		m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: strings.Repeat("The store keeps tags as a list on each note, so untag must drop every copy of the word. ", 4)})
	})
	fitShot(t, dir, "stream", fitSizes, func(m *model) {
		m.running = true
		m.onEvent(agent.Event{Kind: agent.EvText, Text: strings.Repeat("Untag now removes every copy of the tag and exits 1 when the note has no such tag. ", 4)})
	})
}
