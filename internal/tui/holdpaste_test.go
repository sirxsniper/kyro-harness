package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A paste while a box is held by typing, after its settle time, goes into
// the message as any paste does: a token, its tab kept, and the box stays.
func TestPasteWhileTypingHoldsABoxIsAToken(t *testing.T) {
	m, c := holdModel(t)
	typeAt(m, c, "fix this ", 200*time.Millisecond)
	reply := openPush(m, c)
	c.add(800 * time.Millisecond) // past the settle time, still held by the typing
	if !m.holding() || m.boxNow().Sub(m.perm.shown) < boxSettle {
		t.Fatal("the box is held by the typing alone")
	}
	text := "build:\n\tgo build ./..." + strings.Repeat("\nstep", 20)
	m.Update(pasted(text))
	if v := m.ta.Value(); v != "fix this "+pasteToken(1, text) {
		t.Fatalf("the message holds %q", v)
	}
	if m.pastes[1] != text {
		t.Fatalf("the paste is kept exactly, tab and all: %q", m.pastes[1])
	}
	if m.perm == nil || m.perm.taken {
		t.Fatalf("the paste leaves the box as it was: %+v", m.perm)
	}
	select {
	case ans := <-reply:
		t.Fatalf("the paste answered the box: %+v", ans)
	default:
	}
	in, _, _ := buildInputWith(m.o.Root, m.ta.Value(), m.pastes, m.recalled)
	if in.Text != "fix this "+text {
		t.Fatalf("the model gets %q", in.Text)
	}
}

// A backspace just after a token while a box holds, in its settle time or
// while it is held by the typing, takes the whole token, so no part of it
// reaches the model.
func TestBackspaceWhileABoxHoldsTakesTheToken(t *testing.T) {
	text := "build:\n\tgo build ./..." + strings.Repeat("\nstep", 20)
	for _, after := range []time.Duration{300 * time.Millisecond, 800 * time.Millisecond} {
		m, c := holdModel(t)
		typeAt(m, c, "look at ", 200*time.Millisecond)
		c.add(200 * time.Millisecond)
		m.Update(pasted(text))
		if v := m.ta.Value(); v != "look at "+pasteToken(1, text) {
			t.Fatalf("%v: before the box, the message holds %q", after, v)
		}
		openPush(m, c)
		c.add(after)
		if !m.holding() {
			t.Fatalf("%v: the box holds", after)
		}
		keyAt(m, c, tea.KeyBackspace, 0)
		if v := m.ta.Value(); v != "look at " {
			t.Fatalf("%v: the token goes whole: %q", after, v)
		}
		in, _, _ := buildInputWith(m.o.Root, m.ta.Value(), m.pastes, m.recalled)
		if strings.Contains(in.Text, "pasted text") {
			t.Fatalf("%v: the token's text reaches the model: %q", after, in.Text)
		}
		if m.perm == nil || m.perm.taken {
			t.Fatalf("%v: the backspace leaves the box as it was", after)
		}
	}

	// A question held by typing takes a paste the same way.
	m, c := holdModel(t)
	typeAt(m, c, "see ", 200*time.Millisecond)
	m.Update(askMsg{q: tools.Question{Text: "Which way?", Options: []string{"Keep it", "Change it"}, Recommended: 0}, reply: make(chan string, 1)})
	m.ask.shown = c.now()
	c.add(800 * time.Millisecond)
	m.Update(pasted(text))
	if v := m.ta.Value(); v != "see "+pasteToken(1, text) || m.ask == nil || m.ask.taken {
		t.Fatalf("the question stays and the message holds %q", v)
	}
}
