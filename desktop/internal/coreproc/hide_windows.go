//go:build windows

package coreproc

import (
	"os/exec"
	"syscall"
)

// A core is a console program started with a console of its own that is
// never shown: every console program it starts (shells, git, MCP servers,
// hooks, language servers) shares that console, so none opens a window,
// as for Kyro Code's background sessions (internal/bg). A process group of
// its own keeps a Ctrl+C meant for another program away from it.
const (
	createNoWindow        = 0x08000000
	createNewProcessGroup = 0x00000200
)

func hide(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | createNewProcessGroup, HideWindow: true}
}
