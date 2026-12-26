package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/mcpauth"
)

// Signing in to an MCP server that asks for it: from /mcp here, and from
// kyro mcp login (WaitMCPSignIn). Both start only when the user asks.

// terminalPick is the value of a picker row that only the terminal can
// choose: what it does happens on this computer.
type terminalPick string

// mcpSignIn asks a server where to sign in to it and opens the page.
func (m *model) mcpSignIn(name string) tea.Cmd {
	if r := m.rc.cmd.res; r != nil && !(r.desk && m.desk != nil) {
		// A page is elsewhere; Kyro Desktop's window is on this computer,
		// where the browser opens, as the terminal is.
		return r.refuse("Signing in to an MCP server is only done in the terminal.")
	}
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if _, ok := m.mcpServer(name); !ok {
		return m.noMCPServer(name)
	}
	shown := drawableLine(name)
	at, err := m.o.Ext.MCP.SignInServer(name)
	if err != nil {
		return m.say(drawableLine(err.Error())+".", "warn")
	}
	return tea.Batch(m.say("Asking the MCP server "+shown+" where to sign in…", "info"), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), mcpauth.BeginWait)
		defer cancel()
		f, err := mcpauth.Begin(ctx, at)
		return funcMsg(func(m *model) tea.Cmd {
			switch {
			case err != nil:
				return m.say("Could not start the sign-in to "+shown+": "+drawableLine(err.Error())+".", "error")
			case m.pick != nil || m.input != nil:
				f.Close()
				return m.say("The sign-in to "+shown+" did not open, as another box was open. Start it again with /mcp login "+shown+".", "warn")
			}
			return m.mcpWaitSignIn(name, f)
		})
	})
}

// mcpWaitSignIn opens the page and waits for the user to sign in on it, in
// a box as waitSignIn's: Esc stops the wait.
func (m *model) mcpWaitSignIn(name string, f *mcpauth.Flow) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	opened := openSignInPage(f.AuthURL) == nil
	frame, done, note := 0, false, ""
	var field *inputState // the paste field, open in the box's place
	box := &picker{labelMax: 38, items: []pickItem{
		{"Open the page again", "in your browser", terminalPick("open")},
		{"Copy the address", "to open it in another browser", terminalPick("copy")},
		{"Paste the address it came back to", "when the browser is on another computer", terminalPick("paste")},
		{"Stop", "stop waiting; nothing is saved", "stop"},
	}}
	if !opened {
		box.sel = 1
	}
	draw := func() { box.title = m.mcpSignInTitle(name, f, opened, note, frame) }
	draw()
	box.onPick = func(it pickItem) tea.Cmd {
		if it.Value == "stop" {
			cancel()
			return nil
		}
		m.pick, note = box, ""
		switch it.Value {
		case terminalPick("open"):
			if err := openSignInPage(f.AuthURL); err != nil {
				opened, note = false, "Could not open the browser ("+err.Error()+")."
			}
		case terminalPick("copy"):
			note, _ = copiedNote("the address", f.AuthURL, copyText(f.AuthURL))
			note += "."
		case terminalPick("paste"):
			// Masked: it holds a code, which no remote page needs to see.
			field = &inputState{label: "The address the browser came back to", hint: "The whole address from the browser: it starts with " + f.Return + ".", mask: true,
				onSubmit: func(s string) tea.Cmd {
					m.pick, note = box, ""
					if s != "" {
						if err := f.Paste(s); err != nil {
							note = "Not used: " + err.Error() + "."
						}
					}
					draw()
					return nil
				},
				onCancel: func() tea.Cmd { m.pick = box; return nil },
			}
			m.pick, m.input = nil, field
		}
		draw()
		return nil
	}
	m.pick = box
	var tick func() tea.Cmd
	tick = func() tea.Cmd {
		return signInTick(120*time.Millisecond, func(time.Time) tea.Msg {
			return funcMsg(func(m *model) tea.Cmd {
				if done {
					return nil
				}
				if m.pick != box && (field == nil || m.input != field) { // closed: Esc stops the wait
					cancel()
					return nil
				}
				frame++
				draw()
				return tick()
			})
		})
	}
	wait := func() tea.Msg {
		err := f.Wait(ctx)
		return funcMsg(func(m *model) tea.Cmd {
			done = true
			cancel()
			if m.pick == box {
				m.pick = nil
			}
			if field != nil && m.input == field {
				m.input = nil
			}
			switch {
			case errors.Is(err, context.Canceled):
				return m.say("Sign-in stopped. Nothing was saved.", "info")
			case err != nil:
				return m.say("Not signed in to "+drawableLine(name)+": "+drawableLine(err.Error())+".", "error")
			}
			return m.mcpSignChanged(name, "Signed in to the MCP server "+drawableLine(name)+".")
		})
	}
	return tea.Batch(tick(), wait)
}

// mcpSignInTitle is the box's text: whose page it is, what to do there and
// the spinner.
func (m *model) mcpSignInTitle(name string, f *mcpauth.Flow, opened bool, note string, frame int) string {
	w := max(m.width-8, 32)
	s := "Sign in to the MCP server " + drawableLine(name) + "\n\n" + sDim.Render("The page is on ") + sAccent.Render(drawableLine(f.Host)) + "\n\n"
	if !opened {
		s += wrap(drawableLine(f.AuthURL), w) + "\n\n"
	}
	s += sDim.Render(wrap(mcpSignInHow(opened), w)) + "\n\n"
	if note != "" {
		s += sWarn.Render(wrap(drawableLine(note), w)) + "\n\n"
	}
	return s + sAccent.Render(spinnerFrames[frame%len(spinnerFrames)]+" Waiting for you to sign in")
}

