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
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func TestRewindCutsConversationBeforeTheTurn(t *testing.T) {
	var seen [][]provider.Message
	srv := fakeQwen(t, []string{"One.", "Two.", "Three."}, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	for _, s := range []string{"first", "second", "third"} {
		if err := a.Run(context.Background(), s); err != nil {
			t.Fatal(err)
		}
	}
	a.AddNote("[The user ran: ls]\nexit_code: 0")
	turns := a.Turns()
	if len(turns) != 3 {
		t.Fatalf("want 3 turns, got %d", len(turns))
	}
	for i, want := range []int{0, 2, 4} {
		if turns[i].Msg != want || turns[i].When.IsZero() {
			t.Fatalf("turn %d: msg %d, want %d (%+v)", i, turns[i].Msg, want, turns[i])
		}
	}
	if turns[1].HasFiles() {
		t.Fatal("no snapshot store, so no files to restore")
	}
	if _, err := a.Rewind(1, true, false); err == nil {
		t.Fatal("files cannot be restored without snapshots")
	}
	msg, err := a.Rewind(1, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(msg, "conversation is back to before that message") {
		t.Fatalf("unexpected message %q", msg)
	}
	msgs := a.Messages()
	// first, One., then the note saying the files were kept
	if len(msgs) != 3 || noToday(session.FlatText(msgs[0].Content)) != "first" || msgs[1].Content != "One." {
		t.Fatalf("cut at the wrong place: %+v", msgs)
	}
	if s, _ := msgs[2].Content.(string); !strings.HasPrefix(s, "[Kyro] The user went back") {
		t.Fatalf("missing note: %v", msgs[2].Content)
	}
	if n := len(a.Turns()); n != 1 {
		t.Fatalf("want 1 turn left, got %d", n)
	}
	// the next message goes where the cut was
	if err := a.Run(context.Background(), "second again"); err != nil {
		t.Fatal(err)
	}
	if tt := a.Turns(); len(tt) != 2 || tt[1].Msg != 3 || tt[1].Text != "second again" {
		t.Fatalf("new turn: %+v", tt)
	}
}

func TestRewindRestoresFiles(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	root := t.TempDir()
	c := provider.New(srv.URL, "")
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Snap: snapshot.Open(root, filepath.Join(t.TempDir(), "snap")),
	}, &recUI{})
	f := filepath.Join(root, "a.txt")
	os.WriteFile(f, []byte("before"), 0o644)
	if err := a.Run(context.Background(), "change a.txt"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(f, []byte("after"), 0o644)
	os.WriteFile(filepath.Join(root, "new.txt"), []byte("x"), 0o644)
	tt := a.Turns()
	if len(tt) != 1 || !tt[0].HasFiles() {
		t.Fatalf("want a turn with a snapshot: %+v", tt)
	}
	msg, err := a.Rewind(0, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(f); string(b) != "before" {
		t.Fatalf("file not restored: %q", b)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); err == nil {
		t.Fatal("new file not removed")
	}
	if !strings.Contains(msg, "1 file restored, 1 new file removed") || !strings.Contains(msg, "conversation is kept") {
		t.Fatalf("message %q", msg)
	}
	// files only: the conversation stays, with a note
	msgs := a.Messages()
	if last, _ := msgs[len(msgs)-1].Content.(string); !strings.Contains(last, "put the project files back") {
		t.Fatalf("missing note: %q", last)
	}
	if len(a.Turns()) != 1 {
		t.Fatal("files only must keep the turn")
	}
}

func TestShiftTurnsAfterCompaction(t *testing.T) {
	turns := []Turn{{Msg: 0}, {Msg: 4}, {Msg: 9}}
	shiftTurns(turns, 4) // msgs[4:] kept behind one summary
	if turns[0].Msg != -1 || turns[1].Msg != 1 || turns[2].Msg != 6 {
		t.Fatalf("got %+v", turns)
	}
	if turns[0].HasConversation() || !turns[1].HasConversation() {
		t.Fatal("summarised turns cannot be cut back to")
	}
}

func TestLoadMessagesFindsTurns(t *testing.T) {
	a := New(Config{Root: t.TempDir()}, &recUI{})
	a.LoadMessages([]provider.Message{
		{Role: "user", Content: "[Summary of the earlier conversation]\n…"},
		{Role: "user", Content: "fix it"},
		{Role: "assistant", Content: "Done."},
		{Role: "user", Content: "[Kyro] The user stopped you here."},
		{Role: "user", Content: "[Attached file: a.go]\n```go\npackage a\n```\n\nexplain @a.go"},
	})
	tt := a.Turns()
	if len(tt) != 2 || tt[0].Text != "fix it" || tt[0].Msg != 1 || tt[1].Text != "explain @a.go" || tt[1].Msg != 4 {
		t.Fatalf("got %+v", tt)
	}
	if tt[0].HasFiles() {
		t.Fatal("loaded turns have no snapshots")
	}
}

func TestShellNote(t *testing.T) {
	res := tools.Result{Content: "exit_code: 1\nstdout:\nhello\nstderr:\nboom\nThe command failed. Read the error above and fix its cause before running it again; do not repeat it unchanged.\n", IsError: true}
	got := ShellNote("make test", res, false)
	want := "[The user ran: make test]\nexit_code: 1\nstdout:\nhello\nstderr:\nboom"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
	stopped := ShellNote("sleep 9", tools.Result{Content: "exit_code: -1\nThe command was stopped because you were interrupted.\n"}, true)
	if strings.Contains(stopped, "interrupted") || !strings.HasSuffix(stopped, "(stopped by the user before it finished)") {
		t.Fatalf("stopped note: %q", stopped)
	}
	timed := ShellNote("x", tools.Result{Content: "exit_code: -1\nThe command timed out after 2m0s. If it is meant to keep running, use is_background.\n"}, false)
	if !strings.HasSuffix(timed, "(timed out after 2m0s)") {
		t.Fatalf("timeout note: %q", timed)
	}
	long := ShellNote("cat big", tools.Result{Content: "exit_code: 0\nstdout:\n" + strings.Repeat("x", 50000)}, false)
	if len(long) > maxNoteOutput+200 || !strings.Contains(long, "characters cut") {
		t.Fatalf("output not capped: %d", len(long))
	}
}

func TestShellRunsInTheProject(t *testing.T) {
	a := New(Config{Root: t.TempDir(), TmpDir: t.TempDir()}, &recUI{})
	os.WriteFile(filepath.Join(a.cfg.Root, "here.txt"), nil, 0o644)
	res := a.Shell(context.Background(), "ls")
	if res.IsError || !strings.Contains(res.Content, "here.txt") || !strings.Contains(res.Display, "exit 0") {
		t.Fatalf("got %+v", res)
	}
	a.env.Tree = func() string { return time.Now().String() } // every look sees a change
	a.Shell(context.Background(), "touch made.txt")
	if a.State().Unverified() {
		t.Fatal("the user's own command must not make Kyro's work unverified")
	}
}

func TestRunWithImages(t *testing.T) {
	img := tools.Image{MIME: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfake"), Note: "shot.png"}

	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
	a.cfg.Main.Info.Vision = true
	if err := a.RunWith(context.Background(), "what is wrong here?", []tools.Image{img}); err != nil {
		t.Fatal(err)
	}
	sent := seen[0][len(seen[0])-1]
	flat := noToday(session.FlatText(sent.Content))
	if flat != "[Attached image: shot.png]\n[image]what is wrong here?" {
		t.Fatalf("vision message: %q", flat)
	}
	if s, ok := session.TypedText(sent.Content); !ok || s != "what is wrong here?" {
		t.Fatalf("typed text: %q %v", s, ok)
	}

	// a model that cannot see, with no vision model: the text says so
	seen = nil
	ui := &recUI{}
	b, _ := newTestAgent(t, srv.URL, permission.Full, ui, true)
	if err := b.RunWith(context.Background(), "look", []tools.Image{img}); err != nil {
		t.Fatal(err)
	}
	s, _ := seen[0][len(seen[0])-1].Content.(string)
	s = noToday(s)
	if !strings.HasPrefix(s, "[Attached image: shot.png]\n```\nNot shown") || !strings.HasSuffix(s, "\n\nlook") {
		t.Fatalf("no-vision message: %q", s)
	}
	if typed, ok := session.TypedText(s); !ok || typed != "look" {
		t.Fatalf("typed text: %q", typed)
	}
	warned := false
	for _, e := range ui.events {
		if e.Kind == EvNotice && strings.Contains(e.Text, "cannot see images") {
			warned = true
		}
	}
	if !warned {
		t.Fatal("the user was not told the picture was not shown")
	}
}

func TestFence(t *testing.T) {
	if Fence("plain") != "```" || Fence("a ``` b") != "````" || Fence("`````") != "``````" {
		t.Fatal("fence must be longer than any backtick run")
	}
}

func TestUndoNoteCountsInTheRightNumber(t *testing.T) {
	cases := map[[2]int]string{
		{1, 0}: "Restored 1 file from the last turn.",
		{0, 2}: "Removed 2 new files from the last turn.",
		{2, 1}: "Restored 2 files and removed 1 new file from the last turn.",
		{0, 0}: "The last turn changed no files: nothing to undo.",
	}
	for in, want := range cases {
		if got := undoNote(in[0], in[1]); got != want {
			t.Errorf("undoNote(%d, %d) = %q, want %q", in[0], in[1], got, want)
		}
	}
}

// What the conversation changed counts every change since its first turn,
// made in a turn or between turns (by a subagent, a command, the user).
func TestSessionChangesCountEveryChange(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	var seen [][]provider.Message
	srv := fakeQwen(t, nil, &seen)
	defer srv.Close()
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\n"), 0o644)
	a := New(Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(),
		Snap: snapshot.Open(root, filepath.Join(t.TempDir(), "snap")),
	}, &recUI{})
	if a.SessionChanges(context.Background()) != nil {
		t.Fatal("nothing before the first turn")
	}
	a.Run(context.Background(), "hello")
	os.WriteFile(filepath.Join(root, "a.txt"), []byte("one\ntwo\n"), 0o644) // between turns
	os.WriteFile(filepath.Join(root, "b.txt"), []byte("new\n"), 0o644)
	cs := a.SessionChanges(context.Background())
	if len(cs) != 2 || cs[0].Path != "a.txt" || cs[0].Added != 1 || cs[1].Path != "b.txt" {
		t.Fatalf("%+v", cs)
	}
	a.Reset()
	if a.SessionChanges(context.Background()) != nil {
		t.Fatal("a new conversation starts again")
	}
}
