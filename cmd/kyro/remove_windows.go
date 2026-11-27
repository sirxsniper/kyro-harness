//go:build windows

package main

import (
	"os"
	"os/exec"
	"syscall"
)

// removeProgram deletes the program once Kyro has exited, then the folders
// in dirs that are left empty. Those that can go at once go now.
func removeProgram(program string, dirs []string) {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: deleteLaterCommand(program, dirs), HideWindow: true}
	cmd.Start()
	for _, d := range dirs {
		os.Remove(d) // only when empty
	}
}
