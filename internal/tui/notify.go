package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Kyro calls you when it needs you (a question or a permission box), and
// when a piece of work you started ends: the terminal bell, and a desktop
// notification where the system has one (over SSH, the terminal's own
// notification where it has one). Not while the terminal says you are
// looking at it, not right after you pressed a key, not more than once in a
// while, and not when the setting says off.

const (
	askAfter   = time.Minute      // a key pressed this recently: you are here
	doneAfter  = time.Minute      // work this long: worth saying it ended
	alertsMute = 15 * time.Second // at most one alert in this time
)

// sendAlert rings the bell and shows a notification. A variable so tests
// can see the alerts without a desktop.
var sendAlert = func(mode, title, body string) {
	seq := ""
	if mode != "bell" && terminalNotifies(runtime.GOOS, os.Getenv) {
		seq = terminalNotice(title, body, os.Getenv)
	}
	termWrite("\a" + seq) // the bell moves nothing on screen
	if mode == "bell" || os.Getenv("SSH_CONNECTION") != "" {
		return // over SSH a desktop notification would show on the far machine
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	switch runtime.GOOS {
	case "darwin":
		// The text goes in as an argument, never into the script.
		exec.CommandContext(ctx, "osascript", "-e", "on run argv", "-e",
			"display notification (item 2 of argv) with title (item 1 of argv)", "-e", "end run", title, body).Run()
	case "linux", "freebsd", "openbsd", "netbsd":
		if os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
			return
		}
		if path, err := exec.LookPath("notify-send"); err == nil {
			exec.CommandContext(ctx, path, "--app-name=Kyro", title, body).Run()
		}
	case "windows":
		windowsNotice(title, body)
	}
}

// terminalNotifies reports whether the terminal is the place for a
// notification: over SSH, or on a Linux machine with no desktop.
func terminalNotifies(goos string, env func(string) string) bool {
	if env("SSH_CONNECTION") != "" {
		return true
	}
	switch goos {
	case "linux", "freebsd", "openbsd", "netbsd":
		return env("DISPLAY") == "" && env("WAYLAND_DISPLAY") == ""
	}
	return false
}

// terminalNotice is the escape sequence that shows a notification in the
// terminal Kyro runs in, for the terminals known to show one ("" for any
// other: the bell is all they get). Inside tmux it is passed through to the
// terminal around it, and that terminal is the one named: tmux sets its own
// TERM and TERM_PROGRAM in its panes.
func terminalNotice(title, body string, env func(string) string) string {
	title, body = noticeText(title), noticeText(body)
	term, prog, kind := env("TERM"), env("TERM_PROGRAM"), ""
	inTmux := env("TMUX") != ""
	if inTmux {
		term, kind = tmuxClient()
		prog = ""
	}
	named := func(name string) bool { return strings.HasPrefix(strings.ToLower(kind), name) }
	var seq string
	switch {
	case prog == "iTerm.app" || env("LC_TERMINAL") == "iTerm2" || prog == "WezTerm" || named("iterm2") || named("wezterm"):
		seq = "\x1b]9;" + title + ": " + body + "\a"
	case term == "xterm-kitty" || named("kitty"):
		seq = "\x1b]99;;" + title + ": " + body + "\x1b\\"
	case term == "xterm-ghostty" || prog == "ghostty" || strings.HasPrefix(term, "foot") || named("ghostty") || named("foot"):
		seq = "\x1b]777;notify;" + title + ";" + body + "\a"
	default:
		return ""
	}
	if inTmux {
		seq = "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	return seq
}

// tmuxClient is the terminal tmux itself runs in, as tmux knows it: its
// TERM (xterm-kitty, xterm-ghostty, foot) and the name and version it
// answers with, where it answers ("WezTerm 20240203", "kitty(0.35.2)").
// Asked once, also over SSH; empty when tmux cannot say. A variable so tests
// can say.
var tmuxClient = sync.OnceValues(func() (term, kind string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "tmux", "display-message", "-p", "#{client_termname}\t#{client_termtype}").Output()
	if err != nil {
		return "", ""
	}
	term, kind, _ = strings.Cut(strings.TrimRight(string(out), "\r\n"), "\t")
	return strings.TrimSpace(term), strings.TrimSpace(kind)
})

