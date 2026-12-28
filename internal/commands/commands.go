// Package commands loads work commands (/plan, /review, …). Each is a
// Markdown instruction file with a small front matter. Files in plugins,
// ~/.kyro/commands/ and <project>/.kyro/commands/ replace or add to the
// built-in ones.
package commands

import (
	"embed"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

//go:embed builtin/*.md
var builtin embed.FS

// Command is one instruction file.
type Command struct {
	Name        string
	Description string
	Usage       string   // what to type after it, for the menu ("[plan name] · empty: the latest plan")
	Flow        string   // quick, tasks or workflow
	Tools       []string // allowed tools; empty = all. "run_shell_command:git" limits commands to that prefix
	Agent       string   // run as a subagent with this role
	Write       []string // the files it may write or edit (globs); empty = any
	Body        string
	Source      string // "built-in", "user", "project" or "plugin <name>"
	// Args is how the command reads positional arguments ($1, $0…): "pi"
	// (pi's prompts: $1 is the first, a missing one is ""), "claude0"
	// (Claude Code's commands: $0 is the first, a missing one stays as
	// written) or "claude1" (older Claude commands: $1 is the first). ""
	// for none: only $ARGUMENTS and $TARGET, so a body with awk '{print $1}'
	// stays as it is.
	Args string
	// Dir is the folder the command's file is in ("" for a built-in one).
	Dir string
}

// Dir is a folder of command files and the source shown for them, such as
// "plugin changelog".
type Dir struct{ Path, Source string }

// Load returns all commands: project files win over user files, which win
// over the commands of plugins, which win over the built-in ones. Among
// plugins a later one wins.
func Load(userDir, projectDir string, plugins ...Dir) map[string]*Command {
	out := map[string]*Command{}
	entries, _ := fs.ReadDir(builtin, "builtin")
	for _, e := range entries {
		b, _ := builtin.ReadFile("builtin/" + e.Name())
		if c := Parse(strings.TrimSuffix(e.Name(), ".md"), string(b)); c != nil {
			c.Source = "built-in"
			out[c.Name] = c
		}
	}
	dirs := append(append([]Dir(nil), plugins...), Dir{userDir, "user"}, Dir{projectDir, "project"})
	for _, d := range dirs {
		for _, c := range LoadDir(d.Path, d.Source) {
			out[c.Name] = c
		}
	}
	return out
}

// LoadDir reads the command files (<name>.md) of one folder, sorted by name.
func LoadDir(dir, source string) []*Command {
	if dir == "" {
		return nil
	}
	files, _ := os.ReadDir(dir)
	var out []*Command
	for _, f := range files {
		if f.IsDir() || !strings.HasSuffix(f.Name(), ".md") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, f.Name()))
		if err != nil {
			continue
		}
		if c := Parse(strings.TrimSuffix(f.Name(), ".md"), string(b)); c != nil {
			c.Source, c.Dir = source, dir
			out = append(out, c)
		}
	}
	return out
}

