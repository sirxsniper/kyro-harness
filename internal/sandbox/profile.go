package sandbox

import (
	"fmt"
	"slices"
	"strings"
)

// profile is the macOS sandbox profile for p and the parameters it takes,
// as NAME=path. No path is ever part of the profile's own text, so a
// folder's name cannot add a rule. The last rule that fits a path wins,
// which is why the deeper folders come later.
func profile(p policy) (text string, params []string) {
	var b strings.Builder
	param := func(f string) string {
		name := fmt.Sprintf("P%d", len(params))
		params = append(params, name+"="+f)
		return fmt.Sprintf("(param %q)", name)
	}
	b.WriteString("(version 1)\n(allow default)\n(deny file-write*)\n")
	b.WriteString(`(allow file-write* (literal "/dev/null") (literal "/dev/zero") (literal "/dev/dtracehelper") (literal "/dev/ptmx") (literal "/dev/tty") (regex #"^/dev/ttys[0-9]+$") (regex #"^/dev/fd/"))` + "\n")
	type rule struct {
		f    string
		open bool
	}
	var rules []rule
	for _, f := range p.Write {
		rules = append(rules, rule{f, true})
	}
	for _, f := range p.Protect {
		rules = append(rules, rule{f, false})
	}
	slices.SortStableFunc(rules, func(a, b rule) int { return len(a.f) - len(b.f) })
	for _, r := range rules {
		verb := "deny"
		if r.open {
			verb = "allow"
		}
		fmt.Fprintf(&b, "(%s file-write* (subpath %s))\n", verb, param(r.f))
	}
	// A folder that may be written could be swapped for a link to another
	// place, which the next command would then find open.
	for _, f := range slices.Concat(p.Write, p.Pins) {
		fmt.Fprintf(&b, "(deny file-write-unlink (literal %s))\n", param(f))
	}
	for _, f := range p.Hide {
		fmt.Fprintf(&b, "(deny file-read* file-write* (subpath %s))\n", param(f))
	}
	return b.String(), params
}
