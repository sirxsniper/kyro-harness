//go:build unix

package tools

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/bg"
)

// H-7.1: a job a Kyro Code leaves running when it is asked to stop is
// written to the left file; a later one takes it over as its own: the jobs
// tool lists it as left by an earlier session and reads its log, its
// processes count as its own for the stop check, it never stops it at its
// own end, and it can stop it.
func TestLeftJobsAreTakenOver(t *testing.T) {
	tmp := t.TempDir()
	SetLeftFile(filepath.Join(t.TempDir(), "run", "left", "proj.json"))
	t.Cleanup(func() { SetLeftFile("") })
	first := NewBackground()
	it, err := first.StartJob(JobStart{Shell: DefaultShell(), Dir: tmp, Command: "echo serving; exec sleep 60", Tmp: tmp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { first.Stop(it.ID, "test") })
	waitFor(t, func() bool { b, _ := os.ReadFile(it.Log); return strings.Contains(string(b), "serving") })
	saveLeftJobs() // as the first Kyro Code does at its end, when it leaves the jobs running
	jobs := readLeft(leftFile())
	if len(jobs) != 1 || jobs[0].PGID != it.PID || jobs[0].Log != it.Log || len(jobs[0].Procs) == 0 || jobs[0].Command != "echo serving; exec sleep 60" {
		t.Fatalf("the left file: %+v", jobs)
	}

	later := NewBackground()
	taken := TakeLeftJobs(later)
	if len(taken) != 1 || !taken[0].Left || !taken[0].Running || taken[0].Log != it.Log {
		t.Fatalf("taken: %+v", taken)
	}
	if again := TakeLeftJobs(later); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
	env := &Env{BG: later, Root: tmp, TmpDir: tmp}
	list := JobsTool{}.Run(context.Background(), env, map[string]any{"action": "list"})
	if !strings.Contains(list.Content, "left by an earlier session") {
		t.Fatalf("the list: %s", list.Content)
	}
	out := JobsTool{}.Run(context.Background(), env, map[string]any{"action": "output", "id": float64(taken[0].ID)})
	if !strings.Contains(out.Content, "serving") || !strings.Contains(out.Content, "An earlier session left it running") {
		t.Fatalf("output: %s", out.Content)
	}
	procs, err := bg.RunningProcs()
	if err != nil {
		t.Fatal(err)
	}
	own := false
	for _, p := range procs {
		if p.PID == it.PID {
			own = p.Own
		}
	}
	if !own {
		t.Fatal("the job taken over is not the stop check's own")
	}
	later.StopAll() // the later one's end: not its job to end
	if got, _ := later.Get(taken[0].ID); !got.Running {
		t.Fatal("the end of the later Kyro Code stopped a job it took over")
	}
	if _, err := later.Stop(taken[0].ID, "you"); err != nil {
		t.Fatal(err)
	}
	if got, ended, _ := later.Wait(context.Background(), taken[0].ID, 10*time.Second); !ended || got.State != "stopped" {
		t.Fatalf("stopped: %+v %v", got, ended)
	}
	if TakeLeftJobs(NewBackground()) != nil || readLeft(leftFile()) != nil {
		t.Fatal("a job that ended is still in the left file")
	}
}

// H-7.2: a process number used again by another program is never taken
// for the job that had it: the job's own processes are gone.
func TestLeftJobWithAnotherProgramIsNotTaken(t *testing.T) {
	SetLeftFile(filepath.Join(t.TempDir(), "left.json"))
	t.Cleanup(func() { SetLeftFile("") })
	created, _ := bg.CreatedOf(os.Getpid())
	// This test's own group and process, with another creation time.
	pgid := syscall.Getpgrp()
	writeLeft(leftFile(), []leftJob{{PGID: pgid, Created: "1", Label: "old server", Command: "old server",
		Procs: []leftProc{{PID: os.Getpid(), Created: created + "9"}}}})
	if got := TakeLeftJobs(NewBackground()); len(got) != 0 {
		t.Fatalf("taken: %+v", got)
	}
	if _, err := os.Stat(leftFile()); !os.IsNotExist(err) {
		t.Fatal("a job that is gone stayed in the left file")
	}
}

// H-7.3: the log of a job in the left file survives the scratch sweep,
// however old; another old log goes.
func TestLeftJobLogSurvivesTheSweep(t *testing.T) {
	tmp := t.TempDir()
	SetLeftFile(filepath.Join(t.TempDir(), "left.json"))
	t.Cleanup(func() { SetLeftFile("") })
	kept, gone := filepath.Join(tmp, "job-3-111.log"), filepath.Join(tmp, "job-4-222.log")
	for _, p := range []string{kept, gone} {
		os.WriteFile(p, []byte("output\n"), 0o600)
		old := time.Now().Add(-4 * 24 * time.Hour)
		os.Chtimes(p, old, old)
	}
	writeLeft(leftFile(), []leftJob{{PGID: 1, Log: kept, Procs: []leftProc{{PID: 1}}}})
	sweepScratch(tmp, time.Now(), sweepWalkLimit)
	if _, err := os.Stat(kept); err != nil {
		t.Fatalf("the left job's log was swept: %v", err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatal("an old log was kept")
	}
}

// Review S2 (kyro-agent): with --session-dir each conversation folder has a
// left file of its own, so a job one console chat left running is taken
// only by that chat's next Kyro Code, never by another chat in the same
// project; the sweep keeps the logs of every left file of the project.
func TestLeftJobsStayTheSessionFolders(t *testing.T) {
	tmp := t.TempDir()
	run := filepath.Join(t.TempDir(), "run", "left")
	chatA, chatB := filepath.Join(t.TempDir(), "a"), filepath.Join(t.TempDir(), "b")
	fileA, fileB := LeftFileFor(run, "work-1a2b3c4d", chatA), LeftFileFor(run, "work-1a2b3c4d", chatB)
	if fileA == fileB || filepath.Dir(fileA) != run || !strings.HasPrefix(filepath.Base(fileA), "work-1a2b3c4d.session-") ||
		LeftFileFor(run, "work-1a2b3c4d", "") != filepath.Join(run, "work-1a2b3c4d.json") || LeftFileFor(run, "work-1a2b3c4d", chatA+"/") != fileA {
		t.Fatalf("left files: %s %s", fileA, fileB)
	}
	t.Cleanup(func() { SetLeftFile("") })
	SetLeftFile(fileA)
	first := NewBackground()
	it, err := first.StartJob(JobStart{Shell: DefaultShell(), Dir: tmp, Command: "echo serving; exec sleep 60", Tmp: tmp})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { first.Stop(it.ID, "test") })
	waitFor(t, func() bool { b, _ := os.ReadFile(it.Log); return strings.Contains(string(b), "serving") })
	saveLeftJobs()

	SetLeftFile(fileB) // another chat of the project
	if got := TakeLeftJobs(NewBackground()); len(got) != 0 {
		t.Fatalf("another chat took the job: %+v", got)
	}
	old := time.Now().Add(-4 * 24 * time.Hour)
	os.Chtimes(it.Log, old, old)
	gone := filepath.Join(tmp, "job-9-999.log")
	os.WriteFile(gone, []byte("x\n"), 0o600)
	os.Chtimes(gone, old, old)
	sweepScratch(tmp, time.Now(), sweepWalkLimit) // chat B's sweep of the shared scratch
	if _, err := os.Stat(it.Log); err != nil {
		t.Fatalf("chat A's left job's log was swept by chat B: %v", err)
	}
	if _, err := os.Stat(gone); !os.IsNotExist(err) {
		t.Fatal("an old log of no left job was kept")
	}

	SetLeftFile(fileA) // the chat's own next Kyro Code
	later := NewBackground()
	taken := TakeLeftJobs(later)
	if len(taken) != 1 || !taken[0].Left || taken[0].Log != it.Log {
		t.Fatalf("the chat's own next Kyro Code: %+v", taken)
	}
	if _, err := later.Stop(taken[0].ID, "you"); err != nil {
		t.Fatal(err)
	}
	later.Wait(context.Background(), taken[0].ID, 10*time.Second)
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
}