// Sorted lists commands by name.
func Sorted(m map[string]*Command) []*Command {
	var out []*Command
	for _, c := range m {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Parse reads one instruction file.
func Parse(name, text string) *Command {
	c := &Command{Name: name, Flow: "quick"}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if strings.HasPrefix(text, "---\n") {
		end := strings.Index(text[4:], "\n---")
		if end >= 0 {
			front := text[4 : 4+end]
			text = strings.TrimLeft(text[4+end+4:], "\n")
			for _, line := range strings.Split(front, "\n") {
				k, v, ok := strings.Cut(line, ":")
				if !ok {
					continue
				}
				k = strings.TrimSpace(k)
				v = strings.TrimSpace(v)
				if i := strings.Index(v, " #"); i >= 0 {
					v = strings.TrimSpace(v[:i])
				}
				switch k {
				case "description":
					c.Description = v
				case "usage":
					c.Usage = v
				case "flow":
					c.Flow = v
				case "agent":
					c.Agent = v
				case "tools":
					c.Tools = parseList(v)
				case "write":
					c.Write = parseList(v)
				case "args":
					switch v = strings.ToLower(strings.Trim(v, `"'`)); v {
					case "pi", "claude0", "claude1":
						c.Args = v
					}
				}
			}
		}
	}
	c.Body = strings.TrimSpace(text)
	if c.Body == "" {
		return nil
	}
	return c
}

func parseList(v string) []string {
	v = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(v, "["), "]"))
	var out []string
	for _, p := range strings.Split(v, ",") {
		p = strings.Trim(strings.TrimSpace(p), `"'`)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// Expand fills in the arguments the user typed after the command:
// $ARGUMENTS (or what it means when nothing was given), ${ARGUMENTS:-default}
// and $TARGET in every command; the positional forms only in a command
// whose front matter says args: (§3.6.1). A plugin's command gets its
// folder for ${KYRO_PLUGIN_DIR}.
func (c *Command) Expand(args string) string {
	raw := strings.TrimSpace(args)
	body := c.Body
	if dir := c.pluginDir(); dir != "" {
		body = strings.ReplaceAll(body, "${KYRO_PLUGIN_DIR}", filepath.ToSlash(dir))
	}
	target := raw
	if target == "" {
		target = "the current changes"
	}
	all := raw
	if all == "" {
		all = "(nothing given; use the conversation so far)"
	}
	body = expandDefaults(body, "ARGUMENTS", raw)
	if c.Args != "" {
		return expandPositional(body, raw, all, c.Args, target)
	}
	body = strings.ReplaceAll(body, "$ARGUMENTS", all)
	body = strings.ReplaceAll(body, "$TARGET", target)
	return body
}

// pluginDir is the folder of the plugin a command came with ("" for none).
func (c *Command) pluginDir() string {
	if c.Dir == "" || !strings.HasPrefix(c.Source, "plugin ") || filepath.Base(c.Dir) != "commands" {
		return ""
	}
	return filepath.Dir(c.Dir)
}

// expandDefaults fills ${NAME:-default}: the value, or the default when
// there is none.
// The scan goes on after what it put in, so a value that holds the form
// itself is left as it is.
func expandDefaults(body, name, value string) string {
	open := "${" + name + ":-"
	var b strings.Builder
	for {
		i := strings.Index(body, open)
		if i < 0 {
			break
		}
		j := strings.IndexByte(body[i+len(open):], '}')
		if j < 0 {
			break
		}
		def := body[i+len(open) : i+len(open)+j]
		v := value
		if v == "" {
			v = def
		}
		b.WriteString(body[:i])
		b.WriteString(v)
		body = body[i+len(open)+j+1:]
	}
	b.WriteString(body)
	return b.String()
}

// expandPositional fills the arguments of a command with args: set. A $
// right after a letter, a digit, another $ or a \ is never a placeholder
// ($B$2 stays), and \$ gives $.
func expandPositional(body, raw, all, mode, target string) string {
	words := splitWords(raw)
	zero := mode == "claude0"
	pi := mode == "pi"
	word := func(n int) (string, bool) { // n counted as the mode counts
		if !zero {
			n--
		}
		if n >= 0 && n < len(words) {
			return words[n], true
		}
		return "", false
	}
	var b strings.Builder
	used := false
	for i := 0; i < len(body); i++ {
		ch := body[i]
		if ch == '\\' && i+1 < len(body) && body[i+1] == '$' {
			b.WriteByte('$')
			i++
			continue
		}
		if ch != '$' || i > 0 && stopsArg(body[i-1]) {
			b.WriteByte(ch)
			continue
		}
		rest := body[i:]
		switch {
		case strings.HasPrefix(rest, "$ARGUMENTS["):
			if j := strings.IndexByte(rest, ']'); j > 0 {
				if n, err := strconv.Atoi(rest[len("$ARGUMENTS["):j]); err == nil {
					used = true
					if n >= 0 && n < len(words) {
						b.WriteString(words[n])
					} else if pi {
						// a missing one is "" in pi's rule
					} else {
						b.WriteString(rest[:j+1])
					}
					i += j
					continue
				}
			}
		case strings.HasPrefix(rest, "$ARGUMENTS"):
			used = true
			b.WriteString(all)
			i += len("$ARGUMENTS") - 1
			continue
		case strings.HasPrefix(rest, "$TARGET"):
			b.WriteString(target)
			i += len("$TARGET") - 1
			continue
		case pi && strings.HasPrefix(rest, "$@"):
			used = true
			b.WriteString(raw)
			i++
			continue
		case pi && strings.HasPrefix(rest, "${"):
			if j := strings.IndexByte(rest, '}'); j > 0 {
				if v, ok := piBraced(rest[2:j], words, raw); ok {
					used = true
					b.WriteString(v)
					i += j
					continue
				}
			}
		case len(rest) > 1 && rest[1] >= '0' && rest[1] <= '9' && (len(rest) == 2 || !isDigit(rest[2])):
			n := int(rest[1] - '0')
			if n == 0 && !zero {
				break
			}
			used = true
			if v, ok := word(n); ok {
				b.WriteString(v)
			} else if !pi {
				b.WriteString(rest[:2])
			}
			i++
			continue
		}
		b.WriteByte(ch)
	}
	out := b.String()
	if !used && !pi && raw != "" {
		out = strings.TrimRight(out, "\n") + "\n\nARGUMENTS: " + raw
	}
	return out
}

// piBraced fills pi's ${N:-default}, ${@:-default}, ${@:N} and ${@:N:L}.
func piBraced(inner string, words []string, raw string) (string, bool) {
	name, def, hasDef := strings.Cut(inner, ":-")
	switch {
	case name == "@" && hasDef:
		if raw == "" {
			return def, true
		}
		return raw, true
	case strings.HasPrefix(inner, "@:"):
		parts := strings.Split(inner[2:], ":")
		start, err := strconv.Atoi(parts[0])
		if err != nil || start < 1 {
			return "", false
		}
		end := len(words)
		if len(parts) > 1 {
			l, err := strconv.Atoi(parts[1])
			if err != nil || l < 0 {
				return "", false
			}
			end = min(len(words), start-1+l)
		}
		if start-1 >= len(words) {
			return "", true
		}
		return strings.Join(words[start-1:end], " "), true
	}
	n, err := strconv.Atoi(name)
	if err != nil || n < 1 {
		return "", false
	}
	if n-1 < len(words) {
		return words[n-1], true
	}
	if hasDef {
		return def, true
	}
	return "", true
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// stopsArg: after one of these a $ is part of other text ($B$2, a$1, \$).
func stopsArg(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || isDigit(c) || c == '$' || c == '\\' || c == '_'
}

// splitWords splits the arguments as a shell does: quotes keep words
// together.
func splitWords(s string) []string {
	var out []string
	var cur strings.Builder
	quote := byte(0)
	in := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '"' || c == '\'':
			quote, in = c, true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				out = append(out, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if in {
		out = append(out, cur.String())
	}
	return out
}

// ToolNames returns the plain tool names a command allows, and the shell
// prefixes it limits run_shell_command to (empty = any command).
func (c *Command) ToolNames() (names map[string]bool, shellPrefixes []string) {
	if len(c.Tools) == 0 {
		return nil, nil
	}
	names = map[string]bool{}
	for _, t := range c.Tools {
		if n, prefix, ok := strings.Cut(t, ":"); ok {
			names[n] = true
			shellPrefixes = append(shellPrefixes, strings.TrimSpace(prefix))
			continue
		}
		names[t] = true
		if t == "run_shell_command" {
			shellPrefixes = append(shellPrefixes, "")
		}
	}
	for _, p := range shellPrefixes {
		if p == "" {
			return names, nil
		}
	}
	return names, shellPrefixes
}
