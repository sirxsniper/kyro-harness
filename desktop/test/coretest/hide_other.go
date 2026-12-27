//go:build !windows

package coretest

import "os/exec"

func hideWindow(cmd *exec.Cmd) {}
