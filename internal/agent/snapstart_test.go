package agent

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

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
