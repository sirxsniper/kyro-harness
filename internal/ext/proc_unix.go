//go:build !windows

package ext

import (
	"os/exec"
	"syscall"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// setProcGroup runs a hook in its own process group so a timeout stops
// everything it started.
func setProcGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // its own group, and no terminal to ask questions on
	cmd.Cancel = func() error {
		if tools.Leaving() {
			select {} // a stop request from another Kyro Code leaves it running
		}
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return nil
	}
	cmd.WaitDelay = 2 * time.Second
}
