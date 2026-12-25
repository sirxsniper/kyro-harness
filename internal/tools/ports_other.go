//go:build !(windows || linux || darwin)

package tools

const listenersCheap = true

// listeners is not known here: ports are only tried by binding them.
func listeners(pids []int) []listener { return nil }
