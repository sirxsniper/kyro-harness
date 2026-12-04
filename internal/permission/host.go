package permission

import (
	"path"
	"strings"
)

// hostTools are the tools that work on the host in host mode.
var hostTools = map[string]bool{"read_file": true, "write_file": true, "edit": true, "glob": true, "grep_search": true, "run_shell_command": true}

// onHost is the checker that judges a call that runs on the host: its
// paths are the host's, with the folder the work is in as the project, and
// only the rules kept for that host allow anything there. The user's rules
// that ask or block hold on every machine.
func (c *Checker) onHost() *Checker {
	h := *c
	h.Host, h.Root, h.Home, h.Scratch, h.KyroHome = "", c.HostRoot, c.HostHome, c.HostScratch, "/nonexistent/.kyro"
	if h.Root == "" {
		h.Root = c.HostHome
	}
	if h.Root == "" {
		h.Root = "/"
	}
	h.remote = true
	h.Rules = hostRules(c.Rules, c.Host)
	return &h
}

// hostPrefix starts each rule kept for one host: "@root@pve1 Kind(edit
// project)".
func hostPrefix(host string) string { return "@" + strings.ToLower(host) + " " }

// hostRules are the rules that hold on host: those kept for it, without
// their prefix, and the user's other rules that ask or block.
func hostRules(r Rules, host string) Rules {
	pre := hostPrefix(host)
	pick := func(list []string, shared bool) []string {
		var out []string
		for _, p := range list {
			if rest, ok := strings.CutPrefix(p, pre); ok {
				out = append(out, rest)
			} else if shared && !strings.HasPrefix(p, "@") {
				out = append(out, p)
			}
		}
		return out
	}
	return Rules{Allow: pick(r.Allow, false), Ask: pick(r.Ask, true), Deny: pick(r.Deny, true), AllowDisasters: r.AllowDisasters}
}

// localRules are the rules that hold on this machine: none kept for a host.
func localRules(list []string) []string {
	var out []string
	for _, p := range list {
		if !strings.HasPrefix(p, "@") {
			out = append(out, p)
		}
	}
	return out
}

// newHostPathEnv resolves paths as a host has them: POSIX paths that Kyro
// cannot look up on disk, so links are never followed. scratch is the
// scratch folder Kyro made there, if any.
func newHostPathEnv(root, home, scratch string) *pathEnv {
	e := &pathEnv{remote: true}
	if root != "" {
		e.root = path.Clean(root)
		e.realRoot = e.root
	}
	if home != "" {
		e.home = path.Clean(home)
		e.realHome = e.home
	}
	// macOS keeps them under /private, where the file tools name them.
	for _, t := range []string{"/tmp", "/var/tmp", "/dev/shm", "/private/tmp", "/private/var/tmp"} {
		if t != e.home {
			e.tmp = append(e.tmp, t)
		}
	}
	if s := path.Clean(scratch); scratch != "" && path.IsAbs(s) && s != "/" && s != e.home && !under(s, e.root) && !under(e.root, s) && !under(e.home, s) {
		e.scratch, e.realScratch = s, s
		e.tmp = append(e.tmp, s)
	}
	return e
}
