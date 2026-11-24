package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// guidesView prints /guides: Kyro's own guidance in a line, then the
// user's guides and how to write one.
func (m *model) guidesView(w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("Guidance") + "\n")
	given := 0
	for id, n := range m.guidesGiven {
		if !strings.HasPrefix(id, "user:") {
			given += n
		}
	}
	line := fmt.Sprintf("Kyro's own guidance is built in: it gives the model a short note when it sees one of %d known pitfalls, once each, at the end of a tool result.", agent.BuiltinGuideCount())
	if given > 0 {
		line += fmt.Sprintf(" %d this session.", given)
	}
	b.WriteString(sDim.Render(wrap(line, w)) + "\n")
	var list []ext.Guide
	var warnings []string
	if m.o.Ext != nil && m.o.Ext.Guides != nil {
		list, warnings = m.o.Ext.Guides.List(), m.o.Ext.Guides.Warnings()
	}
	b.WriteString("\n" + sAccent.Render(fmt.Sprintf("Your guides (%d)", len(list))) + "\n")
	for _, g := range list {
		on := ""
		if g.Paths != nil {
			on = strings.Join(g.Paths, ", ")
		} else if g.Match != nil {
			on = strings.Join(g.Match, ", ")
		}
		what := g.When
		if on != "" {
			what += " · " + on
		}
		tail := ""
		if n := m.guidesGiven["user:"+g.Name]; n > 0 {
			tail = sDim.Render(fmt.Sprintf("  %d this session", n))
		}
		fmt.Fprintf(&b, "%s %-17s %s%s\n", sOK.Render("●"), truncate(g.Name, 17), sDim.Render(truncate(what+" · "+g.Source+" · "+tildify(g.File), max(w-22, 20))), tail)
	}
	for _, wn := range warnings {
		b.WriteString(sWarn.Render("! "+truncate(wn, w-2)) + "\n")
	}
	b.WriteString("\n" + sDim.Render(wrap("Write your own as one Markdown file each in "+tildify(config.GuidesDir())+" or the project's .kyro/guides/ (a plugin can bring a guides/ folder too):", w)) + "\n")
	b.WriteString(sDim.Render("  ---\n  when: files\n  paths: [\"**/migrations/**\"]\n  ---\n  Never edit an existing migration; add a new one.") + "\n")
	b.WriteString(sDim.Render(wrap("when: prompt (match: words in your message), files (paths), command (match), failure (match: optional), phase (match: workflow phases), finish (paths: optional). once: session gives it once a session instead of once a task. Or ask Kyro to make one: it has a create-guide skill.", w)))
	return b.String()
}

// configIdleCompact is /settings → Compact when idle.
func (m *model) configIdleCompact() tea.Cmd {
	s := m.o.Settings
	mins, pct := s.IdleCompact()
	var items []pickItem
	for _, n := range []int{0, 5, 10, 20, 30, 60} {
		label, detail := fmt.Sprintf("after %d min", n), ""
		if n == 0 {
			label, detail = "Off", "only compact when the context is nearly full"
		}
		if n == 10 {
			detail = "default"
		}
		items = append(items, pickItem{label, detail, n})
	}
	sel := 0
	for i, it := range items {
		if it.Value.(int) == mins {
			sel = i
		}
	}
	m.pick = &picker{title: "Compact the conversation when nothing has happened for", items: items, sel: sel, onPick: func(it pickItem) tea.Cmd {
		n := it.Value.(int)
		s.IdleCompactMinutes = &n
		if n == 0 {
			return tea.Batch(m.save(), m.say("Compact when idle: off", "ok"), m.back())
		}
		var pitems []pickItem
		for _, p := range []int{10, 15, 25, 40} {
			d := ""
			if p == 15 {
				d = "default"
			}
			pitems = append(pitems, pickItem{fmt.Sprintf("%d%% of the context", p), d, p})
		}
		psel := 1
		for i, it := range pitems {
			if it.Value.(int) == pct {
				psel = i
			}
		}
		m.pick = &picker{title: "…but only once the conversation fills at least", items: pitems, sel: psel, onPick: func(it pickItem) tea.Cmd {
			s.IdleCompactPercent = it.Value.(int)
			mm, pp := s.IdleCompact()
			return tea.Batch(m.save(), m.say(fmt.Sprintf("Compact when idle: after %d min, once the conversation fills %d%% of the context.", mm, pp), "ok"), m.back(), m.armIdle())
		}}
		return nil
	}}
	return nil
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func idleCompactText(s *config.Settings) string {
	mins, pct := s.IdleCompact()
	if mins == 0 {
		return "off"
	}
	return fmt.Sprintf("after %d min, above %d%%", mins, pct)
}
