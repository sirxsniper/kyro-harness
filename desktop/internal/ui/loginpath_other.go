//go:build !darwin

package ui

// fixLoginPath: only a Mac app started from the Finder lacks the PATH a
// terminal has (loginpath_darwin.go).
func fixLoginPath() {}
