//go:build darwin

package tools

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// listenersCheap: lsof takes a while; a free port is found by binding it.
const listenersCheap = false

// listeners lists the TCP ports listened on that lsof shows this user,
// each with its process. macOS has no cheaper way without cgo: it is asked
// only when a command left something running or a server starts.
func listeners(pids []int) []listener {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, _ := exec.CommandContext(ctx, "lsof", "-nP", "-iTCP", "-sTCP:LISTEN", "-Fpn").Output()
	var out []listener
	pid := 0
	for _, line := range strings.Split(string(b), "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, _ = strconv.Atoi(line[1:])
		case strings.HasPrefix(line, "n"):
			if i := strings.LastIndexByte(line, ':'); i >= 0 {
				if port, err := strconv.Atoi(line[i+1:]); err == nil {
					out = append(out, listener{port: port, pid: pid})
				}
			}
		}
	}
	return out
}
