//go:build linux

package tui

import (
	"bufio"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func hwNames() (string, string) {
	osName := "Linux"
	if b, err := os.ReadFile("/etc/os-release"); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			if v, ok := strings.CutPrefix(l, "PRETTY_NAME="); ok {
				v = strings.Trim(v, `"`)
				if i := strings.Index(v, " ("); i > 0 {
					v = v[:i] // "Debian GNU/Linux 13 (trixie)" is Debian GNU/Linux 13
				}
				osName = strings.Replace(v, "GNU/Linux ", "", 1)
			}
		}
	}
	cpu := ""
	if f, err := os.Open("/proc/cpuinfo"); err == nil {
		sc := bufio.NewScanner(f)
		for sc.Scan() && cpu == "" {
			k, v, ok := strings.Cut(sc.Text(), ":")
			if ok && strings.TrimSpace(k) == "model name" {
				cpu = strings.TrimSpace(v)
			}
		}
		f.Close()
	}
	if cpu == "" { // ARM: lscpu names the cores
		if out, err := exec.Command("lscpu").Output(); err == nil {
			for _, l := range strings.Split(string(out), "\n") {
				if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "Model name" && cpu == "" {
					cpu = strings.TrimSpace(v)
				}
			}
		}
	}
	if cpu == "" {
		cpu = "CPU"
	}
	return osName, cpu
}

// cpuTimes is the idle and total time of all processors, from /proc/stat.
func cpuTimes() (uint64, uint64, bool) {
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0, false
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 5 || f[0] != "cpu" {
		return 0, 0, false
	}
	var total, idle uint64
	for i, v := range f[1:] {
		n, _ := strconv.ParseUint(v, 10, 64)
		total += n
		if i == 3 || i == 4 { // idle and iowait
			idle += n
		}
	}
	return idle, total, true
}

func cpuPercent() (float64, bool) { return 0, false }

// memory is the memory in use and in all, from /proc/meminfo.
func memory() (uint64, uint64, bool) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, false
	}
	var total, avail uint64
	for _, l := range strings.Split(string(b), "\n") {
		f := strings.Fields(l)
		if len(f) < 2 {
			continue
		}
		n, _ := strconv.ParseUint(f[1], 10, 64)
		switch f[0] {
		case "MemTotal:":
			total = n * 1024
		case "MemAvailable:":
			avail = n * 1024
		}
	}
	if total == 0 || avail > total {
		return 0, 0, false
	}
	return total - avail, total, true
}

func hideWindow(*exec.Cmd) {}
