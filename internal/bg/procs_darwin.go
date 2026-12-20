//go:build darwin

package bg

import (
	"bytes"
	"os"
	"path/filepath"
	"strconv"
	"unsafe"

	"golang.org/x/sys/unix"
)

const caseless = true

// sZomb is a process that has ended and waits for its parent (SZOMB).
const sZomb = 5

// Processes lists this user's processes: PIDs, parents and start times
// from kern.proc.uid, the program file from proc_info (no cgo).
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

// execPath is the program file process pid runs, from the kernel's own
// record of the file it runs (proc_info's PROC_PIDPATHINFO, as libproc's
// proc_pidpath; no cgo), never the path it was started by (kern.procargs2
// gives that path as execve got it, which can be relative to another
// folder). A path that is not absolute is not taken.
func execPath(pid int) (string, error) {
	const (
		procInfoCallPidinfo = 2    // PROC_INFO_CALL_PIDINFO
		procPidPathInfo     = 11   // PROC_PIDPATHINFO
		pathMax             = 4096 // PROC_PIDPATHINFO_MAXSIZE
	)
	buf := make([]byte, pathMax)
	_, _, e := unix.Syscall6(unix.SYS_PROC_INFO, procInfoCallPidinfo, uintptr(pid), procPidPathInfo, 0,
		uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	switch {
	case e == unix.ESRCH:
		return "", ErrNoProcess
	case e != 0:
		return "", ErrNotOurs
	}
	if i := bytes.IndexByte(buf, 0); i >= 0 {
		buf = buf[:i]
	}
	path := string(buf)
	if !filepath.IsAbs(path) {
		return "", ErrNotOurs
	}
	return path, nil
}

func kinfo(pid int) (unix.KinfoProc, error) {
	kp, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil {
		return unix.KinfoProc{}, ErrNoProcess
	}
	if kp.Proc.P_pid != int32(pid) {
		return unix.KinfoProc{}, ErrNoProcess
	}
	if kp.Proc.P_stat == sZomb {
		return unix.KinfoProc{}, ErrNoProcess // ended, not yet reaped by its parent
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

// OwnedByMe checks that process pid runs as this user: its real user id
// is this process's.
func OwnedByMe(pid int) error {
	kp, err := kinfo(pid)
	if err != nil {
		return err
	}
	if int(kp.Eproc.Pcred.P_ruid) != os.Getuid() {
		return ErrNotOurs
	}
	return nil
}

// SelfCreated is this process's own creation time.
func SelfCreated() string {
	c, _ := CreatedOf(os.Getpid())
	return c
}
