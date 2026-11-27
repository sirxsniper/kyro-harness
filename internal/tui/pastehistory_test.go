package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// traceText is a 3,000-line paste.
func traceText() string {
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "trace line %d: at main.run (main.go:%d)\n", i, i)
	}
	return b.String()
}

// A pasted tab survives Up then Enter: the earlier message is sent again
// exactly as it was.
func TestRecalledPasteKeepsItsTab(t *testing.T) {
	m := memoryModel(t)
	m.Update(pasted("\tgo build ./..."))
	m.Update(press1(tea.KeyEnter))
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); !pasteTokenRe.MatchString(v) || m.ta.Height() != 1 {
		t.Fatalf("Up shows %q, %d rows", v, m.ta.Height())
	}
	m.Update(press1(tea.KeyEnter))
	if got := m.sentInput.Text; got != "\tgo build ./..." {
		t.Fatalf("sent again as %q", got)
	}
}

// A message sent with a long paste comes back as it was in the box: what
// was typed, and one token for the paste. It stays one row, quick to type
// after, and goes again whole.
func TestRecalledLongPasteIsOneToken(t *testing.T) {
	m := memoryModel(t)
	text := traceText()
	typeIn(m, "explain ")
	m.Update(pasted(text))
	box := m.ta.Value()
	m.Update(press1(tea.KeyEnter))
	if m.history[len(m.history)-1] != "explain "+text {
		t.Fatal("the history keeps the text itself")
	}
	m.endRun()
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); v != box || m.ta.Height() != 1 {
		t.Fatalf("Up shows %.80q in %d rows, want %q", v, m.ta.Height(), box)
	}
	start := time.Now()
	typeIn(m, " carefully")
	// The bound is wide so a busy machine never fails it; a box holding
	// the whole paste took well over half a second.
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Fatalf("10 keys took %s", d)
	}
	m.Update(press1(tea.KeyEnter))
	if want := "explain " + text + " carefully"; m.sentInput.Text != want {
		t.Fatalf("sent %d bytes, want %d", len(m.sentInput.Text), len(want))
	}
}

// A message kept from an earlier session that holds a tab or many lines
// comes back as one token, and goes again byte for byte; walking over it
// again and again keeps one copy of it. A short one comes back as text to
// change.
func TestRecalledEarlierSessionMessage(t *testing.T) {
	m := memoryModel(t)
	rule := "build:\n\tgo build ./...\n\tgo vet ./..."
	m.history = []string{rule, traceText(), "run the tests"}
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); v != "run the tests" {
		t.Fatalf("a short message: %q", v)
	}
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); !pasteTokenRe.MatchString(v) || m.ta.Height() != 1 {
		t.Fatalf("a long message: %.80q, %d rows", v, m.ta.Height())
	}
	m.Update(press1(tea.KeyUp))
	if v := m.ta.Value(); v != pasteToken(2, rule) {
		t.Fatalf("a message with tabs: %q", v)
	}
	for range 3 {
		m.Update(press1(tea.KeyDown))
		m.Update(press1(tea.KeyUp))
	}
	if len(m.pastes) != 2 {
		t.Fatalf("%d pastes kept after walking back and forth, want 2", len(m.pastes))
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != rule {
		t.Fatalf("sent %q, want %q", m.sentInput.Text, rule)
	}
}

