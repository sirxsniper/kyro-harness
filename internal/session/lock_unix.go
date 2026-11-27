//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package session

import (
	"errors"
	"os"
	"syscall"
)

// lockFile takes an exclusive lock without waiting: false when another
// process holds it, an error when the file cannot be locked at all.
func lockFile(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return true, err
}

func unlockFile(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
