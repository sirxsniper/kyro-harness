//go:build !(darwin || linux || freebsd || openbsd || netbsd || dragonfly || windows)

package session

import (
	"errors"
	"os"
)

func lockFile(f *os.File) (bool, error) { return true, errors.New("no file locks here") }

func unlockFile(f *os.File) {}
