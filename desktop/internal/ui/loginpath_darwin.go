//go:build darwin

package ui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
//
// The window waits loginPathStart for the answer at most. A shell still
// busy then (a profile that loads nvm or conda) is given loginPathWait in
// all, as VS Code gives its own: meanwhile the app has the usual folders,
// and its answer is every session's started after it (loginPathLate, in
// coreEnv). desktop.log says which it was (loginPathNote).
func fixLoginPath() {
	if os.Getppid() != 1 {
		return
	}
	login.done = make(chan struct{})
	home, _ := os.UserHomeDir()
	shell := loginShell()
	launchd := os.Getenv("PATH")
	usual := macPathUsual(home)
	there := func(d string) bool { st, err := os.Stat(d); return err == nil && st.IsDir() }
	began := time.Now()
	got := make(chan string, 1)
	go func() { got <- loginPath(shell, loginPathWait) }()
	select {
	case p := <-got:
		os.Setenv("PATH", mergePath(p, launchd, usual, there))
		login.settle(shell, p, time.Since(began), false)
	case <-time.After(loginPathStart):
		os.Setenv("PATH", mergePath("", launchd, usual, there))
		go func() {
			p := <-got
			if p != "" {
				login.mu.Lock()
				login.late = mergePath(p, launchd, usual, there)
				login.mu.Unlock()
			}
			login.settle(shell, p, time.Since(began), true)
		}()
	}
}

const (
	loginPathStart = 3 * time.Second  // the window waits this long for it at most
	loginPathWait  = 10 * time.Second // the shell's answer is taken this long after the start
)

// loginState is what fixLoginPath found.
type loginState struct {
	mu    sync.Mutex
	late  string        // the login shell's PATH (merged), when it came after the window started
	level string        // desktop.log's level for note
	note  string        // what desktop.log says
	done  chan struct{} // closed once the note is known; nil when the app kept its own PATH
}

var login loginState

func (l *loginState) settle(shell, p string, took time.Duration, late bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	secs := strconv.FormatFloat(took.Seconds(), 'f', 1, 64) + " s"
	switch {
	case p == "":
		l.level = "WARN"
		l.note = "the login shell (" + shell + ") gave no PATH within " + strconv.Itoa(int(loginPathWait.Seconds())) + " s: the sessions have " +
			"the usual folders (Homebrew's, ~/.local/bin, Go's, Cargo's), and a tool only its profile adds may be missing " +
			"(start Kyro Desktop from a terminal to give it that terminal's PATH)"
	case late:
		l.level = "INFO"
		l.note = "the login shell's PATH (" + shell + ", " + strconv.Itoa(strings.Count(p, ":")+1) + " folders) came after " + secs +
			": the sessions started from then on have it"
	default:
		l.level = "INFO"
		l.note = "the login shell's PATH (" + shell + ", " + strconv.Itoa(strings.Count(p, ":")+1) + " folders, " + secs + ")"
	}
	close(l.done)
}

// loginPathLate is the login shell's PATH when it came after the window
// started ("" otherwise): coreEnv gives it to the sessions.
func loginPathLate() string {
	login.mu.Lock()
	defer login.mu.Unlock()
	return login.late
}

// loginPathNote waits up to wait for what fixLoginPath found: desktop.log's
// level and line ("" when the app kept its own PATH, or nothing yet).
func loginPathNote(wait time.Duration) (string, string) {
	if login.done == nil {
		return "", ""
	}
	select {
	case <-login.done:
	case <-time.After(wait):
		return "", ""
	}
	login.mu.Lock()
	defer login.mu.Unlock()
	return login.level, login.note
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
