package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

type alertRec struct{ mode, title, body string }

func alertModel(t *testing.T, alerts string) (*model, *[]alertRec) {
	t.Helper()
	var got []alertRec
	old := sendAlert
	sendAlert = func(mode, title, body string) { got = append(got, alertRec{mode, title, body}) }
	t.Cleanup(func() { sendAlert = old })
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{Alerts: alerts}})
	m.Update(teaSize(100, 30))
	return m, &got
}

// You pressed a key a moment ago: no alert, however late the question.
func TestNoAlertWhileYouType(t *testing.T) {
	m, _ := alertModel(t, "")
	m.running, m.started = true, time.Now().Add(-5*time.Minute)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("x")})
	m.Update(askMsg{q: tools.Question{Text: "Approve?"}, reply: make(chan string, 1)})
	if m.lastAlertText != "" {
		t.Fatalf("you are here: %q", m.lastAlertText)
	}
	m.lastInput = time.Now().Add(-2 * time.Minute)
	m.ask = nil
	m.Update(askMsg{q: tools.Question{Text: "Approve?"}, reply: make(chan string, 1)})
	if want := "Kyro needs you · " + m.folderName() + ": Approve?"; m.lastAlertText != want {
		t.Fatalf("away for two minutes: %q, want %q", m.lastAlertText, want)
	}
}

// A question calls you however early in a turn it comes, and between turns
// too; another one at once does not call again.
func TestAlertForAQuestionWheneverItComes(t *testing.T) {
	m, got := alertModel(t, "")
	m.running, m.started = true, time.Now().Add(-5*time.Second)
	m.Update(askMsg{q: tools.Question{Text: "Which database?"}, reply: make(chan string, 1)})
	if want := "Kyro needs you · " + m.folderName() + ": Which database?"; m.lastAlertText != want {
		t.Fatalf("a question 5 s in: %q", m.lastAlertText)
	}
	// Another one at once is not called again.
	m.ask = nil
	first := m.lastAlert
	m.Update(permMsg{req: agent.PermissionRequest{Summary: "rm -rf build"}, reply: make(chan agent.PermissionAnswer, 1)})
	if m.lastAlert != first {
		t.Fatal("at most one alert in a while")
	}
	// Between turns, from an agent at work.
	m.perm, m.running = nil, false
	m.lastAlert, m.lastAlertText = time.Time{}, ""
	m.Update(askMsg{q: tools.Question{Text: "Approve this plan?"}, reply: make(chan string, 1)})
	if !strings.HasSuffix(m.lastAlertText, ": Approve this plan?") {
		t.Fatalf("a question between turns: %q", m.lastAlertText)
	}
	// The alert itself: the bell and notification, as the setting says.
	m.lastAlert = time.Time{}
	if c := m.alert("Kyro needs you", "x"); c != nil {
		c()
	}
	if len(*got) != 1 || (*got)[0] != (alertRec{"on", "Kyro needs you", "x"}) {
		t.Fatalf("sent: %+v", *got)
	}
}

// Long work ending calls you; short work, a stopped turn, a focused
// terminal or the setting off do not.
func TestAlertForLongWorkAndWhenNot(t *testing.T) {
	m, got := alertModel(t, "bell")
	end := func(took time.Duration, stopping bool) string {
		m.lastAlert, m.lastAlertText = time.Time{}, ""
		m.running, m.agentTurn, m.stopping = true, true, stopping
		m.turnID++
		m.workStart = time.Now().Add(-took)
		m.Update(turnDoneMsg{id: m.turnID})
		return m.lastAlertText
	}
	if a := end(20*time.Second, false); a != "" {
		t.Fatalf("short: %q", a)
	}
	if a := end(5*time.Minute, true); a != "" {
		t.Fatalf("stopped: %q", a)
	}
	if a := end(5*time.Minute, false); !strings.HasPrefix(a, "Kyro finished · "+m.folderName()+": 5m") {
		t.Fatalf("long work: %q", a)
	}
	m.lastAlert = time.Time{}
	if c := m.alertDone(nil, false); c == nil {
		t.Fatal("an alert for long work")
	} else {
		c()
	}
	if len(*got) == 0 || (*got)[0].mode != "bell" || !strings.Contains((*got)[0].body, "5m") {
		t.Fatalf("bell only, as set: %+v", *got)
	}
	m.Update(tea.FocusMsg{})
	if a := end(5*time.Minute, false); a != "" {
		t.Fatalf("you are looking: %q", a)
	}
	m.Update(tea.BlurMsg{})
	m.o.Settings.Alerts = "off"
	if a := end(5*time.Minute, false); a != "" {
		t.Fatalf("off: %q", a)
	}
}

// On Linux with a desktop, the notification goes through notify-send with
// the text as plain arguments.
func TestDesktopNotificationOnLinux(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	dir := t.TempDir()
	out := filepath.Join(dir, "args")
	os.WriteFile(filepath.Join(dir, "notify-send"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\" > "+out+"\n"), 0o755)
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("DISPLAY", ":0")
	t.Setenv("SSH_CONNECTION", "") // over SSH the far desktop is not told
	// What the terminal is told is caught here, not sent to the terminal
	// the tests run in.
	var told []string
	old := termWrite
	termWrite = func(s string) { told = append(told, s) }
	t.Cleanup(func() { termWrite = old })
	sendAlert("on", "Kyro needs you", `Approve "x"; $(rm -rf /)?`)
	b, err := os.ReadFile(out)
	if err != nil || string(b) != "--app-name=Kyro\nKyro needs you\nApprove \"x\"; $(rm -rf /)?\n" {
		t.Fatalf("notify-send got %q (%v)", b, err)
	}
	if len(told) != 1 || told[0] != "\a" {
		t.Fatalf("the terminal was told %q, want the bell", told)
	}
}

// Keys typed as a box opens go into the message being written; they never
// answer a box nobody has read. After the settle time they answer it.
func TestBoxIgnoresKeysTypedAsItOpens(t *testing.T) {
	old := boxSettle
	boxSettle = 600 * time.Millisecond
	defer func() { boxSettle = old }()
	a := agent.New(agent.Config{Root: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}})
	m.Update(teaSize(100, 30))
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Summary: "rm -rf build"}, reply: reply})
	for _, r := range "1n y" {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	select {
	case ans := <-reply:
		t.Fatalf("a box answered by keys typed before it showed: %+v", ans)
	default:
	}
	if m.perm == nil || m.perm.typing || m.perm.sel != 0 {
		t.Fatalf("the box is untouched: %+v", m.perm)
	}
	if got := m.ta.Value(); got != "1n y" {
		t.Fatalf("the typing went on into the message: %q", got)
	}
	m.perm.shown = time.Now().Add(-time.Second)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("1")})
	select {
	case ans := <-reply:
		if !ans.Allow {
			t.Fatalf("1 is yes: %+v", ans)
		}
	default:
		t.Fatal("after the settle time keys answer the box")
	}
}
