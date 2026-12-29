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
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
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
			skills = append(skills, m.deskSkillRow(s))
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
	memory := m.deskMemoryRows()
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

// deskSkillRow is one skill of desktop.extensions: its state as the
// settings have it now (on, off, user-only), what the loaded list says
// until it is loaded again (after_reload), and where it came from.
func (m *model) deskSkillRow(s ext.Skill) map[string]any {
	state := "on"
	off := s.Off
	if set := m.o.Settings; set != nil {
		off = set.SkillDisabled(s.Name)
	}
	switch {
	case off:
		state = "off"
	case s.UserOnly:
		state = "user-only"
	}
	row := map[string]any{"name": s.Name, "description": s.Description, "source": s.Source, "dir": s.Dir, "state": state,
		"bundle": s.Bundle, "origin": s.Origin, "from": s.From, "hidden": s.Hidden}
	if off != s.Off {
		row["after_reload"] = map[bool]string{true: "off", false: "on"}[off]
	}
	return row
}

// deskMemoryRows are the memory notes this session finds: yours and this
// project's, newest first, as /memory lists them.
func (m *model) deskMemoryRows() []any {
	out := []any{}
	st := m.o.Memory
	if st == nil {
		return out
	}
	for _, scope := range []memstore.Scope{memstore.User, memstore.Project} {
		for _, n := range st.Notes(scope, m.o.MemProject) {
			row := map[string]any{"id": memstore.Ref(n, m.o.MemProject), "text": n.Text, "saved": n.Saved.UnixMilli(), "scope": string(n.Scope),
				"kind": n.Kind, "subject": n.Subject}
			if !n.Updated.IsZero() {
				row["updated"] = n.Updated.UnixMilli()
			}
			if len(n.Hosts) > 0 {
				row["hosts"] = n.Hosts
			}
			out = append(out, row)
		}
	}
	return out
}

// deskMemory is desktop.memory: a memory note added (args add, value
// {text, scope ("user" or "project", the project's by default), kind,
// subject}), changed (change, name: its id, value {text}) or deleted
// (delete, name), as /memory does it, said in the conversation the same
// way. Ids are as desktop.extensions gives them (u-…, p-…; a bare id is
// this project's).
func (m *model) deskMemory(c rcCmdMsg, res *rcResult) tea.Cmd {
	st := m.o.Memory
	if st == nil {
		return res.refuse("This session keeps no memory.")
	}
	var v struct {
		Text    string `json:"text"`
		Scope   string `json:"scope"`
		Kind    string `json:"kind"`
		Subject string `json:"subject"`
	}
	json.Unmarshal(c.Value, &v)
	ref := strings.TrimSpace(c.Name)
	var err error
	var said string
	switch strings.TrimSpace(c.Args) {
	case "add":
		n := memstore.Note{Text: v.Text, Kind: v.Kind, Subject: v.Subject, Source: "user", Scope: memstore.Project, Project: m.o.MemProject}
		if v.Scope == string(memstore.User) {
			n.Scope, n.Project = memstore.User, ""
		}
		if n.Kind == "" {
			n.Kind = map[memstore.Scope]string{memstore.User: "user", memstore.Project: "project"}[n.Scope]
		}
		if n.Scope == memstore.Project {
			st.SetFolder(m.o.MemProject, config.ProjectFolder(m.o.Root))
		}
		_, err = st.Add(n)
		said = "Memory saved: "
	case "change":
		scope, slug, id, ok := memstore.ParseRef(ref, m.o.MemProject)
		if !ok || slug != m.o.MemProject && scope == memstore.Project {
			return res.refuse("There is no memory note " + ref + " here.")
		}
		text := v.Text
		_, _, err = st.Update(scope, slug, id, memstore.Patch{Text: &text})
		said = "Memory changed: "
	case "delete":
		scope, slug, id, ok := memstore.ParseRef(ref, m.o.MemProject)
		if !ok || slug != m.o.MemProject && scope == memstore.Project {
			return res.refuse("There is no memory note " + ref + " here.")
		}
		var gone memstore.Note
		gone, err = st.Forget(scope, slug, id)
		v.Text = gone.Text
		said = "Memory deleted: "
	default:
		return res.refuse("desktop.memory takes add, change or delete.")
	}
	if err != nil {
		return res.refuse("Cannot do it: " + memErr(err))
	}
	res.result = map[string]any{"memory": m.deskMemoryRows()}
	return m.memoryChanged(said + truncate(strings.TrimSpace(v.Text), 80))
}
