//go:build windows

package bg

import (
	"errors"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// The flags a background session starts with: a console of its own that is
// never shown (every console program it starts shares it, so none opens a
// window), a process group of its own (Ctrl+C in the old terminal does not
// reach it), and out of the terminal's job (some terminal hosts end what
// they started when they close). DETACHED_PROCESS is not used: a session
// with no console at all would have every console program it starts
// without flags of its own (git, MCP servers, hooks, language servers)
// open a window, and with it set Windows ignores CREATE_NO_WINDOW.
const (
	createNoWindow         = 0x08000000
	createNewProcessGroup  = 0x00000200
	createBreakawayFromJob = 0x01000000
)

// Detached reports what Start found: inside is true when the terminal's
// job allows no breaking away, so the session ends with its terminal.
type Detached struct {
	Inside bool
}

// StartDetached starts the command build makes, detached from this
// terminal, and returns the one that runs: build(true) is the one started
// again inside the terminal's job, when the job allows no breaking away. Go hands only the three
// standard handles to the child, so nothing of the terminal is held.
func StartDetached(build func(inside bool) *exec.Cmd) (*exec.Cmd, Detached, error) {
	cmd := build(false)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | createNewProcessGroup | createBreakawayFromJob, HideWindow: true}
	err := cmd.Start()
	if err == nil {
		return cmd, Detached{}, nil
	}
	if !errors.Is(err, windows.ERROR_ACCESS_DENIED) {
		return nil, Detached{}, err
	}
	// The job allows no breaking away: start it inside, and say so.
	cmd = build(true)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNoWindow | createNewProcessGroup, HideWindow: true}
	if err := cmd.Start(); err != nil {
		return nil, Detached{}, err
	}
	return cmd, Detached{Inside: true}, nil
}

// IgnoreHangups does nothing on Windows: the console's close, logoff and
// shutdown events come as SIGTERM, a stop request.
func IgnoreHangups() {}

// ConsoleHidden reports whether this process has a console that is never
// shown, or none.
func ConsoleHidden() bool {
	r, _, _ := procGetConsoleWindow.Call()
	if r == 0 {
		return true
	}
	r2, _, _ := procIsWindowVisible.Call(r)
	return r2 == 0
}

var (
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	user32               = windows.NewLazySystemDLL("user32.dll")
	procGetConsoleWindow = kernel32.NewProc("GetConsoleWindow")
	procIsWindowVisible  = user32.NewProc("IsWindowVisible")
)
