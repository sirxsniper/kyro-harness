//go:build linux

package tools

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// listenersCheap: the system's tables are read in a moment.
const listenersCheap = true

// listeners lists the TCP ports listened on at this computer, from
// /proc/net/tcp and tcp6; the process is named for those of pids, whose
// open files are read, and is 0 for the rest.
func listeners(pids []int) []listener {
	byInode := map[string]int{} // a listening socket's inode: its port
	for _, f := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(b), "\n")[1:] {
			fs := strings.Fields(line)
			if len(fs) < 10 || fs[3] != "0A" { // 0A: listening
				continue
			}
			_, hex, ok := strings.Cut(fs[1], ":")
			port, err := strconv.ParseUint(hex, 16, 16)
			if !ok || err != nil {
				continue
			}
			byInode[fs[9]] = int(port)
		}
	}
	owner := map[string]int{}
	for _, pid := range pids {
		dir := filepath.Join("/proc", strconv.Itoa(pid), "fd")
		des, _ := os.ReadDir(dir)
		for _, de := range des {
			l, err := os.Readlink(filepath.Join(dir, de.Name()))
			if inode, ok := strings.CutPrefix(l, "socket:["); err == nil && ok {
				owner[strings.TrimSuffix(inode, "]")] = pid
			}
		}
	}
	var out []listener
	for inode, port := range byInode {
		out = append(out, listener{port: port, pid: owner[inode]})
	}
	return out
}
