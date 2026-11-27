//go:build linux

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

const hupHelperEnv = "KYRO_HUP_HELPER"

type idleModel struct{}

func (idleModel) Init() tea.Cmd                       { return nil }
func (idleModel) Update(tea.Msg) (tea.Model, tea.Cmd) { return idleModel{}, nil }
func (idleModel) View() string                        { return "" }

// TestHupHelper is the program TestHupStopsJobs closes: a screen with a
// background job running, cleaned up as kyro's main does once the screen
// returns.
func TestHupHelper(t *testing.T) {
	if os.Getenv(hupHelperEnv) != "1" {
		t.Skip("run by TestHupStopsJobs")
	}
	catchHangups() // as kyro's main does before the screen starts
	b := tools.NewBackground()
	tmp := t.TempDir()
	it, err := b.StartShell(tools.DefaultShell(), tmp, "sleep 60", tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	fmt.Printf("KYRO_HUP_JOB %d\n", it.PID)
	p := tea.NewProgram(idleModel{}, tea.WithInput(nil), tea.WithOutput(io.Discard))
	if _, err := p.Run(); err != nil {
		fmt.Println("run:", err)
	}
	// A closed terminal sends another hang-up after the first, which comes
	// while kyro cleans up. Sent to this thread, it is taken before the
	// next line runs.
	runtime.LockOSThread()
	syscall.Tgkill(os.Getpid(), syscall.Gettid(), syscall.SIGHUP)
	runtime.UnlockOSThread()
	tools.StopAllJobs()
}

// A closed window or a dropped SSH connection (SIGHUP) ends the screen the
// way quitting does, so kyro stops its background jobs instead of leaving
// them running with no parent.
func TestHupStopsJobs(t *testing.T) {
	if os.Getenv(hupHelperEnv) == "1" {
		t.Skip("inside the helper")
	}
	cmd := exec.Command(os.Args[0], "-test.run=^TestHupHelper$", "-test.count=1")
	cmd.Env = append(os.Environ(), hupHelperEnv+"=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	pid := 0
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && f[0] == "KYRO_HUP_JOB" {
			pid, _ = strconv.Atoi(f[1])
			break
		}
	}
	if pid == 0 {
		t.Fatal("the helper started no job")
	}
	go io.Copy(io.Discard, out)
	defer syscall.Kill(-pid, syscall.SIGKILL)

	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	deadline := time.After(30 * time.Second)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
wait:
	for {
		cmd.Process.Signal(syscall.SIGHUP)
		select {
		case err := <-exited:
			if err != nil {
				t.Errorf("kyro did not end cleanly on SIGHUP: %v", err)
			}
			break wait
		case <-deadline:
			t.Fatal("kyro did not end on SIGHUP")
		case <-tick.C:
		}
	}
	for end := time.Now().Add(10 * time.Second); alive(pid); {
		if time.Now().After(end) {
			t.Fatalf("the background job %d is still running after SIGHUP", pid)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// alive reports whether a process runs: gone, or ended and not yet reaped,
// is not.
func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	return i < 0 || i+2 >= len(s) || s[i+2] != 'Z'
}
