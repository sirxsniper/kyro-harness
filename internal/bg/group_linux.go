//go:build linux

package bg

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// GroupProcs lists the processes of process group pgid that run as this
// user and began no earlier than after, with their command lines.
func GroupProcs(pgid int, after string) []Running {
	des, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	uid := os.Getuid()
	var out []Running
	for _, de := range des {
		pid, err := strconv.Atoi(de.Name())
		if err != nil || pid <= 0 {
			continue
		}
		st, err := readStat(pid)
		if err != nil || st.pgrp != pgid || !laterOrSame(after, st.start) {
			continue
		}
		fi, err := os.Stat(filepath.Join("/proc", de.Name()))
		if err != nil {
			continue
		}
		if s, ok := fi.Sys().(*syscall.Stat_t); !ok || int(s.Uid) != uid {
			continue
		}
		r := Running{Proc: Proc{PID: pid, PPID: st.ppid, Created: st.start, Name: st.comm}, Mine: true}
		if b, err := os.ReadFile(filepath.Join("/proc", de.Name(), "cmdline")); err == nil {
			r.Cmd = strings.TrimSpace(strings.ReplaceAll(string(b), "\x00", " "))
		}
		out = append(out, r)
	}
	return out
}
