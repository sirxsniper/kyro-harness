package tui

import (
	"encoding/json"
	"os/exec"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/lsp"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// desktop.extensions: what this session has loaded besides the engine, as
// /mcp, /skills, /hooks and /plugins show it, as data for the window's
// Settings › Extensions: each MCP server with its state and tools, the
// skills, the hooks by event, the plugins with what each adds, the
// commands and the custom agents. Adding and removing plugins and MCP
// servers is the window's (kyro plugin and kyro mcp's code, run outside the
// session); /reload loads a change here.

// deskExtensions is the result of desktop.extensions.
func (m *model) deskExtensions() map[string]any {
	mcp := []any{}
	for _, s := range m.mcpStatus() {
		row := map[string]any{"name": s.Name, "source": s.Source, "transport": s.Transport, "target": s.Target, "state": s.State,
			"tools": nonNil(s.Tools)}
		if s.Err != "" {
			row["error"] = s.Err
		}
		if s.Log != "" {
			row["log"] = s.Log
		}
		if s.Took > 0 {
			row["took_ms"] = s.Took.Milliseconds()
		}
		if s.SignedIn {
			row["signed_in"] = true
		}
		if s.NeedsSignIn {
			row["needs_sign_in"] = true
		}
		mcp = append(mcp, row)
	}
	skills := []any{}
	hooks := []any{}
	guides := []any{}
	if ex := m.o.Ext; ex != nil {
		for _, s := range ex.Skills.List() {
			skills = append(skills, map[string]any{"name": s.Name, "description": s.Description, "source": s.Source, "dir": s.Dir})
		}
		for _, e := range ex.Hooks.List().Events() {
			if len(e.List) == 0 {
				continue
			}
			rows := []any{}
			for _, h := range e.List {
				row := map[string]any{"command": h.Command}
				if e.Tool {
					row["match"] = h.Match
				}
				if h.Plugin != "" {
					row["plugin"] = h.Plugin
				}
				rows = append(rows, row)
			}
			hooks = append(hooks, map[string]any{"event": e.Event, "what": hookWhat[e.Event], "tool": e.Tool, "hooks": rows})
		}
		for _, g := range ex.Guides.List() {
			guides = append(guides, map[string]any{"name": g.Name, "when": g.When, "source": g.Source, "file": g.File})
		}
	}
	plugins := []any{}
	for _, p := range m.pluginList() {
		state := "on"
		switch {
		case p.Problem != "":
			state = "problem"
		case p.Replaced:
			state = "replaced"
		case p.Disabled:
			state = "off"
		}
		row := map[string]any{"name": p.Name, "version": p.Version, "description": p.Description, "scope": p.Scope, "state": state,
			"dir": p.Dir, "adds": pluginAdds(p), "runs_programs": p.RunsPrograms(), "skills": names(p.Skills, func(s ext.Skill) string { return s.Name }),
			"commands": names(p.Commands, func(c *commands.Command) string { return "/" + c.Name }), "mcp": nonNil(sortedNames(p.MCPServers)),
			"hooks": p.Hooks.Count(), "themes": nonNil(p.Themes), "warnings": nonNil(p.Warnings)}
		if p.Problem != "" {
			row["problem"] = p.Problem
		}
		// A change saved since the start applies at /reload.
		if s := m.o.Settings; s != nil && s.PluginDisabled(p.Name) != p.Disabled {
			row["after_reload"] = map[bool]string{true: "off", false: "on"}[s.PluginDisabled(p.Name)]
		}
		plugins = append(plugins, row)
	}
	commands := []any{}
	for name, c := range m.o.Commands {
		commands = append(commands, map[string]any{"name": name, "description": c.Description, "source": c.Source})
	}
	sort.Slice(commands, func(i, j int) bool {
		return commands[i].(map[string]any)["name"].(string) < commands[j].(map[string]any)["name"].(string)
	})
	agents := []any{}
	for _, c := range m.a.CustomAgents() {
		row := map[string]any{"name": c.Name, "description": c.Description, "path": c.Path, "edits": c.Edits()}
		if c.Model != "" {
			row["model"] = c.Model
		}
		agents = append(agents, row)
	}
	memory := []any{}
	if m.o.MemDir != "" {
		notes := tools.MemoryNotes(m.o.MemDir)
		for i := len(notes) - 1; i >= 0; i-- { // the newest first, as /memory lists them
			n := notes[i]
			memory = append(memory, map[string]any{"id": n.ID, "text": n.Text, "saved": n.Saved.UnixMilli()})
		}
	}
	code := []any{}
	for _, s := range lsp.Builtin {
		found := ""
		for _, c := range s.Cmds {
			if _, err := exec.LookPath(c[0]); err == nil {
				found = c[0]
				break
			}
		}
		code = append(code, map[string]any{"name": s.Name, "lang": s.Lang, "installed": found != "", "command": found})
	}
	return map[string]any{"mcp": mcp, "skills": skills, "hooks": hooks, "guides": guides, "plugins": plugins, "commands": commands,
		"agents": agents, "memory": memory, "code": code, "untrusted": m.o.Untrusted, "dirs": map[string]any{
			"plugins": config.PluginsDir(), "skills": config.SkillsDir(), "commands": config.Path("commands"), "agents": config.Path("agents"),
			"project_plugins": config.ProjectPluginsDir(m.o.Root)}}
}

// names are the names of a list, as name gives them.
func names[T any](list []T, name func(T) string) []string {
	out := []string{}
	for _, v := range list {
		out = append(out, name(v))
	}
	return out
}

// nonNil is a list as JSON shows it: [] for none.
func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}
	return list
}

// deskMemory is desktop.memory: a memory note added (args add, value
// {text}), changed (change, name: its id, value {text}) or deleted (delete,
// name), as /memory does it, said in the conversation the same way.
func (m *model) deskMemory(c rcCmdMsg, res *rcResult) tea.Cmd {
	if m.o.MemDir == "" {
		return res.refuse("This session keeps no memory notes.")
	}
	var v struct {
		Text string `json:"text"`
	}
	json.Unmarshal(c.Value, &v)
	id := strings.TrimSpace(c.Name)
	var err error
	var said string
	switch strings.TrimSpace(c.Args) {
	case "add":
		_, err = tools.SaveMemoryNote(m.o.MemDir, v.Text)
		said = "Memory saved: "
	case "change":
		_, err = tools.UpdateMemoryNote(m.o.MemDir, id, v.Text)
		said = "Memory changed: "
	case "delete":
		for _, n := range tools.MemoryNotes(m.o.MemDir) {
			if n.ID == id {
				v.Text = n.Text
			}
		}
		_, err = tools.DeleteMemoryNote(m.o.MemDir, id)
		said = "Memory deleted: "
	default:
		return res.refuse("desktop.memory takes add, change or delete.")
	}
	if err != nil {
		return res.refuse("Cannot do it: " + err.Error())
	}
	res.result = map[string]any{"memory": m.deskExtensions()["memory"]}
	return m.memoryChanged(said + truncate(strings.TrimSpace(v.Text), 80))
}
