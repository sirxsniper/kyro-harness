//go:build linux

package bg

import (
	"errors"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// hardEnd ends process pid by force, after proving again that it runs
// Kyro Code and was created at created. The checks run while a pidfd holds
// the process, and the signal goes through it: a PID that ended and was
// taken by another program meanwhile is never hit. Only the process itself
// is ended, never its children.
func hardEnd(pid int, created string) error {
	fd, err := unix.PidfdOpen(pid, 0)
	if err == nil {
		defer unix.Close(fd)
		if _, err := prove(pid, created); err != nil {
			return err
		}
		if err := unix.PidfdSendSignal(fd, unix.SIGKILL, nil, 0); err != nil {
			return err
		}
		waitGone(pid, created, 5*time.Second)
		return nil
	}
	if errors.Is(err, unix.ESRCH) {
		return ErrNoProcess
	}
	if !errors.Is(err, unix.ENOSYS) {
		return err
	}
	// Kernels before 5.3: kill straight after the checks.
	if _, err := prove(pid, created); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ErrNoProcess
		}
		return err
	}
	waitGone(pid, created, 5*time.Second)
	return nil
}
