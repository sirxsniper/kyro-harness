package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Two switches of Kyro's console have commands and chips of their own:
// ultracode (extra passes, slower and smarter) and the filter (off: the
// replies are uncensored). Each is offered only while the model's server
// lists it as available. The choice is kept per server, sent with every
// request of the conversation and its helpers, and shown on the status bar
// only when it differs from normal: Ultracode on, the filter off.

// switchControls are the controls of /ultracode and /filter.
var switchControls = map[string]string{"ultracode": "ultracode", "filter": "filters"}

// switchNames name each control as the screen says it.
var switchNames = map[string]string{"ultracode": "Ultracode", "filters": "Filter"}

// offers reports whether the main model offers a control now.
func (m *model) offers(control string) bool {
	_, _, ok := m.a.Toggle(control)
	return ok
}

// cmdSwitch is /ultracode and /filter: on, off, or no word to switch.
func (m *model) cmdSwitch(cmd, args string) tea.Cmd {
	control := switchControls[cmd]
	_, on, ok := m.a.Toggle(control)
	if !ok {
		return m.say(switchNames[control]+" is not available for "+m.modelName()+".", "info")
	}
	want := !on
	switch strings.ToLower(strings.TrimSpace(args)) {
	case "":
	case "on":
		want = true
	case "off":
		want = false
	default:
		return m.say("Use /"+cmd+" on, /"+cmd+" off, or /"+cmd+" alone to switch it.", "warn")
	}
	return m.setSwitch(control, want)
}

// modelName names the main model for a line ("this model" when none is
// connected).
func (m *model) modelName() string {
	if id := m.a.Model().Info.ID; id != "" {
		return id
	}
	return "this model"
}

// setSwitch turns a control on or off for the main model's server, keeps
// it in the settings and says what changes.
func (m *model) setSwitch(control string, v bool) tea.Cmd {
	c, on, ok := m.a.Toggle(control)
	if !ok {
		return m.say(switchNames[control]+" is not available for "+m.modelName()+".", "info")
	}
	idle := v && c.NeedsThinking && !m.a.ThinkingOn() // on, but not sent at this level
	if v == on {
		line := switchNames[control] + " is already " + onOff(v) + "."
		if idle {
			line += " " + needsThinking(control)
		}
		return m.say(line, "info")
	}
	m.o.Settings.SetOption(m.a.Model().Provider, control, v, c.DefaultOn())
	m.statusAt = time.Time{}
	if idle {
		return tea.Batch(m.save(), m.say(switchNames[control]+" on. "+needsThinking(control), "info"), m.waveOn())
	}
	return tea.Batch(m.save(), m.say(switchNote(control, v), "ok"), m.waveOn())
}

// needsThinking says that a switch works only with thinking on, as the
// level set turns it off.
func needsThinking(control string) string {
	return switchNames[control] + " works only with thinking on, so it waits until /effort turns thinking on."
}

// switchNote says what a change means.
func switchNote(control string, v bool) string {
	what := switchNames[control] + " " + onOff(v) + "."
	switch {
	case control == "ultracode" && v:
		what = "Ultracode on: extra passes, slower and smarter."
	case control == "filters" && !v:
		what = "Filter off: the replies are uncensored."
	}
	return what + " The next reply re-reads the conversation once."
}

// waveCells is the wave on Ultracode's chip.
var waveCells = []string{"⣀", "⣄", "⣤", "⣦", "⣶", "⣷", "⣿", "⣷", "⣶", "⣦", "⣤", "⣄"}

// ultraChip is Ultracode's chip at a frame: its name, then cells of the
// wave, which moves one cell a frame in Kyro's warm to cool colours. It is
// as wide at every frame.
func ultraChip(frame, cells int) string {
	bg := lipgloss.NewStyle().Background(cUltraBG)
	hues := []lipgloss.TerminalColor{cOrange, cPink, cPurple, cBlue, cCyan, cPurple}
	var b strings.Builder
	b.WriteString(bg.Foreground(cPurple).Bold(true).Render(" ULTRACODE "))
	for i := range cells {
		b.WriteString(bg.Foreground(hues[(i+frame/2)%len(hues)]).Render(waveCells[(i+frame)%len(waveCells)]))
	}
	b.WriteString(bg.Render(" "))
	return b.String()
}

