package tools

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// listener is a TCP port a process listens on (pid 0: not known).
type listener struct{ port, pid int }

// progName is a command word as a program's name: no folder, no .exe, no
// @version (npx vite@5).
func progName(w string) string {
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(strings.ReplaceAll(w, `\`, "/")), ".exe"))
	name, _, _ = strings.Cut(name, "@")
	return name
}

// portsOf are the ports each of procs listens on.
func portsOf(procs []bg.Running) map[int][]int {
	pids := make([]int, 0, len(procs))
	for _, p := range procs {
		pids = append(pids, p.PID)
	}
	out := map[int][]int{}
	for _, l := range listeners(pids) {
		if l.pid != 0 && slices.Contains(pids, l.pid) && !slices.Contains(out[l.pid], l.port) {
			out[l.pid] = append(out[l.pid], l.port)
		}
	}
	for _, ps := range out {
		slices.Sort(ps)
	}
	return out
}
