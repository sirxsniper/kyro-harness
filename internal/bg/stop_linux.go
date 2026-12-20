//go:build linux

package bg

import (
	"errors"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// requestStop sends SIGTERM to process pid, proved again while a pidfd
// holds it, through that pidfd: a PID that ended and was taken by another
// program meanwhile is never sent anything. Kernels before 5.3 have no
// pidfd: the signal then goes straight after the checks.
func requestStop(pid int, created string) error {
	return signalProved(pid, created, unix.SIGTERM)
}

// signalProved sends sig to process pid once it is proved to be the Kyro
// Code created at created, through a pidfd where the kernel has them.
func signalProved(pid int, created string, sig unix.Signal) error {
	fd, err := unix.PidfdOpen(pid, 0)
	if err == nil {
		defer unix.Close(fd)
		if _, err := prove(pid, created); err != nil {
			return err
		}
		if err := unix.PidfdSendSignal(fd, sig, nil, 0); err != nil {
			if errors.Is(err, unix.ESRCH) {
				return ErrNoProcess
			}
			return err
		}
		return nil
	}
	if errors.Is(err, unix.ESRCH) {
		return ErrNoProcess
	}
	if !errors.Is(err, unix.ENOSYS) {
		return err
	}
	if _, err := prove(pid, created); err != nil {
		return err
	}
	if err := syscall.Kill(pid, syscall.Signal(sig)); err != nil {
		if errors.Is(err, syscall.ESRCH) {
			return ErrNoProcess
		}
		return err
	}
	return nil
}

// hardEnd ends process pid by force, after proving again that it runs
// Kyro Code and was created at created. The checks run while a pidfd holds
// the process, and the signal goes through it: a PID that ended and was
// taken by another program meanwhile is never hit. Only the process itself
// is ended, never its children.
func hardEnd(pid int, created string) error {
	if err := signalProved(pid, created, unix.SIGKILL); err != nil {
		return err
	}
	waitGone(pid, created, 5*time.Second)
	return nil
}
