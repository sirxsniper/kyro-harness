package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// kyro diff prints the patch alone on stdout, says the rest on stderr, and
// ends with a code of its own when there is nothing to print.
func TestDiffCommand(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	diff := func(wantCode int, args ...string) (out, say string) {
		t.Helper()
		var o, s bytes.Buffer
		err := printDiff(context.Background(), root, args, &o, &s)
		if code, _ := exitStatus(err); code != wantCode {
			t.Fatalf("kyro diff %v ends with %d, want %d: %v\n%s", args, code, wantCode, err, s.String())
		}
		if wantCode != 0 && o.Len() > 0 {
			t.Fatalf("kyro diff %v has no patch to print:\n%s", args, o.String())
		}
		return o.String(), s.String()
	}
	if _, say := diff(exitNoSession); !strings.Contains(say, "No sessions in this folder yet") {
		t.Fatal(say)
	}
	if _, err := os.Stat(config.Path("snapshots", config.ProjectSlug(root))); err == nil {
		t.Fatal("looking makes no snapshot store")
	}
	log, err := session.New(config.Path("sessions", config.ProjectSlug(root)))
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	log.Message(provider.Message{Role: "user", Content: "hello"})
	if _, say := diff(exitNoSession, "session"); !strings.Contains(say, "no turn with a snapshot") {
		t.Fatal(say)
	}

	st := snapshot.Open(root, config.Path("snapshots", config.ProjectSlug(root)))
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	turn := func(work func()) {
		t.Helper()
		id, err := st.Take(context.Background(), "turn")
		if err != nil {
			t.Fatal(err)
		}
		log.Event(review.Kind, review.Event{Op: review.Start, Snap: id, Text: "turn"})
		work()
		cs, tree, err := st.ChangesTo(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		log.Event(review.Kind, review.Event{Op: review.End, Snap: id, Tree: tree, Files: len(cs)})
	}
	turn(func() { write("a.txt", "one\n") })
	turn(func() { write("b.txt", strings.Repeat("two\n", 4000)) })
	write("mine.txt", "the user's own\n")
	out, say := diff(0)
	if !strings.HasPrefix(out, "diff --git a/b.txt b/b.txt\n") || strings.Count(out, "\n+two") != 4000 || strings.Contains(out, "a.txt") || strings.Contains(out, "mine.txt") {
		t.Fatalf("the latest turn, all of it:\n%.500s", out)
	}
	if !strings.Contains(say, "the snapshots cannot tell them apart") {
		t.Fatalf("what the snapshots cannot tell is said: %q", say)
	}
	if out, _ := diff(0, "session"); !strings.Contains(out, "+++ b/a.txt") || !strings.Contains(out, "+++ b/b.txt") || strings.Contains(out, "mine.txt") {
		t.Fatalf("the session, without the user's own file:\n%.500s", out)
	}
	turn(func() {})
	if _, say := diff(exitNoChange, "turn"); !strings.Contains(say, "The latest turn changed no files.") {
		t.Fatal(say)
	}

	// Not in git, and then in it.
	if _, say := diff(1, "uncommitted"); !strings.Contains(say, "not in a git repository") {
		t.Fatal(say)
	}
	if _, say := diff(1, "this", "bug"); !strings.Contains(say, `kyro "diff this bug"`) {
		t.Fatal(say)
	}
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Dir = root
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, b)
		}
	}
	git("init", "-q")
	git("add", ".")
	git("commit", "-q", "-m", "all of it")
	if _, say := diff(exitNoChange, "uncommitted"); !strings.Contains(say, "Nothing is waiting to be committed.") {
		t.Fatal(say)
	}
	write("new.txt", "not tracked\n")
	if out, _ := diff(0, "uncommitted"); !strings.Contains(out, "+not tracked") || strings.Contains(out, "b.txt") {
		t.Fatalf("what is not committed:\n%.500s", out)
	}
}
