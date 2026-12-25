package tools

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// A check try_checks saw fail on the last commit in this turn shows the
// failure was there before, whether it ran before the failure here or
// after it: the last commit is the same.
func TestFailedBeforeEitherOrder(t *testing.T) {
	s := NewState()
	start := time.Now()
	s.NoteHeadFail("go test ./...")
	s.MarkChanged("/p/a.go")
	s.MarkChecksFailed()
	s.NoteFailing([]string{"go test ./..."}, nil)
	if !s.FailedBefore(start) {
		t.Fatal("a try on the last commit before the change counts")
	}
}

// The checks a missing command failed are no failure of the files.
func TestFailingMissing(t *testing.T) {
	s := NewState()
	s.MarkChanged("/p/a.go")
	s.MarkChecksFailed()
	s.NoteFailing([]string{"go test ./..."}, []string{"go test ./..."})
	if !s.FailingMissing() {
		t.Fatal("only a missing command failed")
	}
	s.NoteFailing([]string{"go test ./...", "make lint"}, []string{"go test ./..."})
	if s.FailingMissing() {
		t.Fatal("make lint ran and failed")
	}
}

// A change Kyro learns of later is recorded at the file's own time, so a
// picture taken after it still counts; a time not after the last check is
// not taken, as the check did not see it.
func TestChangeAtItsOwnTime(t *testing.T) {
	withBrowser(t, true)
	s := NewState()
	before := time.Now()
	s.RecordShot("wide", 1280, true)
	s.RecordShot("narrow", 390, true)
	s.MarkChangeAt("/p/web/index.html", Delta{Made: true, Sized: true, Added: 3, Screen: ScreenPage}, before)
	if len(s.ShotsMissing()) != 0 {
		t.Fatalf("the shots after the change count: %v", s.ShotsMissing())
	}
	s.RecordChecks(true, "", "checks passed")
	if s.Unverified() {
		t.Fatal("checks and shots after it prove it")
	}
	s.MarkChangeAt("/p/web/style.css", Delta{Sized: true, Added: 3, Screen: ScreenPage}, before)
	if !s.Unverified() || !s.LastChange().After(before) || len(s.ShotsMissing()) != 2 {
		t.Fatal("a time before the checks is not taken: the change is after them")
	}
}

// What the user sent by remote control and pictures are no change of the
// work; a file the turn made and deleted again is none either.
func TestMarkDiffLeavesOut(t *testing.T) {
	env := newEnv(t)
	patch := strings.Join([]string{
		"diff --git a/.kyro/uploads/notes.txt b/.kyro/uploads/notes.txt",
		"new file mode 100644",
		"@@ -0,0 +1 @@",
		"+x",
		"diff --git a/shot.png b/shot.png",
		"new file mode 100644",
		"Binary files /dev/null and b/shot.png differ",
		"",
	}, "\n")
	if n := MarkDiff(env, patch, nil, time.Time{}); n != 0 || env.State.Unverified() {
		t.Fatalf("recorded %d", n)
	}
	run(t, env, WriteFile{}, map[string]any{"file_path": "t.sh", "content": "echo 1\necho 2\necho 3\n"})
	if r := run(t, env, Verify{}, map[string]any{"checks": []any{"sh t.sh | grep -q 3"}}); r.IsError || env.State.Unverified() {
		t.Fatalf("proven: %+v", r)
	}
	os.Remove(filepath.Join(env.Root, "t.sh"))
	gone := "diff --git a/t.sh b/t.sh\ndeleted file mode 100644\n--- a/t.sh\n+++ /dev/null\n@@ -1,3 +0,0 @@\n-echo 1\n-echo 2\n-echo 3\n"
	MarkDiff(env, gone, nil, time.Time{})
	if env.State.Unverified() || len(env.State.SinceProof()) != 0 {
		t.Fatal("a scratch file made and deleted in the turn is no change")
	}
	// One the turn did not make is.
	env.State.BeginTurn()
	MarkDiff(env, gone, nil, time.Time{})
	if !env.State.Unverified() {
		t.Fatal("deleting a file from before the turn is a change")
	}
}

// Windows' file names are one whatever their case.
func TestChangedAfterCase(t *testing.T) {
	s := NewState()
	start := time.Now().Add(-time.Second) // Windows' clock moves in ticks
	s.MarkChanged(`C:\p\Index.html`)
	if got := s.ChangedAfter(`C:\p\index.html`, start); got != (runtime.GOOS == "windows") {
		t.Fatalf("changed after: %v", got)
	}
}
