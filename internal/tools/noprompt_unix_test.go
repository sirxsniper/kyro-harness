//go:build !windows

package tools

import (
	"os"
	"strings"
	"testing"
	"time"
)

// A command that asks the keyboard for something (ssh's password, sudo,
// a yes/no) must fail at once: Kyro's screen owns the terminal, and the
// question would hang there until the time limit while drawing over it.
func TestCommandsCannotReachTheTerminal(t *testing.T) {
	if f, err := os.OpenFile("/dev/tty", os.O_RDWR, 0); err == nil {
		f.Close()
	} else {
		t.Log("no terminal here: run under script(1) to see the difference")
	}
	env := newEnv(t)
	start := time.Now()
	r := run(t, env, RunShell{}, map[string]any{"command": "printf 'Password: ' > /dev/tty && read -r x < /dev/tty && echo got $x", "timeout": 8})
	if took := time.Since(start); took > 3*time.Second {
		t.Fatalf("the command waited %s for the keyboard:\n%s", took.Round(time.Second), r.Content)
	}
	if !r.IsError || strings.Contains(r.Content, "got") {
		t.Fatalf("a keyboard read must fail:\n%s", r.Content)
	}
}
