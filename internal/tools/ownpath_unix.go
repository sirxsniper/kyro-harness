//go:build !windows

package tools

import (
	"os"
	"syscall"
)

// ownPrivateDir reports a folder (not a link) that belongs to the user
// and that nobody else may enter.
func ownPrivateDir(dir string) bool {
	fi, err := os.Lstat(dir)
	if err != nil || !fi.IsDir() || fi.Mode().Perm()&0o077 != 0 {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Getuid()
}
