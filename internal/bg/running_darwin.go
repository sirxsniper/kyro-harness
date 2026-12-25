//go:build darwin

package bg

import (
	"bytes"
	"encoding/binary"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// everyProc lists every process the kernel names, other users' too: its
// user, parent, start and name from kern.proc.all, and for this user's its
// command line (another user's the kernel does not show).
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
		if r.Mine {
			r.Cmd = cmdline(pid)
		}
		out = append(out, r)
	}
	return out, nil
}

// selfSession: on macOS the user is what counts.
func selfSession() int { return 0 }

// cmdline is a process's command line from kern.procargs2: its arguments'
// count, the program's path and its padding, then the arguments, each
// ended by a NUL. "" when it cannot be read.
func cmdline(pid int) string {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(b) < 4 {
		return ""
	}
	return procArgs(b)
}

// procArgs reads kern.procargs2's arguments from b.
func procArgs(b []byte) string {
	argc := int(binary.NativeEndian.Uint32(b))
	b = b[4:]
	i := bytes.IndexByte(b, 0)
	if i < 0 {
		return ""
	}
	b = bytes.TrimLeft(b[i:], "\x00")
	var args []string
	for len(args) < argc && len(b) > 0 {
		j := bytes.IndexByte(b, 0)
		if j < 0 {
			j = len(b)
		}
		args = append(args, string(b[:j]))
		b = b[min(j+1, len(b)):]
	}
	return strings.Join(args, " ")
}
