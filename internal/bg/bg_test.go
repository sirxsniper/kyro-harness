package bg

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

// goTool is the go command of the toolchain running the tests.
func goTool() string {
	g := filepath.Join(runtime.GOROOT(), "bin", "go")
	if runtime.GOOS == "windows" {
		g += ".exe"
	}
	if _, err := os.Stat(g); err == nil {
		return g
	}
	return "go"
}

var (
	kyroOnce sync.Once
	kyroBin  string
	kyroErr  error
	kyroDir  string
)

// builtKyro is Kyro Code built as a release is (-trimpath, -s -w and the
// version set), once per package run, into a folder of its own.
func builtKyro(t *testing.T) string {
	t.Helper()
	if testing.Short() {
		t.Skip("builds Kyro Code")
	}
	kyroOnce.Do(func() {
		kyroDir, kyroErr = os.MkdirTemp("", "kyro-bg-test-")
		if kyroErr != nil {
			return
		}
		kyroBin = filepath.Join(kyroDir, "kyro"+exeSuffix())
		out, err := exec.Command(goTool(), "build", "-trimpath", "-ldflags",
			"-s -w -X github.com/sirxsniper/kyro-harness/internal/version.Version=v0.1.69-test",
			"-o", kyroBin, "../../cmd/kyro").CombinedOutput()
		if err != nil {
			kyroErr = err
			kyroBin = string(out)
		}
	})
	if kyroErr != nil {
		t.Fatalf("building Kyro Code: %v\n%s", kyroErr, kyroBin)
	}
	return kyroBin
}

// standInEnv makes a copy of the test program wait two minutes: go test's
// binary is not Kyro Code. A copy of the system's sleep does not do
// everywhere: where all of coreutils is one program, it goes by its name.
const standInEnv = "KYRO_TEST_STAND_IN"

func TestMain(m *testing.M) {
	if os.Getenv(standInEnv) != "" {
		time.Sleep(2 * time.Minute)
		return
	}
	code := m.Run()
	if kyroDir != "" {
		os.RemoveAll(kyroDir)
	}
	os.Exit(code)
}

func exeSuffix() string {
	if runtime.GOOS == "windows" {
		return ".exe"
	}
	return ""
}

// copyFile copies src to dst, executable.
func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	os.MkdirAll(filepath.Dir(dst), 0o755)
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	out.Close()
}

