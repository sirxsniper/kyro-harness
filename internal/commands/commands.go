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
			c.Source = source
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

// Expand fills in the arguments the user typed after the command.
func (c *Command) Expand(args string) string {
	args = strings.TrimSpace(args)
	body := c.Body
	target := args
	if target == "" {
		target = "the current changes"
	}
	if args == "" {
		args = "(nothing given; use the conversation so far)"
	}
	body = strings.ReplaceAll(body, "$ARGUMENTS", args)
	body = strings.ReplaceAll(body, "$TARGET", target)
	return body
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
