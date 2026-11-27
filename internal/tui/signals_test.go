package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

func envOf(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

// tmuxIs has tmux say it runs in a terminal with this TERM and answer, and
// counts how often it is asked.
func tmuxIs(t *testing.T, term, kind string) *int {
	t.Helper()
	old := tmuxClient
	asked := 0
	tmuxClient = func() (string, string) { asked++; return term, kind }
	t.Cleanup(func() { tmuxClient = old })
	return &asked
}

// Each terminal that shows notifications gets its own sequence, exactly;
// any other gets nothing. tmux is not asked outside tmux.
func TestTerminalNoticeBytes(t *testing.T) {
	asked := tmuxIs(t, "xterm-kitty", "")
	for _, c := range []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"TERM_PROGRAM": "iTerm.app"}, "\x1b]9;Kyro needs you: Allow it?\a"},
		{map[string]string{"LC_TERMINAL": "iTerm2", "TERM": "xterm-256color"}, "\x1b]9;Kyro needs you: Allow it?\a"},
		{map[string]string{"TERM_PROGRAM": "WezTerm"}, "\x1b]9;Kyro needs you: Allow it?\a"},
		{map[string]string{"TERM": "xterm-kitty"}, "\x1b]99;;Kyro needs you: Allow it?\x1b\\"},
		{map[string]string{"TERM": "xterm-ghostty"}, "\x1b]777;notify;Kyro needs you;Allow it?\a"},
		{map[string]string{"TERM_PROGRAM": "ghostty"}, "\x1b]777;notify;Kyro needs you;Allow it?\a"},
		{map[string]string{"TERM": "foot-extra"}, "\x1b]777;notify;Kyro needs you;Allow it?\a"},
		{map[string]string{"TERM": "xterm-256color"}, ""},
		{map[string]string{"TERM_PROGRAM": "Apple_Terminal"}, ""},
		{map[string]string{"ConEmuANSI": "ON"}, ""},
	} {
		if got := terminalNotice("Kyro needs you", "Allow it?", envOf(c.env)); got != c.want {
			t.Errorf("%v: %q, want %q", c.env, got, c.want)
		}
	}
	if *asked != 0 {
		t.Fatalf("tmux asked %d times outside tmux", *asked)
	}
}