// ultraIdleChip is Ultracode's chip while the reasoning level turns
// thinking off: the setting is on, but Ultracode is not sent, so the chip
// is still and dim, with no wave.
func ultraIdleChip() string {
	return lipgloss.NewStyle().Foreground(cDim).Background(cUltraBG).Render(" ULTRACODE · thinking off ")
}

// uncensoredChip is the filter's chip while it is off.
func uncensoredChip() string {
	return lipgloss.NewStyle().Foreground(cWarn).Background(cWarnBG).Bold(true).Render(" ▲ UNCENSORED ")
}

// waveWidth is how many cells of the wave the chip shows: three in a
// narrow window.
func (m *model) waveWidth() int {
	if m.width < 100 {
		return 3
	}
	return 7
}

// switchChips are the chips of the switches that differ from normal, ""
// when none does.
func (m *model) switchChips() string {
	var chips []string
	if _, on, ok := m.a.Toggle("ultracode"); ok && on {
		chips = append(chips, m.ultraChipNow())
	}
	if _, on, ok := m.a.Toggle("filters"); ok && !on {
		chips = append(chips, uncensoredChip())
	}
	return strings.Join(chips, " ")
}

// ultraChipNow is Ultracode's chip as it is now: the wave while it is sent,
// still and dim while the level turns thinking off.
func (m *model) ultraChipNow() string {
	if !m.ultraWaves() {
		return ultraIdleChip()
	}
	return ultraChip(m.wave, m.waveWidth())
}

// ultraOn reports Ultracode on for the main model.
func (m *model) ultraOn() bool {
	_, on, ok := m.a.Toggle("ultracode")
	return ok && on
}

// ultraWaves reports Ultracode's wave moving: Ultracode on and thinking on.
// With thinking off the plain model answers, Ultracode or not.
func (m *model) ultraWaves() bool {
	return m.ultraOn() && m.a.ThinkingOn()
}

// waveMsg moves Ultracode's wave on a frame.
type waveMsg struct{}

func waveTick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return waveMsg{} })
}

// waveOn starts the wave's timer when Ultracode is on and sent, and it is
// not running. It runs only while the wave moves, and redraws the status
// bar alone: the rows that did not change are not drawn again.
func (m *model) waveOn() tea.Cmd {
	if m.waving || !m.ultraWaves() {
		return nil
	}
	m.waving = true
	return waveTick()
}

// onWave takes a frame of the wave.
func (m *model) onWave() tea.Cmd {
	if !m.ultraWaves() {
		m.waving = false
		m.statusAt = time.Time{}
		return nil
	}
	m.wave++
	m.statusAt = time.Time{}
	return waveTick()
}

// chipAt is the control whose chip is at column x of row y of the full
// window, "" for none: the status bar is the window's last rows.
func (m *model) chipAt(x, y int) string {
	rows := strings.Split(m.statusTextBar, "\n")
	top := m.height - len(rows)
	if y < top || y >= m.height {
		return ""
	}
	row := ansi.Strip(rows[y-top])
	chips := map[string]string{"ultracode": ansi.Strip(m.ultraChipNow()), "filters": ansi.Strip(uncensoredChip())}
	for control, text := range chips {
		head := text
		if control == "ultracode" {
			head = " ULTRACODE " // the wave after it moves
		}
		i := strings.Index(row, head)
		if i < 0 {
			continue
		}
		from := cellWidth(row[:i])
		if x >= from && x < from+cellWidth(text) {
			return control
		}
	}
	return ""
}

// clickChip turns off the option whose chip was clicked: Ultracode goes
// off, the filter comes back on.
func (m *model) clickChip(x, y int) tea.Cmd {
	switch m.chipAt(x, y) {
	case "ultracode":
		return m.setSwitch("ultracode", false)
	case "filters":
		return m.setSwitch("filters", true)
	}
	return nil
}

// listEvery is how often the model list of a server that says which
// models are loaded is read again while Kyro is idle.
const listEvery = 20 * time.Second

// listMsg asks for the model list again; listedMsg says it came.
type listMsg struct{}
type listedMsg struct{}

func listTick() tea.Cmd {
	return tea.Tick(listEvery, func(time.Time) tea.Msg { return listMsg{} })
}

// readList reads the main model's server's list in the background while
// Kyro is idle, when the server says which models are loaded: the requests
// it holds back, and the switches it offers, follow the list.
func (m *model) readList() tea.Cmd {
	c := m.a.Model().Client
	if m.busy() || !c.ReportsLoaded() {
		return listTick()
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c.Models(ctx)
		return listedMsg{}
	}
}
