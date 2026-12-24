package tui

import (
	"context"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Bridge connects the agent (running in the background) to the screen.
// Everything goes through one ordered queue that never blocks the sender, so
// the agent can report from any goroutine, the screen's own included.
type Bridge struct {
	p *tea.Program
	q chan tea.Msg
}

// NewBridge makes a bridge; call Run with it.
func NewBridge() *Bridge { return &Bridge{q: make(chan tea.Msg, 1<<14)} }

func (b *Bridge) send(m tea.Msg) {
	select {
	case b.q <- m:
	default:
		// The queue is full only if the screen is gone; drop rather than hang.
	}
}

// done queues the end of a turn behind every event the turn sent.
func (b *Bridge) done(m turnDoneMsg) {
	if b == nil {
		return
	}
	b.q <- m
}

// Event forwards an agent event to the screen.
func (b *Bridge) Event(e agent.Event) { b.send(evMsg(e)) }

// Permission shows the permission box and waits for the answer.
func (b *Bridge) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	ch := make(chan agent.PermissionAnswer, 1)
	b.send(permMsg{req: r, reply: ch})
	select {
	case a := <-ch:
		return a
	case <-ctx.Done():
		return agent.PermissionAnswer{}
	}
}

// Ask shows a question and waits for the answer.
func (b *Bridge) Ask(ctx context.Context, q tools.Question) (string, error) {
	ch := make(chan string, 1)
	b.send(askMsg{q: q, reply: ch})
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// screenStopMsg is a stop request from kyro --kill in another window.
type screenStopMsg struct{}

// endedByKill is the screen's line when kyro --kill ended it.
const endedByKill = "Ended by kyro --kill from another window."

// Run shows the screen until the user quits. The agent in o must have been
// created with the same bridge as its UI.
func Run(b *Bridge, o Options) error {
	prepareTerminal() // before any style is built: some ask the terminal themselves
	m := newModel(o)
	m.bridge = b
	m.mirror().Keep(false) // the transcript is kept only while remote control is on (rcKeep)
	m.pics = newPicStore(detectPictures(runtime.GOOS, os.Getenv, term.IsTerminal(int(os.Stdout.Fd()))), o.Settings)
	opts := []tea.ProgramOption{tea.WithReportFocus()} // alerts stay quiet while you look
	if terminalSyncs() {
		opts = append(opts, tea.WithSyncOutput()) // frames drawn whole: a frame drawn in full never flickers
	}
	p := tea.NewProgram(m, opts...)
	b.p = p
	// kyro --kill from another window asks the screen to stop: it quits as
	// /exit does, saved, and its goodbye says why. What its tools started
	// runs on (tools.LeaveRunning).
	var stopAsked atomic.Bool
	stopListen := bg.ListenStop(func() {
		tools.LeaveRunning()
		stopAsked.Store(true)
		b.send(screenStopMsg{})
	})
	defer stopListen()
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
	if keys := typedKeys(typed); len(keys) > 0 {
		go func() { // keys typed while the terminal was asked
			for _, k := range keys {
				p.Send(k)
			}
		}()
	}
	// The terminal's own title comes back when Kyro ends, however it ends.
	// Only terminals sure to read escape codes outside the screen are told
	// anything at all (signalCaps).
	caps := signalCaps()
	if caps.title {
		termWrite(titlePush)
	}
	defer endNotice(2 * time.Second)
	defer func() {
		if caps.progress {
			termWrite(progressNone)
		}
		if caps.title {
			termWrite(titleRestore)
		}
	}()
	_, err := p.Run()
	screenProgram.Store(nil)
	close(done)
	m.rcQuit() // bye to the console, up to two seconds
	m.endBench()
	if err == nil {
		if stopAsked.Load() {
			fmt.Println("  " + sDim.Render(endedByKill))
		}
		// The terminal gets a line to find the session again, in both
		// layouts.
		fmt.Println(goodbye(m))
		if o.Left != nil && m.left != nil && !stopAsked.Load() {
			o.Left(*m.left)
		}
	}
	return err
}
