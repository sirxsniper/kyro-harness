//go:build unix

package bg

import (
	"os/exec"
	"os/signal"
	"syscall"
)

// Detached reports what Start found (nothing to report outside Windows).
type Detached struct {
	Inside bool
}

// StartDetached starts the command build makes in a session and process
// group of its own, with no controlling terminal: closing the terminal or
// an ssh logout does not reach it, and once the starting process exits it
// is reparented to init or launchd, which reaps it when it ends.
func StartDetached(build func(inside bool) *exec.Cmd) (*exec.Cmd, Detached, error) {
	cmd := build(false)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, Detached{}, err
	}
	return cmd, Detached{}, nil
}

// IgnoreHangups is a background session's first act: a hang-up is never
// its end. SIGTERM and SIGINT stay stop requests.
func IgnoreHangups() { signal.Ignore(syscall.SIGHUP) }

// ConsoleHidden is true outside Windows: there is no console window.
func ConsoleHidden() bool { return true }