// Inside tmux, whose panes say TERM=tmux-256color and TERM_PROGRAM=tmux,
// the terminal around it is the one tmux names, and the sequence is passed
// through to it.
func TestTerminalNoticeThroughTmux(t *testing.T) {
	pane := map[string]string{"TERM": "tmux-256color", "TERM_PROGRAM": "tmux", "TMUX": "/tmp/tmux-1000/default,1,0"}
	through := func(seq string) string {
		return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	for _, c := range []struct {
		term, kind string
		extra      map[string]string
		want       string
	}{
		{"xterm-kitty", "", nil, through("\x1b]99;;Kyro needs you: Allow it?\x1b\\")},
		{"xterm-256color", "kitty(0.35.2)", nil, through("\x1b]99;;Kyro needs you: Allow it?\x1b\\")},
		{"xterm-ghostty", "", nil, through("\x1b]777;notify;Kyro needs you;Allow it?\a")},
		{"xterm-256color", "ghostty 1.1.3", nil, through("\x1b]777;notify;Kyro needs you;Allow it?\a")},
		{"foot", "", nil, through("\x1b]777;notify;Kyro needs you;Allow it?\a")},
		{"xterm-256color", "WezTerm 20240203-110809-5046fc22", nil, through("\x1b]9;Kyro needs you: Allow it?\a")},
		{"xterm-256color", "", map[string]string{"LC_TERMINAL": "iTerm2"}, through("\x1b]9;Kyro needs you: Allow it?\a")},
		{"xterm-256color", "", nil, ""},
		{"", "", nil, ""},
	} {
		tmuxIs(t, c.term, c.kind)
		env := map[string]string{}
		for k, v := range pane {
			env[k] = v
		}
		for k, v := range c.extra {
			env[k] = v
		}
		if got := terminalNotice("Kyro needs you", "Allow it?", envOf(env)); got != c.want {
			t.Errorf("tmux in %q %q %v: %q, want %q", c.term, c.kind, c.extra, got, c.want)
		}
	}
}

// The terminal shows the notification over SSH, and on a Linux machine
// with no desktop; a local desktop has its own.
func TestTerminalNotifiesWhere(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		want bool
	}{
		{"darwin", map[string]string{"SSH_CONNECTION": "10.0.0.2 5000 10.0.0.5 22"}, true},
		{"linux", map[string]string{"SSH_CONNECTION": "x", "DISPLAY": ":0"}, true},
		{"linux", map[string]string{}, true},
		{"linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, false},
		{"linux", map[string]string{"DISPLAY": ":0"}, false},
		{"darwin", map[string]string{}, false},
		{"windows", map[string]string{}, false},
	} {
		if got := terminalNotifies(c.goos, envOf(c.env)); got != c.want {
			t.Errorf("%s %v: %v", c.goos, c.env, got)
		}
	}
}

// What goes into a sequence is cleaned: no control characters, no ';',
// at most 200 characters.
func TestNoticeTextIsCleaned(t *testing.T) {
	got := terminalNotice("Kyro; needs\x07 you", "rm -rf build;\x1b]2;owned\a", envOf(map[string]string{"TERM": "xterm-ghostty"}))
	if got != "\x1b]777;notify;Kyro, needs you;rm -rf build,]2,owned\a" {
		t.Fatalf("%q", got)
	}
	if n := len([]rune(noticeText(strings.Repeat("é", 300)))); n != 200 {
		t.Fatalf("capped at %d", n)
	}
	if got := titleText("no\x07tes\x1b"); got != "notes" {
		t.Fatalf("title %q", got)
	}
}

// Progress goes only to the terminals known to show it, and nothing goes
// to a dumb terminal or to output that is not a terminal.
func TestSignalCapsByTerminal(t *testing.T) {
	for _, c := range []struct {
		goos string
		env  map[string]string
		tty  bool
		want termCaps
	}{
		{"linux", map[string]string{"TERM": "xterm-256color"}, true, termCaps{title: true}},
		{"linux", map[string]string{"WT_SESSION": "f00d"}, true, termCaps{title: true, progress: true}},
		{"darwin", map[string]string{"TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.2.0"}, true, termCaps{title: true, progress: true}},
		{"darwin", map[string]string{"TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.10.1"}, true, termCaps{title: true, progress: true}},
		{"darwin", map[string]string{"TERM_PROGRAM": "ghostty", "TERM_PROGRAM_VERSION": "1.1.3"}, true, termCaps{title: true}},
		{"linux", map[string]string{"TERM_PROGRAM": "ghostty"}, true, termCaps{title: true}},
		{"darwin", map[string]string{"TERM_PROGRAM": "iTerm.app"}, true, termCaps{title: true}},
		{"linux", map[string]string{"TERM": "dumb", "WT_SESSION": "f00d"}, true, termCaps{}},
		{"linux", map[string]string{"WT_SESSION": "f00d"}, false, termCaps{}},
		// On Windows, Windows Terminal only: another console would keep
		// the title after Kyro ends.
		{"windows", map[string]string{"WT_SESSION": "f00d"}, true, termCaps{title: true, progress: true}},
		{"windows", map[string]string{}, true, termCaps{}},
		{"windows", map[string]string{"ConEmuANSI": "ON"}, true, termCaps{}},
		{"windows", map[string]string{"TERM_PROGRAM": "vscode"}, true, termCaps{}},
	} {
		if got := capsFor(c.goos, envOf(c.env), c.tty); got != c.want {
			t.Errorf("%s %v tty=%v: %+v, want %+v", c.goos, c.env, c.tty, got, c.want)
		}
	}
}

// signalModel is a model whose terminal takes the given signals; what it
// writes outside the screen is kept.
func signalModel(t *testing.T, caps termCaps) (*model, *[]string) {
	t.Helper()
	oldCaps, oldWrite := signalCaps, termWrite
	var wrote []string
	signalCaps = func() termCaps { return caps }
	termWrite = func(s string) { wrote = append(wrote, s) }
	t.Cleanup(func() { signalCaps, termWrite = oldCaps, oldWrite })
	m := memoryModel(t)
	m.o.Root = "/home/sam/code/notes"
	return m, &wrote
}

// signalTitles runs what signals() gives now and returns the titles set.
func signalTitles(m *model) []string {
	m.sigAt = time.Time{}
	cmd := m.signals()
	if cmd == nil {
		return nil
	}
	var out []string
	var run func(tea.Msg)
	run = func(msg tea.Msg) {
		switch msg := msg.(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					run(c())
				}
			}
		case nil:
		default:
			out = append(out, fmt.Sprint(msg))
		}
	}
	run(cmd())
	return out
}

