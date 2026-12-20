package tui

import (
	"bufio"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// A key typed at kyro setup is read in a field that shows it as dots, and
// only its masked form is shown after; piped input is read as a line.
func TestSecretIsNotShown(t *testing.T) {
	hidden := false
	key, err := readField("  API key: ", true, 7, func(fd int) bool { return fd == 7 }, func(prompt string, mask bool) (string, error) {
		hidden = mask
		return "sk-ant-api03-abcdefghijklmnop", nil
	})
	if err != nil || key != "sk-ant-api03-abcdefghijklmnop" || !hidden {
		t.Fatalf("terminal: %q %v hidden %v", key, err, hidden)
	}
	if _, err := readField("  API key: ", true, 7, func(int) bool { return true }, func(string, bool) (string, error) { return "", errors.New("interrupted") }); err != ErrCancelled {
		t.Errorf("an interrupted read: %v", err)
	}

	old := stdin
	t.Cleanup(func() { stdin = old })
	stdin = bufio.NewReader(strings.NewReader("sk-piped-key\n"))
	key, err = readField("  API key: ", true, 7, func(int) bool { return false }, func(string, bool) (string, error) {
		t.Fatal("piped input read as a terminal")
		return "", nil
	})
	if err != nil || key != "sk-piped-key" {
		t.Errorf("piped: %q %v", key, err)
	}
}

// kyro setup's questions are fields: Left and a letter edit in place, in
// an address and in a key, which shows as dots with the cursor among them.
// Enter ends the field with the whole text, Esc cancels it.
func TestSetupFieldsEditInPlace(t *testing.T) {
	for _, mask := range []bool{false, true} {
		f := &fieldModel{prompt: "  Address: ", in: inputState{mask: mask}}
		for _, r := range "kyro.examplecom" {
			f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		}
		for range 3 {
			f.Update(tea.KeyMsg{Type: tea.KeyLeft})
		}
		f.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'.'}})
		if got := fieldAt(&f.in); got != "kyro.example.|com" {
			t.Fatalf("mask %v: %s", mask, got)
		}
		v := ansi.Strip(f.View())
		if mask && (strings.Contains(v, "kyro") || !strings.Contains(v, "  Address: "+strings.Repeat("•", 16))) {
			t.Fatalf("a key shows as dots: %q", v)
		}
		if !mask && !strings.Contains(v, "  Address: kyro.example.com") {
			t.Fatalf("the field: %q", v)
		}
		if _, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil || !f.done || f.in.text != "kyro.example.com" || f.View() != "" {
			t.Fatalf("enter ends it with the whole text: %q", f.in.text)
		}
	}
	f := &fieldModel{prompt: "  Name: "}
	if _, cmd := f.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd == nil || !f.cancel {
		t.Fatal("esc cancels")
	}
}
