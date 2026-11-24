//go:build windows

package tools

import (
	"os/exec"
	"strconv"
	"time"
)

func setProcGroup(cmd *exec.Cmd) {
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
	exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}