// systemProgram is a program every system has, which is not Kyro Code.
func systemProgram() string {
	if runtime.GOOS == "windows" {
		return filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE")
	}
	for _, p := range []string{"/bin/sleep", "/usr/bin/sleep"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return "/bin/sleep"
}

func TestRegistryRoundTrip(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	retry := time.Date(2026, 12, 20, 16, 40, 0, 0, time.UTC)
	e := Entry{ID: "3f2a9c", Kind: KindRemote, Folder: "/work/app", Conversation: Conversation{Log: "/x/a.jsonl", Title: "Fix the login retry", Turns: 3},
		Remote: &Remote{Session: "kyro-3f2a9c00", URL: "https://k/remote/Q", Server: "kyro", State: "retrying", Viewers: 1, RetryAt: &retry},
		Model:  "kyro/velo", ModelName: "Velo", Mode: "bypass", State: StateWorking}
	r, err := Register(e, "v0.1.69")
	if err != nil {
		t.Fatal(err)
	}
	got, err := Read("3f2a9c")
	if err != nil {
		t.Fatal(err)
	}
	if got.PID != os.Getpid() || got.Created == "" || got.Version != "v0.1.69" || got.Exe == "" || got.Remote == nil ||
		!got.Remote.RetryAt.Equal(retry) || got.Conversation.Title != "Fix the login retry" || got.Mode != "bypass" {
		t.Fatalf("read back: %+v", got)
	}
	if runtime.GOOS != "windows" {
		fi, _ := os.Stat(EntryPath("3f2a9c"))
		if fi.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", fi.Mode())
		}
	}
	b, _ := os.ReadFile(EntryPath("3f2a9c"))
	for _, word := range []string{"token", "kyro_at_", "key"} {
		if strings.Contains(strings.ToLower(string(b)), word) {
			t.Fatalf("the entry holds %q:\n%s", word, b)
		}
	}
	// Update holds a change back for 2 seconds; Flush writes it.
	r.Update(func(e *Entry) { e.State = StateIdle })
	if got, _ := Read("3f2a9c"); got.State != StateWorking {
		t.Fatalf("written at once: %s", got.State)
	}
	r.Flush()
	if got, _ := Read("3f2a9c"); got.State != StateIdle {
		t.Fatalf("flushed: %s", got.State)
	}
	r.Set(func(e *Entry) { e.State = StateWaiting })
	if got, _ := Read("3f2a9c"); got.State != StateWaiting {
		t.Fatalf("set: %s", got.State)
	}
	// A screen is kept by its PID.
	s, _ := Register(Entry{Kind: KindScreen, Folder: "/work/app"}, "v0.1.69")
	if _, err := os.Stat(ProcPath(os.Getpid())); err != nil {
		t.Fatal(err)
	}
	if len(Entries()) != 1 || len(ProcEntries()) != 1 {
		t.Fatalf("entries: %d sessions, %d procs", len(Entries()), len(ProcEntries()))
	}
	r.Close()
	s.Close()
	if _, err := os.Stat(EntryPath("3f2a9c")); err == nil {
		t.Fatal("closed entry still there")
	}
}

// An entry is stale when its process is gone, when the PID is another
// process's (the creation time differs), or when the program is not Kyro
// Code; a reader removes it, and a background session gets an ended
// record saying the process is gone.
func TestStaleEntries(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	self, _ := CreatedOf(os.Getpid())
	cases := []Entry{
		{ID: "dead01", Kind: KindRemote, PID: 0x7ffffff0, Created: "1"},
		{ID: "wrong1", Kind: KindRemote, PID: os.Getpid(), Created: self + "1"},
		{ID: "notky1", Kind: KindRemote, PID: os.Getpid(), Created: self}, // the test binary is not Kyro Code
	}
	for _, e := range cases {
		if err := WriteJSON(EntryPath(e.ID), e); err != nil {
			t.Fatal(err)
		}
	}
	WriteJSON(ProcPath(0x7ffffff1), Entry{Kind: KindScreen, PID: 0x7ffffff1, Created: "1"})
	live, procs := Clean()
	if len(live) != 0 || len(procs) != 0 {
		t.Fatalf("live: %+v %+v", live, procs)
	}
	for _, e := range cases {
		if _, err := os.Stat(EntryPath(e.ID)); err == nil {
			t.Errorf("%s: still registered", e.ID)
		}
		en, err := ReadEnded(e.ID)
		if err != nil || !strings.Contains(en.Why, "the process is gone") {
			t.Errorf("%s: ended %+v %v", e.ID, en, err)
		}
	}
	if len(ProcEntries()) != 0 {
		t.Fatal("stale screen entry kept")
	}
}

