//go:build windows

package permission

import "syscall"

// shortName is p's short form (C:\...\CLAUDE~1), "" when it has none.
func shortName(p string) string {
	long, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 520)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil || n == 0 || int(n) > len(buf) {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
