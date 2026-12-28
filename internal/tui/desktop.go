package tui

import (
	"context"
	"io"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/remote"
)

// A session of Kyro Desktop's runs this same model without a screen, as a
// session without a screen does (headless.go), with the desktop's window
// as the way in: the window watches the mirror through a view of its own
// (remote.View) from the start to the end of the session, and its
// messages, answers and commands come in as a console page's do
// (remote_input.go), through the same functions as the keys. So every
// command, setting, prompt and check is the terminal's own, and the window
// only draws it. Remote control (/remote-control) still works beside it:
// the console link and the window each get every change.

// Desktop is what a session of Kyro Desktop's needs besides the options.
type Desktop struct {
	// Ready is called once, before the session takes its first message,
	// with the link the window's side reads and writes through.
	Ready func(*DesktopLink)
	// Alert calls the user as the window's own notification (a question
	// waits, long work ended); nil: no call.
	Alert func(title, body string)
	// Edit opens a file in the user's editor, beside the window (the
	// window's own choice of editor), without waiting for it: where the
	// terminal hands itself to an editor until it closes (/instructions'
	// "Open in"). nil: those rows stay off.
	Edit func(path string, line int)
	// Width is the width the screen's own printed blocks (a command's
	// output) are laid out to; 0: 120.
	Width int
}

// deskState is the model's part while a session of Kyro Desktop's runs.
type deskState struct {
	alert func(title, body string)
	// edit opens a file in the window's editor (nil: no editor rows).
	edit  func(path string, line int)
	width int  // the width printed blocks are laid out to
	quit  bool // the window asked the session to end
	// pics are the pictures the session took (desktop_state.go); unseen:
	// a turn ended while the window did not show the session; tip is the
	// tip shown now, picked for the conversation tipLog (deskTip).
	pics   []deskPic
	unseen bool
	tip    string
	tipLog string
	// back is a message handed back to the window's message box (a rewind,
	// a fork from before it), numbered so the same words handed back again
	// are taken again.
	back  string
	backN int
}

// The messages of a session of Kyro Desktop's.
type deskMsg interface{ deskMsg() }

type deskStartMsg struct{}

// deskQuitMsg ends the session as /exit does: the turn stops and the
// conversation is saved.
type deskQuitMsg struct{}

func (deskStartMsg) deskMsg() {}
func (deskQuitMsg) deskMsg()  {}

// DesktopLink is the session as the window's side sees it: the view to
// read, and the way in.
type DesktopLink struct {
	b        *Bridge
	view     *remote.View
	complete func(remote.Command) remote.Ack
}

// View is the session's transcript, state and prompts as they change.
func (l *DesktopLink) View() *remote.View { return l.view }

// Command runs a command of the console's protocol (send_message,
// run_command, set_control, answer, stop, take_back, answer_now) as a
// page's command runs: its result comes back to this view alone, as a
// command_ack event. A complete command is answered at once instead
// (Complete).
func (l *DesktopLink) Command(c remote.Command) {
	if c.ID != "" {
		l.view.Sent(c.ID)
	}
	l.b.send(rcCmdMsg(c))
}

// Complete answers a complete command (files for an @ list, earlier
// messages) at once, off the session's loop.
func (l *DesktopLink) Complete(c remote.Command) remote.Ack { return l.complete(c) }

// Focus tells the session whether the user looks at it: the window has the
// focus and shows this session. Alerts wait while they do, and the machine
// is sampled only then.
func (l *DesktopLink) Focus(focused bool) {
	if focused {
		l.b.send(tea.FocusMsg{})
	} else {
		l.b.send(tea.BlurMsg{})
	}
}

// Quit ends the session as /exit does.
func (l *DesktopLink) Quit() { l.b.send(deskQuitMsg{}) }

// RunDesktop runs a session of Kyro Desktop's until it ends: the window
// asked (Quit), or the program failed. The agent in o must have been
// created with b as its UI.
func RunDesktop(b *Bridge, o Options, d Desktop) error {
	headlessOn.Store(true) // nothing is written to a terminal: there is none
	defer headlessOn.Store(false)
	prepareHeadless()
	o.Desktop, o.Headless, o.FullWindow, o.UpdateCheck = true, false, false, nil
	if d.Width <= 0 {
		d.Width = 120
	}
	m := newModel(o)
	m.bridge = b
	m.pics = newPicStore(picTerm{never: true}, o.Settings)
	alert := d.Alert
	if alert == nil {
		alert = func(string, string) {}
	}
	m.desk = &deskState{alert: alert, edit: d.Edit, width: d.Width}
	view := m.mirror().Watch()
	m.rc.view = view
	defer view.Close()
	if d.Ready != nil {
		d.Ready(&DesktopLink{b: b, view: view, complete: m.rcComplete})
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	p := tea.NewProgram(m, tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(), tea.WithContext(ctx))
	b.p = p
	done := make(chan struct{})
	go func() {
		for {
			select {
			case msg := <-b.q:
				p.Send(msg)
			case <-done:
				return
			}
		}
	}()
	_, err := p.Run()
	close(done)
	m.rcQuit() // a remote control turned on from the window says bye
	m.endBench()
	if err == nil && o.Left != nil && m.left != nil && !m.desk.quit {
		o.Left(*m.left) // /worktree new: the window opens the session that goes on there
	}
	return err
}

// deskUpdate takes the messages of a session of Kyro Desktop's.
func (m *model) deskUpdate(msg deskMsg) tea.Cmd {
	if m.desk == nil {
		return nil
	}
	switch msg.(type) {
	case deskStartMsg:
		// A fixed size first: it starts what the screen starts on its
		// first size (the reopened conversation's history, Bypass's line).
		_, sized := m.update(tea.WindowSizeMsg{Width: m.desk.width, Height: 40})
		cmds := []tea.Cmd{sized, m.deskWatch()}
		if t := strings.TrimSpace(m.o.FirstMessage); t != "" {
			cmds = append(cmds, func() tea.Msg { return firstMsg{text: t} })
		}
		return tea.Batch(cmds...)
	case deskQuitMsg:
		m.desk.quit = true
		if m.running {
			return tea.Sequence(m.stop(), tea.Quit)
		}
		return tea.Quit
	}
	return nil
}

// deskWatch starts what remote control starts for its page, for the
// window: the transcript kept, the state, the model list and the files for
// the @ list.
func (m *model) deskWatch() tea.Cmd {
	m.rcSyncHistory()
	m.rcIndexFiles()
	agent.SetMirrored(true)
	m.rcKeep()
	m.rcState(true)
	// The header's machine and the git state, as the terminal's full
	// screen has them: sampled while the window shows the session.
	return tea.Batch(m.rcTickOn(), m.rcModelsRefresh(), m.hwLater(0), m.gitNow(), m.cloudRefresh(false))
}
