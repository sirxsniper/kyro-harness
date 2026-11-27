//go:build !windows

package main

import "os"

// removeProgram deletes the program, then the folders in dirs that are left
// empty.
func removeProgram(program string, dirs []string) {
	os.Remove(program)
	for _, d := range dirs {
		os.Remove(d) // only when empty
	}
}
