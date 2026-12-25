//go:build !(windows || linux || darwin)

package bg

// GroupProcs is not known here: what a command leaves running is not seen.
func GroupProcs(pgid int, after string) []Running { return nil }
