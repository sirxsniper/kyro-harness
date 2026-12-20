package tui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func pasted(s string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s), Paste: true}
}

// A pasted tab is kept: the paste goes in as a token and the model gets the
// text exactly, tab and all; the history keeps it too.
func TestPastedTabReachesTheModel(t *testing.T) {
	m := memoryModel(t)
	m.Update(pasted("\tgo build ./..."))
	if v := m.ta.Value(); v != "[pasted text 1 · 1 line · 15 B]" {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(press1(tea.KeyEnter))
	if got := m.sentInput.Text; got != "\tgo build ./..." {
		t.Fatalf("the model got %q", got)
	}
	if h := m.history[len(m.history)-1]; h != "\tgo build ./..." {
		t.Fatalf("the history keeps %q", h)
	}
}

// A 3,000-line paste is one row in the box, typing after it stays quick,
// and the message carries all of it.
func TestLongPasteIsOneToken(t *testing.T) {
	m := memoryModel(t)
	var b strings.Builder
	for i := 1; i <= 3000; i++ {
		fmt.Fprintf(&b, "trace line %d: at main.run (main.go:%d)\n", i, i)
	}
	text := b.String()
	typeIn(m, "explain ")
	m.Update(pasted(strings.ReplaceAll(text, "\n", "\r\n")))
	tok := pasteToken(1, text)
	if !strings.HasPrefix(tok, "[pasted text 1 · 3,000 lines · ") || !pasteTokenRe.MatchString(tok) {
		t.Fatalf("token %q", tok)
	}
	if v := m.ta.Value(); v != "explain "+tok {
		t.Fatalf("the box holds %q", v)
	}
	if m.ta.LineCount() != 1 || m.ta.Height() != 1 {
		t.Fatalf("the box is %d lines, %d rows", m.ta.LineCount(), m.ta.Height())
	}
	start := time.Now()
	typeIn(m, " carefully, ")
	m.Update(press1(tea.KeyCtrlJ))
	// Typing after the paste was seconds before it became a token; the
	// bound is wide so a busy machine never fails it.
	if d := time.Since(start); d > 250*time.Millisecond {
		t.Fatalf("13 keys took %s", d)
	}
	typeIn(m, "please")
	m.Update(press1(tea.KeyEnter))
	if want := "explain " + text + " carefully, \nplease"; m.sentInput.Text != want {
		t.Fatalf("the model got %d bytes, want %d", len(m.sentInput.Text), len(want))
	}
}

// Short pastes with no tab go in as they are; one rune is text, never a
// key (a pasted line end makes a new line, it does not send).
func TestShortPasteGoesInAsText(t *testing.T) {
	m := memoryModel(t)
	m.Update(pasted("line one\r\nline two"))
	if v := m.ta.Value(); v != "line one\nline two" {
		t.Fatalf("the box holds %q", v)
	}
	m.Update(pasted("\r"))
	m.Update(pasted("x"))
	if m.running || m.ta.Value() != "line one\nline two\nx" {
		t.Fatalf("a one-rune paste: running %v, box %q", m.running, m.ta.Value())
	}
	if len(m.pastes) != 0 {
		t.Fatalf("short pastes are kept aside: %v", m.pastes)
	}
}

// One backspace right after a token removes all of it.
func TestBackspaceRemovesAWholeToken(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "see ")
	m.Update(pasted(strings.Repeat("x\n", 20)))
	if !strings.HasSuffix(m.ta.Value(), "]") {
		t.Fatalf("the box holds %q", m.ta.Value())
	}
	m.Update(press1(tea.KeyBackspace))
	if v := m.ta.Value(); v != "see " {
		t.Fatalf("after one backspace: %q", v)
	}
	m.Update(press1(tea.KeyBackspace))
	if v := m.ta.Value(); v != "see" {
		t.Fatalf("then a character at a time: %q", v)
	}
}

// Ctrl+V attaches a picture at the cursor, whatever the box holds; with no
// picture it pastes the text, a long one as a token.
func TestCtrlVAttachesAtTheCursor(t *testing.T) {
	m := memoryModel(t)
	shot := filepath.Join(t.TempDir(), "shot.png")
	os.WriteFile(shot, pngMagic, 0o600)
	oldImg, oldText := clipImage, clipText
	t.Cleanup(func() { clipImage, clipText = oldImg, oldText })
	clipImage = func(string) (string, error) { return shot, nil }
	typeIn(m, "look at this")
	run := func() {
		_, cmd := m.Update(press1(tea.KeyCtrlV))
		if cmd == nil {
			t.Fatal("ctrl+v reads the clipboard")
		}
		m.Update(cmd())
	}
	run()
	if v := m.ta.Value(); v != "look at this @"+shot+" " {
		t.Fatalf("the box holds %q", v)
	}
	clipImage = func(string) (string, error) { return "", errNoImage }
	clipText = func() (string, error) { return strings.Repeat("log\n", 30), nil }
	run()
	if v := m.ta.Value(); !strings.HasSuffix(v, "[pasted text 1 · 30 lines · 120 B]") {
		t.Fatalf("the box holds %q", v)
	}
	clipText = func() (string, error) { return "", errors.New("no clipboard") }
	run()
	if !strings.Contains(printed(m), "No picture or text found on the clipboard.") {
		t.Fatal("an empty clipboard says so")
	}
}

// Passwords in a paste are kept out of the history and the message, as
// typed ones are.
func TestPasteKeepsSecretsOut(t *testing.T) {
	m := memoryModel(t)
	m.histPath = filepath.Join(t.TempDir(), "h.jsonl")
	m.Update(pasted("deploy:\n\tssh root@10.0.0.5\n\tpassword: Hunter2!x\n"))
	m.Update(press1(tea.KeyEnter))
	b, _ := os.ReadFile(m.histPath)
	if strings.Contains(string(b), "Hunter2") || !strings.Contains(string(b), "$KYRO_SECRET_1") {
		t.Fatalf("history: %s", b)
	}
	if strings.Contains(m.sentInput.Text, "Hunter2") || !strings.Contains(m.sentInput.Text, "\tssh root@10.0.0.5") {
		t.Fatalf("the model got %q", m.sentInput.Text)
	}
}

// Mentions are looked for in what was typed only: an @ inside a paste
// attaches nothing.
func TestNoMentionsInsideAPaste(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "a.go"), []byte("package a\n"), 0o600)
	pastes := map[int]string{1: "see @a.go\tfor it"}
	in, atts, _ := buildInputWith(root, "check @a.go and "+pasteToken(1, pastes[1]), pastes, nil)
	if len(atts) != 1 || in.Text != "check @a.go and see @a.go\tfor it" {
		t.Fatalf("attached %+v, text %q", atts, in.Text)
	}
	if !strings.HasSuffix(in.Prompt, in.Text) || strings.Count(in.Prompt, "[Attached file: a.go]") != 1 {
		t.Fatalf("prompt %q", in.Prompt)
	}
}