func TestRunIDCollisions(t *testing.T) {
	a := "kyro-3f2a9c11223344556677889900"
	if id := RunID(a, nil); id != "3f2a9c" {
		t.Fatalf("plain: %s", id)
	}
	// Another running session with the same 6: the newcomer takes 8.
	taken := map[string]string{"3f2a9c": "kyro-3f2a9cffeeddccbbaa99887766"}
	if id := RunID(a, taken); id != "3f2a9c11" {
		t.Fatalf("clash: %s", id)
	}
	// Its own entry is no clash.
	if id := RunID(a, map[string]string{"3f2a9c": a}); id != "3f2a9c" {
		t.Fatalf("own: %s", id)
	}
	taken["3f2a9c11"] = "kyro-3f2a9c1100000000000000000000"
	if id := RunID(a, taken); id != "3f2a9c1122" {
		t.Fatalf("two clashes: %s", id)
	}
	if id, many := Match("3f2a", []string{"3f2a9c", "b81e07"}); id != "3f2a9c" || many != nil {
		t.Fatalf("prefix: %q %v", id, many)
	}
	if id, many := Match("kyro-3f2a9c", []string{"3f2a9c"}); id != "3f2a9c" || many != nil {
		t.Fatalf("with kyro-: %q %v", id, many)
	}
	if id, many := Match("3f2", []string{"3f2a9c"}); id != "" || many != nil {
		t.Fatalf("too short: %q %v", id, many)
	}
	if id, many := Match("3f2a", []string{"3f2a9c", "3f2a00"}); id != "" || len(many) != 2 {
		t.Fatalf("ambiguous: %q %v", id, many)
	}
}

// Ended sessions are listed for a day by kyro ps and their folders swept
// after 7 days; a lock file nobody holds goes after 30 days.
func TestEndedSweep(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	WriteEnded("aaaaaa", Ended{Why: "Stopped by kyro stop.", By: "stop", At: time.Now().Add(-time.Hour)})
	WriteEnded("bbbbbb", Ended{Why: "old", By: "stop", At: time.Now().Add(-8 * 24 * time.Hour)})
	WriteEnded("cccccc", Ended{Why: "two days", By: "stop", At: time.Now().Add(-48 * time.Hour)})
	if got := EndedSince(time.Now().Add(-24 * time.Hour)); len(got) != 1 || got[0].ID != "aaaaaa" {
		t.Fatalf("ended in the last day: %+v", got)
	}
	f, ok, _ := LockRemote("kyro-held")
	if !ok || f == nil {
		t.Fatal("lock")
	}
	free, _, _ := LockRemote("kyro-free2")
	UnlockRemote(free)
	old := time.Now().Add(-31 * 24 * time.Hour)
	for _, n := range []string{"kyro-held", "kyro-free2"} {
		os.Chtimes(remoteLockPath(n), old, old)
	}
	Sweep()
	if _, err := os.Stat(RunFolder("bbbbbb")); err == nil {
		t.Fatal("the folder of a session ended 8 days ago is kept")
	}
	for _, id := range []string{"aaaaaa", "cccccc"} {
		if _, err := os.Stat(RunFolder(id)); err != nil {
			t.Fatalf("%s swept too soon", id)
		}
	}
	if _, err := os.Stat(remoteLockPath("kyro-free2")); err == nil {
		t.Fatal("an old lock nobody holds is kept")
	}
	if _, err := os.Stat(remoteLockPath("kyro-held")); err != nil {
		t.Fatal("a held lock was swept")
	}
	UnlockRemote(f)
}

func TestFolderPointer(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	if _, ok := ReadLast(root); ok {
		t.Fatal("a pointer from nowhere")
	}
	if err := WriteLast(root, Last{Log: "/s/a.jsonl", Session: "kyro-ab", URL: "https://k/remote/x"}); err != nil {
		t.Fatal(err)
	}
	l, ok := ReadLast(root)
	if !ok || l.Log != "/s/a.jsonl" || l.Session != "kyro-ab" || l.At.IsZero() {
		t.Fatalf("pointer: %+v", l)
	}
	if _, ok := ReadLast(t.TempDir()); ok {
		t.Fatal("another folder's pointer")
	}
}

// A file being read is replaced whole: on Windows the rename waits for
// the reader.
func TestRenameRetry(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	p := EntryPath("rrrrrr")
	WriteJSON(p, Entry{ID: "rrrrrr", State: StateIdle})
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		f.Close()
	}()
	if err := WriteJSON(p, Entry{ID: "rrrrrr", State: StateWorking}); err != nil {
		t.Fatalf("written while read: %v", err)
	}
	if e, _ := Read("rrrrrr"); e.State != StateWorking {
		t.Fatalf("state %s", e.State)
	}
}

