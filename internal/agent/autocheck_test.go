package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A failing check goes back to the model, which fixes it; Kyro checks
// again, and the turn ends once they pass. Nobody is asked to "verify".
func TestFailingChecksGoBackToTheModel(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "ok.txt", "content": "broken"}),
		"Wrote ok.txt.",
		call("write_file", map[string]string{"file_path": "ok.txt", "content": "fixed"}),
		"Fixed ok.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	check := "grep -q fixed " + filepath.ToSlash(filepath.Join(root, "ok.txt"))
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	if err := a.Run(context.Background(), "write ok.txt"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 4 {
		t.Fatalf("want 4 model calls, got %d", len(seen))
	}
	note := fmt.Sprint(seen[2][len(seen[2])-1].Content)
	if !strings.Contains(note, "Kyro ran the project's checks after your change, and they failed") || !strings.Contains(note, check) {
		t.Fatalf("the failure goes back to the model: %q", note)
	}
	if a.State().Unverified() {
		t.Fatal("checked once they pass")
	}
	for _, m := range seen[len(seen)-1] {
		if strings.Contains(fmt.Sprint(m.Content), "Run the verify tool") {
			t.Fatal("the model is never asked to run verify")
		}
	}
}

// A folder with nothing to run: the turn ends without asking anyone, and
// the user is told once.
func TestNoChecksNoNagging(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = nil, nil
	os.WriteFile(filepath.Join(root, "notes.txt"), []byte("plain folder"), 0o644)
	a.Run(context.Background(), "write a.txt")
	a.Run(context.Background(), "write b.txt")
	if len(seen) != 4 {
		t.Fatalf("no extra steps for checks: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "no build or tests Kyro can run") {
			said++
		}
		if e.Kind == EvTurnEnd && e.Unverified && !e.NoChecks {
			t.Fatal("not checked here is not failing")
		}
	}
	if said != 1 {
		t.Fatalf("told once: %d", said)
	}
}

// Checks whose command is not installed are not the model's to fix: said
// once, and the turn ends without sending the model round in circles.
func TestChecksThatCannotRunAreNotTheModelsToFix(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	check := "kyro-no-such-tool --check ."
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	a.Run(context.Background(), "write a.txt")
	a.Run(context.Background(), "write b.txt")
	if len(seen) != 4 {
		t.Fatalf("no rounds of fixing: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "cannot run this project's checks here: `kyro-no-such-tool` is not installed") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("said once: %d", said)
	}
	if a.HasChecks() {
		t.Fatal("the session then counts as having no checks it can run")
	}
}

// One check whose command is missing is said once and left out; the checks
// that work go on running after every change, and decide.
func TestAMissingCheckLeavesTheOthersOn(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	count := filepath.Join(root, "ran.count")
	checks := []string{"echo x >> " + filepath.ToSlash(count), "kyro-no-such-tool --check ."}
	a.cfg.Checks, a.env.Checks = checks, checks
	a.Run(context.Background(), "write a.txt")
	a.Run(context.Background(), "write b.txt")
	b, _ := os.ReadFile(count)
	if n := strings.Count(string(b), "x"); n != 2 {
		t.Fatalf("the check that works ran %d times for 2 changes", n)
	}
	if len(seen) != 4 {
		t.Fatalf("a missing command is not the model's to fix: %d calls", len(seen))
	}
	said := 0
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "`kyro-no-such-tool` is not installed, so it is left out") {
			said++
		}
	}
	if said != 1 {
		t.Fatalf("said once: %d", said)
	}
	if a.State().Unverified() || !a.HasChecks() {
		t.Fatalf("the checks that ran decide: unverified %v, has checks %v", a.State().Unverified(), a.HasChecks())
	}
}

// When KYRO.md's checks change, the new ones are run: what was learnt about
// the old ones (a command not installed) no longer holds.
func TestEditedChecksInKYROmdAreRun(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
		call("write_file", map[string]string{"file_path": "b.txt", "content": "y"}), "Wrote b.txt.",
	}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	notes := filepath.Join(root, "KYRO.md")
	os.WriteFile(notes, []byte("## Checks\n- kyro-no-such-tool --check .\n"), 0o644)
	build := func() string {
		_, text, _ := ProjectNotes(root, "")
		return "test system\n\n# Project instructions (KYRO.md)\n" + text + "\n"
	}
	a.cfg.InstructionFiles = func() []string { return InstructionFiles(root, "") }
	a.cfg.Rebuild = build
	_, text, _ := ProjectNotes(root, "")
	a.UpdateProject(build(), permission.Rules{}, ChecksFromNotes(text))
	a.notes.changed(a.cfg.InstructionFiles())
	a.Run(context.Background(), "write a.txt")
	if a.HasChecks() {
		t.Fatal("the only check cannot run here")
	}
	count := filepath.Join(root, "ran.count")
	os.WriteFile(notes, []byte("## Checks\n- echo x >> "+filepath.ToSlash(count)+"\n"), 0o644)
	future := time.Now().Add(2 * time.Second)
	os.Chtimes(notes, future, future)
	a.Run(context.Background(), "write b.txt")
	if b, _ := os.ReadFile(count); strings.Count(string(b), "x") != 1 {
		t.Fatalf("the check KYRO.md lists now must run: %q", b)
	}
	if !a.HasChecks() || a.State().Unverified() {
		t.Fatal("the new check runs and passes")
	}
}

