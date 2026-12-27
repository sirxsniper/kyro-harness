//go:build !windows

package coreproc

import (
	"os/exec"
	"syscall"
)

// A core runs in a process group of its own: a signal meant for the window
// never reaches the session's programs.
func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
