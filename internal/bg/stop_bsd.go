//go:build unix && !linux

package bg

import (
	"errors"
	"syscall"
	"time"
)

// requestStop sends SIGTERM to process pid, straight after proving again
// that it is the Kyro Code created at created (macOS has no pidfd: the gap
// between the check and the signal is as small as it can be made).
func requestStop(pid int, created string) error {
	if _, err := prove(pid, created); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ErrNoProcess
		}
		return err
	}
	return nil
}

// hardEnd ends process pid by force, straight after proving again that it
// runs Kyro Code and was created at created. Only the process itself is
// ended, never its children.
func hardEnd(pid int, created string) error {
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
