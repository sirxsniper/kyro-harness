package bg

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

// Kyro's own processes are this user's, in its sign-in session, started
// after it or below it; any other (a service's, another user's, one from
// before Kyro, another session's) is not, nor is Kyro itself.
func TestMarkOwn(t *testing.T) {
	all := []Running{
		{Proc: Proc{PID: 10, PPID: 1, Created: "100", Name: "explorer.exe"}, Session: 1, Mine: true}, // the user's, from before
		{Proc: Proc{PID: 50, PPID: 10, Created: "300", Name: "kyro.exe"}, Session: 1, Mine: true},    // Kyro itself
		{Proc: Proc{PID: 60, PPID: 50, Created: "400", Name: "bash.exe"}, Session: 1, Mine: true},    // its command's shell
		{Proc: Proc{PID: 70, PPID: 60, Created: "500", Name: "php.exe"}, Session: 1, Mine: true},     // the server it started
		{Proc: Proc{PID: 80, PPID: 999, Created: "600", Name: "php.exe"}, Session: 1, Mine: true},    // its shell gone: started after Kyro
		{Proc: Proc{PID: 812, PPID: 20, Created: "200", Name: "ssh.exe"}, Session: 0, Mine: true},    // the helper's tunnel, in the services' session
		{Proc: Proc{PID: 820, PPID: 20, Created: "700", Name: "ssh.exe"}, Session: 0, Mine: true},    // another session's, started later
		{Proc: Proc{PID: 830, PPID: 4, Created: "800", Name: "svchost.exe"}, Session: 1},             // another user's
		{Proc: Proc{PID: 840, PPID: 10, Created: "", Name: "elevated.exe"}, Session: 1, Mine: false}, // run as administrator: not opened
		{Proc: Proc{PID: 850, PPID: 10, Created: "250", Name: "php.exe"}, Session: 1, Mine: true},    // the user's php, from before Kyro
	}
	got := map[int]bool{}
	for _, r := range markOwn(all, 50, "300", 1) {
		got[r.PID] = r.Own
	}
	for pid, own := range map[int]bool{10: false, 50: false, 60: true, 70: true, 80: true, 812: false, 820: false, 830: false, 840: false, 850: false} {
		if got[pid] != own {
			t.Errorf("PID %d: own %v, want %v", pid, got[pid], own)
		}
	}
}

// On this system: a program this test starts is its own, the test itself
// and the program that started it are not. Only the program it started is
// ended, by the test itself.
func TestRunningProcsHere(t *testing.T) {
	if testing.Short() {
		t.Skip("starts a process")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), standInEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	time.Sleep(200 * time.Millisecond)
	rs, err := RunningProcs()
	if err != nil {
		t.Skipf("no process list here: %v", err)
	}
	own := map[int]bool{}
	seen := map[int]bool{}
	for _, r := range rs {
		own[r.PID], seen[r.PID] = r.Own, true
	}
	if !seen[cmd.Process.Pid] || !own[cmd.Process.Pid] {
		t.Errorf("the program this test started: seen %v, own %v", seen[cmd.Process.Pid], own[cmd.Process.Pid])
	}
	if own[os.Getpid()] {
		t.Error("the test itself is its own")
	}
	if p := os.Getppid(); seen[p] && own[p] {
		t.Error("the program that started the test is its own")
	}
	others := 0
	for _, r := range rs {
		if !r.Own {
			others++
		}
	}
	if others == 0 {
		t.Error("every process is the test's own")
	}
}
