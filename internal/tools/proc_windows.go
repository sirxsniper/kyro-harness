//go:build windows

package tools

import (
	"os/exec"
	"strconv"
	"syscall"
	"time"
)

// createNoWindow gives a console program a console of its own that is never
// shown: a question it asks cannot draw over Kyro's screen or read the keys
// typed into it.
const createNoWindow = 0x08000000

func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow}
	cmd.Cancel = func() error {
		if Leaving() {
			holdForever() // left running: never ended, not even after WaitDelay
		}
		killGroup(cmd)
		return nil
	}
	cmd.WaitDelay = 3 * time.Second
}

// killGroup ends cmd and every program it started, unless this process
// leaves them running (LeaveRunning).
func killGroup(cmd *exec.Cmd) {
	if cmd.Process == nil || Leaving() {
		return
	}
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
