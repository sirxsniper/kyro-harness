//go:build windows

package tools

import (
	"os"
	"path/filepath"
	"strings"
)

// removeReserved removes the file name in dir through its \\?\ form, which
// Windows takes as it is written: by the plain path, nul is the null device
// and the file cannot be reached.
func removeReserved(dir, name string) error {
	return os.Remove(extendedPath(dir) + `\` + name)
}

// extendedPath is dir as an absolute \\?\ path, without a trailing
// backslash: \\?\D:\test, or \\?\UNC\server\share for a network folder.
func extendedPath(dir string) string {
	if strings.HasPrefix(dir, `\\?\`) {
		return strings.TrimRight(dir, `\`)
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = strings.TrimRight(filepath.Clean(dir), `\`)
	if strings.HasPrefix(dir, `\\`) {
		return `\\?\UNC\` + dir[2:]
	}
	return `\\?\` + dir
}
