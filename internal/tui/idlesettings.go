package tui

import (
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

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
	from := "above"
	if !product.Terminal() {
		from = "from" // Kyro Desktop's words (it compacts at the share itself too)
	}
	return fmt.Sprintf("after %d min, %s %d%%", mins, from, pct)
}
