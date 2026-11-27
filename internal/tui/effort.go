package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// effortWords describes each reasoning level in the pickers.
var effortWords = map[string]string{
	"none": "no thinking, the fastest answer", "minimal": "the least thinking",
	"low": "thinks briefly", "medium": "balanced", "high": "thinks with care",
	"xhigh": "thinks deeply, best quality", "max": "thinks the longest",
}

// effortItems lists the levels the connected model accepts, least first; with
// no model, or one that reports none, the common levels.
func (m *model) effortItems() []pickItem {
	levels := []string{"none", "low", "medium", "high", "xhigh", "max"}
	if m.a.HasModel() && len(m.a.EffortLevels()) > 0 {
		levels = m.a.EffortLevels()
	}
	def := ""
	if m.a.HasModel() {
		def = m.a.DefaultEffort()
	}
	var items []pickItem
	for _, l := range levels {
		d := effortWords[l]
		if l == def {
			d += " · server default"
		}
		items = append(items, pickItem{l, d, l})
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

// effortNote says which level is set and which one the model gets.
func (m *model) effortNote() string {
	want := m.a.Effort()
	sent := m.a.EffortActive()
	switch {
	case !m.a.HasModel():
		return "Reasoning effort: " + want + " (applies once a model is connected)."
	case len(m.a.EffortLevels()) == 0:
		return "Reasoning effort: " + want + ". This server does not report reasoning levels, so its own default applies."
	case sent != want && !(want == "off" && sent == "none"):
		return "Reasoning effort: " + want + ". This model has no " + want + " level, so " + sent + " is sent."
	}
	return "Reasoning effort: " + want + "."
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
		m.a.SetEffort(e)
		if !save {
			return m.say(m.effortNote(), "ok")
		}
		m.o.Settings.Effort = e
		return tea.Batch(m.save(), m.say(m.effortNote(), "ok"), m.back())
	}}
	// Open on the level in use, so a reflex Enter keeps it: the level set,
	// or the one the model gets when it has no such level.
	m.pick.markCurrent(func(it pickItem) bool { return it.Value == m.a.Effort() })
	if m.pick.cur == 0 {
		m.pick.markCurrent(func(it pickItem) bool { return it.Value == m.a.EffortActive() })
	}
	return nil
}
