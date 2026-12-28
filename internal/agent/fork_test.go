package agent

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

func TestUndoThenRedo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	root := t.TempDir()
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Snap: snapshot.Open(root, filepath.Join(t.TempDir(), "snap")),
	}, &recUI{})
	f := filepath.Join(root, "a.txt")
	os.WriteFile(f, []byte("before"), 0o644)
	if err := a.Run(context.Background(), "change a.txt"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("after"), 0o644) // what the turn did
	if _, err := a.Redo(); err == nil {
		t.Fatal("nothing to redo before an undo")
	}
	if _, err := a.Undo(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "before" {
		t.Fatalf("undo: %q", b)
	}
	msg, err := a.Redo()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "after" || !strings.Contains(msg, "Put back") {
		t.Fatalf("redo: %q %q", b, msg)
	}
	if _, err := a.Redo(); err == nil {
		t.Fatal("one undo, one redo")
	}
	// A new turn ends what can be redone.
	a.Undo()
	if err := a.Run(context.Background(), "something else"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Redo(); err == nil {
		t.Fatal("after a new turn the undo stays")
	}
}

func TestForkGoesOnInANewSessionAndKeepsTheOld(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"One.", "Two.", "Three."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	dir := t.TempDir()
	old, _ := session.New(dir)
	a.SetLog(old)
	t.Cleanup(old.Close)
	a.Run(context.Background(), "first")
	a.Run(context.Background(), "second")
	msgs, turns, err := a.ForkPoint(1) // before "second"
	if err != nil {
		t.Fatal(err)
	}
	fresh, _ := session.New(dir)
	a.SetLog(fresh)
	t.Cleanup(fresh.Close)
	a.Fork(msgs, turns)
	if got := a.Messages(); len(got) != 2 || len(a.Turns()) != 1 {
		t.Fatalf("the fork holds the conversation before the message: %d messages, %d turns", len(got), len(a.Turns()))
	}
	a.Run(context.Background(), "second, differently")
	if len(session.List(dir)) != 2 {
		t.Fatalf("two sessions: %d", len(session.List(dir)))
	}
	oldMsgs, _ := session.Load(old.Path)
	if len(oldMsgs) != 4 {
		t.Fatalf("the original keeps its 4 messages: %d", len(oldMsgs))
	}
	forkMsgs, _ := session.Load(fresh.Path)
	if len(forkMsgs) != 4 || noToday(fmt.Sprint(forkMsgs[2].Content)) != "second, differently" {
		t.Fatalf("the fork's own file: %+v", forkMsgs)
	}
}

// An undo belongs to the conversation it was made in: after /new, /resume,
// a fork or going back in the conversation, /redo has nothing to take back.
func TestNoRedoInAnotherConversation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	for _, how := range []string{"new", "resume", "fork", "rewind"} {
		t.Run(how, func(t *testing.T) {
			var seen [][]provider.Message
			srv := fakeQwen(t, nil, &seen)
			defer srv.Close()
			root := t.TempDir()
			a := New(Config{
				Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
				Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
				Snap: snapshot.Open(root, filepath.Join(t.TempDir(), "snap")),
			}, &recUI{})
			f := filepath.Join(root, "a.txt")
			os.WriteFile(f, []byte("before"), 0o644)
			if err := a.Run(context.Background(), "change a.txt"); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(f, []byte("after"), 0o644)
			if _, err := a.Undo(); err != nil {
				t.Fatal(err)
			}
			switch how {
			case "new":
				a.Reset()
			case "resume":
				a.LoadMessages([]provider.Message{{Role: "user", Content: "an old conversation"}})
			case "fork":
				a.Fork([]provider.Message{{Role: "user", Content: "from here"}}, nil)
			case "rewind":
				if _, err := a.Rewind(0, false, true); err != nil {
					t.Fatal(err)
				}
			}
			n := len(a.Messages())
			if _, err := a.Redo(); err == nil {
				b, _ := os.ReadFile(f)
				t.Fatalf("redo changed the file to %q", b)
			}
			if b, _ := os.ReadFile(f); string(b) != "before" || len(a.Messages()) != n {
				t.Fatalf("nothing changes: file %q, %d messages (was %d)", b, len(a.Messages()), n)
			}
		})
	}
}
