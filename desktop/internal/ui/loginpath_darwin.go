//go:build darwin

package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

// fixLoginPath gives the app the PATH a terminal would have. Started from
// the Finder, the Dock or Spotlight, a Mac app is launchd's child with
// launchd's PATH (/usr/bin:/bin:/usr/sbin:/sbin): none of Homebrew's
// programs (/opt/homebrew/bin), nor the folders the user's shell profile
// adds (Go's, Node's, ~/.local/bin). The sessions run the project's tools
// with it, so the app asks the user's login shell for its PATH, once, as it
// starts. Started from a terminal, the app has that PATH already and keeps
// it.
func fixLoginPath() {
	if os.Getppid() != 1 {
		return
	}
	home, _ := os.UserHomeDir()
	login := loginPath(loginShell(), 3*time.Second)
	there := func(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }
	os.Setenv("PATH", mergePath(login, os.Getenv("PATH"), macPathUsual(home), there))
}

// loginShell is the user's shell ($SHELL, which launchd sets from the
// user's account), else zsh, the Mac's own.
func loginShell() string {
	if s := os.Getenv("SHELL"); filepath.IsAbs(s) {
		if st, err := os.Stat(s); err == nil && !st.IsDir() {
			return s
		}
	}
	return "/bin/zsh"
}

// loginPath is the PATH shell sets up as a terminal's login shell ("" if
// it did not say within wait): a login and interactive shell, which reads
// the profile and the rc files (zsh's PATH is often set in .zshrc), prints
// it between two lines of its own. printenv, not $PATH: fish keeps PATH as
// a list, and every shell exports it joined with colons. Its input is
// empty (a question in an rc file gets no answer), and it runs in a group
// of its own, all of which ends if it takes too long.
func loginPath(shell string, wait time.Duration) string {
	mark := "kyro-desktop-path-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	script := "echo " + mark + "; /usr/bin/printenv PATH; echo " + mark
	args := []string{"-l", "-i", "-c", script}
	switch filepath.Base(shell) {
	case "csh", "tcsh":
		args = []string{"-c", script} // -l only on its own there; .cshrc is read anyway
	}
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, shell, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 500 * time.Millisecond
	out, _ := cmd.Output()
	return pathBetween(string(out), mark)
}
