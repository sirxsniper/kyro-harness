//go:build windows

package ext

import (
	"os/exec"
	"strconv"
	"time"
)

func setProcGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
}
