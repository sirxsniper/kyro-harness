package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

func goodbyeModel(t *testing.T, w int) *model {
	t.Helper()
	m := memoryModel(t)
	m.width = w
	m.a.LoadMessages([]provider.Message{{Role: "user", Content: "Add tags to notes: tag, untag and list --tag, stored with each note\nand more"}, {Role: "assistant", Content: "Done."}})
	m.sessStart = time.Now().Add(-12*time.Minute - 3*time.Second)
	m.addChanges([]snapshot.Change{{Path: "notes/store.py", Added: 41, Removed: 6}, {Path: "notes/cli.py", Added: 58, Removed: 3}, {Path: "test_notes.py", Added: 112}})
	return m
}

func TestGoodbyeNamesTheSessionAndTheCommands(t *testing.T) {
	m := goodbyeModel(t, 200)
	got := ansi.Strip(goodbye(m))
	for _, want := range []string{"Kyro · “Add tags to notes: tag, untag and list --tag, stored with…”", " · 12", "3 files +211 −9", "kyro -c continues · kyro --resume for others"} {
		if !strings.Contains(got, want) {
			t.Fatalf("missing %q in %q", want, got)
		}
	}
	m.sessName = "tags"
	if got := ansi.Strip(goodbye(m)); !strings.HasPrefix(got, "Kyro · “tags” · ") {
		t.Fatalf("a named session goes by its name: %q", got)
	}
}

// At 80 columns the figures make way: from 52 columns both commands are
// always there, whole, and the line stays off the last column.
func TestGoodbyeKeepsBothCommandsWhenNarrow(t *testing.T) {
	for w := 52; w <= 200; w++ {
		m := goodbyeModel(t, w)
		line := goodbye(m)
		got := ansi.Strip(line)
		if !strings.Contains(got, "kyro -c continues · kyro --resume for others") {
			t.Fatalf("%d columns: %q", w, got)
		}
		if lipgloss.Width(line) >= w {
			t.Fatalf("%d columns: the line is %d wide: %q", w, lipgloss.Width(line), got)
		}
	}
	if got := ansi.Strip(goodbye(goodbyeModel(t, 80))); !strings.Contains(got, "“Add tags") {
		t.Fatalf("the title stays, shortened: %q", got)
	}
}

func TestGoodbyeWithNothingToKeep(t *testing.T) {
	m := memoryModel(t)
	if got := ansi.Strip(goodbye(m)); got != "Kyro · nothing to keep from this session" {
		t.Fatalf("%q", got)
	}
}

// The title is cut after a whole word, at 60 and wherever the window cuts
// it again.
func TestGoodbyeCutsTheTitleOnAWord(t *testing.T) {
	words := strings.Fields("Add tags to notes: tag, untag and list --tag, stored with each note")
	whole := map[string]bool{}
	for i := range words {
		whole[strings.TrimRight(strings.Join(words[:i+1], " "), ",:")] = true
	}
	for _, w := range []int{200, 160, 120, 100, 90, 80, 70} {
		got := ansi.Strip(goodbye(goodbyeModel(t, w)))
		i, j := strings.Index(got, "“"), strings.Index(got, "”")
		if i < 0 || j < i {
			continue // no room for a title
		}
		title := strings.TrimSuffix(got[i+len("“"):j], "…")
		if !whole[title] {
			t.Fatalf("%d columns: cut inside a word: %q", w, got)
		}
	}
	if got := cutOnWord("Supercalifragilistic expialidocious", 10); got != "Supercali…" {
		t.Fatalf("a first word longer than the room: %q", got)
	}
}
