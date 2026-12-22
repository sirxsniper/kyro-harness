package worktree

import (
	"os/exec"
	"syscall"
)

// hideWindow keeps git from opening a window of its own when Kyro has none
// (a background session).
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
