package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Where helpers run: /model offers a picked model for the main
// conversation, for subagents, or (one that can see) for pictures;
// /settings → Subagent model and /model subagents choose the subagent model
// alone. A choice takes effect at once: the model is connected in the
// background, and helpers that start after it use it. /settings →
// Subagents at once and /agents set a limit, automatic by default.

// atOnceText says how many helpers run at once: "1 at a time", "4 at once".
func atOnceText(n int) string {
	if n == 1 {
		return "1 at a time"
	}
	return fmt.Sprintf("%d at once", n)
}

// useFor asks what the model picked in /model is for: the main
// conversation, subagents, or pictures when it can see.
func (m *model) useFor(c ModelChoice, choices []ModelChoice) tea.Cmd {
	items := []pickItem{
		{"Use for the main conversation", "the conversation goes on with it now", "main"},
		{"Use for subagents", "helpers that start from now run on it; the ones running finish where they are", "sub"},
	}
	if c.Info.Vision {
		items = append(items, pickItem{"Use as the vision model", "it describes pictures when the main model cannot see", "vision"})
	}
	m.pick = &picker{title: drawableLine(modelName(c, choices)), items: items, onPick: func(it pickItem) tea.Cmd {
		switch it.Value.(string) {
		case "sub":
			if c.Info.NotLoaded() {
				return m.pickRefused(m.say(notLoadedLine(c, choices), "warn"))
			}
			return m.useSubagent(&c)
		case "vision":
			return m.useVision(c, choices)
		}
		return m.useMain(c, choices)
	}}
	return nil
}

// useMain switches the conversation to c. One its server has not loaded
// is loaded only once the user agrees.
func (m *model) useMain(c ModelChoice, choices []ModelChoice) tea.Cmd {
	if c.Info.NotLoaded() {
		// Sending to it would load it in place of the one in use: only a
		// load the user agrees to here does that.
		if m.o.LoadModel != nil {
			return m.confirmLoad(c, choices)
		}
		return m.pickRefused(m.say(notLoadedLine(c, choices), "warn"))
	}
	mm, err := m.o.UseModel(c)
	if err != nil {
		return m.pickRefused(m.say("Cannot use it: "+err.Error(), "error"))
	}
	m.a.SetModel(mm)
	m.stats = m.a.Stats()
	return tea.Batch(m.afterSettingsPick(m.say("Model: "+m.modelSaid(c, choices), "ok")), m.weekRefresh(true))
}

// useVision makes c the vision model, saved, and connects it in the
// background.
func (m *model) useVision(c ModelChoice, choices []ModelChoice) tea.Cmd {
	if c.Info.NotLoaded() {
		return m.pickRefused(m.say(notLoadedLine(c, choices), "warn"))
	}
	if err := m.o.SetVision(c); err != nil {
		return m.pickRefused(m.say("Cannot use it: "+err.Error(), "error"))
	}
	cmds := []tea.Cmd{m.afterSettingsPick(m.say("Vision model: "+modelName(c, choices), "ok"))}
	if h := m.o.Helpers; h != nil && m.a.HasModel() {
		mm := m.a.Model()
		cmds = append(cmds, func() tea.Msg { h(mm); return nil }) // may take seconds; nothing waits for it
	}
	return tea.Batch(cmds...)
}

// useSubagent makes c the subagent model (nil: the main model's), saved,
// connects it in the background and says where helpers run now. Helpers
// running finish on the model they started on.
func (m *model) useSubagent(c *ModelChoice) tea.Cmd {
	s := m.o.Settings
	s.SubagentModel = config.ModelRef{}
	if c != nil {
		s.SubagentModel = config.ModelRef{Provider: c.Provider, Model: c.Info.ID}
	}
	ref := s.SubagentModel.String()
	saved := m.save()
	a, connect := m.a, m.o.ConnectSubagent
	if connect == nil {
		a.SetSubagent(ref, nil, nil)
		return m.afterSettingsPick(tea.Batch(saved, m.say("Subagents: "+m.subagentsLine(false), "ok")))
	}
	return m.afterSettingsPick(tea.Batch(saved, func() tea.Msg {
		sm, err := connect(c)
		return funcMsg(func(m *model) tea.Cmd {
			if s.SubagentModel.String() != ref {
				return nil // another was chosen meanwhile
			}
			switch said := a.SetSubagent(ref, sm, err); {
			case said: // the conversation has the line that says where they run
				return nil
			case err != nil:
				return m.say("Subagents: "+m.subagentsLine(false), "warn")
			}
			return m.say("Subagents: "+m.subagentsLine(false), "ok")
		})
	}))
}

