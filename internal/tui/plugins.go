package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// Plugins on the screen: /plugins lists them and what each adds, and
// /settings → Plugins turns one on or off, applied by /reload or the next start.

func (m *model) pluginList() []ext.Plugin {
	if m.o.Ext == nil {
		return nil
	}
	return m.o.Ext.Plugins.List()
}

// hidesScreenCommand reports whether a plugin's command has the name of one
// the screen handles itself, such as /settings; the screen's own is kept.
// The user's and the project's commands may take any name.
func hidesScreenCommand(c *commands.Command) bool {
	if !strings.HasPrefix(c.Source, "plugin ") {
		return false
	}
	switch c.Name {
	case "?", "config", "clear", "quit":
		return true
	}
	for _, s := range sessionCommands {
		if s.Name == c.Name {
			return true
		}
	}
	return false
}

// pluginAdds sums up what a plugin adds, as "2 skills, 1 command, 1 hook".
func pluginAdds(p ext.Plugin) string {
	var parts []string
	add := func(n int, one string) {
		if n == 1 {
			parts = append(parts, "1 "+one)
		} else if n > 1 {
			parts = append(parts, fmt.Sprintf("%d %ss", n, one))
		}
	}
	add(len(p.Skills), "skill")
	add(len(p.Commands), "command")
	add(p.Hooks.Count(), "hook")
	add(len(p.MCPServers), "MCP server")
	add(len(p.Themes), "theme")
	if len(parts) == 0 {
		return "nothing"
	}
	return strings.Join(parts, ", ")
}

// pluginState is a plugin's state now, and what /reload or the next start changes.
func (m *model) pluginState(p ext.Plugin) string {
	switch {
	case p.Problem != "":
		return sBad.Render("not loaded")
	case p.Replaced:
		return sDim.Render("replaced by the project's plugin of the same name")
	}
	state := sOK.Render("on")
	if p.Disabled {
		state = sDim.Render("off")
	}
	if s := m.o.Settings; s != nil && s.PluginDisabled(p.Name) != p.Disabled {
		state += sWarn.Render(" · " + map[bool]string{true: "off", false: "on"}[s.PluginDisabled(p.Name)] + " after /reload")
	}
	return state
}

