//go:build windows

package ext

import (
	"os/exec"
	"strconv"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func setProcGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if tools.Leaving() {
			select {} // a stop request from another Kyro Code leaves it running
		}
		if cmd.Process != nil {
			_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
}
