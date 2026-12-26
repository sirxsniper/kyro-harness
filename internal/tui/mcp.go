package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
)

// /mcp: the MCP servers, each to turn on or off, connect again, or look
// into. The model's tool list changes between turns only, as on /reload.

const mcpUsage = "/mcp [name] · /mcp on|off|reconnect|login|logout <name> · /mcp list"

// mcpLogLines is how many of a failed server's last lines /mcp shows.
const mcpLogLines = 10

func (m *model) mcpStatus() []ext.ServerStatus {
	if m.o.Ext == nil {
		return nil
	}
	return m.o.Ext.MCP.Status()
}

func (m *model) mcpServer(name string) (ext.ServerStatus, bool) {
	list := m.mcpStatus()
	if i := slices.IndexFunc(list, func(s ext.ServerStatus) bool { return s.Name == name }); i >= 0 {
		return list[i], true
	}
	return ext.ServerStatus{}, false
}

func (m *model) noMCPServer(name string) tea.Cmd {
	return m.say("No MCP server called "+drawableLine(name)+". /mcp list shows them.", "warn")
}

func (m *model) cmdMCP(args string) tea.Cmd {
	word, name, _ := strings.Cut(strings.TrimSpace(args), " ")
	name = strings.TrimSpace(name)
	verb := slices.Contains([]string{"on", "off", "reconnect", "login", "logout"}, word)
	switch {
	case word == "":
		return m.mcpPick()
	case word == "list" && name == "":
		return m.extView("mcp")
	case verb && name == "":
		return m.say("Give the server's name: /mcp "+word+" <name>. /mcp list shows them.", "warn")
	case !verb && name == "":
		if st, ok := m.mcpServer(word); ok {
			return m.mcpActions(st)
		}
		return m.noMCPServer(word)
	}
	switch word {
	case "on", "off":
		return m.mcpSetOn(name, word == "on")
	case "reconnect":
		return m.mcpReconnect(name)
	case "login":
		return m.mcpSignIn(name)
	case "logout":
		return m.mcpSignOut(name)
	}
	return m.say("Use "+mcpUsage, "warn")
}

// mcpPick lists the servers to pick one; with none it says how to add one.
func (m *model) mcpPick() tea.Cmd {
	list := m.mcpStatus()
	if len(list) == 0 {
		return m.extView("mcp")
	}
	var items []pickItem
	for _, st := range list {
		items = append(items, pickItem{drawableLine(st.Name), mcpState(st) + " · " + drawableLine(st.Source), st.Name})
	}
	items = append(items, pickItem{"Show them all", "with their tools and where each runs", ""})
	m.pick = &picker{title: "MCP servers · enter shows what you can do with one", items: items, onPick: func(it pickItem) tea.Cmd {
		if st, ok := m.mcpServer(it.Value.(string)); ok {
			return m.mcpActions(st)
		}
		return m.extView("mcp")
	}}
	return nil
}

// mcpState is a server's state in a few words.
func mcpState(st ext.ServerStatus) string {
	switch st.State {
	case ext.StateConnected:
		switch {
		case st.NeedsSignIn:
			return toolCount(len(st.Tools)) + ", but your sign-in has ended"
		case st.SignedIn:
			return toolCount(len(st.Tools)) + ", signed in"
		}
		return toolCount(len(st.Tools))
	case ext.StateFailed:
		return "failed: " + drawableLine(st.Err)
	}
	return st.State
}

// mcpActions offers what can be done with one server.
func (m *model) mcpActions(st ext.ServerStatus) tea.Cmd {
	lasts := "saved in your settings"
	if st.Source != "user" {
		lasts = "until you close " + product.Name() + ": the server is not in your own settings"
	}
	look := pickItem{"Show its tools", drawableLine(strings.Join(st.Tools, ", ")), "show"}
	if st.State == ext.StateFailed {
		look = pickItem{"Show why it failed", "the error and the last lines it wrote", "show"}
	}
	items := []pickItem{look, {"Reconnect", "stop it and connect it again", "reconnect"}, {"Turn off", lasts, "off"}}
	if st.State == ext.StateOff {
		items = []pickItem{{"Turn on", lasts, "on"}}
	}
	name := st.Name
	signIn := pickItem{"Sign in", "in your browser", terminalPick("login")}
	if _, err := m.o.Ext.MCP.SignInServer(name); err == nil && st.NeedsSignIn {
		items = append([]pickItem{signIn}, items...)
	} else if err == nil && st.State == ext.StateFailed {
		items = append(items, signIn)
	}
	if st.SignedIn {
		items = append(items, pickItem{"Sign out", "forget your sign-in to it", "logout"})
	}
	m.pick = &picker{title: "MCP server " + drawableLine(name) + " · " + mcpState(st), items: items, onPick: func(it pickItem) tea.Cmd {
		switch it.Value {
		case "on", "off":
			return m.mcpSetOn(name, it.Value == "on")
		case "reconnect":
			return m.mcpReconnect(name)
		case terminalPick("login"):
			return m.mcpSignIn(name)
		case "logout":
			return m.mcpSignOut(name)
		}
		why, log := m.o.Ext.MCP.WhyFailed(name, mcpLogLines)
		return m.emit(func(w int) string {
			return boxLook{border: cLine, width: max(w-4, 40), padX: 2, padY: 1}.draw(mcpServerView(st, why, log, max(w-10, 30)))
		})
	}}
	return nil
}

