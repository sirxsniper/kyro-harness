//go:build !windows

package tools

import (
	"os/exec"
	"syscall"
	"time"
)

// setProcGroup runs the command in a session of its own: its own process
// group, so a timeout or Esc stops everything it started, and no terminal,
// so a program asking for a password or a yes (ssh, sudo, git) fails at once
// instead of drawing over Kyro's screen and waiting for the time limit.
func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own group, and no terminal to ask questions on
	cmd.Cancel = func() error {
		if Leaving() {
			holdForever() // left running: never ended, not even after WaitDelay
		}
		killGroup(cmd)
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
}

// killGroup ends cmd's process group, unless this process leaves the
// programs it started running (LeaveRunning).
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil || Leaving() {
		return
	}
	pgid := cmd.Process.Pid
	syscall.Kill(-pgid, syscall.SIGTERM)
	go func() {
		time.Sleep(2 * time.Second)
		syscall.Kill(-pgid, syscall.SIGKILL)
	}()
}
