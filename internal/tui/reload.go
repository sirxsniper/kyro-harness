package tui

import (
	"fmt"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// Reloaded is what /reload loaded again.
type Reloaded struct {
	Commands    map[string]*commands.Command
	NotesName   string
	MemoryCount int
	MCP         ext.ReloadReport
}

// extSet is what is loaded, by name, to say what a reload changed.
type extSet struct {
	skills, commands, plugins []string
	hooks                     int
}

func (m *model) extNow() extSet {
	var s extSet
	for name := range m.o.Commands {
		s.commands = append(s.commands, "/"+name)
	}
	if ex := m.o.Ext; ex != nil {
		for _, sk := range ex.Skills.List() {
			if sk.Source != "built-in" {
				s.skills = append(s.skills, sk.Name)
			}
		}
		for _, p := range ex.Plugins.Active() {
			s.plugins = append(s.plugins, p.Name)
		}
		s.hooks = ex.Hooks.List().Count()
	}
	return s
}

// cmdReload loads everything a start loads again: skills, plugins,
// commands, hooks, MCP servers, the project's notes, memory and
// permission rules. The conversation goes on; the next reply sees them.
func (m *model) cmdReload() tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if m.o.Reload == nil {
		return m.say("Nothing to reload here.", "info")
	}
	before := m.extNow()
	res, err := m.o.Reload()
	if err != nil {
		return m.say("Cannot reload: "+err.Error(), "error")
	}
	m.o.Commands, m.o.NotesName, m.o.MemoryCount = res.Commands, res.NotesName, res.MemoryCount
	m.stats = m.a.Stats()
	var keyProblems []string
	m.keys, m.userKeys, keyProblems = loadKeys()
	m.ta.KeyMap.InsertNewline = newlineBinding(m.userKeys)
	cmds := []tea.Cmd{m.say(reloadText(before, m.extNow(), res.MCP), "ok")}
	for _, p := range keyProblems {
		cmds = append(cmds, m.say(p, "warn"))
	}
	return tea.Batch(tea.Sequence(append(cmds, m.extWatch())...), m.cloudRefresh(false)) // Kyro Cloud asked again
}

// reloadText says what changed, then what is loaded.
func reloadText(before, after extSet, mcp ext.ReloadReport) string {
	var changes []string
	diff := func(one, many string, was, now []string) {
		added, gone := setDiff(was, now)
		if len(added) > 0 {
			changes = append(changes, "new "+word(len(added), one, many)+" "+strings.Join(added, ", "))
		}
		if len(gone) > 0 {
			changes = append(changes, word(len(gone), one, many)+" gone: "+strings.Join(gone, ", "))
		}
	}
	diff("skill", "skills", before.skills, after.skills)
	diff("command", "commands", before.commands, after.commands)
	diff("plugin", "plugins", before.plugins, after.plugins)
	if before.hooks != after.hooks {
		changes = append(changes, fmt.Sprintf("hooks %d → %d", before.hooks, after.hooks))
	}
	servers := func(names []string, what string) {
		if len(names) > 0 {
			changes = append(changes, "MCP "+word(len(names), "server ", "servers ")+strings.Join(names, ", ")+" "+what)
		}
	}
	servers(mcp.Started, "starting")
	servers(mcp.Restarted, "restarting with new settings")
	servers(mcp.Stopped, "stopped")
	head := "Reloaded: nothing new."
	if len(changes) > 0 {
		head = "Reloaded: " + strings.Join(changes, "; ") + "."
	}
	now := []string{plural(len(after.skills), "skill"), plural(len(after.commands), "command")}
	for _, c := range []struct {
		n    int
		word string
	}{{len(after.plugins), "plugin"}, {after.hooks, "hook"}} {
		if c.n > 0 {
			now = append(now, plural(c.n, c.word))
		}
	}
	return head + " Now " + strings.Join(now, " · ") + ", with the project's notes, memory and permission rules read again."
}

func word(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// setDiff lists what is in now and not in was, and the other way round,
// each sorted.
func setDiff(was, now []string) (added, gone []string) {
	in := func(list []string) map[string]bool {
		m := map[string]bool{}
		for _, x := range list {
			m[x] = true
		}
		return m
	}
	w, n := in(was), in(now)
	for x := range n {
		if !w[x] {
			added = append(added, x)
		}
	}
	for x := range w {
		if !n[x] {
			gone = append(gone, x)
		}
	}
	sort.Strings(added)
	sort.Strings(gone)
	return added, gone
}
