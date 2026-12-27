//go:build !windows

package ui

import "os/exec"

func hideConsole(cmd *exec.Cmd) {}

func setRawArgs(cmd *exec.Cmd, line string) { cmd.Args = append(cmd.Args, line) }

func shellOpen(p string) error { return startHidden("xdg-open", p) }

func setTaskbar(hwnd uintptr, state int) {}
