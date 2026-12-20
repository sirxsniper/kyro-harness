package tui

import (
	tea "github.com/charmbracelet/bubbletea"
)

// The start banner plays its opening in the inline screen too: rather than
// print the header at once, the screen draws it at the top of its live
// area, where the printed header will land, while the logo settles, and
// holds back what is printed meanwhile (the header itself, the start
// notices, a reopened session's history). Once the opening is over, or at
// a key, a click, a resize, a turn's start or a redraw, the settled header
// and everything held are printed in order, in the same update that stops
// drawing the header live, so nothing moves on the screen.

// introState is the inline opening while it plays.
type introState struct {
	held []string // prints held until it ends, in the order emitted
}

// introRows is the least height of window the inline opening plays in.
const introRows = 20

// openingPlays: the logo's opening plays as the screen comes up. The tests
// turn it off, as they answer boxes the moment they open, and turn it on
// where they look at it.
var openingPlays = true

// startIntro begins the inline opening when the screen may move and the
// window has room for it.
func (m *model) startIntro() {
	if !m.full && motionOK() && m.height >= introRows {
		m.intro = &introState{}
	}
}

// endIntro ends the inline opening: what it held is printed, the settled
// header first.
func (m *model) endIntro() tea.Cmd {
	in := m.intro
	if in == nil {
		return nil
	}
	m.intro = nil
	if len(in.held) == 0 {
		return nil
	}
	m.printMu.Lock()
	m.pending = append(m.pending, in.held...)
	m.printMu.Unlock()
	for _, p := range in.held {
		m.onScreen += printedHeight(p)
	}
	return m.flushPrints
}

// introLive is the header as the opening draws it now, for the top of the
// live area ("" when no opening plays).
func (m *model) introLive(w int) string {
	if m.intro == nil {
		return ""
	}
	s, t := m.logoNow()
	return m.headerAt(w, s, t)
}
