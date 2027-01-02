//go:build darwin

package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A shell of the test's own, which greets as a profile may and then runs
// the command it is given, as sh -c does: the PATH it sets is the one read.
func fakeShell(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fakesh")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoginPathFromTheShell(t *testing.T) {
	// -l -i -c <script>: the script is the fourth argument
	sh := fakeShell(t, `echo "Last login: today"; PATH=/opt/homebrew/bin:/usr/bin:/bin; export PATH; eval "$4"`)
	if got := loginPath(sh, 10*time.Second); got != "/opt/homebrew/bin:/usr/bin:/bin" {
		t.Fatalf("the login shell's PATH: %q", got)
	}
}

func TestLoginPathOfAShellThatHangs(t *testing.T) {
	// A profile that waits: the shell, and what it started, end at the time.
	sh := fakeShell(t, `sleep 60 & sleep 60`)
	start := time.Now()
	if got := loginPath(sh, 300*time.Millisecond); got != "" {
		t.Fatalf("PATH %q from a shell that printed none", got)
	}
	if took := time.Since(start); took > 5*time.Second {
		t.Fatalf("waited %s for a shell that hangs", took)
	}
}

// The Mac's own shell as the user has it: its PATH has the system's folders.
func TestLoginPathOfZsh(t *testing.T) {
	got := loginPath("/bin/zsh", 20*time.Second)
	if !strings.Contains(":"+got+":", ":/usr/bin:") {
		t.Fatalf("zsh's login PATH: %q", got)
	}
	t.Logf("zsh's login PATH: %s", got)
}

// What desktop.log says about the login shell's PATH: in time, late (the
// sessions started after it have it), or none with the way round it.
func TestLoginPathNote(t *testing.T) {
	l := &loginState{done: make(chan struct{})}
	l.settle("/bin/zsh", "/opt/homebrew/bin:/usr/bin:/bin", 400*time.Millisecond, false)
	if l.level != "INFO" || l.note != "the login shell's PATH (/bin/zsh, 3 folders, 0.4 s)" {
		t.Fatalf("in time: %s %s", l.level, l.note)
	}
	l = &loginState{done: make(chan struct{})}
	l.settle("/bin/zsh", "/a:/b", 4200*time.Millisecond, true)
	if l.level != "INFO" || !strings.Contains(l.note, "came after 4.2 s: the sessions started from then on have it") {
		t.Fatalf("late: %s %s", l.level, l.note)
	}
	l = &loginState{done: make(chan struct{})}
	l.settle("/opt/homebrew/bin/fish", "", 10*time.Second, true)
	if l.level != "WARN" || !strings.Contains(l.note, "gave no PATH within 10 s") || !strings.Contains(l.note, "from a terminal") {
		t.Fatalf("none: %s %s", l.level, l.note)
	}
	select {
	case <-l.done:
	default:
		t.Fatal("the note was not marked known")
	}
}
