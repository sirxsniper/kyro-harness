package tools

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func sweepFile(t *testing.T, p string, at time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !at.IsZero() {
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
}

func stillThere(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// The sweep runs four days on: what was made now is old by then, and what
// is stamped with that day is today's.
func TestSweepScratch(t *testing.T) {
	tmp := t.TempDir()
	scratch := ScratchPath(tmp)
	now := time.Now().Add(96 * time.Hour)

	sweepFile(t, filepath.Join(scratch, "old", "deep", "a.txt"), time.Time{})
	sweepFile(t, filepath.Join(scratch, "fresh", "deep", "b.txt"), now)
	sweepFile(t, filepath.Join(scratch, "loose.txt"), time.Time{})

	// Links: the targets are touched today, so a sweep that followed them
	// would keep the links; it goes by the links themselves.
	outside := t.TempDir()
	sweepFile(t, filepath.Join(outside, "keep.txt"), now)
	links := true
	if err := os.Symlink(outside, filepath.Join(scratch, "proj")); err != nil {
		links = false
	}
	if links {
		os.MkdirAll(filepath.Join(scratch, "withlink"), 0o700)
		if err := os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(scratch, "withlink", "l")); err != nil {
			t.Fatal(err)
		}
	}

	for _, n := range []string{"output-1.txt", "job-2-77.log", "shot-3.png", "web-4.md", "workflow-change-5.patch", "notes.txt"} {
		sweepFile(t, filepath.Join(tmp, n), time.Time{})
	}
	sweepFile(t, filepath.Join(tmp, "output-9.txt"), now)

	sweepScratch(tmp, now, sweepWalkLimit)

	for _, gone := range []string{"old", "loose.txt"} {
		if stillThere(filepath.Join(scratch, gone)) {
			t.Errorf("scratch/%s is four days old and stays", gone)
		}
	}
	if !stillThere(filepath.Join(scratch, "fresh", "deep", "b.txt")) {
		t.Error("an entry holding a file touched today goes")
	}
	if links {
		if stillThere(filepath.Join(scratch, "proj")) || stillThere(filepath.Join(scratch, "withlink")) {
			t.Error("old links stay")
		}
		if !stillThere(filepath.Join(outside, "keep.txt")) {
			t.Error("a link's target goes")
		}
	}
	for _, gone := range []string{"output-1.txt", "job-2-77.log", "shot-3.png", "web-4.md", "workflow-change-5.patch"} {
		if stillThere(filepath.Join(tmp, gone)) {
			t.Errorf("%s is four days old and stays", gone)
		}
	}
	for _, kept := range []string{"notes.txt", "output-9.txt", "scratch"} {
		if !stillThere(filepath.Join(tmp, kept)) {
			t.Errorf("%s goes", kept)
		}
	}
}

// An entry too big to walk to its end is kept: its newest file is not
// known.
func TestSweepScratchKeepsWhatItCannotWalk(t *testing.T) {
	tmp := t.TempDir()
	big := filepath.Join(ScratchPath(tmp), "big")
	for _, n := range []string{"a", "b", "c"} {
		sweepFile(t, filepath.Join(big, n), time.Time{})
	}
	sweepScratch(tmp, time.Now().Add(96*time.Hour), 3)
	if !stillThere(big) {
		t.Fatal("an entry past the walk's bound goes")
	}
	sweepScratch(tmp, time.Now().Add(96*time.Hour), 4)
	if stillThere(big) {
		t.Fatal("within the bound, an old entry goes")
	}
	// Two days on, nothing is old yet.
	sweepFile(t, filepath.Join(ScratchPath(tmp), "new", "x"), time.Time{})
	sweepScratch(tmp, time.Now().Add(48*time.Hour), sweepWalkLimit)
	if !stillThere(filepath.Join(ScratchPath(tmp), "new", "x")) {
		t.Fatal("two days is not old")
	}
}

// Kyro's askpass program is written once and reused as it is, so its time
// stays that of the first session that wrote it. The sweep leaves it, as
// commands of a session still running may be using it; another old entry
// next to it goes.
func TestSweepScratchKeepsTheAskpassProgram(t *testing.T) {
	defer func(old string) { AskpassExe = old }(AskpassExe)
	AskpassExe = ""
	tmp := t.TempDir()
	scratch := ScratchPath(tmp)
	p := askpassScript(scratch)
	if p == "" {
		t.Fatal("the askpass program is not written")
	}
	if again := askpassScript(scratch); again != p {
		t.Fatalf("reused: %q, then %q", p, again)
	}
	sweepFile(t, filepath.Join(scratch, "old.txt"), time.Time{})

	sweepScratch(tmp, time.Now().Add(96*time.Hour), sweepWalkLimit)

	if !stillThere(p) {
		t.Fatal("the askpass program goes four days on")
	}
	if b, err := os.ReadFile(p); err != nil || string(b) != askpassBody {
		t.Fatalf("the askpass program changed: %q %v", b, err)
	}
	if stillThere(filepath.Join(scratch, "old.txt")) {
		t.Fatal("an old entry next to it stays")
	}
}

// try_checks' copy of the last commit is reused as long as HEAD has not
// moved, and reuse changes nothing in it, so its files keep the time it was
// made. A session that has just been handed the copy may be running checks
// in it: the sweep of a Kyro starting later in the project leaves it, and
// another old entry next to it goes.
func TestSweepScratchKeepsTheHeadCopy(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	env := newEnv(t)
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", env.Root}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	git("config", "core.autocrlf", "false") // the copy keeps the bytes committed, whatever the user's own git config says
	os.WriteFile(filepath.Join(env.Root, "a.txt"), []byte("a\n"), 0o644)
	git("add", "a.txt")
	git("commit", "-q", "-m", "one")

	ctx := context.Background()
	dir, err := headCopy(ctx, env)
	if err != nil {
		t.Fatal(err)
	}
	// Made five days ago, and HEAD has not moved since.
	old := time.Now().Add(-120 * time.Hour)
	var paths []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			paths = append(paths, p)
		}
		return nil
	})
	for i := len(paths) - 1; i >= 0; i-- { // a folder's own time last
		if err := os.Chtimes(paths[i], old, old); err != nil {
			t.Fatal(err)
		}
	}
	again, err := headCopy(ctx, env)
	if err != nil || again != dir {
		t.Fatalf("the copy is reused: %q, then %q %v", dir, again, err)
	}
	sweepFile(t, filepath.Join(ScratchDir(env), "old.txt"), old)

	sweepScratch(env.TmpDir, time.Now(), sweepWalkLimit)

	if b, err := os.ReadFile(filepath.Join(dir, "a.txt")); err != nil || string(b) != "a\n" {
		t.Fatalf("the copy just handed out goes: %q %v", b, err)
	}
	if !stillThere(filepath.Join(dir, ".kyro-head")) {
		t.Fatal("the copy's mark goes")
	}
	if stillThere(filepath.Join(ScratchDir(env), "old.txt")) {
		t.Fatal("an old entry next to it stays")
	}
}

// A browser's profile left by a Kyro that was ended by force goes once
// nothing has changed in it for half a day; one in use stays.
func TestSweepBrowserProfiles(t *testing.T) {
	tmp, now := t.TempDir(), time.Now().Add(24*time.Hour)
	sweepFile(t, filepath.Join(tmp, "browser-1", "Default", "Cookies"), time.Time{})
	sweepFile(t, filepath.Join(tmp, "browser-2", "Default", "Cookies"), now.Add(-time.Hour))
	sweepFile(t, filepath.Join(tmp, "other-3", "a.txt"), time.Time{})
	sweepScratch(tmp, now, sweepWalkLimit)
	if stillThere(filepath.Join(tmp, "browser-1")) {
		t.Error("the profile left yesterday stays")
	}
	if !stillThere(filepath.Join(tmp, "browser-2", "Default", "Cookies")) || !stillThere(filepath.Join(tmp, "other-3")) {
		t.Error("a profile in use, or a folder that is no profile, goes")
	}
}