func TestIdentityKyroCode(t *testing.T) {
	bin := builtKyro(t)
	// A -trimpath build keeps no -ldflags in its build info: the version
	// is the module's when the build stamped one, else not known.
	v, ok := Identify(bin)
	if !ok || v == "(devel)" {
		t.Fatalf("Kyro Code: %q %v", v, ok)
	}
	// Without -trimpath the -ldflags are kept, and the version with them.
	plain := filepath.Join(t.TempDir(), "kyro"+exeSuffix())
	if out, err := exec.Command(goTool(), "build", "-ldflags", "-X github.com/sirxsniper/kyro-harness/internal/version.Version=v0.1.69-test",
		"-o", plain, "../../cmd/kyro").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if v, ok := Identify(plain); !ok || v != "v0.1.69-test" {
		t.Fatalf("Kyro Code built without -trimpath: %q %v", v, ok)
	}
}

// A release build records nothing from git (-buildvcs=false, so release.sh
// and the release workflow build the same bytes): a Windows one's version
// is the product version its version resource names, as internal/winres
// makes it. A program with no version resource, or no Windows program,
// names none.
func TestVersionFromTheWindowsResource(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module rvtest\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	build := func(name string) string {
		t.Helper()
		exe := filepath.Join(t.TempDir(), name)
		cmd := exec.Command(goTool(), "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-o", exe, ".")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOOS=windows", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=", "GOWORK=off", "GOTOOLCHAIN=local")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("building %s: %v\n%s", name, err, out)
		}
		return exe
	}
	bare := build("bare.exe")
	if out, err := exec.Command(goTool(), "run", "../winres", "-version", "v0.1.82-rc.1", "-out", dir, "-arch", "amd64").CombinedOutput(); err != nil {
		t.Fatalf("winres: %v\n%s", err, out)
	}
	stamped := build("stamped.exe")
	if v := resourceVersion(stamped); v != "v0.1.82-rc.1" {
		t.Fatalf("the version resource's version: %q", v)
	}
	// A script is no Windows program.
	script := filepath.Join(dir, "script.cmd")
	os.WriteFile(script, []byte("@echo kyro"), 0o644)
	for _, p := range []string{bare, script, filepath.Join(dir, "missing.exe")} {
		if v := resourceVersion(p); v != "" {
			t.Errorf("%s: %q, want none", p, v)
		}
	}
}

// None of these is Kyro Code, whatever its name: a system program copied
// as kyro (the engine's kyro.exe is a C++ program like it), an empty file,
// a script, a Go program of another module, another main package of this
// module, and go test's binary of cmd/kyro.
func TestIdentityNotKyroCode(t *testing.T) {
	if testing.Short() {
		t.Skip("builds programs")
	}
	dir := t.TempDir()
	name := "kyro" + exeSuffix()
	engine := filepath.Join(dir, "Kyro Engine", "engine", "bin", name)
	copyFile(t, systemProgram(), engine)
	empty := filepath.Join(dir, "empty", name)
	os.MkdirAll(filepath.Dir(empty), 0o755)
	os.WriteFile(empty, nil, 0o755)
	script := filepath.Join(dir, "script", "kyro")
	os.MkdirAll(filepath.Dir(script), 0o755)
	os.WriteFile(script, []byte("#!/bin/sh\necho kyro\n"), 0o755)
	// A Go program of another module, named kyro.
	other := filepath.Join(dir, "othermod")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "go.mod"), []byte("module example.com/kyro\n\ngo 1.21\n"), 0o644)
	os.WriteFile(filepath.Join(other, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644)
	otherBin := filepath.Join(dir, "other", name)
	cmd := exec.Command(goTool(), "build", "-o", otherBin, ".")
	cmd.Dir = other
	cmd.Env = append(os.Environ(), "GOFLAGS=", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("building another module: %v\n%s", err, out)
	}
	// Another main package of this module.
	mcp := filepath.Join(dir, "mcp", name)
	if out, err := exec.Command(goTool(), "build", "-o", mcp, "../mcp/testdata/mcpserver").CombinedOutput(); err != nil {
		t.Fatalf("building the test MCP server: %v\n%s", err, out)
	}
	// go test's binary of cmd/kyro.
	testBin := filepath.Join(dir, "test", name)
	if out, err := exec.Command(goTool(), "test", "-c", "-o", testBin, "../../cmd/kyro").CombinedOutput(); err != nil {
		t.Fatalf("go test -c: %v\n%s", err, out)
	}
	for _, p := range []string{engine, empty, script, otherBin, mcp, testBin, filepath.Join(dir, "missing", name)} {
		if v, ok := Identify(p); ok {
			t.Errorf("%s taken for Kyro Code (%q)", p, v)
		}
	}
}