// Ctrl+R puts the message picked in the box the same way.
func TestSearchedPasteKeepsItsTab(t *testing.T) {
	m := memoryModel(t)
	m.history = []string{"\tgo build ./...", "run the tests"}
	m.Update(press1(tea.KeyCtrlR))
	if m.pick == nil {
		t.Fatal("ctrl+r opens the list")
	}
	var it pickItem
	for _, i := range m.pick.items {
		if i.Value.(string) == "\tgo build ./..." {
			it = i
		}
	}
	m.pick.onPick(it)
	m.pick = nil
	if v := m.ta.Value(); !pasteTokenRe.MatchString(v) {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "\tgo build ./..." {
		t.Fatalf("sent %q", m.sentInput.Text)
	}
}

// A command from an earlier session comes back with the command in front of
// its token, so Enter runs the command again and nothing goes to Kyro as a
// message. A long one-paragraph command comes back as text to change.
func TestRecalledCommandStillRuns(t *testing.T) {
	trace := strings.Repeat("\tat retry (client.go:12)\n", 20)
	paragraph := "/btw " + strings.Repeat("why does the retry loop sleep so long? ", 30)
	for _, c := range []struct {
		name, entry, box string
	}{
		{"a long /btw", "/btw why does this fail?\n" + trace, "/btw " + pasteToken(1, "why does this fail?\n"+trace)},
		{"a /btw of one paragraph", paragraph, paragraph},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := memoryModel(t)
			m.history = []string{c.entry}
			m.Update(press1(tea.KeyUp))
			if v := m.ta.Value(); v != c.box {
				t.Fatalf("Up shows %.120q, want %.120q", v, c.box)
			}
			m.Update(press1(tea.KeyEnter))
			if m.running || m.agentTurn || m.sentInput.Text != "" {
				t.Fatalf("went to Kyro as a message: %.80q", m.sentInput.Text)
			}
			if !strings.Contains(printed(m), "a side question, not kept") {
				t.Fatalf("/btw did not run: %.200q", printed(m))
			}
			if strings.TrimSpace(m.history[len(m.history)-1]) != strings.TrimSpace(c.entry) {
				t.Fatalf("the history keeps %.80q", m.history[len(m.history)-1])
			}
		})
	}
	for _, c := range []struct{ entry, head, command string }{
		{"!printf 'a\\tb\\n'\t# tab", "!", "printf 'a\\tb\\n'\t# tab"},
		{"!!printf 'a\\tb\\n'\t# tab", "!!", "printf 'a\\tb\\n'\t# tab"},
	} {
		t.Run(c.head, func(t *testing.T) {
			m := memoryModel(t)
			m.history = []string{c.entry}
			m.Update(press1(tea.KeyUp))
			if v := m.ta.Value(); v != c.head+pasteToken(1, c.entry[len(c.head):]) {
				t.Fatalf("Up shows %q", v)
			}
			m.Update(press1(tea.KeyEnter))
			if !m.running || m.agentTurn || m.activeTool == nil || m.activeTool.Summary != c.command {
				t.Fatalf("running %v, Kyro's turn %v, command %+v", m.running, m.agentTurn, m.activeTool)
			}
		})
	}
}

// A message from an earlier session attaches the files it mentions again,
// whether it comes back as text or as a token; a paste added to it still
// attaches nothing.
func TestRecalledMessageAttachesItsFiles(t *testing.T) {
	paragraph := "Look at @a.go and fix the retry loop. " + strings.Repeat("It must back off and give up after five tries. ", 25)
	lines := "Look at @a.go and fix the retry loop.\n" + strings.Repeat("\tat retry (a.go:12)\n", 20)
	for _, c := range []struct {
		name, entry string
		token       bool
	}{
		{"one paragraph", paragraph, false},
		{"many lines", lines, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := memoryModel(t)
			os.WriteFile(filepath.Join(m.o.Root, "a.go"), []byte("package main // MARKER-A\n"), 0o600)
			os.WriteFile(filepath.Join(m.o.Root, "b.go"), []byte("package main // MARKER-B\n"), 0o600)
			m.history = []string{c.entry}
			m.Update(press1(tea.KeyUp))
			v := m.ta.Value()
			if got := pasteTokenRe.MatchString(v); got != c.token {
				t.Fatalf("Up shows %.120q", v)
			}
			if !c.token && v != c.entry {
				t.Fatalf("Up shows %.120q, want the text to change", v)
			}
			typeIn(m, " ")
			m.Update(pasted("\tand @b.go"))
			m.Update(press1(tea.KeyEnter))
			p := m.sentInput.Prompt
			if strings.Count(p, "MARKER-A") != 1 || strings.Contains(p, "MARKER-B") {
				t.Fatalf("attached: a.go %v, b.go %v", strings.Contains(p, "MARKER-A"), strings.Contains(p, "MARKER-B"))
			}
			if want := c.entry + " \tand @b.go"; m.sentInput.Text != want {
				t.Fatalf("sent %.80q", m.sentInput.Text)
			}
		})
	}
}
