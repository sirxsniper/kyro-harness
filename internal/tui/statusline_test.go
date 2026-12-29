package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestStatusCommandFirstLine(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "here.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		`printf '\n  \033[1;32mmain\033[0m ✓\tclean\nsecond line\n'`: "main ✓ clean",
		`ls`:                       "here.txt", // runs in the project folder
		`echo partial; exit 3`:     "partial",
		`printf 'a\rb\007c'`:       "abc",
		`true`:                     "",
		`echo out; echo err >&2`:   "out",
		`nosuchcommand-kyro 2>&1`:  "sh: 1: nosuchcommand-kyro: not found",
		`printf 'bell\033]0;t\a'`:  "bell",
		`printf '%s' "$(seq 3)"`:   "1",
		`echo "  padded  "`:        "padded",
		`printf 'x\n'; sleep 0.01`: "x",
	}
	for command, want := range cases {
		got := runStatusCommand(command, dir, 2*time.Second)
		if command == `nosuchcommand-kyro 2>&1` {
			if !strings.Contains(got, "not found") {
				t.Errorf("%s: %q", command, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%s: %q, want %q", command, got, want)
		}
	}
}

// With no sh on PATH (Windows with Git for Windows as it installs: Git\cmd
// only, as Kyro Desktop started from the Start menu has it), the status
// command runs in the shell the shell tool uses: the RC window run's
// settings-app-look.spec.ts:14 found the status bar empty after 25 s when
// the app was started from PowerShell.
func TestStatusCommandWithoutShOnPath(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", t.TempDir()) // a folder with no programs in it
	if got := runStatusCommand(`echo "branch main"`, dir, 5*time.Second); got != "branch main" {
		t.Fatalf("no sh on PATH: %q", got)
	}
}

func TestSlowStatusCommandIsStopped(t *testing.T) {
	start := time.Now()
	got := runStatusCommand("echo early; sleep 5; echo late", t.TempDir(), 200*time.Millisecond)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("a slow command held the run for %s", took)
	}
	if got != "" {
		t.Errorf("a command that timed out should show nothing: %q", got)
	}
	// A background child that keeps the output open cannot hold it either.
	start = time.Now()
	runStatusCommand("(sleep 5 &) ; echo quick", t.TempDir(), 200*time.Millisecond)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("a background child held the run for %s", took)
	}
}

func statusModel(t *testing.T, command string) *model {
	t.Helper()
	return statusModelWith(t, &config.Settings{StatusCommand: command})
}

func statusModelWith(t *testing.T, s *config.Settings) *model {
	t.Helper()
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s})
	m.width = 120
	return m
}

func TestStatusCommandShowsOnTheStatusLine(t *testing.T) {
	m := statusModel(t, `printf '\033[33mbranch themes · 2 changed\033[0m\n'`)
	if !strings.Contains(ansi.Strip(m.statusBar()), "shift+tab mode") {
		t.Fatalf("the hint should show before the first run:\n%s", ansi.Strip(m.statusBar()))
	}
	cmd := m.statusStart()
	if cmd == nil {
		t.Fatal("no run started")
	}
	next := m.onStatus(cmd())
	if next == nil {
		t.Error("the next run is not scheduled")
	}
	bar := ansi.Strip(m.statusBar())
	if !strings.Contains(bar, "branch themes · 2 changed") || strings.Contains(bar, "shift+tab mode") {
		t.Errorf("status text not in place of the hint:\n%s", bar)
	}
	for _, l := range strings.Split(m.statusBar(), "\n") {
		if w := ansi.StringWidth(l); w > m.width {
			t.Errorf("line is %d wide", w)
		}
	}

	// A long line is cut to fit.
	m.statusText = strings.Repeat("word ", 80)
	for _, l := range strings.Split(m.statusBar(), "\n") {
		if w := ansi.StringWidth(l); w > m.width {
			t.Errorf("a long status line made a line %d wide", w)
		}
	}

	// Clearing the command stops the loop and brings the hint back.
	m.o.Settings.StatusCommand = ""
	if m.statusStart() != nil {
		t.Error("a run started with no command")
	}
	if m.onStatus(statusTickMsg{gen: m.statusGen - 1}) != nil {
		t.Error("the old loop carried on")
	}
	if !strings.Contains(ansi.Strip(m.statusBar()), "shift+tab mode") {
		t.Error("the hint did not come back")
	}
}

func TestSlowStatusCommandDoesNotBlockTheScreen(t *testing.T) {
	m := statusModel(t, "sleep 5; echo late")
	start := time.Now()
	cmd := m.statusStart()
	m.Update(statusTickMsg{gen: m.statusGen})
	_ = m.View()
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Fatalf("starting the status command held the screen for %s", took)
	}
	if cmd == nil {
		t.Fatal("no run started")
	}
	// The run itself happens off the screen's loop; an old result is ignored.
	m.statusStart()
	m.onStatus(statusOutMsg{gen: m.statusGen - 1, text: "stale"})
	if m.statusText != "" {
		t.Errorf("a result from an old loop was shown: %q", m.statusText)
	}
}

func TestStatusCommandNotRunInAnUntrustedFolder(t *testing.T) {
	m := statusModel(t, "echo hi")
	m.o.Untrusted = true
	if m.statusStart() != nil {
		t.Error("the status command would run before the folder is trusted")
	}
}
