//go:build !darwin

package ui

import "time"

// fixLoginPath: only a Mac app started from the Finder lacks the PATH a
// terminal has (loginpath_darwin.go).
func fixLoginPath() {}

// loginPathLate: the login shell's PATH that came late (a Mac's only).
func loginPathLate() string { return "" }

// loginPathNote: desktop.log's line on the login shell's PATH (a Mac's only).
func loginPathNote(time.Duration) (string, string) { return "", "" }