// mcpServerView is one server in full: all its tools, or why it failed and
// the last lines it wrote.
func mcpServerView(st ext.ServerStatus, why, log string, w int) string {
	var b strings.Builder
	b.WriteString(sBold.Render("MCP server "+drawableLine(st.Name)) + sDim.Render("  "+st.Transport+" · "+drawableLine(st.Source)) + "\n")
	b.WriteString(sDim.Render(wrap(drawableLine(st.Target), w)) + "\n\n")
	if st.State != ext.StateFailed {
		b.WriteString(wrap(strings.TrimSuffix(mcpState(st)+": "+drawableLine(strings.Join(st.Tools, ", ")), ": "), w))
		return b.String()
	}
	b.WriteString(sBad.Render(wrap("Failed: "+drawable(why), w)))
	if log != "" {
		b.WriteString("\n\n" + sDim.Render("The last lines it wrote:") + "\n" + wrap(drawable(log), w))
	}
	if st.Log != "" {
		b.WriteString("\n\n" + sDim.Render(wrap("Log: "+drawableLine(tildify(st.Log)), w)))
	}
	return b.String()
}

// mcpSetOn turns a server on or off. For the user's own servers it is
// saved; one from the project or a plugin changes for this run only, as
// its file is shared.
func (m *model) mcpSetOn(name string, on bool) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	st, ok := m.mcpServer(name)
	if !ok {
		return m.noMCPServer(name)
	}
	if on == (st.State != ext.StateOff) {
		return m.say("The MCP server "+drawableLine(name)+" is already "+onOff(on)+".", "info")
	}
	saved := st.Source == "user"
	if saved {
		err := m.o.Settings.EditMCPServers(func(servers map[string]config.MCPServer) error {
			s, ok := servers[name]
			if !ok {
				return fmt.Errorf("%s is no longer in your settings; /reload brings the list up to date", name)
			}
			s.Enabled = nil
			if !on {
				s.Enabled = &on
			}
			servers[name] = s
			return nil
		})
		if err != nil {
			return m.say("Could not save: "+drawableLine(err.Error()), "error")
		}
	}
	gone, err := m.o.Ext.MCP.SetOn(name, on, saved)
	if err != nil {
		return m.say(drawableLine(err.Error())+".", "warn")
	}
	line := "The MCP server " + drawableLine(name) + " is " + onOff(on)
	if !saved {
		line += " until you close " + product.Name() + "; the file it is set in stays as it is"
	}
	return m.mcpChanged(name, line+".", gone)
}

// mcpReconnect stops a server and connects it again.
func (m *model) mcpReconnect(name string) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if _, ok := m.mcpServer(name); !ok {
		return m.noMCPServer(name)
	}
	gone, err := m.o.Ext.MCP.Reconnect(name)
	if err != nil {
		return m.say(drawableLine(err.Error())+".", "warn")
	}
	return m.mcpChanged(name, "Connecting the MCP server "+drawableLine(name)+" again.", gone)
}

// mcpChanged takes a stopped server's tools from the model's list and says
// how its new connection went; a failure is said by extWatch. The tools come
// back before the next turn under the same names, so the conversation's
// fixed start stays as it is.
func (m *model) mcpChanged(name, line string, gone []string) tea.Cmd {
	m.a.DropTools(gone)
	m.stats = m.a.Stats()
	ex := m.o.Ext
	return tea.Sequence(m.say(line, "ok"), func() tea.Msg {
		ex.MCP.WaitAll(context.Background())
		return funcMsg(func(m *model) tea.Cmd {
			if st, ok := m.mcpServer(name); ok && st.State == ext.StateConnected {
				return m.say("The MCP server "+drawableLine(name)+" is connected: "+mcpState(st)+", ready for your next message.", "ok")
			}
			return nil
		})
	}, m.extWatch())
}
