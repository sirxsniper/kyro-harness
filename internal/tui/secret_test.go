package tui

import (
	"bufio"
	"errors"
	"strings"
	"testing"
)

// A key typed at kyro setup is read with the terminal's echo off, and only
// its masked form is shown; piped input is read as a line.
func TestSecretIsNotShown(t *testing.T) {
	hidden := false
	key, err := readSecret(7, func(fd int) bool { return fd == 7 }, func(fd int) ([]byte, error) {
		hidden = true
		return []byte("sk-ant-api03-abcdefghijklmnop\n"), nil
	})
	if err != nil || key != "sk-ant-api03-abcdefghijklmnop" || !hidden {
		t.Fatalf("terminal: %q %v hidden %v", key, err, hidden)
	}
	if _, err := readSecret(7, func(int) bool { return true }, func(int) ([]byte, error) { return nil, errors.New("interrupted") }); err != ErrCancelled {
		t.Errorf("an interrupted read: %v", err)
	}

	old := stdin
	t.Cleanup(func() { stdin = old })
	stdin = bufio.NewReader(strings.NewReader("sk-piped-key\n"))
	key, err = readSecret(7, func(int) bool { return false }, func(int) ([]byte, error) {
		t.Fatal("piped input read as a terminal")
		return nil, nil
	})
	if err != nil || key != "sk-piped-key" {
		t.Errorf("piped: %q %v", key, err)
	}
}
