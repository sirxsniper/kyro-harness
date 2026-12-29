package tui

import (
	"context"
	"errors"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Compacting when idle: once nothing has happened for the set minutes and
// the conversation fills at least the set share of the context, Kyro
// summarises the older turns, as /compact does, so the next message starts
// from a lean context. The latest turns stay word for word. A message typed
// meanwhile waits for it; Esc stops it and changes nothing.

type idleCheckMsg struct{ gen int }

// armIdle starts a new wait (the earlier one no longer counts).
func (m *model) armIdle() tea.Cmd {
	mins, _ := m.o.Settings.IdleCompact()
	if mins == 0 {
		return nil
	}
	return m.idleAfter(time.Duration(mins) * time.Minute)
}

func (m *model) idleAfter(d time.Duration) tea.Cmd {
	m.idleGen++
	gen := m.idleGen
	return tea.Tick(d, func(time.Time) tea.Msg { return idleCheckMsg{gen: gen} })
}

// idleCheck runs when a wait ends: compact if everything is still quiet,
// wait again if something is open or happened meanwhile.
func (m *model) idleCheck(msg idleCheckMsg) tea.Cmd {
	if msg.gen != m.idleGen {
		return nil
	}
	mins, pct := m.o.Settings.IdleCompact()
	if mins == 0 {
		return nil
	}
	wait := time.Duration(mins) * time.Minute
	if left := wait - time.Since(m.lastActive); left > time.Second {
		return m.idleAfter(left)
	}
	busy := m.running || m.connecting || m.work != nil || m.perm != nil || m.ask != nil || m.input != nil || m.pick != nil ||
		m.ta.Value() != "" || !m.a.HasModel()
	if busy {
		return m.idleAfter(wait)
	}
	if !m.a.IdleCompactWorth(pct) {
		return nil // nothing to do until the next turn
	}
	return m.startIdleCompact()
}

// heldBack reports an error of a request that never reached a model: the
// model is not loaded on the server (Kyro never loads one by itself), or
// the server does not answer.
func heldBack(err error) bool {
	var nl *provider.NotLoadedError
	var ce *provider.ConnError
	return err != nil && (errors.As(err, &nl) || errors.As(err, &ce))
}

// startIdleCompact runs the compaction as /compact does, but Esc stops it.
func (m *model) startIdleCompact() tea.Cmd {
	a := m.a
	m.running = true
	m.compacting = true
	m.idleCompact = true
	m.started = time.Now()
	m.turnID++
	id := m.turnID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	b := m.bridge
	return tea.Batch(m.startTick(), func() tea.Msg {
		err := a.CompactAuto(ctx)
		if ctx.Err() != nil {
			err = nil // stopped: nothing changed
		}
		b.done(turnDoneMsg{err: err, id: id})
		return nil
	})
}
