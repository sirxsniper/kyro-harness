package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// A subagent's own conversation must not end up in the session log, or a
// resumed session would hold the subagent's messages as the user's.
func TestSubagentConversationStaysOutOfTheSessionLog(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "reviewer", "task": "Review the parser"}),
		"No findings.", // the reviewer
		"Reviewed: no findings.",
	}, &seen)
	defer srv.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := provider.New(srv.URL, "")
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log, MaxSubagents: 1,
	}, &recUI{})
	if err := a.Run(context.Background(), "review the parser"); err != nil {
		t.Fatal(err)
	}
	log.Close()
	if len(seen) != 3 {
		t.Fatalf("want 3 model calls, got %d", len(seen))
	}
	saved, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved) != len(a.Messages()) {
		t.Fatalf("saved %d messages, the conversation has %d", len(saved), len(a.Messages()))
	}
	for _, m := range saved {
		if m.Role == "user" && m.Content == "Review the parser" {
			t.Fatal("the reviewer's task was saved as a user message")
		}
	}
}

// What a subagent ran is kept in the session record, so its work can be
// checked afterwards, without its messages joining the conversation.
func TestSubagentCallsAreRecorded(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("agent", map[string]string{"role": "reviewer", "task": "Review the parser"}),
		call("run_shell_command", map[string]string{"command": "git diff --stat"}), // the reviewer
		"No findings.",
		"Reviewed: no findings.",
	}, &seen)
	defer srv.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c := provider.New(srv.URL, "")
	root := t.TempDir()
	exec.Command("git", "init", "-q", root).Run()
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Log: log, MaxSubagents: 1,
	}, &recUI{})
	if err := a.Run(context.Background(), "review the parser"); err != nil {
		t.Fatal(err)
	}
	log.Close()
	b, _ := os.ReadFile(log.Path)
	if !strings.Contains(string(b), `"args":{"command":"git diff --stat"}`) || !strings.Contains(string(b), `"sub":"reviewer`) {
		t.Fatalf("the reviewer's call is not recorded:\n%s", b)
	}
}

// A subagent that runs out of steps hands back what it had, clearly marked:
// the main agent must know it stopped unfinished.
func TestSubagentOutOfStepsSaysSo(t *testing.T) {
	var seen [][]provider.Message
	step := "Let me read a.txt next.\n" + call("read_file", map[string]string{"file_path": "a.txt"})
	srv := fakeQwen(t, []string{step, step, step, step, step}, &seen)
	defer srv.Close()
	a, root := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("alpha"), 0o644)
	a.SetSubagents(1)
	a.SetAgents([]CustomAgent{{Name: "checker", Description: "checks", Prompt: "You check.", MaxSteps: 2}})
	rep, err := a.spawn(context.Background(), "checker", "check a.txt and report")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rep, "Stopped after 2 steps before finishing; what it had so far:") || !strings.Contains(rep, "Let me read a.txt next.") {
		t.Fatalf("report of a subagent stopped at its step limit: %q", rep)
	}
}

// One stopped by the user says so too; one that finished is passed on as
// it wrote it.
func TestSubagentStoppedByTheUserSaysSo(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"Looking at it.\n" + call("run_shell_command", map[string]string{"command": "sleep 5"})}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	rep, err := a.spawn(ctx, "explorer", "look around")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(rep, "Stopped by the user before finishing; what it had so far:") {
		t.Fatalf("report of a stopped subagent: %q", rep)
	}
	seen = nil
	srv2 := fakeQwen(t, []string{"All good."}, &seen)
	defer srv2.Close()
	b, _ := newTestAgent(t, srv2.URL, permission.Full, &recUI{}, true)
	b.SetSubagents(1)
	if rep, err := b.spawn(context.Background(), "explorer", "look around"); err != nil || rep != "All good." {
		t.Fatalf("a finished report: %q %v", rep, err)
	}
}