// The parents of a process are walked while each was created before its
// child; a PID reused by a later process is not followed.
func TestAncestorsLeftAlone(t *testing.T) {
	table := []Proc{
		{PID: 1, PPID: 0, Created: "100"},
		{PID: 50, PPID: 1, Created: "200"},  // the terminal's shell
		{PID: 60, PPID: 50, Created: "300"}, // the screen of Kyro Code
		{PID: 70, PPID: 60, Created: "400"}, // its tool's shell
		{PID: 80, PPID: 70, Created: "500"}, // kyro --kill
	}
	got := Ancestors(80, table)
	for _, pid := range []int{70, 60, 50, 1} {
		if !got[pid] {
			t.Errorf("PID %d is an ancestor", pid)
		}
	}
	if got[80] {
		t.Error("a process is not its own ancestor")
	}
}

func TestReusedPIDNotFollowed(t *testing.T) {
	table := []Proc{
		{PID: 60, PPID: 1, Created: "900"}, // took the PID of the parent after it ended
		{PID: 80, PPID: 60, Created: "500"},
	}
	if got := Ancestors(80, table); got[60] {
		t.Fatal("a parent PID reused after the child started is followed")
	}
}

// A process that runs a program that is not Kyro Code is a candidate by
// its name and is left alone; nothing is sent to it, and it still runs.
func TestSurveyLeavesTheEngineAlone(t *testing.T) {
	if testing.Short() {
		t.Skip("starts processes")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	dir := t.TempDir()
	engine := filepath.Join(dir, "Kyro Engine", "engine", "bin", "kyro"+exeSuffix())
	src, args := systemProgram(), []string{"-n", "120", "127.0.0.1"}
	if runtime.GOOS != "windows" {
		src, args = os.Args[0], nil
	}
	copyFile(t, src, engine)
	cmd := exec.Command(engine, args...)
	cmd.Env = append(os.Environ(), standInEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		cmd.Process.Kill()
		cmd.Wait()
	}()
	time.Sleep(300 * time.Millisecond)
	targets, _ := Survey(dir)
	found := false
	for _, tg := range targets {
		if tg.PID == cmd.Process.Pid {
			found = true
			if tg.Leave != LeaveNotKyro {
				t.Fatalf("the engine-like program: %+v", tg)
			}
		}
		if tg.Leave == "" {
			t.Fatalf("a target to stop in the test's folder: %+v", tg)
		}
	}
	if !found {
		t.Fatalf("the engine-like program was not looked at: %+v", targets)
	}
	// Stop is never given it; hardEnd and requestStop refuse it.
	created, _ := CreatedOf(cmd.Process.Pid)
	if err := hardEnd(cmd.Process.Pid, created); err == nil {
		t.Fatal("hardEnd ended a program that is not Kyro Code")
	}
	if runtime.GOOS != "windows" {
		if err := requestStop(cmd.Process.Pid, created); err == nil {
			t.Fatal("a stop request was sent to a program that is not Kyro Code")
		}
	}
	if !Alive(cmd.Process.Pid, created) {
		t.Fatal("the engine-like program was ended")
	}
}

// A process that cannot be opened from here (run as administrator) is known
// by its program file: the engine is left alone as not Kyro Code (kyro ps
// --all listed it as a Kyro Code that cannot be ended, 21 Dec 2026), one
// whose file cannot be read is still named.
func TestSurveyUnopened(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	name := "kyro" + exeSuffix()
	engine := filepath.Join(t.TempDir(), "Kyro Engine", name)
	copyFile(t, systemProgram(), engine)
	was := procTable
	defer func() { procTable = was }()
	procTable = func() ([]Proc, error) {
		return []Proc{
			{PID: 1 << 30, Name: name, Image: engine, Err: ErrNotOurs},
			{PID: 1<<30 + 4, Name: name, Image: engine + ".gone", Err: ErrNotOurs},
			{PID: 1<<30 + 8, Name: name, Err: ErrNotOurs},
		}, nil
	}
	targets, _ := Survey("")
	got := map[int]Target{}
	for _, tg := range targets {
		got[tg.PID] = tg
	}
	if tg := got[1<<30]; tg.Leave != LeaveNotKyro || tg.Err != nil {
		t.Errorf("the engine run as administrator: %+v", tg)
	}
	if tg := got[1<<30+8]; !errors.Is(tg.Err, ErrNotOurs) || tg.Image != name {
		t.Errorf("a program whose file is not known: %+v", tg)
	}
}

// What a process started, and what those started, are its descendants;
// a parent PID taken by a later process is not followed.
func TestDescendants(t *testing.T) {
	table := []Proc{
		{PID: 60, PPID: 50, Created: "300", Name: "kyro"},  // the session (gone already in real life)
		{PID: 70, PPID: 60, Created: "400", Name: "bash"},  // its command's shell
		{PID: 80, PPID: 70, Created: "500", Name: "kyro"},  // the engine that shell started
		{PID: 90, PPID: 60, Created: "250", Name: "other"}, // created before the session: its PPID is a reused one
		{PID: 95, PPID: 90, Created: "600", Name: "child"},
		{PID: 99, PPID: 1, Created: "700", Name: "unrelated"},
	}
	got := Descendants(60, "300", table)
	var pids []int
	for _, p := range got {
		pids = append(pids, p.PID)
	}
	if len(pids) != 2 || pids[0] != 70 || pids[1] != 80 {
		t.Fatalf("descendants: %v", pids)
	}
}

// A background session ended by force wrote nothing itself: its ended.json
// says it was ended by force, by whom and after how long, never "the
// process is gone".
func TestForcedEndRecorded(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	e := Entry{ID: "f00d01", Kind: KindRemote, PID: 1234, Created: "1", Folder: "/work", Conversation: Conversation{Log: "/work/c.jsonl", Title: "t"},
		Remote: &Remote{URL: "https://console/remote/x"}}
	if err := WriteJSON(EntryPath(e.ID), e); err != nil {
		t.Fatal(err)
	}
	forcedEnd(e, "kyro --kill", 10*time.Second)
	en, err := ReadEnded(e.ID)
	if err != nil || en.By != "forced" || en.Why != "Ended by force by kyro --kill after 10 s: it did not stop when asked." || en.URL != "https://console/remote/x" || en.Conversation != "/work/c.jsonl" {
		t.Fatalf("ended.json: %+v %v", en, err)
	}
	if _, err := os.Stat(EntryPath(e.ID)); err == nil {
		t.Fatal("the entry stays")
	}
}

// This process runs as this user; a PID that runs nothing is no process.
func TestOwnedByMe(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("no process list here")
	}
	if err := OwnedByMe(os.Getpid()); err != nil {
		t.Fatalf("this process: %v", err)
	}
	if _, err := prove(os.Getpid(), SelfCreated()); errors.Is(err, ErrNotOurs) {
		t.Fatalf("prove refuses this process as another user's: %v", err)
	}
	if runtime.GOOS == "linux" && os.Getuid() != 0 {
		// PID 1 runs as root.
		if err := OwnedByMe(1); !errors.Is(err, ErrNotOurs) {
			t.Fatalf("PID 1: %v", err)
		}
	}
}