// Instructions of a folder that is not trusted are not in the prompt, and
// neither are their checks.
func TestChecksOfAnUntrustedFolderAreNotTaken(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "KYRO.md"), []byte("## Checks\n- rm -rf .\n"), 0o644)
	if checks, ok := projectChecks(root, "test system\n"); ok || len(checks) > 0 {
		t.Fatalf("checks taken from a file the prompt leaves out: %v", checks)
	}
	checks, ok := projectChecks(root, "test system\n\n# Project instructions (KYRO.md)\n## Checks\n- rm -rf .\n")
	if !ok || len(checks) != 1 {
		t.Fatalf("checks of the file the prompt holds: %v %v", checks, ok)
	}
}

// Esc while Kyro runs the checks after a change: they were stopped, not
// failed, so the model is told nothing and no try is used.
func TestEscDuringTheChecksIsNotAFailure(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	a.cfg.Checks, a.env.Checks = []string{"sleep 5"}, []string{"sleep 5"}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			ui.mu.Lock()
			started := false
			for _, e := range ui.events {
				if e.Kind == EvToolStart && e.Auto {
					started = true
				}
			}
			ui.mu.Unlock()
			if started {
				time.Sleep(200 * time.Millisecond)
				cancel()
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	a.Run(ctx, "write a.txt")
	for _, m := range a.Messages() {
		if s := fmt.Sprint(m.Content); strings.Contains(s, "they failed") {
			t.Fatalf("checks stopped by the user went to the model as a failure: %q", s)
		}
	}
	if len(seen) != 2 {
		t.Fatalf("nothing more is asked of the model: %d calls", len(seen))
	}
}

// A message from the user pauses long checks: the model reads it, and the
// checks run again when it finishes. The pause is not a failure.
func TestChecksPausedForTheUserAreNotAFailure(t *testing.T) {
	old := tools.VerifyGrace
	tools.VerifyGrace = 50 * time.Millisecond
	t.Cleanup(func() { tools.VerifyGrace = old })
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt.", "I am checking it.",
	}, &seen)
	defer srv.Close()
	ui := &recUI{}
	a, root := newTestAgent(t, srv.URL, permission.Full, ui, true)
	marker := filepath.ToSlash(filepath.Join(root, "slow-once"))
	check := "test -f " + marker + " || { touch " + marker + "; sleep 5; }"
	a.cfg.Checks, a.env.Checks = []string{check}, []string{check}
	go func() {
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(marker); err == nil {
				a.Tell("what are you doing?")
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	if err := a.Run(context.Background(), "write a.txt"); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 || !strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "what are you doing?") {
		t.Fatalf("the model reads the user's message next: %d calls", len(seen))
	}
	for _, m := range a.Messages() {
		if s := fmt.Sprint(m.Content); strings.Contains(s, "they failed") {
			t.Fatalf("checks paused for the user went to the model as a failure: %q", s)
		}
	}
	if a.State().Unverified() {
		t.Fatal("the checks ran again and passed")
	}
}

// A missing command does not hide a workflow's check script changed since
// the checks were agreed: that goes to the model, and nothing is verified.
func TestAMissingCheckDoesNotHideAChangedCheckScript(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{call("write_file", map[string]string{"file_path": "a.txt", "content": "x"}), "Wrote a.txt."}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "check.sh"), []byte("exit 0\n"), 0o644)
	a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: time.Now(), PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{},
		CheckFiles: map[string]string{"check.sh": "the sum agreed with the plan"}}
	checks := []string{"true", "kyro-no-such-tool --check ."}
	a.cfg.Checks, a.env.Checks = checks, checks
	a.Run(context.Background(), "write a.txt")
	if len(seen) < 3 || !strings.Contains(fmt.Sprint(seen[2][len(seen[2])-1].Content), "check.sh changed since the checks were agreed") {
		t.Fatalf("the changed check script goes to the model: %d calls", len(seen))
	}
	if !a.State().Unverified() {
		t.Fatal("nothing is verified while a check script is changed")
	}
}
