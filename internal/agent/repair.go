package agent

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A local model's tool calls are mostly right but not always well formed.
// These fix the common slips instead of failing the call: arguments in
// a code fence or sent as a JSON string, raw line breaks inside strings,
// trailing commas, values of the wrong type, a familiar name for a tool or
// an argument.

var reTrailingComma = regexp.MustCompile(`,(\s*[}\]])`)

// mendInputs puts into each call the arguments it runs with, for a server
// that takes a call's arguments back only as a JSON object (Anthropic). An
// input streamed as it is written can be JSON the model got wrong, which
// would go back as {} after the call ran with what Kyro made of it: the
// model would see a call it never made. Arguments Kyro can mend are written
// out as the object that runs; others stay as they came, and the call is
// not run (execTool answers it with what came).
func mendInputs(calls []provider.ToolCall) {
	for i := range calls {
		args := calls[i].Function.Arguments
		var m map[string]any
		if strings.TrimSpace(args) == "" || json.Unmarshal([]byte(args), &m) == nil && m != nil {
			continue
		}
		fixed, ok := repairArgs(args)
		if !ok {
			continue
		}
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if enc.Encode(fixed) == nil {
			calls[i].Function.Arguments = strings.TrimSpace(b.String())
		}
	}
}

// invalidInput is arguments that are not JSON as the Messages API advises
// they go back to the model: the text that came, as a JSON string.
func invalidInput(args string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.Encode(map[string]string{"INVALID_JSON": args})
	return strings.TrimSpace(b.String())
}

// repairArgs parses arguments that are not valid JSON as they stand.
func repairArgs(s string) (map[string]any, bool) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(strings.TrimPrefix(s, "```json"), "```")
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	try := func(x string) (map[string]any, bool) {
		var m map[string]any
		if json.Unmarshal([]byte(x), &m) == nil && m != nil {
			return m, true
		}
		return nil, false
	}
	if m, ok := try(s); ok {
		return m, true
	}
	if strings.HasPrefix(s, `"`) { // the object sent as a JSON string
		var inner string
		if json.Unmarshal([]byte(s), &inner) == nil {
			if m, ok := repairArgs(inner); ok {
				return m, true
			}
		}
	}
	fixed := reTrailingComma.ReplaceAllString(escapeRaw(s), "$1")
	return try(fixed)
}

