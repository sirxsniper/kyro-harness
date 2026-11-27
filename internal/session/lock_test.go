package session

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// TestHoldSession is not a test: run by TestSessionOpenInAnotherKyro as a
// second Kyro that keeps a session open until its stdin closes.
func TestHoldSession(t *testing.T) {
	path := os.Getenv("KYRO_TEST_HOLD_SESSION")
	if path == "" {
		t.Skip("helper process only")
	}
	l, err := Append(path)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("open\n")
	bufio.NewReader(os.Stdin).ReadString('\n')
	l.Close()
}

// A session another Kyro has open cannot be appended to: the two
// conversations would mix in one file. Once it closes, it can.
func TestSessionOpenInAnotherKyro(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	l.Message(provider.Message{Role: "user", Content: "hello"})
	l.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestHoldSession$")
	cmd.Env = append(os.Environ(), "KYRO_TEST_HOLD_SESSION="+l.Path)
	stdin, _ := cmd.StdinPipe()
	stdout, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Process.Kill()
	if line, _ := bufio.NewReader(stdout).ReadString('\n'); line != "open\n" {
		t.Fatalf("the other Kyro did not open the session: %q", line)
	}
	if _, err := Append(l.Path); !errors.Is(err, ErrInUse) {
		t.Fatalf("Append while another Kyro has it open: %v", err)
	}
	if err := AddEvent(l.Path, "name", map[string]any{"name": "still nameable"}); err != nil {
		t.Fatalf("naming a session open elsewhere: %v", err)
	}
	stdin.Close()
	cmd.Wait()
	again, err := Append(l.Path)
	if err != nil {
		t.Fatalf("Append once the other closed: %v", err)
	}
	again.Close()
}

// In one Kyro, a session can be opened twice (the screen reopening the one
// it writes to); closing twice is harmless.
func TestSessionOpenTwiceInOneKyro(t *testing.T) {
	l, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	second, err := Append(l.Path)
	if err != nil {
		t.Fatalf("a second open in the same process: %v", err)
	}
	second.Message(provider.Message{Role: "user", Content: "one"})
	second.Close()
	second.Close()
	l.Message(provider.Message{Role: "assistant", Content: "two"})
	l.Close()
	l.Close()
	if msgs, _ := Load(l.Path); len(msgs) != 2 {
		t.Fatalf("messages: %+v", msgs)
	}
	if len(locks.held) != 0 {
		t.Fatalf("locks left: %v", locks.held)
	}
}
