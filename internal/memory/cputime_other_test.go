//go:build !windows && !unix

package memory

import "time"

// cpuTime is not known here: timing tests measure the clock.
func cpuTime() (time.Duration, bool) { return 0, false }
