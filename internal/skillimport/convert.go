package skillimport

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Conversion (§3.6): skills stay byte for byte; commands, agents, MCP
// servers and hooks are written in Kyro's form, the originals kept beside
// the bundle for updates.

// converted is one file written in Kyro's form.
type converted struct {
	name string // the command's or the agent's name
	from string // the upstream file, relative to the plugin's folder
	text string // the file Kyro writes
	desc string
	note string // what changed, for the preview ("" none)
}

// builtinCommand reports one of Kyro's own commands, which an imported one
// does not replace (it is named <bundle>-<name> instead).
func builtinCommand(name string) bool {
	_, ok := commands.Load("", "")[name]
	return ok
}

// claudeArgs is how a Claude command counts its arguments: claude0 ($0 is
// the first, today's rule) when it uses $0 or $ARGUMENTS[, claude1 (older
// commands, $1 the first) when it uses $1…$9, else claude0.
func claudeArgs(body string) string {
	one := false
	for i := 0; i+1 < len(body); i++ {
		if body[i] != '$' || i > 0 && argStop(body[i-1]) {
			continue
		}
		switch c := body[i+1]; {
		case c == '0':
			return "claude0"
		case c >= '1' && c <= '9':
			one = true
		case strings.HasPrefix(body[i:], "$ARGUMENTS["):
			return "claude0"
		}
	}
	if one {
		return "claude1"
	}
	return "claude0"
}

// argStop: after one of these a $ is part of other text ($B$2, a$1, \$).
func argStop(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '$' || c == '\\' || c == '_'
}

// convertCommand writes a Claude Code command (or a pi prompt, pi true) as a
// Kyro command: description, argument-hint as usage, args: for its
// arguments; allowed-tools, model and effort are dropped (Kyro never
// pre-approves tools).
func convertCommand(root string, f Found, pi bool, bundle string) converted {
	b, _ := readCapped(filepath.Join(root, filepath.FromSlash(f.File)), 1<<20)
	front, body := frontMatter(b)
	name := f.Name
	var notes []string
	if builtinCommand(name) {
		name = bundle + "-" + name
		notes = append(notes, "named /"+name+", as /"+f.Name+" is Kyro's own")
	}
	args := "pi"
	if !pi {
		args = claudeArgs(body)
		body = strings.ReplaceAll(body, "${CLAUDE_PLUGIN_ROOT}", "${"+ext.PluginDirVar+"}")
		if args == "claude1" {
			notes = append(notes, "arguments counted from $1, as older Claude commands did")
		}
		if t := strings.TrimSpace(front["allowed-tools"]); t != "" {
			notes = append(notes, "allowed-tools ("+t+") dropped: Kyro never pre-approves tools")
		}
		if m := strings.TrimSpace(front["model"]); m != "" {
			notes = append(notes, "model "+m+" dropped")
		}
	}
	desc := oneLine(front["description"])
	if desc == "" {
		desc = f.Description
	}
	var fm strings.Builder
	fm.WriteString("---\n")
	if desc != "" {
		fm.WriteString("description: " + cutLine(desc, 300) + "\n")
	}
	if u := oneLine(rawFront(b, "argument-hint")); u != "" {
		fm.WriteString("usage: " + u + "\n")
	}
	fm.WriteString("args: " + args + "\n---\n")
	body = strings.TrimLeft(body, "\n")
	if strings.TrimSpace(body) == "" {
		body = desc + "\n"
	}
	return converted{name: name, from: f.File, text: fm.String() + body, desc: desc, note: strings.Join(notes, "; ")}
}

// agentToolMap maps other apps' tool names to Kyro's; "" is a tool a Kyro
// agent cannot have (it is dropped with a line).
var agentToolMap = map[string]string{
	"read": "read_file", "write": "write_file", "edit": "edit", "multiedit": "edit", "notebookedit": "edit",
	"bash": "run_shell_command", "powershell": "run_shell_command", "glob": "glob", "grep": "grep_search", "ls": "glob", "find": "glob",
	"webfetch": "web_fetch", "websearch": "web_search", "todowrite": "todo_write", "skill": "skill",
	"task": "", "agent": "", "askuserquestion": "",
}

