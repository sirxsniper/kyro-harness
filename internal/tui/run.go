package tui

import (
	"context"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Bridge connects the agent (running in the background) to the screen.
type Bridge struct{ p *tea.Program }

// Event forwards an agent event to the screen.
func (b *Bridge) Event(e agent.Event) {
	if b.p != nil {
		b.p.Send(evMsg(e))
	}
}

// Permission shows the permission box and waits for the answer.
func (b *Bridge) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	if b.p == nil {
		return agent.PermissionAnswer{}
	}
	ch := make(chan agent.PermissionAnswer, 1)
	b.p.Send(permMsg{req: r, reply: ch})
	select {
	case a := <-ch:
		return a
	case <-ctx.Done():
		return agent.PermissionAnswer{}
	}
}

// Ask shows a question and waits for the answer.
func (b *Bridge) Ask(ctx context.Context, q tools.Question) (string, error) {
	if b.p == nil {
		return "", context.Canceled
	}
	ch := make(chan string, 1)
	b.p.Send(askMsg{q: q, reply: ch})
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// NewBridge makes a bridge; call Run with it.
func NewBridge() *Bridge { return &Bridge{} }

// Run shows the screen until the user quits. The agent in o must have been
// created with the same bridge as its UI.
func Run(b *Bridge, o Options) error {
	m := newModel(o)
	p := tea.NewProgram(m)
	b.p = p
	_, err := p.Run()
	b.p = nil
	return err
}
