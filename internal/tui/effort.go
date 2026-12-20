package tui

import (
	"cmp"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// effortWords describes each reasoning level in the pickers.
var effortWords = map[string]string{
	"none": "no thinking, the fastest answer", "minimal": "the least thinking",
	"low": "thinks briefly", "medium": "balanced", "high": "thinks with care",
	"xhigh": "thinks deeply, best quality", "max": "thinks the longest",
}

// effortItems lists Default first, the server's own level for the model,
// then the levels the connected model lists itself, least first. A model
// that lists none, or no model, has Default alone.
func (m *model) effortItems() []pickItem {
	label, detail := "Default", "the server's own default for the model, no level sent"
	if m.a.HasModel() {
		if d := m.a.DefaultEffort(); d != "" {
			label += " (" + d + ")"
		}
		if len(m.a.EffortLevels()) == 0 {
			detail = "this model lists no levels: the server's own default applies"
		}
	}
	items := []pickItem{{label, detail, provider.DefaultEffort}}
	if !m.a.HasModel() {
		return items
	}
	for _, l := range m.a.EffortLevels() {
		items = append(items, pickItem{l, effortWords[l], l})
	}
	return items
}

func (m *model) effortNames() []string {
	var out []string
	for _, it := range m.effortItems() {
		out = append(out, it.Label)
	}
	return out
}

// effortNote says which level is set, and so what the model gets.
func (m *model) effortNote() string {
	shown, sent := m.a.EffortShown(), m.a.EffortActive()
	switch {
	case !m.a.HasModel():
		return "Reasoning effort: " + shown + " (applies once a model is connected)."
	case sent == "":
		return "Reasoning effort: " + shown + ". No level is sent, so the server's own default for this model applies."
	case !slices.Contains(m.a.EffortLevels(), sent):
		return "Reasoning effort: " + sent + ", sent as picked, though this model does not list it."
	}
	return "Reasoning effort: " + sent + "."
}

// setEffort sets the session's reasoning level and gives the line that says
// it. A level that turns thinking off while a switch that needs it is on
// (Ultracode) says, too, that the switch works only with thinking on.
func (m *model) setEffort(e string) string {
	was := m.a.ThinkingOn()
	m.a.SetEffort(e)
	m.statusAt = time.Time{} // Ultracode's chip follows thinking
	line := m.effortNote()
	if !was || m.a.ThinkingOn() {
		return line
	}
	for _, control := range []string{"ultracode", "filters"} {
		if c, on, ok := m.a.Toggle(control); ok && on && c.NeedsThinking {
			line += " " + switchNames[control] + " works only with thinking on, so it waits until thinking is on again."
		}
	}
	return line
}

// effortPicker opens the level picker; save keeps the choice for later
// sessions (from /settings), otherwise it applies to this session only.
func (m *model) effortPicker(save bool) tea.Cmd {
	title := "Reasoning effort for this session"
	if save {
		title = "Reasoning effort"
	}
	m.pick = &picker{title: title, items: m.effortItems(), onPick: func(it pickItem) tea.Cmd {
		e := it.Value.(string)
		line := m.setEffort(e)
		if !save {
			return tea.Batch(m.say(line, "ok"), m.waveOn())
		}
		m.o.Settings.PickEffort(e)
		return tea.Batch(m.save(), m.say(line, "ok"), m.back(), m.waveOn())
	}}
	// Open on the level in use, so a reflex Enter keeps it: the level
	// sent, or Default when none is.
	m.pick.markCurrent(func(it pickItem) bool { return it.Value == cmp.Or(m.a.EffortActive(), provider.DefaultEffort) })
	return nil
}
