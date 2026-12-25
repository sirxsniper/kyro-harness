package tools

import (
	"fmt"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// A check that names a port of this computer by number is tied to what
// listens there. Kyro gives each agent a free port of its own as
// $KYRO_PORT, from the ports 8100 to 8999: a fixed port there may be
// another agent's server, and a fixed port a check starts its own server
// on clashes with another run of it. verify and try_checks say so of the
// checks they are given; a goal's criteria and a workflow's new checks,
// which every agent of the work runs with a port of its own, are not
// taken with one.

// The ports Kyro hands its agents' servers (FreePort).
const portPoolLo, portPoolHi = 8100, 8999

// fixedPorts are the ports of this computer that checks name by number
// where $KYRO_PORT belongs, in their words or in the scripts they run: one of Kyro's ports for its agents, or one a
// check starts a server on. A reserved port is refused on its own. Of
// checks the agent runs itself, its own port and those its running jobs
// listen on are its to name; checks every agent runs (everyAgent) are run
// by agents with ports of their own.
func fixedPorts(env *Env, checks []string, everyAgent bool) []int {
	own := map[int]bool{}
	if !everyAgent {
		own[env.Port] = true
		for _, it := range env.bg().List() {
			if it.Kind == KindShell && it.Running && ownJob(env, it) {
				for _, p := range it.Ports {
					own[p] = true
				}
			}
		}
	}
	var out []int
	for _, c := range checks {
		texts := []string{c}
		for _, sc := range scriptsRun(env, c) {
			if checkScript(env, sc.file) {
				texts = append(texts, sc.text)
			}
		}
		for _, text := range texts {
			for _, u := range portsNamed(text, false) {
				if own[u.port] || env.Reserved.Has(u.port) || slices.Contains(out, u.port) {
					continue
				}
				if u.bind || u.port >= portPoolLo && u.port <= portPoolHi {
					out = append(out, u.port)
				}
			}
		}
	}
	return out
}

// checkScript reports whether a script a check runs is written to check:
// one under .kyro/checks/ or $KYRO_TMP, or a shell's script. The project's
// own program (a server that imports http.server) is read for none.
func checkScript(env *Env, file string) bool {
	switch strings.ToLower(filepath.Ext(file)) {
	case ".sh", ".bash", ".zsh", ".ps1":
		return true
	}
	p := Resolve(env.Root, file)
	return IsCheckFile(env.Root, p) || strings.HasPrefix(p, ScratchPath(env.TmpDir)+string(filepath.Separator))
}

// fixedPortNote is the line verify and try_checks add for checks they
// were given that name ports by number ("" when none does).
func fixedPortNote(env *Env, checks []string) string {
	ports := fixedPorts(env, checks, false)
	if len(ports) == 0 {
		return ""
	}
	own := ""
	if env.Port != 0 {
		own = " (" + strconv.Itoa(env.Port) + ")"
	}
	return fmt.Sprintf("%s written as a number in the checks: write $KYRO_PORT%s in its place. Kyro gives each agent a free port of its own as $KYRO_PORT and hands ports %d-%d to its agents, so a fixed one may be another agent's server.\n",
		portsAre(ports), own, portPoolLo, portPoolHi)
}

// fixedPortRefusal refuses checks every agent of the work runs that name
// ports by number ("" when none does); again is the call to make after.
func fixedPortRefusal(env *Env, checks []string, again string) string {
	ports := fixedPorts(env, checks, true)
	if len(ports) == 0 {
		return ""
	}
	return fmt.Sprintf("Nothing was recorded: %s written as a number in these checks: write $KYRO_PORT in its place, and %s. Every agent of the work runs them with a free port of its own as $KYRO_PORT, and Kyro hands ports %d-%d to its agents, so a fixed one may be another agent's server.",
		strings.ToLower(portsAre(ports)[:1])+portsAre(ports)[1:], again, portPoolLo, portPoolHi)
}

// portsAre is "Port 8121 is" or "Ports 8121 and 8122 are".
func portsAre(ports []int) string {
	if len(ports) == 1 {
		return capital(portWords(ports)) + " is"
	}
	return capital(portWords(ports)) + " are"
}