func (m *model) pluginsView(w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("Plugins") + sDim.Render("  skills, commands, hooks, MCP servers and themes installed together") + "\n\n")
	list := m.pluginList()
	skillFrom := map[string]string{}
	var servers []ext.ServerStatus
	if m.o.Ext != nil {
		for _, sk := range m.o.Ext.Skills.List() {
			skillFrom[strings.ToLower(sk.Name)] = sk.Source
		}
		servers = m.o.Ext.MCP.Status()
	}
	// used says which source wins a name a plugin also has.
	used := func(p ext.Plugin, from string) string {
		if from == "" || from == p.Source() || !p.Active() {
			return ""
		}
		return sDim.Render(" (" + sourceLabel(from) + " is used)")
	}
	row := func(label, text string) {
		fmt.Fprintf(&b, "  %s %s\n", sDim.Render(fmt.Sprintf("%-9s", label)), text)
	}
	for _, p := range list {
		dot := sOK.Render("●")
		if !p.Active() {
			dot = sDim.Render("○")
		}
		if p.Problem != "" {
			dot = sBad.Render("✗")
		}
		// What a plugin's manifest, files and folder say is made safe to
		// draw.
		head := dot + " " + sAccent.Render(drawableLine(p.Name))
		if p.Version != "" {
			head += " " + sDim.Render(drawableLine(p.Version))
		}
		b.WriteString(head + sDim.Render(" · "+p.Scope+" · ") + m.pluginState(p) + "\n")
		if p.Problem != "" {
			b.WriteString("  " + sBad.Render(truncate(drawableLine(p.Problem), w-2)) + "\n")
		} else if p.Description != "" {
			b.WriteString("  " + truncate(drawableLine(p.Description), w-2) + "\n")
		}
		b.WriteString("  " + sDim.Render(truncate(drawableLine(tildify(p.Dir)), w-2)) + "\n")
		if p.Problem != "" {
			b.WriteString("\n")
			continue
		}
		if p.Imported() {
			if from := importedFrom(p); from != "" {
				row("imported", "from "+truncate(drawableLine(from), max(w-17, 20)))
			}
			switch programsWord(p) {
			case "programs off":
				row("programs", sWarn.Render("off")+sDim.Render(": its hooks and MCP servers do not run · /settings → Plugins, p turns them on"))
			case "programs on":
				row("programs", sOK.Render("on")+sDim.Render(": its hooks and MCP servers run · /settings → Plugins, p turns them off"))
			}
		}
		var names []string
		for _, sk := range p.Skills {
			names = append(names, drawableLine(sk.Name)+used(p, skillFrom[strings.ToLower(sk.Name)]))
		}
		if len(names) > 0 {
			row("skills", strings.Join(names, ", "))
		}
		names = nil
		for _, c := range p.Commands {
			from := ""
			if c2, ok := m.o.Commands[c.Name]; ok {
				from = c2.Source
			}
			if hidesScreenCommand(c) {
				names = append(names, "/"+drawableLine(c.Name)+sDim.Render(" (Kyro's own is used)"))
				continue
			}
			names = append(names, "/"+drawableLine(c.Name)+used(p, from))
		}
		if len(names) > 0 {
			row("commands", strings.Join(names, ", "))
		}
		for _, h := range pluginHookLines(p.Hooks) {
			row("hook", truncate(drawableLine(h), max(w-12, 20)))
		}
		for _, name := range sortedNames(p.MCPServers) {
			text := drawableLine(name + ": " + serverTarget(p.MCPServers[name]))
			for _, s := range servers {
				if s.Name != name || !p.Active() {
					continue
				}
				switch {
				case s.Source != p.Source():
					text += sDim.Render(" (" + sourceLabel(s.Source) + " is used)")
				case s.State == ext.StateConnected:
					text += sOK.Render(fmt.Sprintf(" · %d tools", len(s.Tools)))
				case s.State == ext.StateFailed:
					text += sBad.Render(" · failed: " + drawableLine(s.Err))
				default:
					text += sDim.Render(" · " + s.State)
				}
			}
			row("MCP", truncate(text, max(w-12, 20)))
		}
		names = nil
		for _, t := range p.Themes {
			names = append(names, drawableLine(strings.TrimSuffix(filepath.Base(t), ".json")))
		}
		if len(names) > 0 {
			row("themes", strings.Join(names, ", "))
		}
		for _, warn := range p.Warnings {
			b.WriteString("  " + sWarn.Render("! ") + sDim.Render(truncate(drawableLine(warn), w-4)) + "\n")
		}
		b.WriteString("\n")
	}
	if len(list) == 0 {
		b.WriteString(sDim.Render("No plugins yet.") + "\n\n")
	}
	b.WriteString(sDim.Render(wrap("/skills add <link> installs skills and plugins from a link (GitHub, Claude Code plugins and marketplaces, pi, DeepSeek Harness); kyro plugin add <git URL or folder> installs a Kyro plugin (--project for this project) and kyro plugin help lists the rest. /settings → Plugins turns one on or off, and p an import's programs, after /reload or the next start. Yours live in "+tildify(config.PluginsDir())+", the project's in .kyro/plugins.", w)))
	return b.String()
}

// pluginHookLines describes hooks as "pre_tool run_shell_command: ./guard.sh".
func pluginHookLines(h config.Hooks) []string {
	var out []string
	for _, e := range h.Events() {
		for _, hk := range e.List {
			line := e.Event
			if hk.Match != "" && e.Tool {
				line += " " + hk.Match
			}
			out = append(out, line+": "+strings.Join(strings.Fields(hk.Command), " "))
		}
	}
	return out
}

func serverTarget(s config.MCPServer) string {
	if strings.TrimSpace(s.Command) != "" {
		return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
	}
	return s.URL
}

func sortedNames(m map[string]config.MCPServer) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// sourceLabel names where a skill, command or server came from.
func sourceLabel(source string) string {
	switch source {
	case "user":
		return "yours"
	case "project":
		return "the project's"
	case "built-in":
		return "the built-in one"
	}
	return source
}

// programsWord says whether an import's hooks and MCP servers may run.
func programsWord(p ext.Plugin) string {
	switch {
	case !p.RunsPrograms():
		return ""
	case !p.Imported():
		return "runs programs"
	case p.ProgramsOff:
		return "programs off"
	}
	return "programs on"
}

// importedFrom is where an import came from, for /plugins.
func importedFrom(p ext.Plugin) string {
	from := firstNonEmpty(p.Import.Link, p.Import.Source)
	if from == "" {
		return ""
	}
	if c := p.Import.Commit; len(c) >= 7 && !strings.ContainsAny(c, ":-") {
		from += " (" + c[:7] + ")"
	}
	return from
}

