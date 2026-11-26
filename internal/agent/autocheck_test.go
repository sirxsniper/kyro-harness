package agent

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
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
	check := "grep -q fixed " + filepath.Join(root, "ok.txt")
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
