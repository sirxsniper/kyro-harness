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
