//go:build !windows

package permission

// longName is the long name of a short one, which only Windows has.
func longName(string) string { return "" }