// A stop file is keyed to one process (its PID and creation time), and
// one nobody read for an hour is swept.
func TestStopFile(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	p := stopFile(4321, "99")
	if filepath.Base(p) != "4321.99" || filepath.Base(filepath.Dir(p)) != "stop" {
		t.Fatalf("stop file %s", p)
	}
	os.MkdirAll(filepath.Dir(p), 0o700)
	os.WriteFile(p, nil, 0o600)
	fresh := stopFile(4322, "99")
	os.WriteFile(fresh, nil, 0o600)
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(p, old, old)
	Sweep()
	if _, err := os.Stat(p); err == nil {
		t.Fatal("an old stop file stays")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Fatal("a fresh stop file was swept")
	}
	// It is no session's folder either.
	for _, en := range EndedSince(time.Time{}) {
		if en.ID == "stop" {
			t.Fatal("the stop folder is taken for a session")
		}
	}
}

// On Windows a Kyro Code in another sign-in session (an ssh login, a
// scheduled task) cannot open the stop event: its stop file asks instead,
// and is taken away once read.
func TestListenStopReadsTheStopFile(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("the stop file is Windows' way across sign-in sessions")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	got := make(chan struct{}, 2)
	cancel := ListenStop(func() { got <- struct{}{} })
	defer cancel()
	p := stopFile(os.Getpid(), SelfCreated())
	os.MkdirAll(filepath.Dir(p), 0o700)
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(3 * time.Second):
		t.Fatal("the stop file was not read")
	}
	if _, err := os.Stat(p); err == nil {
		t.Fatal("the stop file stays")
	}
}

