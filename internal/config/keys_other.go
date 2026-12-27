//go:build !windows

package config

// sharingError reports a file another program holds open; only Windows
// refuses to remove or replace one.
func sharingError(error) bool { return false }

// Only Windows has a Credential Manager: see keys_windows.go.

const winStoreName = ""

func credUsable() bool             { return false }
func credShut() bool               { return false }
func credGet(string) string        { return "" }
func credSet(string, string) error { return nil }
func credDelete(string) error      { return nil }
func credNames() ([]string, error) { return nil, nil }

func credCodeGet(string) string { return "" }

func userProfile() string { return "" }

// inProfile: only Windows leaves who reads a file to its folder (OnlyYou).
func inProfile(string) bool { return false }
