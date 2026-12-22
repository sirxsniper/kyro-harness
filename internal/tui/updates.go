package tui

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// A newer Kyro: the screen asks at start and every updateEvery while it
// runs (Options.UpdateCheck decides whether GitHub is asked or what the
// last look found is enough), says a new version once per session in a
// line, and keeps a chip in the status bar until Kyro restarts.

// UpdateState is what a check for a newer Kyro found.
type UpdateState struct {
	Latest    string // a newer version than this one, "" when there is none
	Installed bool   // it was installed in the background: a restart uses it
	Failed    string // why installing it in the background failed ("" when it did not)
}

// updateEvery is how often the screen checks while it runs.
var updateEvery = 2 * time.Hour

// updateState is the last check's result and the lines said this session.
type updateState struct {
	st       UpdateState
	said     map[string]bool // by version and what was said of it
	checking bool            // a check is under way: a tick does not start another
}

type updateMsg struct{ st UpdateState }
type updateTickMsg struct{}

// updateCheck runs a check in the background; startup: the last look may
// be an hour old rather than the tick's two.
func (m *model) updateCheck(startup bool) tea.Cmd {
	check := m.o.UpdateCheck
	if check == nil || m.upd.checking {
		return nil
	}
	m.upd.checking = true
	return func() tea.Msg {
		// An install in the background takes minutes at most.
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
		defer cancel()
		return updateMsg{st: check(ctx, startup)}
	}
}

// updateTick arms the next check; it is armed whatever Updates is set to,
// so turning it on later works.
func (m *model) updateTick() tea.Cmd {
	if m.o.UpdateCheck == nil {
		return nil
	}
	return tea.Tick(updateEvery, func(time.Time) tea.Msg { return updateTickMsg{} })
}

// onUpdate takes a check's result: the chip follows it, and a version is
// said once a session for each thing that happened to it.
func (m *model) onUpdate(st UpdateState) tea.Cmd {
	m.upd.checking = false
	m.upd.st = st
	m.statusAt = time.Time{}
	if st.Latest == "" {
		return nil
	}
	kind, text, level := "out", "Kyro "+st.Latest+" is out. Run kyro update, or set Updates to automatic in /settings.", "info"
	switch {
	case st.Installed:
		kind, text, level = "installed", "Kyro "+st.Latest+" was installed in the background. Restart Kyro to use it.", "ok"
	case st.Failed != "":
		kind, text, level = "failed", "Kyro "+st.Latest+" could not be installed in the background: "+st.Failed+". Run kyro update.", "warn"
	}
	if m.upd.said == nil {
		m.upd.said = map[string]bool{}
	}
	if m.upd.said[st.Latest+" "+kind] {
		return nil
	}
	m.upd.said[st.Latest+" "+kind] = true
	return m.say(text, level)
}

// updateChip is the status bar's chip for a newer Kyro: "v0.1.67
// available", or "restart to use v0.1.67" once it is installed ("" when
// there is none, or a version is held).
func (m *model) updateChip() string {
	st := m.upd.st
	switch {
	case st.Latest == "" || m.o.Settings != nil && m.o.Settings.Updates == "off",
		config.HeldVersion() != "": // held in another terminal, since the last check
		return ""
	case st.Installed:
		return chip("restart to use "+st.Latest, cLight, cInfoBG)
	}
	return chip(st.Latest+" available", cLight, cInfoBG)
}

// heldText says, after the Updates setting, that a version is held (kyro
// update v0.1.72 or --previous), "" for none.
func heldText() string {
	if v := config.HeldVersion(); v != "" {
		return " · held at " + v + " until you run kyro update"
	}
	return ""
}
