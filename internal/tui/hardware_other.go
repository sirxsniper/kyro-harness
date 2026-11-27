//go:build !linux && !darwin && !windows

package tui

import (
	"os/exec"
	"runtime"
)

func hwNames() (string, string)        { return runtime.GOOS, "CPU" }
func cpuTimes() (uint64, uint64, bool) { return 0, 0, false }
func cpuPercent() (float64, bool)      { return 0, false }
func memory() (uint64, uint64, bool)   { return 0, 0, false }
func hideWindow(*exec.Cmd)             {}
