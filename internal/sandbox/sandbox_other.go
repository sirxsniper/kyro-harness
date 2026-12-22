//go:build !linux && !darwin

package sandbox

import (
	"os/exec"
	"runtime"
)

const guardsMissing = true

func check() Support {
	if runtime.GOOS == "windows" {
		return Support{Why: "Windows is not covered yet"}
	}
	return Support{Why: "this system is not covered"}
}

func wrap(*exec.Cmd, policy) {}

func writable(string) bool { return true }
