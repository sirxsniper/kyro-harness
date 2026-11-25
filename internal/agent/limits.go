package agent

import (
	"fmt"
	"sort"
	"strings"
)

// A command such as /plan may limit the tools, the shell and the files the
// model can use. The tool list sent to the server stays the same every turn
// (it keeps the prompt cache warm), so the limits are told in words at the
// start of the command, and each refusal says what to use instead.

// limitsNote tells the model, before it starts, what a command lets it use.
// It is "" for a command without limits.
func limitsNote(command string, allowed map[string]bool, shell, write, all []string) string {
	if allowed == nil && len(shell) == 0 && len(write) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[Kyro] What /%s lets you use. Anything else is refused, so do not try it.\n", command)
	if allowed != nil {
		var can, cannot []string
		for _, n := range all {
			if allowed[n] {
				if n == "run_shell_command" && len(shell) > 0 {
					can = append(can, n+" ("+orList(shell)+" only)")
					continue
				}
				if n == "verify" && command == "plan" {
					can = append(can, n+" (the project's own checks only, with no checks given)")
					continue
				}
				can = append(can, n)
			} else {
				cannot = append(cannot, n)
			}
		}
		b.WriteString("- Tools: " + strings.Join(can, ", ") + ".\n")
		if len(cannot) > 0 {
			b.WriteString("- Not in /" + command + ": " + strings.Join(cannot, ", ") + ".\n")
		}
	}
	if len(shell) > 0 {
		fmt.Fprintf(&b, "- Shell: only commands that start with %s, each program on its own; no pipes or lists into other programs and no writing to files. Read a file with read_file (not cat, head, tail, less or sed), find files with glob (not find), search text with grep_search (not grep or rg).\n", orList(shell))
	}
	if len(write) > 0 {
		b.WriteString("- Files: you may write only " + orList(write) + "; no other file, and no code.\n")
	}
	return strings.TrimRight(b.String(), "\n")
}

// toolNames lists the tools this agent can be offered, in a fixed order.
func (a *Agent) toolNames() []string {
	var names []string
	for _, t := range a.reg.All() {
		if a.sub != "" && !subagentTools[t.Name()] {
			continue
		}
		names = append(names, t.Name())
	}
	sort.Strings(names)
	return names
}

// instead names the Kyro tool that does what a refused program was for.
func instead(program string) string {
	switch program {
	case "cat", "head", "tail", "less", "more", "sed", "awk", "nl", "wc", "bat":
		return "read a file with read_file (offset and limit for a part of it)"
	case "find", "fd", "tree":
		return "find files with glob"
	case "grep", "rg", "ag", "ack", "egrep", "fgrep":
		return "search text with grep_search"
	case "touch", "tee", "cp", "mv", "mkdir", "rm", "printf":
		return "change files only as this command allows, with write_file or edit"
	}
	return ""
}

// shellRefusal explains why a command line was refused and what to use.
func shellRefusal(shell []string, bad string) string {
	msg := fmt.Sprintf("Refused: here the shell runs only commands that start with %s, each on its own. Not allowed: %s.", orList(shell), firstLine(bad, 120))
	if f := strings.Fields(bad); len(f) > 0 {
		if s := instead(f[0]); s != "" {
			msg += " Instead, " + s + "."
		}
	}
	return msg + " Nothing else can run in this command."
}

// toolRefusal explains that a command does not offer a tool.
func toolRefusal(command, name string, allowed map[string]bool) string {
	return fmt.Sprintf("Refused: %s is not available in /%s. Use only: %s.", name, command, strings.Join(keys(allowed), ", "))
}

func orList(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " or " + items[len(items)-1]
}

// subagentToolNames lists the tools a subagent can be offered.
func (a *Agent) subagentToolNames() []string {
	var names []string
	for _, t := range a.reg.All() {
		if subagentTools[t.Name()] {
			names = append(names, t.Name())
		}
	}
	sort.Strings(names)
	return names
}
