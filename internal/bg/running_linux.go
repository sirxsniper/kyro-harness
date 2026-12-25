//go:build linux

package bg

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// everyProc lists every process in /proc, other users' too: its user from
// the owner of /proc/<pid>, its name, parent and start from its stat, and
// its command line.
func everyProc() ([]Running, error) {
	des, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	uid := os.Getuid()
	var out []Running
	for _, de := range des {
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		fi, err := os.Stat(filepath.Join("/proc", de.Name()))
		if err != nil {
			continue
		}
		st, err := readStat(pid)
		if err != nil {
			continue // gone meanwhile
		}
		r := Running{Proc: Proc{PID: pid, PPID: st.ppid, Created: st.start, Name: st.comm}}
		if s, ok := fi.Sys().(*syscall.Stat_t); ok {
			r.Mine = int(s.Uid) == uid
		}
		if b, err := os.ReadFile(filepath.Join("/proc", de.Name(), "cmdline")); err == nil {
			r.Cmd = strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
		}
		out = append(out, r)
	}
	return out, nil
}

// selfSession: on Linux the user is what counts.
func selfSession() int { return 0 }