// The title says how Kyro is: idle, working (with the workflow's step),
// needing you, and done until the next key.
func TestWindowTitleStates(t *testing.T) {
	m, _ := signalModel(t, termCaps{title: true})
	if got := signalTitles(m); len(got) != 1 || got[0] != "kyro · notes" {
		t.Fatalf("idle: %q", got)
	}
	m.running = true
	if got := signalTitles(m); len(got) != 1 || got[0] != "◐ kyro · notes · working" {
		t.Fatalf("working: %q", got)
	}
	m.a.State().Workflow = &tools.Workflow{Goal: "tags", Phase: "final_checks"}
	if got := signalTitles(m); len(got) != 1 || got[0] != "◐ kyro · notes · final checks" {
		t.Fatalf("a workflow step: %q", got)
	}
	m.perm = &permState{req: agent.PermissionRequest{Summary: "rm -rf build"}}
	if got := signalTitles(m); len(got) != 1 || got[0] != "◆ kyro · notes · needs you" {
		t.Fatalf("a box open: %q", got)
	}
	m.perm, m.running = nil, false
	m.a.State().Workflow.Phase = "done"
	if got := signalTitles(m); len(got) != 1 || got[0] != "✓ kyro · notes · done" {
		t.Fatalf("work ended: %q", got)
	}
	if got := signalTitles(m); len(got) != 0 {
		t.Fatalf("done holds: %q", got)
	}
	m.Update(press1(tea.KeyRight))
	if m.lastTitle != "kyro · notes" {
		t.Fatalf("after the next key: %q", m.lastTitle)
	}
}

// The title is set when it changes, never again on every update.
func TestWindowTitleOncePerChange(t *testing.T) {
	m, _ := signalModel(t, termCaps{title: true})
	m.running = true
	n := 0
	for range 50 {
		n += len(signalTitles(m))
		m.Update(tickMsg(time.Now()))
	}
	if n != 1 {
		t.Fatalf("%d titles for one state", n)
	}
	// Between ticks the title is not worked out again at all.
	m.sigAt = time.Now()
	m.sigKey = sigState{running: m.running, input: m.lastInput}
	if cmd := m.signals(); cmd != nil {
		t.Fatal("worked out again within the same moment")
	}
}

// Progress: working, needing you, and cleared once it ends, each written
// once; none at all where the terminal does not take it, and no title
// where titles are off.
func TestTaskbarProgress(t *testing.T) {
	m, wrote := signalModel(t, termCaps{progress: true})
	if got := signalTitles(m); len(got) != 0 || len(*wrote) != 0 {
		t.Fatalf("idle at the start: titles %q, wrote %q", got, *wrote)
	}
	m.running = true
	signalTitles(m)
	signalTitles(m)
	m.ask = &askState{}
	signalTitles(m)
	m.ask, m.running = nil, false
	signalTitles(m)
	if want := []string{progressWorking, progressNeeds, progressNone}; strings.Join(*wrote, "|") != strings.Join(want, "|") {
		t.Fatalf("wrote %q, want %q", *wrote, want)
	}
	m, wrote = signalModel(t, termCaps{title: true})
	m.running = true
	signalTitles(m)
	if len(*wrote) != 0 {
		t.Fatalf("progress without the terminal taking it: %q", *wrote)
	}
	m, _ = signalModel(t, termCaps{})
	if cmd := m.signals(); cmd != nil {
		t.Fatal("nothing for a terminal that takes nothing")
	}
}
