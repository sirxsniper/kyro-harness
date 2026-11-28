//go:build !windows

package tools

import "path/filepath"

// reservedPath is the path of name in dir; only Windows reserves names.
func reservedPath(dir, name string) string {
	return filepath.Join(dir, name)
}
