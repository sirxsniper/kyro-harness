//go:build darwin

package bg

import (
	"bytes"
	"encoding/binary"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

const caseless = true

// Processes lists this user's processes: PIDs, parents and start times
// from kern.proc.uid, the program file from kern.procargs2 (no cgo).
func Processes() ([]Proc, error) {
	kps, err := unix.SysctlKinfoProcSlice("kern.proc.uid", os.Getuid())
	if err != nil {
		return nil, err
	}
	var out []Proc
	for _, kp := range kps {
		pid := int(kp.Proc.P_pid)
		if pid <= 0 {
			continue
		}
		p := Proc{PID: pid, PPID: int(kp.Eproc.Ppid), Created: startOf(kp)}
		p.Name = unix.ByteSliceToString(kp.Proc.P_comm[:])
		p.Image, p.Err = execPath(pid)
		out = append(out, p)
	}
	return out, nil
}

func startOf(kp unix.KinfoProc) string {
	tv := kp.Proc.P_starttime
	return strconv.FormatInt(int64(tv.Sec)*1_000_000+int64(tv.Usec), 10)
}

// execPath reads the program file of pid from kern.procargs2: argc, then
// the path the program was started from.
func execPath(pid int) (string, error) {
	b, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		if err == unix.ESRCH {
			return "", ErrNoProcess
		}
		return "", ErrNotOurs
	}
	if len(b) < 4 {
		return "", ErrNotOurs
	}
	_ = binary.LittleEndian.Uint32(b[:4]) // argc
	rest := b[4:]
	if i := bytes.IndexByte(rest, 0); i >= 0 {
		rest = rest[:i]
	}
	return string(rest), nil
}

func kinfo(pid int) (unix.KinfoProc, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return unix.KinfoProc{}, ErrNoProcess
	}
	if kp.Proc.P_pid != int32(pid) {
		return unix.KinfoProc{}, ErrNoProcess
	}
	return *kp, nil
}

// CreatedOf is the creation time of process pid.
func CreatedOf(pid int) (string, error) {
	kp, err := kinfo(pid)
	if err != nil {
		return "", err
	}
	return startOf(kp), nil
}

// ImageOf is the program file process pid runs.
func ImageOf(pid int) (string, error) { return execPath(pid) }

// SelfCreated is this process's own creation time.
func SelfCreated() string {
	c, _ := CreatedOf(os.Getpid())
	return c
}
