package coretest

import (
	"os/exec"
	"syscall"
)

// hideWindow starts a core as the window does: with a console of its own
// that is never shown.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x08000000 | syscall.CREATE_NEW_PROCESS_GROUP} // CREATE_NO_WINDOW
}
