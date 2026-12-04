package main

import (
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

func logAt(t *testing.T, levels ...string) *session.Log {
	t.Helper()
	l, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	for _, lv := range levels {
		l.Effort(lv)
	}
	return l
}

// kyro -c and --resume go on at the level the session last used, and say
// so when it is not the saved default.
func TestReopenedSessionKeepsItsEffort(t *testing.T) {
	level, note := effortOnOpen(logAt(t, "medium", "xhigh"), "high", "")
	if level != "xhigh" || note != "Reasoning effort: xhigh, as this session last used; new sessions use high." {
		t.Fatalf("got %q, %q", level, note)
	}
	if level, note := effortOnOpen(logAt(t, "high"), "high", ""); level != "high" || note != "" {
		t.Fatalf("the saved default: %q, %q", level, note)
	}
	if level, note := effortOnOpen(logAt(t), "high", ""); level != "high" || note != "" {
		t.Fatalf("a session that recorded none: %q, %q", level, note)
	}
	if _, note := effortOnOpen(logAt(t, "max"), "", ""); !strings.HasSuffix(note, "new sessions use the server's default.") {
		t.Fatalf("no saved default: %q", note)
	}
}

// --effort wins, and is recorded when the session stood at another level.
func TestEffortFlagIsRecorded(t *testing.T) {
	l := logAt(t, "xhigh")
	if level, note := effortOnOpen(l, "high", "max"); level != "max" || note != "" {
		t.Fatalf("got %q, %q", level, note)
	}
	if got, _ := session.SavedEffort(l.Path); got != "max" {
		t.Fatalf("recorded %q", got)
	}
	fresh := logAt(t)
	effortOnOpen(fresh, "high", "high")
	if _, ok := session.SavedEffort(fresh.Path); ok {
		t.Fatal("a flag naming the saved default was recorded")
	}
}

// The copy kyro -c makes of a session open elsewhere goes on at its level.
func TestCopyKeepsTheEffort(t *testing.T) {
	orig := logAt(t, "xhigh")
	msgs := []provider.Message{{Role: "user", Content: "hi"}, {Role: "assistant", Content: "Hello."}}
	cp, err := newCopy(t.TempDir(), orig.Path, msgs)
	if err != nil {
		t.Fatal(err)
	}
	cp.Close()
	if got, ok := session.SavedEffort(cp.Path); !ok || got != "xhigh" {
		t.Fatalf("the copy's level: %q %v", got, ok)
	}
}

// A reopened session with nothing else to say shows the level's note on
// its own, never after a stray full stop.
func TestEffortNoteJoinsTheResumeNote(t *testing.T) {
	effort := "Reasoning effort: xhigh, as this session last used; new sessions use high."
	for _, c := range []struct{ note, effort, want string }{
		{"", effort, effort},
		{"A workflow was at work", effort, "A workflow was at work. " + effort},
		{"A workflow was at work.", "", "A workflow was at work."},
		{"", "", ""},
	} {
		if got := joinNotes(c.note, c.effort); got != c.want {
			t.Fatalf("joinNotes(%q, %q) = %q, want %q", c.note, c.effort, got, c.want)
		}
	}
}
