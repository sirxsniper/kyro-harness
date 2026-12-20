//go:build darwin || linux || freebsd || openbsd || netbsd || dragonfly

package signin

import (
	"errors"
	"os"
	"syscall"
)

// tryLock takes an exclusive lock without waiting: false when another
// process (or another open of the file) holds it, an error when the file
// cannot be locked at all.
func tryLock(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
		return false, nil
	}
	return err == nil, err
}

func unlock(f *os.File) { syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }
