//go:build !windows

package main

import "os"

// openShared opens a file to read; elsewhere than Windows a file held open
// can be moved aside and deleted by its writer.
func openShared(path string) (*os.File, error) { return os.Open(path) }
