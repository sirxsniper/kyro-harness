package tui

import (
	"cmp"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// desktop.config: the settings Kyro keeps in settings.json that have no
// row of their own in /settings (the terminal sets them in the file), for
// Kyro Desktop's Settings window: read them (args "get"), set one (args
// "set", name, value), or read how a permission pattern reads (args
// "describe"). A change is saved as /settings saves (merged with the file)
// and used at once where the session can (a goal's turns, codemode, the
// formatters); hooks, rules and other tools' skill folders are loaded by a
// reload, which the window runs; MCP tools in the model's list apply from
// the next start. The skills turned off (skills_disabled, a list of names)
// are loaded again here at once when Kyro is idle, else when it finishes,
// and new conversations list the change; the memory switches (memory,
// memory_auto: true or false) apply at once and change no prompt. Only
// Kyro Desktop's window sends it (deskCommand).

// deskHookEvents are the events a hook can run on, in the order Settings
// shows them (config.Hooks.Events).
var deskHookEvents = []string{"session_start", "user_prompt", "pre_tool", "post_tool", "tool_failed", "pre_compact", "agent_end", "attention", "stop", "session_end"}

// deskConfigNow is the result of desktop.config get (and of every set).
func (m *model) deskConfigNow() map[string]any {
	s := m.o.Settings
	mins, pct := s.IdleCompact()
	goal := 20
	if s.GoalTurns != nil {
		goal = max(*s.GoalTurns, 0)
	}
	if m.a != nil {
		goal = m.a.GoalTurns()
	}
	formatters := map[string]string{}
	for k, v := range s.Formatters {
		formatters[k] = v
	}
	other := []any{}
	for _, d := range s.OtherSkills {
		other = append(other, map[string]any{"path": d, "skills": m.otherSkillCount(d)})
	}
	hooks := []any{}
	for _, ev := range s.Hooks.Events() {
		for i, h := range ev.List {
			hooks = append(hooks, map[string]any{"event": ev.Event, "index": i, "match": h.Match, "command": h.Command})
		}
	}
	return map[string]any{
		"goal_turns":           goal,
		"codemode":             s.Codemode,
		"format":               s.FormatAfterEdit,
		"formatters":           formatters,
		"mcp_tools":            cmp.Or(s.MCPTools, "auto"),
		"other_skills":         other,
		"skills_disabled":      nonNil(s.SkillsDisabled),
		"memory":               s.MemoryOn(),
		"memory_auto":          s.MemoryAutoOn(),
		"hooks":                hooks,
		"idle_compact_minutes": mins,
		"idle_compact_percent": pct,
		"device":               DeviceName(),
	}
}

// otherSkillCount is how many skills this session loaded from one of the
// other_skills folders (their source names the folder, "~" expanded); -1
// when the folder is no folder Kyro can read skills from.
func (m *model) otherSkillCount(dir string) int {
	srcs := ext.OtherSkillSources([]string{dir})
	if len(srcs) == 0 || m.o.Ext == nil {
		return -1
	}
	n := 0
	for _, sk := range m.o.Ext.Skills.List() {
		if strings.EqualFold(filepath.Clean(sk.Source), filepath.Clean(srcs[0].Source)) {
			n++
		}
	}
	return n
}

// deskConfig runs desktop.config.
func (m *model) deskConfig(c rcCmdMsg, res *rcResult) tea.Cmd {
	s := m.o.Settings
	switch strings.TrimSpace(c.Args) {
	case "", "get":
		res.result = m.deskConfigNow()
		return nil
	case "describe":
		var p string
		json.Unmarshal(c.Value, &p)
		if p = strings.TrimSpace(p); p == "" {
			res.result = map[string]any{"reads": ""}
			return nil
		}
		res.result = map[string]any{"reads": permission.Describe(p)}
		return nil
	case "set":
	default:
		return res.refuse("desktop.config takes get, set or describe.")
	}
	var said string
	switch strings.TrimSpace(c.Name) {
	case "goal_turns":
		var n int
		if err := json.Unmarshal(c.Value, &n); err != nil || n < 0 || n > 1000 {
			return res.refuse("The goal turn limit is a whole number from 0 to 1000.")
		}
		s.GoalTurns = &n
		m.a.SetGoalTurns(n)
		said = fmt.Sprintf("Goal turn limit: %d automatic turns.", n)
		if n == 0 {
			said = "Goal turn limit: 0, Kyro never starts a turn for a goal by itself."
		}
	case "codemode":
		var on bool
		if err := json.Unmarshal(c.Value, &on); err != nil {
			return res.refuse("Codemode is on or off.")
		}
		s.Codemode = on
		m.a.SetCodemode(on)
		said = "Codemode: " + onOff(on) + "."
	case "formatters":
		var f map[string]string
		if err := json.Unmarshal(c.Value, &f); err != nil {
			return res.refuse("Your own formatters are file endings with their commands.")
		}
		clean := map[string]string{}
		for ext, cmd := range f {
			ext, cmd = strings.ToLower(strings.TrimSpace(ext)), strings.TrimSpace(cmd)
			if ext == "" && cmd == "" {
				continue
			}
			if !strings.HasPrefix(ext, ".") || len(ext) < 2 || strings.ContainsAny(ext, " /\\") {
				return res.refuse("A formatter's file ending starts with a dot, like .py.")
			}
			if cmd == "" {
				return res.refuse("The formatter for " + ext + " needs a command, like black -q {file}.")
			}
			clean[ext] = cmd
		}
		if len(clean) == 0 {
			clean = nil
		}
		s.Formatters = clean
		m.a.SetFormat(s.FormatAfterEdit, s.Formatters)
		said = fmt.Sprintf("Your own formatters: %s.", plural(len(clean), "file ending"))
		if len(clean) == 0 {
			said = "Your own formatters: none; the project's own formatter runs."
		}
	case "mcp_tools":
		var v string
		json.Unmarshal(c.Value, &v)
		if !slices.Contains([]string{"auto", "direct", "on_demand"}, v) {
			return res.refuse("MCP tools in the model's list are auto, direct or on_demand.")
		}
		if v == "auto" {
			v = ""
		}
		s.MCPTools = v
		said = "MCP tools in the model's list: " + map[string]string{"": "automatic", "direct": "listed", "on_demand": "on demand"}[v] + " (applies from the next start)."
	case "other_skills":
		var l []string
		if err := json.Unmarshal(c.Value, &l); err != nil {
			return res.refuse("Other tools' skill folders are a list of folders.")
		}
		var keep []string
		for _, d := range l {
			if d = strings.TrimSpace(d); d != "" && !slices.Contains(keep, d) {
				keep = append(keep, d)
			}
		}
		s.OtherSkills = keep
		said = fmt.Sprintf("Other tools' skill folders: %s.", plural(len(keep), "folder"))
		if len(keep) == 0 {
			said = "Other tools' skill folders: none."
		}
	case "skills_disabled":
		var l []string
		if err := json.Unmarshal(c.Value, &l); err != nil {
			return res.refuse("The skills turned off are a list of skill names.")
		}
		s.SkillsDisabled = nil
		for _, n := range l {
			if n = strings.TrimSpace(n); n != "" {
				s.SetSkillEnabled(n, false)
			}
		}
		said = fmt.Sprintf("Skills turned off: %s. New conversations use the change.", plural(len(s.SkillsDisabled), "skill"))
		if len(s.SkillsDisabled) == 0 {
			said = "Skills turned off: none. New conversations use the change."
		}
		if err := s.Save(); err != nil {
			return res.refuse("Could not save: " + err.Error())
		}
		// Loaded again at once when Kyro is idle, else once it finishes.
		if m.running {
			m.skillsWait = true
			said += " It applies when Kyro finishes."
		} else if err := m.reloadSkillsNow(); err != nil {
			said += " It could not be loaded yet: " + err.Error()
		}
		res.said(said, "ok")
		res.result = m.deskConfigNow()
		return nil
	case "memory", "memory_auto":
		var on bool
		if err := json.Unmarshal(c.Value, &on); err != nil {
			return res.refuse("Memory and automatic saving are on or off.")
		}
		auto := c.Name == "memory_auto"
		if auto {
			s.MemoryAuto = map[bool]string{true: "", false: "off"}[on]
			said = "Automatic saving: " + onOff(on) + "."
		} else {
			s.Memory = map[bool]string{true: "", false: "off"}[on]
			said = "Memory: " + onOff(on) + "."
		}
	case "hook_add", "hook_remove":
		var h struct {
			Event   string `json:"event"`
			Match   string `json:"match"`
			Command string `json:"command"`
			Index   int    `json:"index"`
		}
		if err := json.Unmarshal(c.Value, &h); err != nil || !slices.Contains(deskHookEvents, h.Event) {
			return res.refuse("A hook needs one of the ten events.")
		}
		list := hookList(&s.Hooks, h.Event)
		if c.Name == "hook_add" {
			h.Command, h.Match = strings.TrimSpace(h.Command), strings.TrimSpace(h.Match)
			if h.Command == "" {
				return res.refuse("A hook needs the command it runs.")
			}
			if h.Match != "" && !slices.Contains([]string{"pre_tool", "post_tool", "tool_failed"}, h.Event) {
				return res.refuse("Only the tool events pick tools with a match.")
			}
			*list = append(*list, config.Hook{Match: h.Match, Command: h.Command})
			said = "Hook added. Reload extensions to run it in this session."
		} else {
			if h.Index < 0 || h.Index >= len(*list) {
				return res.refuse("That hook is not in your settings.")
			}
			*list = slices.Delete(*list, h.Index, h.Index+1)
			said = "Hook removed. Reload extensions to stop it in this session."
		}
	case "rule_add":
		var r struct {
			Pattern string `json:"pattern"`
			Effect  string `json:"effect"`
			Scope   string `json:"scope"`
		}
		json.Unmarshal(c.Value, &r)
		r.Pattern = strings.TrimSpace(r.Pattern)
		if r.Pattern == "" {
			return res.refuse("A rule needs a pattern, like Bash(git push:*) or Edit(src/**).")
		}
		if r.Effect != "allow" && r.Effect != "ask" && r.Effect != "deny" {
			return res.refuse("A rule allows, asks or denies.")
		}
		if r.Scope == "project" {
			if m.o.Root == "" {
				return res.refuse("This session has no project to keep the rule in.")
			}
			if err := config.AddProjectRule(m.o.Root, false, r.Effect, r.Pattern); err != nil {
				return res.refuse("Could not save the rule: " + err.Error())
			}
			res.said("Rule saved for this project on this computer: "+r.Effect+" "+permission.Describe(r.Pattern)+". Reload extensions to use it in this session.", "ok")
			res.result = m.deskConfigNow()
			return nil
		}
		list := map[string]*[]string{"allow": &s.Permissions.Allow, "ask": &s.Permissions.Ask, "deny": &s.Permissions.Deny}[r.Effect]
		if !slices.Contains(*list, r.Pattern) {
			*list = append(*list, r.Pattern)
		}
		said = "Rule saved for every project: " + r.Effect + " " + permission.Describe(r.Pattern) + ". Reload extensions to use it in this session."
	default:
		return res.refuse("Kyro Desktop has no setting " + c.Name + " to set here.")
	}
	if err := s.Save(); err != nil {
		return res.refuse("Could not save: " + err.Error())
	}
	res.said(said, "ok")
	res.result = m.deskConfigNow()
	return nil
}

// hookList is the user's list of hooks for one event.
func hookList(h *config.Hooks, event string) *[]config.Hook {
	switch event {
	case "session_start":
		return &h.SessionStart
	case "user_prompt":
		return &h.UserPrompt
	case "pre_tool":
		return &h.PreTool
	case "post_tool":
		return &h.PostTool
	case "tool_failed":
		return &h.ToolFailed
	case "pre_compact":
		return &h.PreCompact
	case "agent_end":
		return &h.AgentEnd
	case "attention":
		return &h.Attention
	case "stop":
		return &h.Stop
	}
	return &h.SessionEnd
}
