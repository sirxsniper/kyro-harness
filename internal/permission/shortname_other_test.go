//go:build !windows

package permission

// shortName is p's short form, which only Windows has.
func shortName(string) string { return "" }
