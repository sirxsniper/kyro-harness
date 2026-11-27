//go:build !windows

package lsp

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcGroup runs the server in its own process group so stopping it also
// stops anything it started.
func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own group, and no terminal to ask questions on
	cmd.WaitDelay = 2 * time.Second
}

func killGroup(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
}
