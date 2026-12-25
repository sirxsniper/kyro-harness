package tools

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// standInServe makes this test program a stand-in server when it is started
// with it set: it listens on the port it names (0: any) on the loopback
// until it is ended.
const standInServe = "KYRO_TEST_STAND_IN_SERVE"

// standInOpen makes this test program a stand-in for a program opened for
// the user when it is started with it set: it writes its PID to the file
// it names, listens on nothing and ends 3 seconds later.
const standInOpen = "KYRO_TEST_STAND_IN_OPEN"

func init() {
	if pidFile, ok := os.LookupEnv(standInOpen); ok {
		os.WriteFile(pidFile, []byte(strconv.Itoa(os.Getpid())), 0o600)
		time.Sleep(3 * time.Second)
		os.Exit(0)
	}
	port, ok := os.LookupEnv(standInServe)
	if !ok {
		return
	}
	l, err := net.Listen("tcp", "127.0.0.1:"+port)
	if err != nil {
		os.Exit(3)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	time.Sleep(time.Minute) // ended by the test well before
	os.Exit(0)
}

// shellEnv is an env with background work and a POSIX shell, and the
// command that starts this program as a stand-in server on port (0: any)
// with its output thrown away, as a model writes it.
func shellEnv(t *testing.T, port int) (*Env, string) {
	t.Helper()
	sh := DefaultShell()
	if powerShell(sh) {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	env.Shell = sh
	t.Setenv(standInServe, strconv.Itoa(port))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return env, fmt.Sprintf("%q > /dev/null 2>&1", filepath.ToSlash(exe))
}

// listening waits until the process pid listens, and gives its ports.
func listening(t *testing.T, pid int) []int {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if ps := portsOf([]bg.Running{{Proc: bg.Proc{PID: pid}}})[pid]; len(ps) > 0 {
			return ps
		}
	}
	t.Fatalf("PID %d never listened", pid)
	return nil
}

var reJobPID = regexp.MustCompile(`\(PID (\d+), port (\d+)\)`)

// A server started with & inside a command outlives it: Kyro takes it in as
// a background job, with its port, and jobs stop ends it, and only it.
func TestLeftRunningBecomesAJob(t *testing.T) {
	env, serve := shellEnv(t, 0)
	r := run(t, env, RunShell{}, map[string]any{"command": serve + " & sleep 1; echo started"})
	if r.IsError || !strings.Contains(r.Content, "started") {
		t.Fatalf("the command: %+v", r)
	}
	m := reJobPID.FindStringSubmatch(r.Content)
	if m == nil || !strings.Contains(r.Content, "Left running when the command ended:") || !strings.Contains(r.Content, "It is background job 1 now: the jobs tool (action stop, id 1) ends it") {
		t.Fatalf("what it left is not told: %s", r.Content)
	}
	pid, _ := strconv.Atoi(m[1])
	created, err := bg.CreatedOf(pid)
	if err != nil {
		t.Fatalf("the server it left does not run: %v", err)
	}
	items := env.BG.List()
	if len(items) != 1 || !items[0].Running || items[0].Kind != KindShell || len(items[0].Ports) != 1 || strconv.Itoa(items[0].Ports[0]) != m[2] {
		t.Fatalf("jobs: %+v", items)
	}
	if l := items[0].Line(); !strings.Contains(l, "port "+m[2]) {
		t.Fatalf("its line: %s", l)
	}
	r = run(t, env, JobsTool{}, map[string]any{"action": "stop", "id": float64(1)})
	if !strings.Contains(r.Content, "stopped after") || !strings.Contains(r.Content, "Its output is not kept") ||
		!strings.Contains(r.Content, "What its command left running has ended: ") || strings.Contains(r.Content, "Left running by its command") ||
		!strings.Contains(r.Content, fmt.Sprintf("PID %d and all it started ended: nothing of it runs now or listens on port %s.", pid, m[2])) {
		t.Fatalf("stop: %s", r.Content)
	}
	for deadline := time.Now().Add(5 * time.Second); bg.Alive(pid, created); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the server still runs after jobs stop")
		}
	}

	// A command that leaves nothing is told nothing.
	r = run(t, env, RunShell{}, map[string]any{"command": "echo plain"})
	if strings.Contains(r.Content, "Left running") || len(env.BG.List()) != 1 {
		t.Fatalf("a plain command: %s", r.Content)
	}
}

// A background job whose shell ends while what it started runs on is
// still running, until that ends; StopShells ends it and says what it was.
func TestBackgroundJobRunsAsLongAsWhatItLeft(t *testing.T) {
	env, serve := shellEnv(t, 0)
	r := run(t, env, RunShell{}, map[string]any{"command": serve + " & echo started", "is_background": true})
	if r.IsError {
		t.Fatalf("start: %+v", r)
	}
	var it BackgroundItem
	for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		it, _ = env.BG.Get(1)
		if it.Procs != "" || time.Now().After(deadline) {
			break
		}
	}
	if !it.Running || it.Procs == "" {
		t.Fatalf("after its shell ended: %+v", it)
	}
	stopped := env.BG.StopShells("Kyro")
	if len(stopped) != 1 || stopped[0].Running || stopped[0].StoppedBy != "Kyro" || len(stopped[0].Ports) != 1 {
		t.Fatalf("stopped: %+v", stopped)
	}
	if line := StoppedLine(stopped); !strings.HasPrefix(line, "job 1 (") || !strings.Contains(line, ", port ") {
		t.Fatalf("the line: %s", line)
	}
}

