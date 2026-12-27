package tui

import (
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"
)

// The terminal itself is told how Kyro is doing. The window (or tab) title
// names the folder and says whether Kyro is working, needs you or is done,
// so with several tabs open the one that needs you shows. Where the
// terminal shows progress on its tab or taskbar (Windows Terminal,
// Ghostty), it shows that too.

// termCaps is what the terminal Kyro runs in can be told.
type termCaps struct {
	title    bool // a window title
	progress bool // the progress sequence, OSC 9;4
}

// signalCaps is what the terminal takes, worked out once from the
// environment. A variable so tests can say.
var signalCaps = sync.OnceValue(func() termCaps {
	return capsFor(runtime.GOOS, os.Getenv, term.IsTerminal(int(os.Stdout.Fd())))
})

// capsFor works out what a terminal takes from its environment: nothing
// when the output is not a terminal or the terminal is a dumb one, progress
// only where it is known to mean progress (in ConEmu OSC 9 means other
// things). On Windows only Windows Terminal is told anything: a title set
// in another console would stay on it after Kyro ends, as the title cannot
// be given back there once the screen is gone (escape codes written then
// would show as text).
func capsFor(goos string, env func(string) string, tty bool) termCaps {
	if !tty || env("TERM") == "dumb" || goos == "windows" && env("WT_SESSION") == "" {
		return termCaps{}
	}
	return termCaps{
		title:    true,
		progress: env("WT_SESSION") != "" || env("TERM_PROGRAM") == "ghostty" && versionAtLeast(env("TERM_PROGRAM_VERSION"), 1, 2),
	}
}

// versionAtLeast reports whether a version such as "1.2.3" is major.minor
// or later.
func versionAtLeast(v string, major, minor int) bool {
	parts := strings.SplitN(strings.TrimPrefix(v, "v"), ".", 3)
	ma, err := strconv.Atoi(parts[0])
	if err != nil {
		return false
	}
	mi := 0
	if len(parts) > 1 {
		mi, _ = strconv.Atoi(strings.TrimFunc(parts[1], func(r rune) bool { return !unicode.IsDigit(r) }))
	}
	return ma > major || ma == major && mi >= minor
}

// termWrite writes a sequence for the terminal itself, outside the screen
// Kyro draws: while the screen is up, through the renderer between two of
// its frames, so it never lands inside one. A variable so tests can see it.
var termWrite = func(s string) {
	if headlessOn.Load() {
		return // no terminal: the bell, OSC 52 and the clear never reach output.log
	}
	if p := screenProgram.Load(); p != nil {
		p.Raw(s)
		return
	}
	os.Stdout.WriteString(s)
}

// screenProgram is the program drawing the screen, while it is up.
var screenProgram atomic.Pointer[tea.Program]

// The progress sequences: working (no amount known), waiting for you, and
// none.
const (
	progressWorking = "\x1b]9;4;3;0\a"
	progressNeeds   = "\x1b]9;4;4;100\a"
	progressNone    = "\x1b]9;4;0;0\a"
)

// The window title is pushed before the screen starts and popped after it,
// so the terminal gets its own title back; cleared first for terminals that
// keep no stack of titles.
const (
	titlePush    = "\x1b[22;0t"
	titleRestore = "\x1b]2;\a\x1b[23;0t"
)

// sigState is what the title depends on that changes from one update to the
// next; while it holds, the title is worked out again at most a few times a
// second.
type sigState struct {
	running, asking bool
	input           time.Time
}

// signals is what Kyro tells the terminal itself after each update: the
// window title and the progress, each only when it changes.
func (m *model) signals() tea.Cmd {
	if m.o.Headless || m.o.Desktop {
		return nil
	}
	caps := signalCaps()
	if !caps.title && !caps.progress {
		return nil
	}
	k := sigState{running: m.running, asking: m.perm != nil || m.ask != nil, input: m.lastInput}
	if k == m.sigKey && time.Since(m.sigAt) < 250*time.Millisecond {
		return nil
	}
	m.sigKey, m.sigAt = k, time.Now()
	title, progress := m.titleNow()
	var cmds []tea.Cmd
	if caps.title && title != m.lastTitle {
		m.lastTitle = title
		cmds = append(cmds, tea.SetWindowTitle(title))
	}
	if caps.progress && progress != m.lastProgress {
		first := m.lastProgress == ""
		m.lastProgress = progress
		if !first || progress != progressNone { // nothing to clear at the start
			cmds = append(cmds, func() tea.Msg {
				termWrite(progress)
				return nil
			})
		}
	}
	return tea.Batch(cmds...)
}

// titleNow is the window title and the progress for how Kyro is now:
//
//	kyro · notes                    nothing going on
//	◐ kyro · notes · review         working: a turn, an agent or a workflow
//	◆ kyro · notes · needs you      a question or permission box is open
//	✓ kyro · notes · done           the work ended, until the next key
func (m *model) titleNow() (title, progress string) {
	name := "kyro · " + titleText(m.folderName())
	asking := m.perm != nil || m.ask != nil
	what := "working"
	working := m.running
	if m.a.State().WorkflowActive() {
		working = true
		if _, wf := m.a.State().Snapshot(); wf != nil && phaseName[wf.Phase] != "" {
			what = strings.ToLower(phaseName[wf.Phase])
		}
	}
	if !working {
		working = m.agentsStillWorking()
	}
	// Not when the person stopped it, nor after a compaction Kyro started
	// on its own while they were away.
	if m.wasWorking && !working && !m.noWake && !m.idleEnded {
		m.doneAt = time.Now()
	}
	m.wasWorking, m.idleEnded = working, false
	switch {
	case asking:
		return "◆ " + name + " · needs you", progressNeeds
	case working:
		return "◐ " + name + " · " + what, progressWorking
	case !m.doneAt.IsZero() && m.doneAt.After(m.lastInput):
		return "✓ " + name + " · done", progressNone
	}
	return name, progressNone
}

// titleText keeps control characters out of the title: one would end its
// sequence early.
func titleText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
