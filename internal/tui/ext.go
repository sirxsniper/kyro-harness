package tui

import (
	"context"
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// The user's MCP servers, skills and hooks on the screen: the counts on the
// status bar, /mcp, /skills and /hooks, and the same views in /settings.

// mcpCount is the built-in servers (Exa) plus the connected ones.
func (m *model) mcpCount() int {
	if m.o.Ext == nil {
		return m.o.MCPCount
	}
	return m.o.MCPCount + m.o.Ext.MCP.Connected()
}

func (m *model) skillCount() int {
	if m.o.Ext == nil {
		return m.o.SkillCount
	}
	return m.o.Ext.Skills.OwnCount()
}

func (m *model) hookCount() int {
	if m.o.Ext == nil {
		return 0
	}
	return m.o.Ext.Hooks.List().Count()
}

// extWatch shows the plugins that could not be loaded, waits in the
// background for the MCP connections begun so far, then shows each failure
// once and refreshes the counts.
func (m *model) extWatch() tea.Cmd {
	ex := m.o.Ext
	if ex == nil {
		return nil
	}
	plugins := ex.Plugins.TakeNotices()
	return func() tea.Msg {
		ex.MCP.WaitAll(context.Background())
		notes := ex.MCP.TakeNotices()
		return funcMsg(func(m *model) tea.Cmd {
			var cmds []tea.Cmd
			for _, n := range plugins {
				cmds = append(cmds, m.say(n+" · /plugins for details", "warn"))
			}
			for _, n := range notes {
				cmds = append(cmds, m.say(n+" · /mcp for details", "warn"))
			}
			return tea.Sequence(cmds...)
		})
	}
}

// extView prints /mcp, /skills, /hooks or /plugins.
func (m *model) extView(name string) tea.Cmd {
	var body func(w int) string
	switch name {
	case "mcp":
		body = m.mcpView
	case "skills":
		body = m.skillsView
	case "hooks":
		body = m.hooksView
	case "plugins":
		body = m.pluginsView
	default:
		return nil
	}
	return m.emit(func(w int) string {
		return boxLook{border: cLine, width: max(w-4, 40), padX: 2, padY: 1}.draw(body(max(w-10, 30)))
	})
}

func (m *model) mcpView(w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("MCP servers") + "\n\n")
	row := func(ok bool, name, kind, state, detail string) {
		dot := sOK.Render("●")
		if !ok {
			dot = sDim.Render("○")
		}
		fmt.Fprintf(&b, "%s %-16s %-30s %s\n", dot, truncate(name, 16), truncate(kind, 30), state)
		if detail != "" {
			b.WriteString("  " + sDim.Render(truncate(detail, w-2)) + "\n")
		}
	}
	// The web tools are Kyro's own: search through the Kyro console, then
	// SearXNG, then Exa; pages read directly, then through Exa.
	row(true, "web", "built in", truncate("web_search (Kyro console → SearXNG → Exa), web_fetch (direct → Exa)", max(w-50, 24)), "")
	var list []ext.ServerStatus
	if m.o.Ext != nil {
		list = m.o.Ext.MCP.Status()
	}
	for _, s := range list {
		kind := s.Transport + " · " + s.Source
		var state, detail string
		switch s.State {
		case ext.StateConnected:
			state = sOK.Render(toolCount(len(s.Tools)))
			detail = strings.Join(s.Tools, ", ")
		case ext.StateConnecting:
			state = sWarn.Render("connecting")
		case ext.StateOff:
			state = sDim.Render("off")
		default:
			state = sBad.Render("failed")
			detail = s.Err
		}
		row(s.State == ext.StateConnected, s.Name, kind, state, detail)
		target := s.Target
		if s.Log != "" {
			target += " · log " + tildify(s.Log)
		}
		b.WriteString("  " + sDim.Render(truncate(target, w-2)) + "\n")
	}
	if len(list) == 0 {
		b.WriteString("\n" + sDim.Render("No servers of your own yet."))
	}
	b.WriteString("\n" + sDim.Render(wrap("Add one with kyro mcp add in a terminal, then /reload here. "+`They are kept under "mcp_servers" in `+tildify(config.SettingsPath())+` or the project's .kyro/settings.json.`, w)))
	return b.String()
}

func (m *model) skillsView(w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("Skills") + sDim.Render("  loaded by the model when a task needs one") + "\n\n")
	var list []ext.Skill
	if m.o.Ext != nil {
		list = m.o.Ext.Skills.List()
	}
	for _, s := range list {
		// What a skill's file and folder say is made safe to draw.
		name := drawableLine(s.Name)
		fmt.Fprintf(&b, "%s %s %s\n", sAccent.Render(name), sDim.Render("· "+s.Source), truncate(drawableLine(s.Description), max(w-cellWidth(name)-12, 20)))
		b.WriteString("  " + sDim.Render(truncate(drawableLine(tildify(s.Dir)), w-2)) + "\n")
	}
	if len(list) == 0 {
		b.WriteString(sDim.Render("No skills yet.") + "\n")
	}
	b.WriteString("\n" + sDim.Render(wrap("A skill is a folder with a SKILL.md that starts with name and description: "+tildify(config.SkillsDir())+"/<name>/ for you, .kyro/skills/<name>/ for the project.", w)))
	return b.String()
}

// hookWhat says when each hook event runs and what its output does.
var hookWhat = map[string]string{
	ext.EventPreTool:      "before a tool runs; exit code 2 blocks it",
	ext.EventPostTool:     "after a tool runs; what it prints goes to the model",
	ext.EventToolFailed:   "after a tool fails; what it prints goes to the model",
	ext.EventSessionStart: "before the first turn; what it prints joins the instructions",
	ext.EventUserPrompt:   "when you send a message; what it prints goes to the model with it",
	ext.EventPreCompact:   "before the conversation is summarised; what it prints is kept in the summary",
	ext.EventAgentEnd:     "when a subagent ends",
	ext.EventStop:         "when a turn ends",
	ext.EventAttention:    "when Kyro waits for you, or finished while you were away",
	ext.EventSessionEnd:   "when Kyro closes",
}

func (m *model) hooksView(w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("Hooks") + sDim.Render("  commands run around tool calls and turns") + "\n\n")
	var set config.Hooks
	if m.o.Ext != nil {
		set = m.o.Ext.Hooks.List()
	}
	group := func(event, what string, list []config.Hook, tool bool) {
		if len(list) == 0 {
			return
		}
		b.WriteString(sAccent.Render(event) + sDim.Render("  "+what) + "\n")
		for _, h := range list {
			match := h.Match
			if match == "" {
				match = "all tools"
			}
			if !tool {
				match = ""
			}
			fmt.Fprintf(&b, "  %-18s %s\n", truncate(match, 18), truncate(h.Command, max(w-22, 20)))
		}
		b.WriteString("\n")
	}
	for _, e := range set.Events() {
		group(e.Event, hookWhat[e.Event], e.List, e.Tool)
	}
	if set.Count() == 0 {
		b.WriteString(sDim.Render("No hooks yet.") + "\n\n")
	}
	b.WriteString(sDim.Render(wrap(`Add them under "hooks" in `+tildify(config.SettingsPath())+` or the project's .kyro/settings.json. Each gets the event as JSON on stdin and has 30 seconds.`, w)))
	return b.String()
}

func tildify(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(p, h) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}
