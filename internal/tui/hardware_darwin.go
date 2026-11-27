//go:build darwin

package tui

import (
	"os/exec"
	"runtime"
	"strconv"
	"strings"
)

func hwNames() (string, string) {
	osName := "macOS"
	if out, err := exec.Command("sw_vers", "-productVersion").Output(); err == nil {
		osName += " " + strings.TrimSpace(string(out))
	}
	cpu := "CPU"
	if out, err := exec.Command("sysctl", "-n", "machdep.cpu.brand_string").Output(); err == nil && strings.TrimSpace(string(out)) != "" {
		cpu = strings.TrimSpace(string(out))
	}
	return osName, cpu
}

func cpuTimes() (uint64, uint64, bool) { return 0, 0, false }

// cpuPercent adds up every process's share of a processor.
func cpuPercent() (float64, bool) {
	out, err := exec.Command("ps", "-A", "-o", "%cpu=").Output()
	if err != nil {
		return 0, false
	}
	var sum float64
	for _, f := range strings.Fields(string(out)) {
		if v, err := strconv.ParseFloat(strings.Replace(f, ",", ".", 1), 64); err == nil {
			sum += v
		}
	}
	return max(0, min(100, sum/float64(runtime.NumCPU()))), true
}

// memory counts what Activity Monitor calls memory used: app, wired and
// compressed pages.
func memory() (uint64, uint64, bool) {
	out, err := exec.Command("sysctl", "-n", "hw.memsize").Output()
	if err != nil {
		return 0, 0, false
	}
	total, _ := strconv.ParseUint(strings.TrimSpace(string(out)), 10, 64)
	vm, err := exec.Command("vm_stat").Output()
	if err != nil || total == 0 {
		return 0, 0, false
	}
	page := uint64(4096)
	var used uint64
	for _, l := range strings.Split(string(vm), "\n") {
		if i := strings.Index(l, "page size of "); i >= 0 {
			if n, err := strconv.ParseUint(strings.Fields(l[i+13:])[0], 10, 64); err == nil {
				page = n
			}
			continue
		}
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		n, _ := strconv.ParseUint(strings.TrimSuffix(strings.TrimSpace(v), "."), 10, 64)
		switch strings.TrimSpace(k) {
		case "Anonymous pages", "Pages wired down", "Pages occupied by compressor":
			used += n
		}
	}
	used *= page
	if used == 0 || used > total {
		return 0, 0, false
	}
	return used, total, true
}

func hideWindow(*exec.Cmd) {}