// escapeRaw escapes raw control characters inside JSON strings.
func escapeRaw(s string) string {
	var b strings.Builder
	in, esc := false, false
	for _, r := range s {
		switch {
		case esc:
			esc = false
		case r == '\\' && in:
			esc = true
		case r == '"':
			in = !in
		case in && r == '\n':
			b.WriteString(`\n`)
			continue
		case in && r == '\r':
			b.WriteString(`\r`)
			continue
		case in && r == '\t':
			b.WriteString(`\t`)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// toolAliases are names models know from other tools, for the tool here
// that does the same.
var toolAliases = map[string]string{
	"bash": "run_shell_command", "shell": "run_shell_command", "sh": "run_shell_command", "terminal": "run_shell_command",
	"run_command": "run_shell_command", "execute_command": "run_shell_command", "exec": "run_shell_command",
	"read": "read_file", "cat": "read_file", "view": "read_file", "open_file": "read_file",
	"write": "write_file", "create_file": "write_file", "write_to_file": "write_file",
	"edit_file": "edit", "str_replace": "edit", "str_replace_editor": "edit", "replace": "edit", "multiedit": "edit", "multi_edit": "edit",
	"grep": "grep_search", "search": "grep_search", "rg": "grep_search", "search_files": "grep_search",
	"find": "glob", "find_files": "glob", "repomap": "repo_map",
	"fetch": "web_fetch", "webfetch": "web_fetch", "websearch": "web_search", "search_web": "web_search",
	"todowrite": "todo_write", "todo": "todo_write",
	"task": "agent", "subagent": "agent",
	// Names from the tools imported skills were written for (Claude Code's,
	// pi's), and Kyro's own old one.
	"askuserquestion": "ask_user", "ask_user_question": "ask_user",
	"ls": "glob", "list_dir": "glob", "notebookedit": "edit", "powershell": "run_shell_command",
	"skill": "skill", "save_memory": "memory", "memory_search": "memory", "remember": "memory",
	"browser_screenshot": "screenshot", "browser_eval": "browser", "browser_console": "browser",
}

// toolAlias finds the tool a familiar name means, if it is here.
func toolAlias(name string, has func(string) bool) (string, bool) {
	k := strings.ToLower(strings.TrimSpace(name))
	if has(k) {
		return k, true
	}
	if t, ok := toolAliases[k]; ok && has(t) {
		return t, true
	}
	return "", false
}

// ToolNames are the built-in tools a permission rule may name, Kyro
// Cloud's included (listed only while it is on, but a rule may name them
// whenever: --deny make_song keeps it off). mcp_call is not one: a call of
// it is judged as the MCP tool it names.
func ToolNames() []string {
	names := []string{"skill", "mcp_search", "codemode"}
	for _, t := range tools.All() {
		names = append(names, t.Name())
	}
	return append(names, cloud.Names...)
}

// ToolNamed is the built-in tool a familiar name means: Bash is
// run_shell_command.
func ToolNamed(name string) (string, bool) {
	return toolAlias(name, func(n string) bool { return slices.Contains(ToolNames(), n) })
}

// argAliases are argument names models use for the ones here.
var argAliases = map[string][]string{
	"file_path":     {"path", "filePath", "file", "filename", "file_name"},
	"old_string":    {"old_str", "oldString", "old_text"},
	"new_string":    {"new_str", "newString", "new_text"},
	"command":       {"cmd"},
	"directory":     {"cwd", "workdir", "working_directory", "dir"},
	"is_background": {"run_in_background", "background"},
	"content":       {"contents", "file_text"},
	"code":          {"script"},
}

// repeatedList reads a list sent as the same parameter written several
// times over, which arrives as one string: its lists joined by
// "</parameter><parameter=key>" lines, from a call written as text in the
// XML tool-call format, or inside tool_calls, as a server's parser can
// deliver it. Each part must be a JSON list; the lists are joined in order.
// Only the arguments the call runs with are mended: the reply goes back to
// the server as it came. Anthropic's calls are never text: there such a
// string is what the model meant.
func repeatedList(s, key string) ([]any, bool) {
	sep := "\n</parameter>\n<parameter=" + key + ">\n"
	if !strings.Contains(s, sep) {
		return nil, false
	}
	out := []any{}
	for _, part := range strings.Split(s, sep) {
		var a []any
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "[") || json.Unmarshal([]byte(part), &a) != nil {
			return nil, false
		}
		out = append(out, a...)
	}
	return out, true
}

// fitArgs renames familiar argument names to the declared ones and turns
// values of the wrong type into the declared type: "3" for a number, "true"
// for a boolean, a list or an object sent as JSON text, and from a server
// whose replies can carry calls written as text (textCalls), a list written
// as the same parameter several times over. It says whether it changed
// anything.
func fitArgs(args map[string]any, schema map[string]any, textCalls bool) bool {
	props, _ := schema["properties"].(map[string]any)
	if props == nil {
		return false
	}
	changed := false
	for want, alts := range argAliases {
		if _, declared := props[want]; !declared {
			continue
		}
		if _, has := args[want]; has {
			continue
		}
		for _, alt := range alts {
			if _, declared := props[alt]; declared {
				continue
			}
			if v, ok := args[alt]; ok {
				args[want] = v
				delete(args, alt)
				changed = true
				break
			}
		}
	}
	for k, v := range args {
		p, _ := props[k].(map[string]any)
		typ, _ := p["type"].(string)
		s, isStr := v.(string)
		if !isStr {
			continue
		}
		t := strings.TrimSpace(s)
		switch typ {
		case "integer", "number":
			if f, err := strconv.ParseFloat(t, 64); err == nil {
				args[k] = f
				changed = true
			}
		case "boolean":
			if b, err := strconv.ParseBool(t); err == nil {
				args[k] = b
				changed = true
			}
		case "array":
			var a []any
			if strings.HasPrefix(t, "[") && json.Unmarshal([]byte(t), &a) == nil {
				args[k] = a
				changed = true
			} else if a, ok := repeatedList(t, k); ok && textCalls {
				args[k] = a
				changed = true
			}
		case "object":
			var o map[string]any
			if strings.HasPrefix(t, "{") && json.Unmarshal([]byte(t), &o) == nil {
				args[k] = o
				changed = true
			}
		}
	}
	return changed
}

// textArgs turns a number or a boolean sent for an argument whose schema
// says only string into its text, as the tools read it: a pattern of 404
// searches for "404". It goes by the schema a call is checked against, so
// an MCP argument that also takes a number keeps it. It says whether it
// changed anything.
func textArgs(args map[string]any, schema map[string]any) bool {
	props, _ := schema["properties"].(map[string]any)
	changed := false
	for k, v := range args {
		p, _ := props[k].(map[string]any)
		if typ, _ := p["type"].(string); typ != "string" {
			continue
		}
		switch v.(type) {
		case float64, bool:
			args[k] = fmt.Sprint(v)
			changed = true
		}
	}
	return changed
}