// convertAgent writes a Claude Code (or pi) agent as a Kyro agent: its name
// one lower-case word, its description on one line, its tools mapped
// (unknown ones dropped with a line), maxTurns as max_steps; model, color,
// effort, memory, isolation, background and skills are dropped.
func convertAgent(root string, f Found) converted {
	b, _ := readCapped(filepath.Join(root, filepath.FromSlash(f.File)), 1<<20)
	front, body := frontMatter(b)
	var notes, tools, dropped []string
	for _, t := range strings.FieldsFunc(front["tools"], func(r rune) bool { return r == ',' || r == ' ' }) {
		t = strings.Trim(strings.TrimSpace(t), `"'[]`)
		if t == "" || t == "*" {
			continue
		}
		key := strings.ToLower(t)
		if i := strings.IndexByte(key, '('); i >= 0 {
			key = key[:i]
		}
		if mapped, ok := agentToolMap[key]; ok {
			if mapped != "" {
				tools = append(tools, mapped)
			} else {
				dropped = append(dropped, t)
			}
			continue
		}
		dropped = append(dropped, t)
	}
	if len(dropped) > 0 {
		notes = append(notes, "tools Kyro's agents do not have dropped: "+strings.Join(dropped, ", "))
	}
	for _, k := range []string{"model", "color", "effort", "memory", "isolation", "background", "skills", "thinking", "advertise", "aliases", "systemPromptMode"} {
		if v := strings.TrimSpace(front[k]); v != "" {
			notes = append(notes, k+" dropped")
		}
	}
	desc := cutLine(ext.PromptLine(f.Description), 500)
	if desc == "" {
		desc = "An agent imported with " + f.Name
	}
	var fm strings.Builder
	fm.WriteString("---\nname: " + f.Name + "\ndescription: " + desc + "\n")
	if len(tools) > 0 {
		fm.WriteString("tools: " + strings.Join(uniq(tools), ", ") + "\n")
	}
	if n, err := strconv.Atoi(strings.TrimSpace(front["maxTurns"])); err == nil && n > 0 {
		fm.WriteString("max_steps: " + strconv.Itoa(min(n, 200)) + "\n")
	}
	fm.WriteString("---\n")
	body = strings.TrimLeft(body, "\n")
	if strings.TrimSpace(body) == "" {
		body = desc + "\n"
	}
	return converted{name: f.Name, from: f.File, text: fm.String() + body, desc: desc, note: strings.Join(notes, "; ")}
}

var (
	reCredential = regexp.MustCompile(`\$\{credential:([^}]+)\}`)
	reUserConfig = regexp.MustCompile(`\$\{user_config\.([A-Za-z0-9_]+)\}`)
)

// convertServers writes MCP servers for plugin.json, off: values that look
// secret become ${NAME} (with a line saying to set NAME), Claude's and
// DeepSeek Harness's names for the plugin's folder and their credential
// references become Kyro's.
func convertServers(in map[string]config.MCPServer) (map[string]config.MCPServer, []string) {
	if len(in) == 0 {
		return nil, nil
	}
	off := false
	out := map[string]config.MCPServer{}
	var needs []string
	fix := func(v string) string {
		v = strings.ReplaceAll(v, "${CLAUDE_PLUGIN_ROOT}", "${"+ext.PluginDirVar+"}")
		v = reCredential.ReplaceAllStringFunc(v, func(m string) string {
			name := envName(reCredential.FindStringSubmatch(m)[1])
			needs = append(needs, "set "+name+" (a key the MCP server needs; never copied)")
			return "${" + name + "}"
		})
		v = reUserConfig.ReplaceAllStringFunc(v, func(m string) string {
			name := envName(reUserConfig.FindStringSubmatch(m)[1])
			needs = append(needs, "set "+name+" (a setting the plugin asks for)")
			return "${" + name + "}"
		})
		return v
	}
	for _, name := range sortedKeys(in) {
		s := in[name]
		s.Command = fix(s.Command)
		s.URL = fix(s.URL)
		var args []string
		for _, a := range s.Args {
			args = append(args, fix(a))
		}
		s.Args = args
		secret := func(k, v string) string {
			v = fix(v)
			if strings.Contains(v, "${") {
				return v
			}
			if ext.IsSecret(k, v) {
				n := envName(k)
				needs = append(needs, "set "+n+" (for the MCP server "+name+"; its value is not copied)")
				return "${" + n + "}"
			}
			return v
		}
		if len(s.Env) > 0 {
			env := map[string]string{}
			for k, v := range s.Env {
				env[k] = secret(k, v)
			}
			s.Env = env
		}
		if len(s.Headers) > 0 {
			h := map[string]string{}
			for k, v := range s.Headers {
				h[k] = secret(k, v)
			}
			s.Headers = h
		}
		s.Enabled = &off
		out[name] = s
	}
	sort.Strings(needs)
	return out, uniq(needs)
}

