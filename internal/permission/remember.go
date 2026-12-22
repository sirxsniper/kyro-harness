package permission

import (
	"path"
	"strings"
)

// "Yes, and don't ask again" remembers the kind of action, not one exact
// command: deleting files inside this project, `git push`, `kill`, editing
// files in this project. These rules say which kind of finding they cover,
// so a command that does something worse (a secret, a path outside the
// project, a disaster) still asks or is blocked.
//
//	Kind(delete project)   rm whose every target is inside the project
//	Kind(leave git push)   a finding of that category whose command is git push
//	Kind(edit project)     edit and write_file inside the project
//	Kind(web)              web search, fetch and screenshots, and opening a
//	                       page in the browser (never acting on one)

// Programs whose first plain word is a subcommand worth keeping.
var withSub = map[string]bool{
	"git": true, "go": true, "npm": true, "pnpm": true, "yarn": true, "bun": true, "npx": true, "cargo": true,
	"docker": true, "podman": true, "kubectl": true, "gh": true, "pip": true, "pip3": true, "uv": true,
	"brew": true, "apt": true, "apt-get": true, "systemctl": true, "launchctl": true, "make": true,
	"composer": true, "php": true, "rails": true, "bundle": true, "dotnet": true, "flutter": true, "terraform": true,
}