// mcpSignInHow says what to do with the page.
func mcpSignInHow(opened bool) string {
	if opened {
		return "The page is open in your browser: sign in there and Kyro goes on by itself."
	}
	return "Open the address in a browser and sign in. When that browser is on another computer its last page does not load: paste that page's address here."
}

// mcpSignOut forgets a server's sign-in and connects the server without it.
func (m *model) mcpSignOut(name string) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	if _, ok := m.mcpServer(name); !ok {
		return m.noMCPServer(name)
	}
	had, err := mcpauth.Forget(name)
	switch {
	case err != nil:
		return m.say("Could not remove the sign-in to "+drawableLine(name)+": "+drawableLine(err.Error())+".", "error")
	case !had:
		return m.say("You are not signed in to the MCP server "+drawableLine(name)+".", "info")
	}
	return m.mcpSignChanged(name, "Signed out of the MCP server "+drawableLine(name)+".")
}

// mcpSignChanged connects a server again after a sign-in or a sign-out, as
// mcpReconnect does. One that is off stays off, and a turn that began
// meanwhile keeps the connection it has.
func (m *model) mcpSignChanged(name, line string) tea.Cmd {
	shown := drawableLine(name)
	st, ok := m.mcpServer(name)
	switch {
	case !ok:
		return m.say(line, "ok")
	case st.State == ext.StateOff:
		return m.say(line+" It is off: /mcp on "+shown+" turns it on.", "ok")
	case m.running:
		return m.say(line+" Once Kyro has finished, /mcp reconnect "+shown+" connects it again.", "ok")
	}
	gone, err := m.o.Ext.MCP.Reconnect(name)
	if err != nil {
		return m.say(line+" It could not be connected again: "+drawableLine(err.Error())+".", "warn")
	}
	return m.mcpChanged(name, line, gone)
}

// WaitMCPSignIn is the sign-in from the terminal, without the full screen
// (kyro mcp login): it opens the page, or shows its address when there is
// no browser here, and waits for the user to sign in. The address the
// browser came back to can be pasted, for a browser on another computer.
// Esc or ctrl+c stops it (ErrCancelled).
func WaitMCPSignIn(f *mcpauth.Flow) error {
	prepareTerminal()
	width := 80
	if w, _, err := term.GetSize(int(os.Stdout.Fd())); err == nil && w > 0 {
		width = w
	}
	opened := openSignInPage(f.AuthURL) == nil
	fmt.Println("  " + sDim.Render("The page is on ") + sAccent.Render(drawableLine(f.Host)))
	// The address starts at the edge, on a line of its own, so it copies whole.
	fmt.Println("\n" + drawableLine(f.AuthURL) + "\n")
	fmt.Println(lipgloss.NewStyle().PaddingLeft(2).Render(sDim.Render(wrap(mcpSignInHow(opened), min(width-4, 100)))))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Println("  Waiting for you to sign in…")
		go func() {
			for {
				l, err := stdin.ReadString('\n')
				if strings.TrimSpace(l) != "" {
					if err := f.Paste(l); err != nil {
						fmt.Println("  Not used: " + drawableLine(err.Error()) + ".")
					}
				}
				if err != nil {
					return
				}
			}
		}()
		return f.Wait(ctx)
	}
	w := &mcpSignInModel{f: f, ctx: ctx, cancel: cancel, width: width}
	if _, err := tea.NewProgram(w).Run(); err != nil {
		return err
	}
	if w.stopped {
		return ErrCancelled
	}
	return w.err
}

// mcpSignInModel is the terminal's spinner and paste field while a sign-in
// waits.
type mcpSignInModel struct {
	f       *mcpauth.Flow
	ctx     context.Context
	cancel  context.CancelFunc
	in      inputState
	note    string
	width   int
	frame   int
	err     error
	stopped bool
	over    bool
}

type mcpSignInDoneMsg struct{ err error }

func (w *mcpSignInModel) tick() tea.Cmd {
	return tea.Tick(120*time.Millisecond, func(time.Time) tea.Msg { return signInTickMsg{} })
}

func (w *mcpSignInModel) Init() tea.Cmd {
	return tea.Batch(w.tick(), func() tea.Msg { return mcpSignInDoneMsg{w.f.Wait(w.ctx)} })
}

func (w *mcpSignInModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		w.width = msg.Width
	case signInTickMsg:
		w.frame++
		return w, w.tick()
	case mcpSignInDoneMsg:
		w.err, w.over = msg.err, true
		return w, tea.Quit
	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			w.stopped, w.over = true, true
			w.cancel()
			return w, tea.Quit
		case tea.KeyEnter:
			w.note = ""
			if s := strings.TrimSpace(w.in.text); s != "" {
				if err := w.f.Paste(s); err != nil {
					w.note = "Not used: " + drawableLine(err.Error()) + "."
				}
			}
			w.in = inputState{}
			return w, nil
		}
		w.in.key(msg)
	}
	return w, nil
}

func (w *mcpSignInModel) View() string {
	if w.over {
		return ""
	}
	const prompt = "  Paste the address it came back to: "
	s := "\n  " + sAccent.Render(spinnerFrames[w.frame%len(spinnerFrames)]+" Waiting for you to sign in") + sDim.Render(" · esc to stop") + "\n"
	if w.note != "" {
		s += lipgloss.NewStyle().PaddingLeft(2).Render(sWarn.Render(wrap(w.note, max(w.width-4, 20)))) + "\n"
	}
	return s + sDim.Render(prompt) + w.in.line(max(w.width-cells(prompt)-1, 8)) + "\n"
}