// envName is a name as an environment variable: upper case, letters,
// digits and _.
func envName(s string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(s) {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return strings.Trim(b.String(), "_")
}

// convertHooks writes Claude Code hooks as Kyro's: the event and the
// matcher mapped, the command kept (Kyro sets ${CLAUDE_PLUGIN_ROOT}); a hook
// of another type, of an event Kyro does not have, or with a matcher Kyro
// cannot match is not imported, said per hook.
func convertHooks(list []ClaudeHook) (config.Hooks, []string, []Skipped) {
	var h config.Hooks
	var lines []string
	var skipped []Skipped
	for _, ch := range list {
		label := ch.Event
		if ch.Matcher != "" {
			label += " " + ch.Matcher
		}
		if ch.Type != "" && ch.Type != "command" {
			skipped = append(skipped, Skipped{"the " + label + " hook (" + ch.Type + ")", "a kind of hook Kyro cannot run"})
			continue
		}
		if strings.TrimSpace(ch.Command) == "" {
			continue
		}
		event, ok := ext.ClaudeEvents[ch.Event]
		if !ok {
			skipped = append(skipped, Skipped{"the " + label + " hook", "a Claude Code hook event Kyro does not have"})
			continue
		}
		match := ""
		if event == ext.EventPreTool || event == ext.EventPostTool || event == ext.EventToolFailed {
			m, ok := ext.ClaudeMatcher(ch.Matcher)
			if !ok {
				skipped = append(skipped, Skipped{"the " + label + " hook", "matcher " + ch.Matcher + " has no Kyro form"})
				continue
			}
			match = m
		}
		hk := config.Hook{Match: match, Command: ch.Command}
		switch event {
		case ext.EventPreTool:
			h.PreTool = append(h.PreTool, hk)
		case ext.EventPostTool:
			h.PostTool = append(h.PostTool, hk)
		case ext.EventToolFailed:
			h.ToolFailed = append(h.ToolFailed, hk)
		case ext.EventUserPrompt:
			h.UserPrompt = append(h.UserPrompt, hk)
		case ext.EventStop:
			h.Stop = append(h.Stop, hk)
		case ext.EventAgentEnd:
			h.AgentEnd = append(h.AgentEnd, hk)
		case ext.EventSessionStart:
			h.SessionStart = append(h.SessionStart, hk)
		case ext.EventSessionEnd:
			h.SessionEnd = append(h.SessionEnd, hk)
		case ext.EventPreCompact:
			h.PreCompact = append(h.PreCompact, hk)
		case ext.EventAttention:
			h.Attention = append(h.Attention, hk)
		}
		where := event
		if match != "" {
			where += " " + match
		} else if event == ext.EventPreTool || event == ext.EventPostTool || event == ext.EventToolFailed {
			where += " every tool"
		}
		lines = append(lines, fmt.Sprintf("%s (Claude's %s): %s", where, label, commandLine(ch.Command)))
	}
	return h, lines, skipped
}

// HookLines describe hooks as "pre_tool run_shell_command: ./guard.sh".
func HookLines(h config.Hooks) []string {
	var out []string
	for _, e := range h.Events() {
		for _, hk := range e.List {
			line := e.Event
			if e.Tool {
				match := hk.Match
				if match == "" || match == "*" {
					match = "every tool"
				}
				line += " " + match
			}
			out = append(out, line+": "+commandLine(hk.Command))
		}
	}
	return out
}

// serverLines describe MCP servers: the command or url, and the names of
// the environment and headers (never their values).
func serverLines(servers map[string]config.MCPServer) []string {
	var out []string
	for _, name := range sortedKeys(servers) {
		s := servers[name]
		line := name + ": "
		if strings.TrimSpace(s.Command) != "" {
			line += commandLine(s.Command + " " + strings.Join(s.Args, " "))
		} else {
			line += commandLine(s.URL)
		}
		if len(s.Env) > 0 {
			line += " (env " + strings.Join(sortedKeys(s.Env), ", ") + ")"
		}
		if len(s.Headers) > 0 {
			line += " (headers " + strings.Join(sortedKeys(s.Headers), ", ") + ")"
		}
		out = append(out, line)
	}
	return out
}

// commandLine is a command as one line of a preview, each line break in
// it shown as ⏎: a command of several lines can never pass for lines of
// the preview of their own ("It adds instructions only…"). The command
// itself is kept as written.
func commandLine(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	return strings.NewReplacer("\n", " ⏎ ", "\r", " ⏎ ").Replace(s)
}

// ensureDir makes the folder a file goes in.
func ensureDir(p string) error { return os.MkdirAll(filepath.Dir(p), 0o755) }

// scrubCopy writes an upstream original (kept beside the bundle for
// updates) with its keys taken out, as the converted files have them: in a
// JSON file each value under "env" or "headers" that looks secret becomes
// ${NAME}, and any other text that looks like a key, a token or a password
// becomes [hidden]; in another file each such text becomes [hidden]. The
// preview says no value is copied, so none is, here either.
func scrubCopy(from, to string) error {
	b, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	out := tools.Hide(string(b))
	if strings.EqualFold(filepath.Ext(from), ".json") {
		dec := json.NewDecoder(bytes.NewReader(b))
		dec.UseNumber()
		var v any
		if dec.Decode(&v) == nil {
			if data, err := json.MarshalIndent(scrubJSON(v, ""), "", "  "); err == nil {
				out = string(data) + "\n"
			}
		}
	}
	return writeText(to, out)
}

// scrubJSON takes the keys out of a JSON value; under is the key it is the
// value of.
func scrubJSON(v any, under string) any {
	switch x := v.(type) {
	case map[string]any:
		secretKeys := strings.EqualFold(under, "env") || strings.EqualFold(under, "headers")
		for k, val := range x {
			if s, ok := val.(string); ok && secretKeys && !strings.Contains(s, "${") && ext.IsSecret(k, s) {
				x[k] = "${" + envName(k) + "}"
				continue
			}
			x[k] = scrubJSON(val, k)
		}
		return x
	case []any:
		for i, val := range x {
			x[i] = scrubJSON(val, under)
		}
		return x
	case string:
		return tools.Hide(x)
	}
	return v
}
