//go:build !windows

package bench

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// screenAvailable reports whether the screen can be measured here: the
// pseudo-terminal is made by the script command.
func screenAvailable() error {
	if _, err := exec.LookPath("script"); err != nil {
		return errors.New("the script command is missing")
	}
	return nil
}

// screenRun starts exe in a pseudo-terminal (via script) and times the
// start screen. With exe "" it times the terminal itself, printing the
// marker straight away. answer makes the terminal reply to Kyro's colour
// and cursor questions, as a real terminal does.
func screenRun(ctx context.Context, exe, dir, home string, idle time.Duration, answer bool) (screenResult, error) {
	var res screenResult
	inner := "exec printf '" + startMarker + "\\n'; "
	if exe != "" {
		inner = "exec " + shQuote(exe)
	}
	line := "stty cols 120 rows 40 2>/dev/null; " + inner
	var args []string
	if runtime.GOOS == "linux" {
		args = []string{"-q", "-e", "-c", line, "/dev/null"}
	} else {
		args = []string{"-q", "/dev/null", "/bin/sh", "-c", line}
	}
	cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(cctx, "script", args...)
	cmd.Dir = dir
	cmd.Env = append(withoutVar(os.Environ(), "KYRO_HOME"), "KYRO_HOME="+home, "TERM=xterm-256color", "SHELL=/bin/sh", "COLORTERM=truecolor")
	cmd.WaitDelay = 2 * time.Second
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return res, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return res, err
	}
	found := make(chan struct{})
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return res, err
	}
	defer func() {
		if pid := findChild(cmd.Process.Pid, exe); pid > 0 {
			if p, err := os.FindProcess(pid); err == nil {
				p.Kill()
			}
		}
		cmd.Process.Kill()
		stdin.Close()
		cmd.Wait()
	}()
	go func() {
		var seen bytes.Buffer
		buf := make([]byte, 32<<10)
		var once, osc, dsr bool
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				if seen.Len() == 0 {
					res.firstByte = ms(time.Since(start))
				}
				seen.Write(buf[:n])
				if answer {
					if !osc && bytes.Contains(seen.Bytes(), []byte("\x1b]11;?")) {
						osc = true
						io.WriteString(stdin, "\x1b]11;rgb:1c1c/1c1c/1c1c\x1b\\")
					}
					if !dsr && bytes.Contains(seen.Bytes(), []byte("\x1b[6n")) {
						dsr = true
						io.WriteString(stdin, "\x1b[1;1R")
					}
				}
				if !once && bytes.Contains(seen.Bytes(), []byte(startMarker)) {
					once = true
					res.frame = ms(time.Since(start))
					close(found)
				}
			}
			if err != nil {
				return
			}
		}
	}()
	select {
	case <-found:
	case <-cctx.Done():
		return res, errors.New("the start screen did not appear within 20 seconds")
	}
	if idle > 0 && exe != "" {
		select {
		case <-time.After(idle):
		case <-ctx.Done():
			return res, ctx.Err()
		}
		if pid := findChild(cmd.Process.Pid, exe); pid > 0 {
			res.rssKB, res.peakKB = memoryOf(pid)
		}
	}
	return res, nil
}

// findChild finds the process running exe below parent.
func findChild(parent int, exe string) int {
	if exe == "" {
		return 0
	}
	out, err := exec.Command("ps", "-A", "-o", "pid=", "-o", "ppid=", "-o", "comm=").Output()
	if err != nil {
		return 0
	}
	kids := map[int][]int{}
	comm := map[int]string{}
	for _, l := range strings.Split(string(out), "\n") {
		f := strings.Fields(l)
		if len(f) < 3 {
			continue
		}
		pid, _ := strconv.Atoi(f[0])
		ppid, _ := strconv.Atoi(f[1])
		kids[ppid] = append(kids[ppid], pid)
		comm[pid] = strings.Join(f[2:], " ")
	}
	name := filepath.Base(exe)
	if len(name) > 15 { // Linux keeps 15 characters of the name
		name = name[:15]
	}
	queue := []int{parent}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, k := range kids[p] {
			if filepath.Base(comm[k]) == name || strings.HasPrefix(filepath.Base(comm[k]), name) {
				return k
			}
			queue = append(queue, k)
		}
	}
	return 0
}

// memoryOf reads a process's resident memory and its peak, in KB.
func memoryOf(pid int) (rss, peak int) {
	if b, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid)); err == nil {
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Fields(l)
			if len(f) < 2 {
				continue
			}
			switch f[0] {
			case "VmRSS:":
				rss, _ = strconv.Atoi(f[1])
			case "VmHWM:":
				peak, _ = strconv.Atoi(f[1])
			}
		}
		if rss > 0 {
			return rss, peak
		}
	}
	out, err := exec.Command("ps", "-o", "rss=", "-p", strconv.Itoa(pid)).Output()
	if err == nil {
		rss, _ = strconv.Atoi(strings.TrimSpace(string(out)))
	}
	return rss, 0
}

func shQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
