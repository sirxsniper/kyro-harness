package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/review"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// TestFilesOfEachTurn follows the file history /diff reads: what each turn
// left, what was changed between two, and undo, redo, rewind and reopening.
func TestFilesOfEachTurn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	root := t.TempDir()
	write := func(name, text string) {
		os.WriteFile(filepath.Join(root, name), []byte(text), 0o644)
	}
	during := func() {}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body)
		during()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"}}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer log.Close()
	st := snapshot.Open(root, filepath.Join(t.TempDir(), "snap"))
	cfg := Config{
		Root: root, Main: Model{Provider: "fake", Client: provider.New(srv.URL, ""), Info: provider.ModelInfo{ID: "m", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "s", TmpDir: t.TempDir(), MemDir: t.TempDir(), Snap: st, Log: log,
	}
	a := New(cfg, &recUI{})
	run := func(text string, work func()) {
		t.Helper()
		// The turn's snapshot is taken while the model reads the request:
		// what Kyro changes in the turn comes after it (its calls wait for
		// it), so the work of this turn waits for it too.
		taken := len(st.List(100))
		during = func() {
			for i := 0; len(st.List(100)) == taken && i < 200; i++ {
				time.Sleep(25 * time.Millisecond)
			}
			work()
		}
		if err := a.Run(context.Background(), text); err != nil {
			t.Fatal(err)
		}
		during = func() {}
	}
	write("a.txt", "1\n")
	run("change a\nplease", func() { write("a.txt", "2\n") })
	h := a.Files()
	if len(h.Turns) != 1 || h.Turns[0].Text != "change a" || h.Turns[0].Files != 1 || h.Turns[0].Open || h.Last != st.Tree() {
		t.Fatalf("%+v", h)
	}
	// What the user does after a turn is not the turn's, even when
	// something ends again before the next one.
	write("b.txt", "the user's\n")
	a.endEvent(false)
	if got := a.Files(); got.Last != h.Last || got.Turns[0].To != h.Turns[0].To {
		t.Fatalf("the turn ended twice: %+v", got)
	}
	run("make c", func() { write("c.txt", "1\n") })
	h = a.Files()
	if len(h.Turns) != 2 || len(h.Gaps) != 1 || h.Gaps[0].From != h.Turns[0].To || h.Turns[1].Files != 1 {
		t.Fatalf("%+v", h)
	}
	if _, err := a.Undo(); err != nil {
		t.Fatal(err)
	}
	if h := a.Files(); !h.Turns[1].Undone || h.Turns[0].Undone || h.Last != h.Turns[1].From {
		t.Fatalf("after undo: %+v", h)
	}
	if _, err := a.Redo(); err != nil {
		t.Fatal(err)
	}
	if h := a.Files(); h.Turns[1].Undone || h.Turns[1].To == "" || h.Last == "" || h.Last == h.Turns[1].From {
		t.Fatalf("after redo: %+v", h)
	}
	// The log tells a reopened session and kyro diff the same.
	same := func(what string, got review.History) {
		t.Helper()
		want := a.Files()
		for _, h := range []*review.History{&got, &want} {
			for i := range h.Turns {
				h.Turns[i].When = h.Turns[i].When.Truncate(0).UTC().Truncate(1e9)
			}
		}
		g, _ := json.Marshal(got)
		w, _ := json.Marshal(want)
		if string(g) != string(w) {
			t.Fatalf("%s:\n%s\nwant\n%s", what, g, w)
		}
	}
	same("the log", review.Read(log.Path))
	again := New(cfg, &recUI{})
	again.LoadMessages(a.Messages())
	same("reopened", again.Files())

	if _, err := a.Rewind(1, true, true); err != nil {
		t.Fatal(err)
	}
	if h := a.Files(); len(h.Turns) != 1 || h.Last == "" {
		t.Fatalf("after rewind: %+v", h)
	}
	same("the log after a rewind", review.Read(log.Path))
	a.Reset()
	if h := a.Files(); len(h.Turns) != 0 {
		t.Fatalf("after /clear: %+v", h)
	}
}
