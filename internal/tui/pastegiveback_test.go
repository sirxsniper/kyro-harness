package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

// pasteWorkModel is a model whose turn is running, as when Kyro works.
func pasteWorkModel(t *testing.T) *model {
	m := memoryModel(t)
	m.running, m.agentTurn = true, true
	return m
}

// A message with a paste, told to Kyro while it works and given back when
// the turn is stopped, comes back as the box held it: the paste is a token
// again, and Enter sends it with its tab.
func TestToldPasteComesBackAsAToken(t *testing.T) {
	m := pasteWorkModel(t)
	typeIn(m, "fix ")
	m.Update(pasted("build:\n\tgo build ./...\n"))
	typeIn(m, " please")
	box := m.ta.Value()
	if box != "fix [pasted text 1 · 2 lines · 23 B] please" {
		t.Fatalf("the box holds %q", box)
	}
	m.Update(press1(tea.KeyEnter))
	typeIn(m, "and run the tests")
	m.Update(press1(tea.KeyEnter))
	m.stopping = true
	m.Update(turnDoneMsg{id: m.turnID})
	if v := m.ta.Value(); v != box+"\n\nand run the tests" {
		t.Fatalf("given back as %q", v)
	}
	if m.ta.Height() != 3 {
		t.Fatalf("the box is %d rows", m.ta.Height())
	}
	m.Update(press1(tea.KeyEnter))
	if want := "fix build:\n\tgo build ./...\n please\n\nand run the tests"; m.sentInput.Text != want {
		t.Fatalf("sent again as %q, want %q", m.sentInput.Text, want)
	}
}

// Alt+Up takes a told message back the same way.
func TestTakenBackPasteIsAToken(t *testing.T) {
	m := pasteWorkModel(t)
	m.Update(pasted("build:\n\tgo build ./...\n"))
	box := m.ta.Value()
	m.Update(press1(tea.KeyEnter))
	m.Update(tea.KeyMsg{Type: tea.KeyUp, Alt: true})
	if v := m.ta.Value(); v != box {
		t.Fatalf("taken back as %q, want %q", v, box)
	}
	m.endRun()
	m.Update(press1(tea.KeyEnter))
	if m.sentInput.Text != "build:\n\tgo build ./...\n" {
		t.Fatalf("sent again as %q", m.sentInput.Text)
	}
	if len(m.told) != 0 {
		t.Fatalf("what was told is kept after the inbox emptied: %v", m.told)
	}
}

// A message Kyro had not read when its turn ended goes on as the next one
// with its paste whole, and a mention inside the paste attaches nothing.
func TestUnreadPasteGoesOnWhole(t *testing.T) {
	m := pasteWorkModel(t)
	os.WriteFile(filepath.Join(m.o.Root, "a.go"), []byte("package main\n"), 0o600)
	m.Update(pasted("see @a.go\tnow"))
	m.Update(press1(tea.KeyEnter))
	m.Update(turnDoneMsg{id: m.turnID})
	if m.sentInput.Text != "see @a.go\tnow" {
		t.Fatalf("went on as %q", m.sentInput.Text)
	}
	if m.sentInput.Prompt != "" {
		t.Fatalf("attached from inside a paste: %q", m.sentInput.Prompt)
	}
}

// A ! command typed while Kyro works stays in the box as it was typed, its
// paste a token, and runs with its tab when sent later.
func TestKeptShellCommandKeepsItsPaste(t *testing.T) {
	m := pasteWorkModel(t)
	typeIn(m, "!")
	m.Update(pasted("printf 'a\\tb'\t# tab\n"))
	box := m.ta.Value()
	if !strings.HasPrefix(box, "![pasted text 1 · ") {
		t.Fatalf("the box holds %q", box)
	}
	m.Update(press1(tea.KeyEnter))
	if v := m.ta.Value(); v != box {
		t.Fatalf("kept as %q, want %q", v, box)
	}
	m.endRun()
	m.Update(press1(tea.KeyEnter))
	if !m.running || m.activeTool == nil || m.activeTool.Summary != "printf 'a\\tb'\t# tab" {
		t.Fatalf("ran %+v", m.activeTool)
	}
}
