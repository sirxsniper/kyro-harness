//go:build !(unix || windows)

package bg

import "os/exec"

// Detached reports what Start found (nothing to report here).
type Detached struct {
	Inside bool
}

// StartDetached starts the command build makes; this system has no way
// here to part it from the terminal.
func StartDetached(build func(inside bool) *exec.Cmd) (*exec.Cmd, Detached, error) {
	cmd := build(false)
	return cmd, Detached{}, cmd.Start()
}

// IgnoreHangups does nothing here.
func IgnoreHangups() {}

// ConsoleHidden is true here: there is no console window.
func ConsoleHidden() bool { return true }