// ~/.kyro may be shared with other Kyro programs (an older Kyro app keeps
// run/children there): the sweep removes only Kyro Code's own session
// folders, a run id holding a session's files, however old anything else
// is, and nothing else is listed as a session.
func TestSweepLeavesOtherFolders(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	old := time.Now().Add(-30 * 24 * time.Hour)
	others := []string{filepath.Join(Dir(), "children"), RunFolder("abcdef12"), RunFolder("deadbeefzz")}
	os.MkdirAll(others[0], 0o700)
	os.WriteFile(filepath.Join(others[0], "20808.json"), []byte(`{"owner_pid": 20808, "children": []}`), 0o600)
	os.MkdirAll(others[1], 0o700) // a run id's name, but none of a session's files
	os.WriteFile(filepath.Join(others[1], "notes.txt"), []byte("x"), 0o600)
	os.MkdirAll(others[2], 0o700)
	os.WriteFile(filepath.Join(others[2], "session.log"), []byte("x"), 0o600)
	gone := RunFolder("0a0b0c")
	os.MkdirAll(gone, 0o700)
	os.WriteFile(filepath.Join(gone, "session.log"), []byte("x"), 0o600)
	for _, d := range append(others, gone) {
		os.Chtimes(d, old, old)
	}
	Sweep()
	for _, d := range others {
		if _, err := os.Stat(d); err != nil {
			t.Errorf("%s was removed", d)
		}
	}
	if _, err := os.Stat(gone); err == nil {
		t.Error("an old session's folder with no ended.json stays")
	}
	for _, n := range []string{"children", "stop", "procs", "last", "remote", "deadbeefzz", "ABCDEF", "abc12"} {
		if IsRunID(n) {
			t.Errorf("%q taken for a run id", n)
		}
	}
	for _, n := range []string{"3f2a9c", "3f2a9c1d", "abc123"} {
		if !IsRunID(n) {
			t.Errorf("%q is a run id", n)
		}
	}
}
