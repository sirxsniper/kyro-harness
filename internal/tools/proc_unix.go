//go:build !windows

package tools

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcGroup runs the command in its own process group so a timeout or
// Esc stops everything it started.
func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		killGroup(cmd)
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
}

func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil {
		return
	}
	pgid := cmd.Process.Pid
	syscall.Kill(-pgid, syscall.SIGTERM)
	go func() {
		time.Sleep(2 * time.Second)
		syscall.Kill(-pgid, syscall.SIGKILL)
	}()
}
