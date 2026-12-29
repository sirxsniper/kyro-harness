//go:build windows

package permission

import (
	"path/filepath"
	"syscall"
)

// longName is the long name of the last part of p (a path as compared
// here) where Windows gave it a short one (CLAUDE~1 for .claude), written
// as names are compared here; "" when it has none or p cannot be asked.
func longName(p string) string {
	short, err := syscall.UTF16PtrFromString(nativePath(p))
	if err != nil {
		return ""
	}
	buf := make([]uint16, 520)
	n, err := syscall.GetLongPathName(short, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return winCanon(filepath.Base(syscall.UTF16ToString(buf[:n])))
}
