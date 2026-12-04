package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The last record of a kind is found among the messages, with when it was
// written; a message that only mentions the kind does not count.
func TestLastEvent(t *testing.T) {
	l, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	l.Event("state", map[string]any{"phase": "plan"})
	l.Message(provider.Message{Role: "user", Content: `"kind":"state" is in this message`})
	l.Event("closed", map[string]any{"phase": "plan"})
	l.Event("state", map[string]any{"phase": "review"})
	l.Close()
	data, ok := LastEvent(l.Path, "state")
	if !ok || string(data) != `{"phase":"review"}` {
		t.Fatalf("last state: %s %v", data, ok)
	}
	evs := LastEvents(l.Path, "state", "closed", "name")
	if _, ok := evs["name"]; ok || len(evs) != 2 {
		t.Fatalf("kinds with none are left out: %v", evs)
	}
	if evs["closed"].T.After(evs["state"].T) || evs["state"].T.IsZero() {
		t.Fatalf("times: %v", evs)
	}
	if _, ok := LastEvent(filepath.Join(t.TempDir(), "none.jsonl"), "state"); ok {
		t.Fatal("no file, no event")
	}
}

// A log written before Kyro kept its state has none, and its messages load
// as before.
func TestLastEventOldLog(t *testing.T) {
	p := filepath.Join(t.TempDir(), "old.jsonl")
	os.WriteFile(p, []byte(strings.Join([]string{
		`{"t":"2026-10-01T10:00:00Z","kind":"message","msg":{"role":"user","content":"hi"}}`,
		`not json`,
		`{"t":"2026-10-01T10:00:01Z","kind":"mode","data":"auto"}`,
	}, "\n")+"\n"), 0o600)
	if _, ok := LastEvent(p, "state"); ok {
		t.Fatal("no state in an old log")
	}
	if d, ok := LastEvent(p, "mode"); !ok || string(d) != `"auto"` {
		t.Fatalf("mode: %s", d)
	}
	if msgs, err := Load(p); err != nil || len(msgs) != 1 {
		t.Fatalf("messages: %v %v", msgs, err)
	}
}

func TestSavedEffort(t *testing.T) {
	l, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := SavedEffort(l.Path); ok {
		t.Fatal("a new log has a level")
	}
	l.Effort("high")
	l.Event("mode", map[string]string{"mode": "auto"})
	l.Effort("xhigh")
	l.Close()
	if got, ok := SavedEffort(l.Path); !ok || got != "xhigh" {
		t.Fatalf("got %q %v", got, ok)
	}
}
