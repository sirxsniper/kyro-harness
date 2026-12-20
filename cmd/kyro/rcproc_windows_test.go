//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// canBreakAway reports whether a program started here can leave this
// process's job: a test run inside a job that allows no breaking away
// (some terminals, some CI runners) cannot show a session surviving its
// terminal's job.
func canBreakAway(t *testing.T) bool {
	cmd := exec.Command(os.Getenv("SystemRoot")+`\System32\cmd.exe`, "/c", "exit")
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: 0x01000000 | 0x08000000}
	err := cmd.Run()
	return !errors.Is(err, windows.ERROR_ACCESS_DENIED)
}

// descendants are pid and the processes under it.
func descendants(pid int) map[int]bool {
	table, _ := bg.Processes()
	out := map[int]bool{pid: true}
	for changed := true; changed; {
		changed = false
		for _, p := range table {
			if out[p.PPID] && !out[p.PID] {
				out[p.PID] = true
				changed = true
			}
		}
	}
	return out
}

// visibleWindows are the visible top-level windows of the processes in
// pids.
func visibleWindows(pids map[int]bool) []string {
	var found []string
	cb := syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		var pid uint32
		windows.GetWindowThreadProcessId(h, &pid)
		if pids[int(pid)] && windows.IsWindowVisible(h) {
			found = append(found, fmt.Sprintf("window of PID %d", pid))
		}
		return 1
	})
	windows.EnumWindows(cb, unsafe.Pointer(nil))
	return found
}

// TestDetachedHasNoWindow: a background session has a console that is
// never shown, and a command its tools run opens no window either.
func TestDetachedHasNoWindow(t *testing.T) {
	e := newKyroEnv(t)
	e.model.reply = func(last string, n int) []string {
		if strings.Contains(last, "run cmd") {
			return shellCall("c1", "cmd //c echo hi && sleep 2")
		}
		return nil
	}
	out, code := e.runKyro(e.proj, "--rc", "--trust", "--bypass", "run cmd")
	if code != 0 {
		t.Fatalf("start: %s", out)
	}
	id := started(t, out)
	en, _ := bg.Read(id)
	if en.Console != "hidden" {
		t.Fatalf("console %q", en.Console)
	}
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		if w := visibleWindows(descendants(en.PID)); len(w) > 0 {
			t.Fatalf("a window showed: %v", w)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// inJob starts kyro with args in a job of its own with the given limits,
// as a terminal host does, and returns its output once it exits, with the
// job's handle for the caller to close.
func inJob(t *testing.T, e *kyroEnv, limits uint32, args ...string) (string, windows.Handle) {
	t.Helper()
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = limits
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(e.bin, args...)
	cmd.Dir = e.proj
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home, "KYRO_KILL_SCOPE="+procDir, "NO_COLOR=1")
	var outBuf syncBuffer
	cmd.Stdout, cmd.Stderr = &outBuf, &outBuf
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		t.Fatal(err)
	}
	windows.CloseHandle(h)
	cmd.Wait()
	return stripANSI(outBuf.String()), job
}

// TestDetachedSurvivesTheTerminalsJob: started from a terminal host that
// ends its job's programs when it closes, the session breaks away and
// keeps running after the job is closed.
func TestDetachedSurvivesTheTerminalsJob(t *testing.T) {
	if !canBreakAway(t) {
		t.Skip("the tests run inside a job that allows no breaking away")
	}
	e := newKyroEnv(t)
	out, job := inJob(t, e, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE|windows.JOB_OBJECT_LIMIT_BREAKAWAY_OK, "--rc", "--trust")
	id := started(t, out)
	en, _ := bg.Read(id)
	windows.CloseHandle(job)
	time.Sleep(time.Second)
	if !bg.Alive(en.PID, en.Created) || en.Job != "" {
		t.Fatalf("ended with the job: %+v", en)
	}
}

// TestJobWithoutBreakawayWarns: in a job that allows no breaking away the
// session starts inside it, and the start says it ends with its terminal.
func TestJobWithoutBreakawayWarns(t *testing.T) {
	e := newKyroEnv(t)
	out, job := inJob(t, e, windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE, "--rc", "--trust")
	defer windows.CloseHandle(job)
	if !strings.Contains(out, "This terminal ends the programs it started when it closes, so the background session ends with it. Start it from Windows Terminal or PowerShell instead.") {
		t.Fatalf("no warning:\n%s", out)
	}
	id := started(t, out)
	en, _ := bg.Read(id)
	if en.Job != "inside" {
		t.Fatalf("job %q", en.Job)
	}
	if ps, _ := e.runKyro(e.proj, "ps"); !strings.Contains(ps, "ends with its terminal") {
		t.Fatalf("kyro ps:\n%s", ps)
	}
}

// TestKillEndsOnlyProvedByForce: a Kyro Code that cannot answer (started
// suspended: no stop event) is ended by force after the wait, and said so.
func TestKillEndsOnlyProvedByForce(t *testing.T) {
	e := newKyroEnv(t)
	cmd := exec.Command(e.bin, "--rpc", "--trust")
	cmd.Dir = e.proj
	cmd.Env = append(os.Environ(), "KYRO_HOME="+e.home)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer cmd.Process.Kill()
	out, code := e.runKyro(e.proj, "--kill", "--timeout", "2")
	want := fmt.Sprintf("PID %d kyro", cmd.Process.Pid)
	if code != 0 || !strings.Contains(out, want) || !strings.Contains(out, "(it cannot be asked to stop on Windows)") {
		t.Fatalf("exit %d:\n%s", code, out)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("it still runs")
	}
}