// subModelPicker lists the models for the subagent model, "Same as main"
// first.
func (m *model) subModelPicker() tea.Cmd {
	o, s := m.o, m.o.Settings
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		choices := o.ListModels(ctx)
		return funcMsg(func(m *model) tea.Cmd {
			rows, cells, groups, _ := m.modelItems(choices, nil, true)
			items := append([]pickItem{{"Same as main", "subagents use the main model", nil}}, rows...)
			cells = append([]pickCells{{}}, cells...)
			shifted := map[int]string{}
			for i, g := range groups {
				shifted[i+1] = g
			}
			if len(groups) == 0 {
				shifted = nil
			}
			m.pick = &picker{title: "Subagent model (every helper starts on it)", items: items, cells: cells, groups: shifted,
				colRight: []bool{true}, colDrop: modelColDrop, curMark: "  current", stack: true, onPick: func(it pickItem) tea.Cmd {
					if it.Value == nil {
						return m.useSubagent(nil)
					}
					c := it.Value.(ModelChoice)
					if c.Info.NotLoaded() {
						return m.pickRefused(m.say(notLoadedLine(c, choices), "warn"))
					}
					return m.useSubagent(&c)
				}}
			m.pick.markCurrent(func(it pickItem) bool {
				if s.SubagentModel.Model == "" {
					return it.Value == nil
				}
				c, ok := it.Value.(ModelChoice)
				return ok && c.Provider == s.SubagentModel.Provider && c.Info.ID == s.SubagentModel.Model
			})
			return nil
		})
	}
}

// agentsRow is the Subagents at once row of /settings: the limit saved and
// the figure it comes to now.
func (m *model) agentsRow() string {
	if n, _, ok := m.consoleAgents(); ok {
		if n == 0 {
			return "none · set by the Kyro console"
		}
		return atOnceText(n) + " · set by the Kyro console"
	}
	n := m.o.Settings.Subagents()
	now := ""
	if m.a != nil && m.a.HasModel() {
		now = atOnceText(m.a.HelpersAtOnce())
	}
	switch {
	case n == 0:
		return "off: the main agent does everything"
	case n > 0 && now != "":
		return fmt.Sprintf("at most %d · %s now", n, now)
	case n > 0:
		return fmt.Sprintf("at most %d", n)
	case now != "":
		return "automatic: " + now
	}
	return "automatic: as the subagent model's server runs them"
}

// agentsPicker sets the limit: automatic, off, or a number.
func (m *model) agentsPicker() tea.Cmd {
	if n, why, ok := m.consoleAgents(); ok {
		return m.say(consoleAgentsLine(n, why), "info") // the console's number: nothing to choose
	}
	s := m.o.Settings
	auto := "as many as the subagent model's server runs at once"
	if m.a != nil && m.a.HasModel() {
		auto += ": " + atOnceText(m.a.HelpersAuto()) + " now"
	}
	items := []pickItem{{"Automatic", auto, config.SubagentsAuto}, {"0", "off: the main agent does everything", 0}}
	for n := 1; n <= 4; n++ {
		items = append(items, pickItem{fmt.Sprint(n), "at most " + atOnceText(n), n})
	}
	items = append(items, pickItem{"8", "at most 8 at once; each one is another request on the server", 8})
	m.pick = &picker{title: "Subagents at once", items: items, onPick: func(it pickItem) tea.Cmd {
		n := it.Value.(int)
		s.SetSubagents(n)
		m.a.SetSubagents(n)
		return tea.Batch(m.save(), m.say(m.agentsSaid(n), "ok"), m.back())
	}}
	m.pick.markCurrent(func(it pickItem) bool { return it.Value == s.Subagents() })
	return nil
}

// agentsSaid says the limit just set, and what it comes to now.
func (m *model) agentsSaid(n int) string {
	switch {
	case n == 0:
		return "Subagents off: the main agent does all the work."
	case n < 0:
		return "Subagents at once: automatic, " + atOnceText(m.a.HelpersAtOnce()) + " now."
	}
	return fmt.Sprintf("Subagents at once: at most %d, %s now.", n, atOnceText(m.a.HelpersAtOnce()))
}

// cmdAgents is /agents: where helpers run and how many at once, or a new
// limit (auto, or 0 to 8).
func (m *model) cmdAgents(args string) tea.Cmd {
	if n, why, ok := m.consoleAgents(); ok {
		if args == "" {
			return m.say(consoleAgentsLine(n, why), "info")
		}
		return m.say(consoleAgentsRefused(why), "warn") // nothing saved
	}
	if args == "" {
		n := m.a.Subagents()
		switch {
		case n == 0:
			return m.say("Subagents are off; the main agent does all the work. /agents auto, or 1 to 8, turns them on.", "info")
		case n < 0:
			return m.say("Subagents: "+m.a.HelpersLine()+" (automatic). /agents 1 to 8 sets a limit; /agents 0 turns them off.", "info")
		}
		return m.say(fmt.Sprintf("Subagents: %s (your limit: at most %d). /agents auto follows the server again; /agents 0 turns them off.", m.a.HelpersLine(), n), "info")
	}
	n := config.SubagentsAuto
	if a := strings.ToLower(args); a != "auto" && a != "automatic" {
		if _, err := fmt.Sscan(args, &n); err != nil || n < 0 || n > 8 {
			return m.say("Give auto, or a number from 0 (off) to 8.", "warn")
		}
	}
	m.a.SetSubagents(n)
	if m.o.SaveAgents != nil {
		m.o.SaveAgents(n)
	}
	return m.say(m.agentsSaid(n)+" Saved as your default.", "ok")
}
