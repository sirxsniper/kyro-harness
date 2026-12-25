package agent

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// autoRuns counts the check runs Kyro made by itself.
func autoRuns(ui *recUI) int {
	ui.mu.Lock()
	defer ui.mu.Unlock()
	n := 0
	for _, e := range ui.events {
		if e.Kind == EvToolStart && e.Tool == "verify" && e.Auto {
			n++
		}
	}
	return n
}

// Checks that failed on the files as they are now are not run again on
// every later reply: a claim that they failed before is met once with how
// to show it, a question after a failure is answered in one call, and the
// checks run again once a file changes.
func TestFailedChecksAreNotRunAgainUntilAChange(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.py", "content": "x = 1"}),
		"Wrote a.py.",
		"The failing check was already failing on the last commit; I left it.",
		"Not verified: false fails the same on the last commit.",
		"4.",
		call("write_file", map[string]string{"file_path": "b.py", "content": "y = 2"}),
		"Wrote b.py.",
		"Still the same failure as before.",
		"Not verified: the same failure as before my change.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = []string{"false"}, []string{"false"}

	if err := a.Run(context.Background(), "write a.py"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 || autoRuns(ui) != 1 {
		t.Fatalf("turn 1: %d model calls, %d check runs", len(seen), autoRuns(ui))
	}
	if again := fmt.Sprint(seen[3][len(seen[3])-1].Content); !strings.Contains(again, "try_checks with the failing command and where head") {
		t.Fatalf("a claim that it failed before is not taken without proof: %q", again)
	}
	note := fmt.Sprint(seen[2][len(seen[2])-1].Content)
	for _, want := range []string{
		"Kyro ran the project's checks after your change, and they failed",
		"If your change caused this, fix the cause: Kyro runs them again after your next change.",
		"try_checks with that command and where head",
		"say in your reply that it was already failing",
	} {
		if !strings.Contains(note, want) {
			t.Fatalf("the failure note lacks %q: %q", want, note)
		}
	}
	if !a.State().ChecksFailed() || a.Stats().Checks != "failing" || !a.Stats().ChecksFailed {
		t.Fatalf("the failure is kept: %+v", a.Stats())
	}

	calls, runs := len(seen), autoRuns(ui)
	if err := a.Run(context.Background(), "what is 2+2?"); err != nil {
		t.Fatal(err)
	}
	if len(seen)-calls != 1 || autoRuns(ui) != runs {
		t.Fatalf("turn 2, a question: %d model calls, %d check runs", len(seen)-calls, autoRuns(ui)-runs)
	}

	calls, runs = len(seen), autoRuns(ui)
	if err := a.Run(context.Background(), "write b.py"); err != nil {
		t.Fatal(err)
	}
	if autoRuns(ui)-runs != 1 {
		t.Fatalf("after a change the checks run again: %d runs", autoRuns(ui)-runs)
	}
	if len(seen)-calls != 4 {
		t.Fatalf("turn 3: %d model calls", len(seen)-calls)
	}
}

// A passing run clears the failure.
func TestPassingChecksClearTheFailure(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}),
		"Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "ok", "content": "x"}),
		"Fixed it.\n\nChecked: the project's check passed.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	check := "test -f " + filepath.ToSlash(root) + "/ok"
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if a.State().ChecksFailed() || a.State().Unverified() || a.Stats().Checks != "" {
		t.Fatalf("passed after the fix: %+v", a.Stats())
	}
	if len(seen) != 4 || autoRuns(ui) != 2 {
		t.Fatalf("%d model calls, %d check runs", len(seen), autoRuns(ui))
	}
}
