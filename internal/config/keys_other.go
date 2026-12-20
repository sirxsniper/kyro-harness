//go:build !windows

package config

// sharingError reports a file another program holds open; only Windows
// refuses to remove or replace one.
func sharingError(error) bool { return false }
