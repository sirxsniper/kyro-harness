package tui

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Kyro calls you when it needs you (a question or a permission box) after a
// turn has run a while, and when long work ends: the terminal bell, and a
// desktop notification where the system has one. Not while the terminal
// says you are looking at it, not more than once in a while, and not when
// the setting says off.

const (
	askAfter   = time.Minute      // a question this far into a turn: you may have left
	doneAfter  = time.Minute      // a turn this long: worth saying it ended
	alertsMute = 15 * time.Second // at most one alert in this time
)

// sendAlert rings the bell and shows a desktop notification. A variable so
// tests can see the alerts without a desktop.
var sendAlert = func(mode, title, body string) {
	os.Stdout.WriteString("\a") // the bell moves nothing on screen
	if mode == "bell" {
		return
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
	}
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
	if mode == "off" || m.focusKnown && m.focused {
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
		sendAlert(mode, title, body)
		return nil
	}
}

// alertAsk calls the user to a question or permission box that came well
// into a turn.
func (m *model) alertAsk(what string) tea.Cmd {
	if !m.running || time.Since(m.started) < askAfter {
		return nil
	}
	return m.alert("Kyro needs you", what)
}

// alertDone says long work ended.
func (m *model) alertDone(took time.Duration, stopped bool) tea.Cmd {
	if stopped || took < doneAfter {
		return nil
	}
	return m.alert("Kyro is done", "Finished after "+took.Round(time.Second).String()+".")
}
