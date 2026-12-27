package permission

import (
	"errors"
	"fmt"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"strings"
)

// noBrackets are the built-in tools whose calls a rule in brackets never
// matches: they are judged by their name alone, or by the commands they run.
func noBrackets(tool string) bool { return helperTools[tool] || tool == "try_checks" }

// kindVerbs are the kinds a Kind rule names together with a command, as
// Remember writes them: Kind(leave git push).
var kindVerbs = []string{string(CatShell), string(CatDelete), string(CatDiscard), string(CatLeave), string(CatStop), string(CatSystem)}

// CheckRule reads a rule given on the command line (kyro -p --allow and
// --deny) and gives it as the checker takes it, or says what is wrong with
// it. A rule in the settings that matches nothing is passed over in
// silence; one given for a run is refused, so a mistyped --deny never
// leaves a script unprotected without a word. host is the run's host
// (user@host, "" for this machine), names are the built-in tools, and
// meant gives the tool a familiar name stands for (Bash).
func CheckRule(text string, allow bool, host string, names []string, meant func(string) (string, bool)) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("it is empty: write a tool, such as edit, or a tool and what it may do, such as run_shell_command(npm test*)")
	}
	pre, body := "", text
	if strings.HasPrefix(text, "@") {
		on, rest, _ := strings.Cut(text, " ")
		on, rest = strings.ToLower(on[1:]), strings.TrimSpace(rest)
		switch {
		case host == "":
			return "", fmt.Errorf("it is for the host %s, and this run works on this machine: give --host too, or leave out @%s", on, on)
		case on != strings.ToLower(host):
			return "", fmt.Errorf("it is for the host %s, and this run works on %s", on, host)
		case rest == "":
			return "", fmt.Errorf("it names no tool after @%s: write @%s run_shell_command(uptime)", on, on)
		}
		pre, body = hostPrefix(host), rest
	}
	if strings.HasPrefix(body, "Kind(") {
		if !allow {
			return "", errors.New("Kind(...) only allows: name the tool or the command, such as run_shell_command(git push*)")
		}
		if err := checkKind(body); err != nil {
			return "", err
		}
		if host != "" && pre == "" && body != "Kind(web)" {
			return "", onHostOnly(host, body)
		}
		return pre + body, nil
	}
	r, ok := parseRule(body)
	if !ok {
		return "", errors.New("write it as a tool, such as edit, or a tool and what it may do in brackets, such as run_shell_command(npm test*)")
	}
	if r.hasArg && r.arg == "" {
		return "", fmt.Errorf("its brackets are empty: %s alone is every call of it", r.tool)
	}
	var match []string
	for _, n := range names {
		if globMatch(r.tool, n) {
			match = append(match, n)
		}
	}
	if len(match) == 0 {
		if strings.Contains(r.tool, "__") { // a tool of an MCP server, which connects later
			if r.hasArg {
				return "", fmt.Errorf("a rule for an MCP tool takes no brackets: %s alone is every call of it", r.tool)
			}
			return pre + body, nil
		}
		if n, ok := meant(r.tool); ok {
			return "", fmt.Errorf("%s has no tool %s: its own is %s", product.Name(), r.tool, n)
		}
		return "", fmt.Errorf("%s has no tool %s. A tool of an MCP server is written server__tool", product.Name(), r.tool)
	}
	some := func(ok func(string) bool) bool {
		for _, n := range match {
			if ok(n) {
				return true
			}
		}
		return false
	}
	if r.hasArg && !some(func(n string) bool { return !noBrackets(n) }) {
		return "", fmt.Errorf("%s takes no brackets: %s alone is every call of it", r.tool, r.tool)
	}
	switch {
	case pre != "" && !some(func(n string) bool { return hostTools[n] }):
		return "", fmt.Errorf("%s does not work on the host: leave out @%s", r.tool, strings.ToLower(host))
	case allow && host != "" && pre == "" && !some(func(n string) bool { return !hostTools[n] }):
		return "", onHostOnly(host, body)
	}
	return pre + body, nil
}

// onHostOnly refuses an allow rule that would hold on this machine alone,
// in a run whose files and commands are the host's.
func onHostOnly(host, body string) error {
	return fmt.Errorf("what is allowed on a host names it: write %s%s", hostPrefix(host), body)
}

// checkKind says what is wrong with a Kind rule that would allow nothing.
func checkKind(body string) error {
	cat, what, ok := parseKind(body)
	switch {
	case !ok:
		return errors.New("a Kind rule ends with its bracket: Kind(edit project)")
	case cat == CatEdit && what == "project", cat == CatWeb && what == "":
		return nil
	}
	for _, k := range kindVerbs {
		if string(cat) == k && what != "" {
			return nil
		}
	}
	return errors.New(product.Name() + " has no such kind: write Kind(edit project), Kind(delete project), Kind(web), or a kind with its command, such as Kind(leave git push)")
}

// loosensRun reports a kyro command that starts a session with fewer checks
// than it would have by itself (Bypass, a folder trusted unasked, rules that
// allow, programs of its own as MCP servers). What that session does is out
// of this one's sight, so the command is judged as one Kyro cannot read:
// Auto asks, and a script's own --allow never widens by a Kyro in a Kyro.
func loosensRun(args []arg) bool {
	for i, a := range args {
		if !a.known || !strings.HasPrefix(a.val, "-") {
			continue
		}
		name, v, joined := strings.Cut(strings.TrimLeft(a.val, "-"), "=")
		switch name {
		case "bypass", "trust", "allow", "mcp":
			return true
		case "mode":
			if !joined {
				if i+1 >= len(args) || !args[i+1].known {
					return true
				}
				v = args[i+1].val
			}
			if m, ok := ParseMode(v); ok && m == Full {
				return true
			}
		}
	}
	return false
}
