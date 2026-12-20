//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package flock

import (
	"errors"
	"os"
	"syscall"
)

// Lock takes an exclusive lock on f without waiting: false when another
// process holds it, an error when the file cannot be locked at all.
func Lock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return true, err
}

// Unlock gives the lock back.
func Unlock(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
