//go:build !windows

package tools

import (
	"os"
	"path/filepath"
)

// removeReserved removes the file name in dir; only Windows reserves names.
func removeReserved(dir, name string) error {
	return os.Remove(filepath.Join(dir, name))
}
