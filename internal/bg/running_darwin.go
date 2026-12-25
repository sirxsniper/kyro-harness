//go:build darwin

package bg

import (
	"os"

	"golang.org/x/sys/unix"
)

// everyProc lists every process the kernel names, other users' too: its
// user, parent, start and name from kern.proc.all.
func everyProc() ([]Running, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	uid := os.Getuid()
	var out []Running
	for _, kp := range kps {
		pid := int(kp.Proc.P_pid)
		if pid <= 0 || kp.Proc.P_stat == sZomb {
			continue
		}
		r := Running{Proc: Proc{PID: pid, PPID: int(kp.Eproc.Ppid), Created: startOf(kp), Name: unix.ByteSliceToString(kp.Proc.P_comm[:])}}
		r.Mine = int(kp.Eproc.Pcred.P_ruid) == uid && int(kp.Eproc.Ucred.Uid) == uid
		out = append(out, r)
	}
	return out, nil
}

// selfSession: on macOS the user is what counts.
func selfSession() int { return 0 }
