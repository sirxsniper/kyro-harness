package tui

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The user's own status command: run in the project folder every 10 s, its
// first line shown on the right of status line 2. It runs in the background,
// so a slow command never holds up the screen, and it is stopped after 2 s.

var (
	statusEvery   = 10 * time.Second
	statusTimeout = 2 * time.Second
)

// statusOutMsg carries one run's first line; gen ties it to the loop that
// asked, so a changed or cleared command stops the old loop.
type statusOutMsg struct {
	gen  int
	text string
}

type statusTickMsg struct{ gen int }

// statusCommand is the command from the user's settings ("" = none). Project
// settings never carry one.
func (m *model) statusCommand() string {
	if m.o.Settings == nil {
		return ""
	}
	return strings.TrimSpace(m.o.Settings.StatusCommand)
}

// statusStart starts the loop afresh (after start-up, trust or a change in
// /settings); any earlier loop ends at its next message.
func (m *model) statusStart() tea.Cmd {
	m.statusGen++
	m.statusText = ""
	return m.statusRun(m.statusGen)
}

// statusRun runs the command once in the background.
func (m *model) statusRun(gen int) tea.Cmd {
	command, dir := m.statusCommand(), m.o.Root
	if command == "" || m.o.Untrusted {
		return nil
	}
	return func() tea.Msg {
		return statusOutMsg{gen: gen, text: runStatusCommand(command, dir, statusTimeout)}
	}
}

func (m *model) onStatus(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case statusOutMsg:
		if msg.gen != m.statusGen {
			return nil
		}
		m.statusText = msg.text
		gen := msg.gen
		return tea.Tick(statusEvery, func(time.Time) tea.Msg { return statusTickMsg{gen: gen} })
	case statusTickMsg:
		if msg.gen != m.statusGen {
			return nil
		}
		if m.desk != nil && m.away() {
			// Kyro Desktop's window does not show the session: its status
			// bar is not seen, so the command waits for the next round.
			gen := msg.gen
			return tea.Tick(statusEvery, func(time.Time) tea.Msg { return statusTickMsg{gen: gen} })
		}
		return m.statusRun(msg.gen)
	}
	return nil
}

// runStatusCommand runs command with sh in dir and returns the first line
// of its output, plain text only. A command that runs over the timeout is
// stopped and shows nothing.
func runStatusCommand(command, dir string, timeout time.Duration) string {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := statusShell(ctx, command)
	cmd.Dir = dir
	cmd.WaitDelay = 200 * time.Millisecond // a child keeping the output open cannot hold us
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil && ctx.Err() != nil {
		return ""
	}
	return statusLine(out.String())
}

// statusShell is the command that runs a status command: sh from PATH;
// where there is none (Windows with Git for Windows as it installs, whose
// PATH has Git\cmd only, and so Kyro Desktop started from the Start menu)
// the shell the shell tool runs commands with (Git Bash), so the status
// line shows what it shows there, not nothing.
func statusShell(ctx context.Context, command string) *exec.Cmd {
	if sh, err := exec.LookPath("sh"); err == nil {
		return exec.CommandContext(ctx, sh, "-c", command)
	}
	shell := tools.DefaultShell()
	if tools.IsPowerShell(shell) {
		return exec.CommandContext(ctx, shell, "-NoProfile", "-NonInteractive", "-Command", command)
	}
	return exec.CommandContext(ctx, shell, "-c", command)
}

// statusLine keeps the first non-empty line, without colours or control
// characters.
func statusLine(s string) string {
	for line := range strings.SplitSeq(s, "\n") {
		line = strings.Map(func(r rune) rune {
			if r == '\t' {
				return ' '
			}
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, ansi.Strip(line))
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
