//go:build darwin

package bg

import (
	"os"

	"golang.org/x/sys/unix"
)

// GroupProcs lists the processes of process group pgid that run as this
// user and began no earlier than after, with their command lines.
func GroupProcs(pgid int, after string) []Running {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.pgrp", pgid)
	if err != nil {
		return nil
	}
	uid := os.Getuid()
	var out []Running
	for _, kp := range kps {
		pid := int(kp.Proc.P_pid)
		if pid <= 0 || kp.Proc.P_stat == sZomb || int(kp.Eproc.Pcred.P_ruid) != uid || int(kp.Eproc.Ucred.Uid) != uid {
			continue
		}
		created := startOf(kp)
		if !laterOrSame(after, created) {
			continue
		}
		out = append(out, Running{Proc: Proc{PID: pid, PPID: int(kp.Eproc.Ppid), Created: created, Name: unix.ByteSliceToString(kp.Proc.P_comm[:])},
			Mine: true, Cmd: cmdline(pid)})
	}
	return out
}