// cmdKey is a command's program and its subcommand: ("git", "push"),
// ("kill", "").
func cmdKey(text string) (prog, sub string) {
	w := strings.Fields(text)
	if len(w) == 0 {
		return "", ""
	}
	prog = path.Base(strings.ReplaceAll(w[0], `\`, "/"))
	if !withSub[prog] {
		return prog, ""
	}
	skipNext := false
	for _, x := range w[1:] {
		switch {
		case skipNext:
			skipNext = false
		case x == "-C" || x == "-c" || x == "--git-dir" || x == "--work-tree" || x == "-f" || x == "--prefix":
			skipNext = true
		case strings.HasPrefix(x, "-"):
		default:
			return prog, x
		}
	}
	return prog, ""
}

func parseKind(p string) (cat Category, what string, ok bool) {
	in, ok := strings.CutPrefix(strings.TrimSpace(p), "Kind(")
	if !ok || !strings.HasSuffix(in, ")") {
		return "", "", false
	}
	in = strings.TrimSuffix(in, ")")
	c, w, _ := strings.Cut(in, " ")
	return Category(c), strings.TrimSpace(w), true
}

func kindOf(f Finding) string {
	t := f.effText
	if t == "" {
		t = f.cmdText
	}
	if t == "" {
		t = f.Detail
	}
	prog, sub := cmdKey(t)
	return strings.TrimSpace(prog + " " + sub)
}

// kindAllows reports whether a remembered kind of action covers a finding.
func (c *Checker) kindAllows(f Finding) bool {
	for _, p := range c.Rules.Allow {
		cat, what, ok := parseKind(p)
		if !ok || cat != f.Category {
			continue
		}
		if cat == CatDelete && what == "project" {
			if f.inside {
				return true
			}
			continue
		}
		if what != "" && what == kindOf(f) {
			return true
		}
	}
	return false
}

// kindAllowsTool reports whether a remembered kind covers a tool call.
func (c *Checker) kindAllowsTool(cat Category, tool string) bool {
	for _, p := range c.Rules.Allow {
		k, what, ok := parseKind(p)
		if !ok {
			continue
		}
		switch {
		case k == CatEdit && what == "project" && cat == CatEdit && editTools[tool]:
			return true
		case k == CatWeb && cat == CatWeb && webTools[tool]:
			return true
		}
	}
	return false
}

// Remember gives the rules that stop Kyro asking again for this kind of
// action in this project, and how to say what they cover ("deleting files",
// "`git push`"; the caller adds "in this project").
func (c *Checker) Remember(tool string, args map[string]any) (rules []string, label string) {
	if c.Host != "" && hostTools[tool] {
		// Remembered for this host alone: the same command on another
		// machine, or on this one, still asks.
		rules, label = c.onHost().Remember(tool, args)
		for i, r := range rules {
			rules[i] = hostPrefix(c.Host) + r
		}
		return rules, label + " on " + c.Host
	}
	if !c.remote {
		c = c.local()
	}
	var labels []string
	add := func(rule, l string) {
		for _, r := range rules {
			if r == rule {
				return
			}
		}
		rules = append(rules, rule)
		labels = append(labels, l)
	}
	var lines []string
	switch {
	case tool == "run_shell_command":
		lines = []string{c.shellLine(args)}
	case tool == "try_checks":
		lines, _ = c.tryCheckLines(args)
	default:
		lines = checkLines(tool, args)
	}
	switch {
	case len(lines) > 0:
		// Commands a tool runs are remembered as the shell commands they are.
		for _, l := range lines {
			n := len(rules)
			c.rememberLine(l, add)
			if len(rules) == n && c.Shell(l).Decision != Allow {
				add("run_shell_command("+strings.TrimSpace(l)+")", "this exact action")
			}
		}
	case editTools[tool]:
		if c.judgeTool(tool, args).cat == CatEdit {
			add("Kind(edit project)", "editing files")
		} else {
			add(c.Pattern(tool, args), "changes to this file")
		}
	case webTools[tool]:
		if tc := c.judgeTool(tool, args); tc.acts {
			add(tool+"("+tc.ruleArg[0]+")", "using pages of "+strings.TrimPrefix(tc.ruleArg[0], "act on "))
		} else if tc.cat == CatWeb {
			add("Kind(web)", "web searches and pages")
		} else {
			add(c.Pattern(tool, args), "this exact action")
		}
	}
	if len(rules) == 0 {
		add(c.Pattern(tool, args), "this exact action")
	}
	return rules, joinLabels(labels)
}

// rememberLine adds the rules that cover one shell line's findings.
func (c *Checker) rememberLine(line string, add func(rule, label string)) {
	pe := c.paths()
	for _, f := range classifyWith(line, pe) {
		if c.findingDecision(f) == Allow || f.Category == CatDisaster {
			continue
		}
		// An exact command is remembered with the folder it ran in: the
		// same words run from another folder touch other files, so a
		// command judged anywhere but the project's root is remembered as
		// the whole line, its cd included.
		exact := "run_shell_command(" + normSpace(f.Detail) + ")"
		switch {
		case f.hdoc:
			// A heredoc's body is part of what was allowed: the whole line,
			// exactly as it was.
			exact = "run_shell_command(" + strings.TrimSpace(line) + ")"
		case f.cwd != pe.root:
			exact = "run_shell_command(" + normSpace(line) + ")"
		}
		switch f.Category {
		case CatDelete:
			if f.inside {
				add("Kind(delete project)", "deleting files")
				continue
			}
			add(exact, "this exact command")
		case CatSecrets, CatSystem, CatUnclear:
			add(exact, "this exact command")
		default:
			if k := kindOf(f); k != "" {
				add("Kind("+string(f.Category)+" "+k+")", "`"+k+"`")
			}
		}
	}
}

// joinLabels says what the rules cover once each: "deleting files and
// these exact commands", never "this exact command, this exact command".
func joinLabels(labels []string) string {
	count := map[string]int{}
	var order []string
	for _, l := range labels {
		if count[l] == 0 {
			order = append(order, l)
		}
		count[l]++
	}
	for i, l := range order {
		if l == "this exact command" && count[l] > 1 {
			order[i] = "these exact commands"
		}
	}
	switch len(order) {
	case 0:
		return ""
	case 1:
		return order[0]
	}
	return strings.Join(order[:len(order)-1], ", ") + " and " + order[len(order)-1]
}

// Describe says in words what a saved rule allows, asks or denies.
func Describe(rule string) string {
	if cat, what, ok := parseKind(rule); ok {
		switch {
		case cat == CatDelete && what == "project":
			return "deleting files inside this project"
		case cat == CatEdit && what == "project":
			return "editing files in this project"
		case cat == CatWeb:
			return "web searches and pages"
		}
		return "`" + what + "`"
	}
	if in, ok := strings.CutPrefix(rule, "run_shell_command("); ok {
		return "`" + strings.TrimSuffix(in, ")") + "`"
	}
	return rule
}