// A server on a reserved port is ended at once, however it was started;
// one started as a job is stopped. The command is told to use another port.
func TestReservedPortIsEnded(t *testing.T) {
	port := FreePort(nil)
	env, serve := shellEnv(t, port)
	env.Reserved = config.Ports{{Lo: port, Hi: port}}
	env.Port = 8123
	r := run(t, env, RunShell{}, map[string]any{"command": serve + " & sleep 1"})
	if !strings.Contains(r.Content, fmt.Sprintf("Kyro ended what the command left running, ")) || !strings.Contains(r.Content, fmt.Sprintf("port %d is reserved in Kyro's settings (reserved_ports). Use another port, such as $KYRO_PORT (8123).", port)) {
		t.Fatalf("the command: %s", r.Content)
	}
	if len(env.BG.List()) != 0 {
		t.Fatalf("it was kept as a job: %+v", env.BG.List())
	}
	for deadline := time.Now().Add(5 * time.Second); !bindable(port); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the server still holds the reserved port")
		}
	}

	r = run(t, env, RunShell{}, map[string]any{"command": serve, "is_background": true})
	if !r.IsError || !strings.Contains(r.Content, fmt.Sprintf("Kyro stopped background job 1: it listens on port %d, which is reserved", port)) {
		t.Fatalf("the job: %+v", r)
	}
	if it, _ := env.BG.Get(1); it.Running {
		t.Fatalf("the job still runs: %+v", it)
	}
}

// A windowed program a command opens for the user (start index.html,
// Start-Process, code .) is theirs: it runs on after the command, as no
// job, so Kyro never stops it and its end wakes no one.
func TestProgramOpenedForTheUserRunsOn(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windowed programs are told by their file on Windows")
	}
	sh := DefaultShell()
	if powerShell(sh) {
		t.Skip("needs a POSIX shell")
	}
	env := bgEnv(t)
	env.Shell = sh
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv(standInOpen, pidFile)
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	was := guiProgram
	guiProgram = func(image string) bool { return strings.EqualFold(filepath.Clean(image), filepath.Clean(exe)) }
	t.Cleanup(func() { guiProgram = was })
	r := run(t, env, RunShell{}, map[string]any{"command": fmt.Sprintf("%q > /dev/null 2>&1 & sleep 1", filepath.ToSlash(exe))})
	if r.IsError || strings.Contains(r.Content, "Left running") || len(env.BG.List()) != 0 {
		t.Fatalf("a program opened for the user is no job: %s %+v", r.Content, env.BG.List())
	}
	b, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(string(b))
	created, err := bg.CreatedOf(pid)
	if err != nil {
		t.Fatalf("it does not run on: %v", err)
	}
	for deadline := time.Now().Add(10 * time.Second); bg.Alive(pid, created); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the stand-in did not end by itself")
		}
	}
}

// What is let go as opened for the user: on Windows windowed programs, a
// shell beside them aside; elsewhere what an opener started. Nothing that
// listens on a port, and no console program.
func TestForTheUser(t *testing.T) {
	was, wasOS := guiProgram, hostOS
	t.Cleanup(func() { guiProgram, hostOS = was, wasOS })
	guiProgram = func(image string) bool { return strings.HasSuffix(image, "msedge.exe") }
	proc := func(image string) bg.Running {
		return bg.Running{Proc: bg.Proc{PID: 1, Name: filepath.Base(image), Image: image}}
	}
	edge, bash, php := proc(`C:\Edge\msedge.exe`), proc(`C:\Git\usr\bin\bash.exe`), proc(`C:\php\php.exe`)
	hostOS = "windows"
	for _, c := range []struct {
		left  []bg.Running
		ports map[int][]int
		want  bool
	}{
		{[]bg.Running{edge, edge}, nil, true},
		{[]bg.Running{bash, edge}, nil, true},
		{[]bg.Running{edge}, map[int][]int{1: {9222}}, false},
		{[]bg.Running{edge, php}, nil, false},
		{[]bg.Running{bash}, nil, false},
	} {
		if got := forTheUser(c.left, c.ports, "start index.html"); got != c.want {
			t.Errorf("%v with ports %v: %v", c.left, c.ports, got)
		}
	}
	hostOS = "linux"
	firefox := bg.Running{Proc: bg.Proc{PID: 1, Name: "firefox"}}
	for command, want := range map[string]bool{"xdg-open index.html": true, "cd web && code .": true, "firefox index.html & sleep 1": false, "node server.js &": false} {
		if got := forTheUser([]bg.Running{firefox}, nil, command); got != want {
			t.Errorf("%s: %v", command, got)
		}
	}
	if runtime.GOOS == "windows" {
		exe, _ := os.Executable()
		if was(exe) {
			t.Error("the test program is a console program")
		}
		if gui := filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"); fileExists(gui) && !was(gui) {
			t.Errorf("%s is a windowed program", gui)
		}
	}
}
