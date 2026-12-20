//go:build !(darwin || linux || freebsd || openbsd || netbsd || dragonfly || windows)

package flock

import (
	"errors"
	"os"
)

// Lock cannot lock here: it says so.
func Lock(f *os.File) (bool, error) { return true, errors.New("no file locks here") }

// Unlock does nothing here.
func Unlock(f *os.File) {}
