//go:build unix

package memory

import (
	"syscall"
	"time"
)

// cpuTime is the CPU time this process has used (user and system): what
// a timing test measures, so another program busy on the computer does
// not count against it.
func cpuTime() (time.Duration, bool) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, false
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), true
}
