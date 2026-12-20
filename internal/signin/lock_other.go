//go:build !(darwin || linux || freebsd || openbsd || netbsd || dragonfly || windows)

package signin

import (
	"errors"
	"os"
)

func tryLock(f *os.File) (bool, error) { return false, errors.New("no file locks here") }

func unlock(f *os.File) {}