// configPlugins turns plugins on or off, and an import's programs (its
// hooks and MCP servers) with p; a change applies at /reload or the next
// start.
func (m *model) configPlugins() tea.Cmd {
	s := m.o.Settings
	list := m.pluginList()
	if len(list) == 0 {
		return m.say("No plugins yet. Install skills and plugins with /skills add <link>, or kyro plugin add <git URL or folder>.", "info")
	}
	var items []pickItem
	for _, p := range list {
		detail := map[bool]string{true: "off", false: "on"}[s.PluginDisabled(p.Name)] + " · " + p.Scope + " · " + pluginAdds(p)
		if w := programsWord(p); w != "" && p.Imported() {
			detail += " · " + w
		}
		if p.Imported() {
			detail += " · imported"
		}
		switch {
		case p.Problem != "":
			detail = "not loaded: " + p.Problem
		case p.Replaced:
			detail = "replaced by the project's plugin of the same name"
		}
		items = append(items, pickItem{p.Name, detail, p})
	}
	sel := 0
	if m.pick != nil {
		sel = m.pick.sel
	}
	at := func(it pickItem) int {
		for i, x := range items {
			if x.Label == it.Label {
				return i
			}
		}
		return 0
	}
	m.pick = &picker{title: "Plugins · enter turns one on or off; /reload applies it", items: items, sel: min(sel, len(items)-1), onPick: func(it pickItem) tea.Cmd {
		p := it.Value.(ext.Plugin)
		if p.Problem != "" {
			return m.say("The plugin "+p.Name+" cannot be loaded: "+p.Problem, "warn")
		}
		on := s.PluginDisabled(p.Name)
		s.SetPluginEnabled(p.Name, on)
		save := m.save()
		m.pick = &picker{sel: at(it)}
		reopen := m.configPlugins()
		line := fmt.Sprintf("Plugin %s turned %s; /reload applies it now.", p.Name, onOff(on))
		if !on && p.RunsPrograms() && !p.ProgramsOff {
			line += " Its hooks and servers stop at /reload."
		}
		return tea.Batch(save, m.say(line, "ok"), reopen)
	}}
	m.pick.keys = []pickKey{{key: "p", label: "programs on or off", do: func(it pickItem) tea.Cmd {
		p := it.Value.(ext.Plugin)
		return m.pluginPrograms(p, at(it))
	}}}
	m.pick.note = "p turns an import's programs (its hooks and MCP servers) on or off: they start or stop at /reload."
	return nil
}

// pluginPrograms turns an import's hooks and MCP servers on (after the
// question that shows them) or off: they start or stop at /reload.
func (m *model) pluginPrograms(p ext.Plugin, at int) tea.Cmd {
	e := m.o.Importer
	reopen := func(m *model) tea.Cmd {
		m.pick = &picker{sel: at}
		return m.configPlugins()
	}
	switch {
	case !p.Imported():
		return tea.Sequence(m.say("The plugin "+p.Name+" is not an import: its programs run while it is on (enter turns it off).", "info"), reopen(m))
	case !p.RunsPrograms():
		return tea.Sequence(m.say(p.Name+" has no hooks or MCP servers: it adds instructions only.", "info"), reopen(m))
	case e == nil:
		return m.say("This is not available here: kyro skill programs on "+p.Bundle()+" in a terminal does it.", "warn")
	}
	on := p.ProgramsOff
	if s := m.o.Settings; s != nil {
		on = !s.ProgramsOn(p.Bundle())
	}
	b := m.bridge
	name := p.Bundle()
	return func() tea.Msg {
		err := e.SetPrograms(name, on, &tuiAsker{b: b, header: "Programs"})
		return funcMsg(func(m *model) tea.Cmd {
			switch {
			case errors.Is(err, skillimport.ErrDeclined):
				return tea.Sequence(m.say("Nothing changed: "+name+"'s programs stay off.", "info"), reopen(m))
			case err != nil:
				return m.say(err.Error(), "error")
			}
			line := name + "'s hooks and MCP servers are " + onOff(on) + ": they " + map[bool]string{true: "start", false: "stop"}[on] + " at /reload or the next start."
			return tea.Sequence(m.say(line, "ok"), reopen(m))
		})
	}
}
