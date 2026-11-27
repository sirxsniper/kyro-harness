package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/snapshot"
)

// middleRows is the conversation column of the full window's middle, each
// row as drawn, plain.
func middleRows(m *model) []string {
	cw := m.contentWidth()
	var out []string
	for _, l := range strings.Split(m.viewMiddle(m.width, 30), "\n") {
		out = append(out, strings.TrimRight(ansi.Strip(ansi.Cut(l, 0, cw)), " "))
	}
	return out
}

// With the sidebar the conversation column is narrower than the window:
// what is being written now is laid out for the column, not cut at it.
func TestLiveLinesFitTheConversationColumn(t *testing.T) {
	m := fullModel(t, 160, 45)
	if m.sideW() == 0 || m.contentWidth() >= 160 {
		t.Fatal("the sidebar is shown at 160 columns")
	}
	m.running = true
	m.toolStart = time.Now()
	m.onEvent(agent.Event{Kind: agent.EvToolStart, Tool: "run_shell_command", Summary: "python3 -m unittest -q " + strings.Repeat("test_notes.TestTags ", 15)})
	m.onEvent(agent.Event{Kind: agent.EvToolProgress, Tool: "run_shell_command", Text: "Ran 111 tests " + strings.Repeat("and more output ", 20)})
	rows := middleRows(m)
	running, progress := "", ""
	for _, r := range rows {
		if strings.Contains(r, "Shell") {
			running = r
		}
		if strings.HasPrefix(r, "  │ Ran 111 tests") {
			progress = r
		}
	}
	if !strings.HasSuffix(running, "0s") {
		t.Fatalf("the running line ends with its time, inside the column: %q", running)
	}
	if !strings.HasSuffix(progress, "…") || ansi.StringWidth(progress) >= m.contentWidth() {
		t.Fatalf("the progress row is cut to the column: %q", progress)
	}
}

// The turn's closing lines are laid out for the column they are drawn in.
func TestTurnEndFitsTheConversationColumn(t *testing.T) {
	m := fullModel(t, 160, 45)
	var changed []snapshot.Change
	for _, p := range []string{"notes/store.py", "notes/cli.py", "test_notes.py", "README.md", ".kyro/checks/tags-smoke.sh", ".kyro/plans/notes-tags.md"} {
		changed = append(changed, snapshot.Change{Path: p, Added: 109, Removed: 3})
	}
	m.turnStart = time.Now().Add(-time.Minute)
	m.toolCount = 20
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Changed: changed, Evidence: []string{"python3 -m unittest -q (111 tests)", "bash .kyro/checks/tags-smoke.sh"}})
	var changedRow string
	for _, r := range middleRows(m) {
		if strings.HasPrefix(r, "  Changed 6 files") {
			changedRow = r
		}
	}
	if !strings.HasSuffix(changedRow, "more") {
		t.Fatalf("the changed files line ends with how many more, inside the column: %q", changedRow)
	}
}

// A line too wide for the column shows that it goes on, and fills the
// column exactly, so the sidebar's rule beside it stays in line.
func TestTooWideLineIsMarked(t *testing.T) {
	m := fullModel(t, 160, 45)
	m.emit(static("  " + strings.Repeat("word ", 60) + "END"))
	m.emit(static("  a short line"))
	m.emit(static("  " + strings.Repeat("表", 100)))
	cw := m.contentWidth()
	found, wide := false, false
	for _, row := range strings.Split(m.viewMiddle(m.width, 30), "\n") {
		plain := ansi.Strip(row)
		if w := ansi.StringWidth(plain); w != m.width {
			t.Fatalf("every row is the window's width, %d, not %d: %q", m.width, w, plain)
		}
		if got := ansi.Cut(plain, cw, cw+2); got != " │" {
			t.Fatalf("the sidebar's rule is at column %d on every row, got %q in %q", cw+1, got, plain)
		}
		text := strings.TrimRight(ansi.Cut(plain, 0, cw), " ")
		switch {
		case strings.HasPrefix(text, "  word word"):
			found = true
			if !strings.HasSuffix(text, "…") || ansi.StringWidth(text) != cw {
				t.Fatalf("a cut line ends with … at the column's edge (%d): %d wide, %q", cw, ansi.StringWidth(text), text)
			}
		case strings.HasPrefix(text, "  表"):
			wide = true
			if !strings.HasSuffix(text, "…") {
				t.Fatalf("a cut line of wide characters ends with …: %q", text)
			}
		}
	}
	if !found || !wide {
		t.Fatal("the lines are drawn")
	}
}

// A long paragraph being written and an open thought are wrapped for the
// conversation column beside the sidebar: every word of both shows, and no
// row is wider than the column.
func TestStreamAndThoughtFitTheConversationColumn(t *testing.T) {
	words := func(tag string) string {
		var w []string
		for i := 0; len(strings.Join(w, " ")) < 300; i++ {
			w = append(w, fmt.Sprintf("%s%02d", tag, i))
		}
		return strings.Join(w, " ")
	}
	check := func(m *model, what, text string) {
		t.Helper()
		cw := m.contentWidth()
		var rows []string
		for _, l := range strings.Split(m.viewMiddle(m.width, 30), "\n") {
			// Past the column only the rule before the sidebar is drawn.
			if past := strings.Trim(ansi.Strip(ansi.Cut(l, cw, m.width-m.sideW())), " │┃"); past != "" {
				t.Fatalf("%s: a row is wider than the column (%d): %q", what, cw, ansi.Strip(l))
			}
			rows = append(rows, ansi.Strip(ansi.Cut(l, 0, cw)))
		}
		out := strings.Join(rows, "\n")
		for _, w := range strings.Fields(text) {
			if !strings.Contains(out, w) {
				t.Fatalf("%s: %q is not shown:\n%s", what, w, out)
			}
		}
	}
	m := fullModel(t, 160, 45)
	if m.sideW() == 0 {
		t.Fatal("the sidebar is shown at 160 columns")
	}
	m.running = true
	m.reason.open = true
	thought := words("thought")
	m.onEvent(agent.Event{Kind: agent.EvReasoning, Text: thought})
	check(m, "the open thought", thought)
	reply := words("reply")
	m.onEvent(agent.Event{Kind: agent.EvText, Text: reply})
	check(m, "the reply being written", reply)
}