// noticeText makes text safe inside an escape sequence: no control
// characters, no ';' (it separates the sequence's fields), at most 200
// characters.
func noticeText(s string) string {
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == 200 {
			break
		}
		switch {
		case unicode.IsControl(r):
			continue
		case r == ';':
			r = ','
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}

// alertMode is the Alerts setting: on, bell or off.
func (m *model) alertMode() string {
	if m.o.Settings == nil {
		return "on"
	}
	switch m.o.Settings.Alerts {
	case "off", "bell":
		return m.o.Settings.Alerts
	}
	return "on"
}

// alert calls the user, unless they are looking or were just called.
func (m *model) alert(title, body string) tea.Cmd {
	mode := m.alertMode()
	hooks := m.o.Ext != nil && len(m.o.Ext.Hooks.List().Attention) > 0
	if mode == "off" && !hooks || m.focusKnown && m.focused {
		return nil
	}
	if !m.lastInput.IsZero() && time.Since(m.lastInput) < askAfter {
		return nil // you pressed a key a moment ago: you are here
	}
	if !m.lastAlert.IsZero() && time.Since(m.lastAlert) < alertsMute {
		return nil
	}
	m.lastAlert, m.lastAlertText = time.Now(), title+": "+body
	return func() tea.Msg {
		if hooks { // these run with Alerts off too
			m.o.Ext.Hooks.Attention(title, body, func(ns []string) {
				for _, n := range ns {
					m.o.Ext.MCP.AddNotice(n)
				}
			})
		}
		if mode != "off" {
			if d := m.desk; d != nil {
				d.alert(title, body) // Kyro Desktop's window calls you, as itself
			} else {
				sendAlert(mode, title, body)
			}
		}
		return nil
	}
}

// folderName is the project's folder, as alerts and the title name it.
func (m *model) folderName() string { return filepath.Base(m.o.Root) }

// alertAsk calls the user to a question or permission box, whenever it
// comes: in a turn, between turns, or from an agent at work.
func (m *model) alertAsk(what string) tea.Cmd {
	return m.alert("Kyro needs you · "+m.folderName(), what)
}

// startWork marks the start of a piece of work: a message or command the
// person sent, not a turn that carries the same work on (a message kept for
// after a turn, or Kyro carrying on when background work ends).
func (m *model) startWork() {
	if m.chained {
		m.chained = false
		return
	}
	m.workStart, m.workFiles, m.workEnd = time.Now(), nil, agent.Event{}
}

// noteWorkEnd keeps what a main turn's end says, for the alert when the
// work ends.
func (m *model) noteWorkEnd(e agent.Event) {
	m.workEnd = e
	for _, c := range e.Changed {
		if m.workFiles == nil {
			m.workFiles = map[string]bool{}
		}
		m.workFiles[c.Path] = true
	}
}

// backgroundOf lists the agent's background jobs and agents. A variable so
// tests can have work running without running it.
var backgroundOf = func(a *agent.Agent) []tools.BackgroundItem { return a.Background() }

// agentsStillWorking reports whether any agent is still on the work, in
// the background or in a workflow step.
func (m *model) agentsStillWorking() bool {
	for _, it := range backgroundOf(m.a) {
		if it.Running && it.Kind == tools.KindAgent {
			return true
		}
	}
	return false
}

// alertDone says the work ended: when it stopped on an error, or when it
// ran a while and nothing is left on it (no agent; jobs such as a dev
// server may still run). A turn the person stopped says nothing.
func (m *model) alertDone(err error, stopped bool) tea.Cmd {
	if stopped {
		return nil
	}
	if err != nil {
		first, _, _ := strings.Cut(strings.TrimSpace(err.Error()), "\n")
		return m.alert("Kyro stopped on an error · "+m.folderName(), first)
	}
	if m.workStart.IsZero() || time.Since(m.workStart) < doneAfter || m.agentsStillWorking() {
		return nil
	}
	name := m.sessName
	if name == "" {
		name = m.folderName()
	}
	return m.alert("Kyro finished · "+name, m.doneBody())
}

// doneBody is what the work came to, as the turn's closing lines say it:
// "✓ Checked · 3 files changed · 10m 04s".
func (m *model) doneBody() string {
	var parts []string
	e := m.workEnd
	switch {
	case e.ChecksFailed:
		parts = append(parts, "! Checks failing")
	case len(e.Evidence) > 0 && !e.Unverified:
		parts = append(parts, glyphOK+" Checked")
	}
	if n := len(m.workFiles); n > 0 {
		parts = append(parts, countWord(n, "file", "files")+" changed")
	}
	parts = append(parts, span(time.Since(m.workStart)))
	return strings.Join(parts, " · ")
}
