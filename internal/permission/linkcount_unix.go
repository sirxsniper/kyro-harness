//go:build !windows

package permission

import (
	"io/fs"
	"syscall"
)

// linkCount is how many names the file fi (at p) has: more than one when
// it is hard linked. It is 1 when the system does not say.
func linkCount(p string, fi fs.FileInfo) uint64 {
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		return uint64(st.Nlink)
	}
	return 1
}
