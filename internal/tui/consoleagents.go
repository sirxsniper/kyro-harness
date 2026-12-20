package tui

import (
	"fmt"
	"strings"
)

// On the Kyro console (an account sign-in or a Kyro API key) the number of
// subagents is the console's: the model's chats less the one this
// conversation uses (agent.SubagentsFixed). The screen says where it comes
// from wherever the number shows, and /agents, /settings and a page's
// control leave it alone there.

// consoleAgents is the console's number of subagents and why, when helpers
// run on a Kyro console (ok false elsewhere, or with no model).
func (m *model) consoleAgents() (n int, why string, ok bool) {
	if m.a == nil || !m.a.HasModel() {
		return 0, "", false
	}
	return m.a.SubagentsFixed()
}

// consoleAgentsLine is /agents on the console.
func consoleAgentsLine(n int, why string) string {
	if n == 0 {
		return "No subagents. " + why + ": the main agent does all the work itself and keeps its steps in a to-do list."
	}
	return fmt.Sprintf("Subagents: %s. %s. It follows the model (/model).", atOnceText(n), why)
}

// consoleAgentsRefused is what /agents with a number, and a page's change,
// say on the console.
func consoleAgentsRefused(why string) string {
	return "The Kyro console sets the subagents here (" + why + "); /agents applies on other servers."
}

// consoleAgentsShort is the sidebar's Subagents row on the console: "3 at
// once · Kyro console", "none · Nova runs one chat", "none · member, one
// at a time", "none · shared pool full".
func consoleAgentsShort(n int, why string) string {
	switch {
	case n > 0:
		return atOnceText(n) + " · Kyro console"
	case strings.Contains(why, "member"):
		return "none · member, one at a time"
	case strings.Contains(why, "shared pool"):
		return "none · shared pool full"
	}
	name, _, _ := strings.Cut(why, " runs ")
	return "none · " + name + " runs one chat"
}

// subagentsLine is the Subagents line of /context and the sidebar: the
// console's number and why, else where helpers run and how many at once.
func (m *model) subagentsLine(short bool) string {
	n, why, ok := m.consoleAgents()
	switch {
	case !ok:
		return m.a.HelpersLine()
	case short:
		return consoleAgentsShort(n, why)
	case n == 0:
		return "None. " + why + ": the main agent does the work itself."
	}
	return fmt.Sprintf("%s. %s.", atOnceText(n), why)
}
