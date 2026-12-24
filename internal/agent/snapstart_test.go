package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// The turn's snapshot is taken while the model reads the request, and is
// in before the reply's first call runs: a file the first call writes is
// the turn's change, the turn has its snapshot to undo, and the turn's end
// lists the file.
func TestSnapshotIsInBeforeTheFirstCall(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "hello.txt", "content": "hi"}),
		"Done.",
	}, &seen)
	defer srv.Close()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	st := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	ui := &recUI{}
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: st,
	}, ui)
	if err := a.Run(context.Background(), "make hello.txt"); err != nil {
		t.Fatal(err)
	}
	tt := a.Turns()
	if len(tt) != 1 || !tt[0].HasFiles() {
		t.Fatalf("the turn has no snapshot: %+v", tt)
	}
	h := a.Files()
	if len(h.Turns) != 1 || h.Turns[0].From != tt[0].Snap || h.Turns[0].Files != 1 || h.Turns[0].Open {
		t.Fatalf("the file history: %+v", h)
	}
	var end *Event
	for i := range ui.events {
		if ui.events[i].Kind == EvTurnEnd {
			end = &ui.events[i]
		}
	}
	if end == nil || len(end.Changed) != 1 || end.Changed[0].Path != "hello.txt" {
		t.Fatalf("the turn's end: %+v", end)
	}
	// Undo puts the file back as it was before the turn: gone.
	if _, err := a.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "hello.txt")); err == nil {
		t.Fatal("hello.txt is still there after the undo")
	}
}

// With a user_prompt hook set up the snapshot is joined before the turn is
// added to the list: each turn still records its own snapshot, so /undo
// puts back the files from before that turn and no other.
func TestSnapshotWithPromptHookIsTheTurnsOwn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{
		call("write_file", map[string]string{"file_path": "one.txt", "content": "1"}),
		"Done.",
		call("write_file", map[string]string{"file_path": "two.txt", "content": "2"}),
		"Done.",
	}, &seen)
	defer srv.Close()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	st := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: st,
	}, &recUI{})
	a.cfg.Ext = ext.New(root, t.TempDir(), "sh")
	a.cfg.Ext.Hooks.Set(config.Hooks{UserPrompt: []config.Hook{{Command: "echo from-the-hook"}}})
	for _, text := range []string{"make one.txt", "make two.txt"} {
		if err := a.Run(context.Background(), text); err != nil {
			t.Fatal(err)
		}
	}
	tt := a.Turns()
	if len(tt) != 2 || !tt[0].HasFiles() || !tt[1].HasFiles() || tt[0].Snap == tt[1].Snap {
		t.Fatalf("each turn has a snapshot of its own: %+v", tt)
	}
	if h := a.Files(); len(h.Turns) != 2 || h.Turns[0].From != tt[0].Snap || h.Turns[1].From != tt[1].Snap {
		t.Fatalf("the file history: %+v", h)
	}
	// Undoing the second turn leaves the first turn's file.
	if _, err := a.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "two.txt")); err == nil {
		t.Fatal("two.txt is still there after the undo")
	}
	if _, err := os.Stat(filepath.Join(root, "one.txt")); err != nil {
		t.Fatal("one.txt, the first turn's, went with the undo of the second")
	}
}
