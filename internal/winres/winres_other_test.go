//go:build !windows

package main

import "testing"

// systemVersionInfo is nil away from Windows: the test reads the program's
// resource itself.
func systemVersionInfo(*testing.T, string) map[string]string { return nil }
