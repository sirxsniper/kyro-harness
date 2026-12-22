package config

import (
	"errors"
	"path/filepath"
	"strings"
)

// MCPServer is one of the user's MCP servers: a command Kyro starts and talks
// to over stdin and stdout, or the URL of a Streamable HTTP server.
type MCPServer struct {
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	// ClientID is Kyro's id at the server's sign-in server, for one that does
	// not give ids out by itself.
	ClientID string `json:"client_id,omitempty"`
	Enabled  *bool  `json:"enabled,omitempty"` // missing = on
}

// IsEnabled reports whether the server should be connected.
func (s MCPServer) IsEnabled() bool { return s.Enabled == nil || *s.Enabled }

// Hook is one command run on an event. Match is a tool name or a glob such
// as "github__*" ("" = every tool); several can be given as "edit|write_file".
type Hook struct {
	Match   string `json:"match,omitempty"`
	Command string `json:"command"`
	// Plugin and Dir are set for a hook that came from a plugin: its name
	// and folder (the hook gets the folder as $KYRO_PLUGIN_DIR). Never saved.
	Plugin string `json:"-"`
	Dir    string `json:"-"`
}

// Hooks are the commands run around tool calls and turns.
type Hooks struct {
	PreTool      []Hook `json:"pre_tool,omitempty"`
	PostTool     []Hook `json:"post_tool,omitempty"`
	SessionStart []Hook `json:"session_start,omitempty"`
	UserPrompt   []Hook `json:"user_prompt,omitempty"`
	Stop         []Hook `json:"stop,omitempty"`
	ToolFailed   []Hook `json:"tool_failed,omitempty"`
	AgentEnd     []Hook `json:"agent_end,omitempty"`
	PreCompact   []Hook `json:"pre_compact,omitempty"`
	Attention    []Hook `json:"attention,omitempty"`
	SessionEnd   []Hook `json:"session_end,omitempty"`
}

// HookEvent is one event and its hooks.
type HookEvent struct {
	Event string
	List  []Hook
	Tool  bool // Match picks the tools it runs for
}

// Events lists every event with its hooks, in the order they are shown.
func (h Hooks) Events() []HookEvent {
	return []HookEvent{
		{"pre_tool", h.PreTool, true},
		{"post_tool", h.PostTool, true},
		{"tool_failed", h.ToolFailed, true},
		{"session_start", h.SessionStart, false},
		{"user_prompt", h.UserPrompt, false},
		{"pre_compact", h.PreCompact, false},
		{"agent_end", h.AgentEnd, false},
		{"stop", h.Stop, false},
		{"attention", h.Attention, false},
		{"session_end", h.SessionEnd, false},
	}
}

// Count is how many hooks there are.
func (h Hooks) Count() int {
	n := 0
	for _, e := range h.Events() {
		n += len(e.List)
	}
	return n
}

// Append adds o's hooks after h's.
func (h Hooks) Append(o Hooks) Hooks {
	return Hooks{
		PreTool:      append(append([]Hook(nil), h.PreTool...), o.PreTool...),
		PostTool:     append(append([]Hook(nil), h.PostTool...), o.PostTool...),
		SessionStart: append(append([]Hook(nil), h.SessionStart...), o.SessionStart...),
		UserPrompt:   append(append([]Hook(nil), h.UserPrompt...), o.UserPrompt...),
		Stop:         append(append([]Hook(nil), h.Stop...), o.Stop...),
		ToolFailed:   append(append([]Hook(nil), h.ToolFailed...), o.ToolFailed...),
		AgentEnd:     append(append([]Hook(nil), h.AgentEnd...), o.AgentEnd...),
		PreCompact:   append(append([]Hook(nil), h.PreCompact...), o.PreCompact...),
		Attention:    append(append([]Hook(nil), h.Attention...), o.Attention...),
		SessionEnd:   append(append([]Hook(nil), h.SessionEnd...), o.SessionEnd...),
	}
}

// ProjectExtensions reads the MCP servers and hooks of a project from
// .kyro/settings.json and .kyro/settings.local.json; the local file wins for
// a server of the same name and its hooks run after the others. A file that
// cannot be read is left out and named in the error, for the caller to show.
// Only call it for a trusted folder.
func ProjectExtensions(root string) (map[string]MCPServer, Hooks, error) {
	servers := map[string]MCPServer{}
	var hooks Hooks
	var errs []error
	for _, f := range projectFiles {
		var p struct {
			MCPServers map[string]MCPServer `json:"mcp_servers"`
			Hooks      Hooks                `json:"hooks"`
		}
		ok, err := readProjectFile(root, f, &p)
		if err != nil {
			errs = append(errs, err)
		}
		if !ok {
			continue
		}
		for k, v := range p.MCPServers {
			servers[k] = v
		}
		hooks = hooks.Append(p.Hooks)
	}
	return servers, hooks, errors.Join(errs...)
}

// SkillsDir is the folder of the user's own skills.
func SkillsDir() string { return Path("skills") }

// GuidesDir is the folder of the user's guides.
func GuidesDir() string { return Path("guides") }

// PluginsDir is the folder of the user's plugins.
func PluginsDir() string { return Path("plugins") }

// ProjectPluginsDir is the folder of a project's plugins.
func ProjectPluginsDir(root string) string { return filepath.Join(root, ".kyro", "plugins") }

// PluginDisabled reports whether the plugin called name is turned off.
func (s *Settings) PluginDisabled(name string) bool {
	for _, n := range s.PluginsDisabled {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// SetPluginEnabled turns a plugin on or off; it reports whether anything
// changed.
func (s *Settings) SetPluginEnabled(name string, on bool) bool {
	if on != s.PluginDisabled(name) {
		return false
	}
	if !on {
		s.PluginsDisabled = append(s.PluginsDisabled, name)
		return true
	}
	var keep []string
	for _, n := range s.PluginsDisabled {
		if !strings.EqualFold(n, name) {
			keep = append(keep, n)
		}
	}
	s.PluginsDisabled = keep
	return true
}
