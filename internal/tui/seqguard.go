package tui

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Terminals report the mouse, the cursor position and their colours in
// escape sequences. The input reader joins a sequence cut between two
// reads, but one whose rest comes too late still arrives in pieces: an Esc
// or alt+[ and then its body as letters, such as "[<65;54;25M". The guard
// here keeps those pieces out of the input box, turns wheel reports back
// into the scroll they were, and lets an Esc, alt+[ or alt+] that starts
// one stop, close or clear nothing; alt+esc before a piece is the Esc key
// and then the piece's ESC, so only that Esc acts. Pasted text is never
// changed.

const (
	// keyHold is how long Esc and alt+esc wait for what follows them before
	// they act: the body of a sequence comes straight after its ESC, and an
	// Esc that stops a turn must not wait long.
	keyHold = 20 * time.Millisecond
	// fragTail is how long after a piece cut before its end is dropped the
	// rest of it is dropped too. alt+[ and alt+] wait as long: one the
	// reader sends on its own is a sequence cut straight after its ESC [ or
	// ESC ], whose body may come as late as the rest of any other piece.
	fragTail = 200 * time.Millisecond
)

// seqGuard is what the screen keeps between keys to find the pieces.
type seqGuard struct {
	held   *tea.KeyMsg // Esc, alt+esc, alt+[ or alt+] waiting to see what follows
	heldID int
	// a dropped piece cut before its end: '[' (CSI) or ']' (OSC); '\\' once
	// an OSC piece is followed by an Esc that may be the ESC of the ESC \
	// ending it; 0 for none
	open   byte
	openAt time.Time // when the last of it was dropped
	now    func() time.Time
}

func (g *seqGuard) clock() time.Time {
	if g.now != nil {
		return g.now()
	}
	return time.Now()
}

// heldKeyMsg lets a held key act once keyHold has passed with nothing
// after it.
type heldKeyMsg struct{ id int }

// keyIn takes every key from the terminal before anything else sees it.
func (m *model) keyIn(msg tea.KeyMsg) tea.Cmd {
	g := &m.guard
	now := g.clock()
	if open := g.open; open != 0 {
		g.open = 0
		if now.Sub(g.openAt) < fragTail {
			switch {
			case open == ']' && msg.Type == tea.KeyEsc && !msg.Alt && !msg.Paste:
				// ESC \ ends an OSC string, and a read may cut it after the
				// ESC. The Esc waits for the \ as long as the rest of a piece
				// may take, and acts only if none comes.
				g.open, g.openAt = '\\', now
				return m.hold(msg, fragTail)
			case open == '\\':
				if msg.Type == tea.KeyRunes && !msg.Alt && !msg.Paste && len(msg.Runes) > 0 && msg.Runes[0] == '\\' {
					if g.held != nil && g.held.Type == tea.KeyEsc {
						g.held = nil
					}
					if len(msg.Runes) == 1 {
						return nil
					}
					return m.keyIn(tea.KeyMsg{Type: tea.KeyRunes, Runes: msg.Runes[1:]})
				}
			default:
				if rest, still, ok := fragMore(open, msg); ok {
					g.open, g.openAt = still, now
					if rest == "" {
						return nil
					}
					return m.keyIn(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(rest)})
				}
			}
		}
	}
	var first tea.Cmd
	if g.held != nil {
		held := *g.held
		g.held = nil
		if wheel, open, ok := fragAfter(held, msg); ok {
			g.open, g.openAt = open, now
			if held.Type == tea.KeyEsc && held.Alt {
				// alt+esc and a piece: ESC ESC, the Esc key and then the
				// ESC of the sequence. The Esc acts; the piece is dropped.
				first = m.routeIn(tea.KeyMsg{Type: tea.KeyEsc})
				return tea.Batch(first, m.scrollBy(wheel))
			}
			return m.scrollBy(wheel)
		}
		first = m.routeIn(held)
	}
	if wheel, open, ok := fragment(msg); ok {
		g.open, g.openAt = open, now
		return tea.Batch(first, m.scrollBy(wheel))
	}
	if holdable(msg) {
		return tea.Batch(first, m.hold(msg, holdFor(msg)))
	}
	return tea.Batch(first, m.routeIn(msg))
}

// hold keeps a key back for up to d to see what follows it.
func (m *model) hold(msg tea.KeyMsg, d time.Duration) tea.Cmd {
	g := &m.guard
	g.held = &msg
	g.heldID++
	id := g.heldID
	return tea.Tick(d, func(time.Time) tea.Msg { return heldKeyMsg{id: id} })
}

// routeIn sends a key where it goes: a paste behind an open box, or the
// screen's key handling.
func (m *model) routeIn(msg tea.KeyMsg) tea.Cmd {
	if cmd, ok := m.pasteBehindBox(msg); ok {
		return cmd
	}
	_, cmd := m.routeKey(msg)
	return cmd
}

// releaseHeld lets the held key act, if it is the one id names.
func (m *model) releaseHeld(id int) tea.Cmd {
	g := &m.guard
	if g.held == nil || g.heldID != id {
		return nil
	}
	k := *g.held
	g.held = nil
	if g.open == '\\' {
		g.open = 0 // no \ came: the Esc was the Esc key
	}
	return m.routeIn(k)
}

// heldFirst lets a held key act before a message that changes what it
// would do (a box opening, a turn ending or starting), so it acts on what
// was on the screen when it was pressed. Through anything else, such as
// the model's events many times a second, it keeps waiting. An Esc after
// an OSC piece keeps waiting through those too: it is far more likely the
// first half of the ESC \ that ends the piece than a key. So do alt+[ and
// alt+]: letting one act early would type its bracket and then the body
// that follows it, and a bracket typed at the end of the wait still goes
// into the message, as a box that has just opened sends typing there for
// longer than that (boxSettle).
func (m *model) heldFirst(msg tea.Msg) tea.Cmd {
	if g := &m.guard; g.held == nil || g.open == '\\' || g.held.Type == tea.KeyRunes {
		return nil
	}
	switch msg.(type) {
	case permMsg, askMsg, turnDoneMsg, forceStopMsg, shellDoneMsg, pickerMsg, firstMsg, wakeMsg, editorDoneMsg, asideDoneMsg, rewindNoteMsg:
		return m.releaseHeld(m.guard.heldID)
	}
	return nil
}

// scrollBy gives the screen the wheel reports found in dropped pieces, as
// if they had come whole.
func (m *model) scrollBy(wheel []tea.MouseEvent) tea.Cmd {
	var cmds []tea.Cmd
	for _, ev := range wheel {
		_, cmd := m.update(tea.MouseMsg(ev))
		cmds = append(cmds, cmd)
	}
	return tea.Batch(cmds...)
}

// holdFor is how long a held key waits for what follows it: alt+[ and
// alt+] as long as the rest of a piece may take, Esc and alt+esc keyHold.
func holdFor(msg tea.KeyMsg) time.Duration {
	if msg.Type == tea.KeyRunes {
		return fragTail
	}
	return keyHold
}

// holdable reports whether a key may be the ESC of a cut sequence: Esc,
// alt+esc (ESC ESC, the Esc key and the ESC of a sequence), or alt+[ and
// alt+], which are ESC [ and ESC ] read as keys.
func holdable(msg tea.KeyMsg) bool {
	switch {
	case msg.Paste:
		return false
	case msg.Type == tea.KeyEsc:
		return true
	case msg.Type == tea.KeyRunes && msg.Alt && len(msg.Runes) == 1:
		return msg.Runes[0] == '[' || msg.Runes[0] == ']'
	}
	return false
}

var (
	// a mouse report: [< button ; column ; row, then M (press) or m (release)
	fragMouse = regexp.MustCompile(`^\[?<(\d+);(\d+);(\d+)([Mm])`)
	// another CSI with two numbers or more, such as the cursor position a
	// terminal answers with: [ row ; column R. It ends in a letter or ~,
	// as every report a terminal sends does.
	fragCSI = regexp.MustCompile(`^\[[<=>?]?\d+(?:;\d+)+[\x20-\x2f]*[A-Za-z~]`)
	// a mouse report or such a CSI cut before its end
	fragMouseHead = regexp.MustCompile(`^\[?<[\d;]*$`)
	fragCSIHead   = regexp.MustCompile(`^\[[<=>?]?\d+;[\d;]*$`)
	// an OSC string, such as the background colour a terminal answers with,
	// ]11;rgb:1d1d/1d1d/1d1d, or the same once alt+] took its ] or its
	// number went on its own
	fragOSC = regexp.MustCompile(`^(?:\]\d+;|\d+(?:;\d+)?;rgba?:|;rgba?:)[^\x00-\x1f\x7f]*$`)
	// what follows ESC [ in a CSI: parameters, intermediates, and a final
	// byte a terminal sends in its reports, a letter or ~
	csiTail   = regexp.MustCompile(`^[\x30-\x3f]*[\x20-\x2f]*[A-Za-z~]`)
	csiParams = regexp.MustCompile(`^[\x30-\x3f]+$`)
	// what follows ESC ] in an OSC string, or the start of it: its number
	// and then the rest after a ;
	oscRest = regexp.MustCompile(`^\d*(?:;[^\x00-\x1f\x7f]*)?$`)
)

// fragment reports whether a key on its own is the body of escape
// sequences: letters that came together, as one key, and read as nothing
// else. It gives the wheel reports among them and whether the last one is
// cut before its end.
func fragment(msg tea.KeyMsg) ([]tea.MouseEvent, byte, bool) {
	if msg.Type != tea.KeyRunes || msg.Alt || msg.Paste || len(msg.Runes) < 2 {
		return nil, 0, false
	}
	return seqBody(string(msg.Runes), false)
}

// seqBody reads s as the bodies of escape sequences whose ESC went
// missing, one after another: the wheel reports among them, whether the
// last one is cut before its end ('[' or ']'), and whether s is nothing
// else. after says a whole body came just before s in the same key.
func seqBody(s string, after bool) (wheel []tea.MouseEvent, open byte, ok bool) {
	if fragOSC.MatchString(s) {
		return nil, ']', true
	}
	if s == "[I" || s == "[O" {
		// A focus report: Kyro asks for these.
		return nil, 0, true
	}
	for n := 0; s != ""; n++ {
		if m := fragMouse.FindStringSubmatch(s); m != nil {
			if ev, ok := wheelEvent(m); ok {
				wheel = append(wheel, ev)
			}
			s = s[len(m[0]):]
			continue
		}
		if loc := fragCSI.FindStringIndex(s); loc != nil {
			s = s[loc[1]:]
			continue
		}
		// A cut CSI only after a whole body, as [1; on its own may be
		// typed text; a cut mouse report on its own needs its < and a ;.
		whole := after || n > 0
		if fragCSIHead.MatchString(s) && whole || fragMouseHead.MatchString(s) && (whole || strings.Contains(s, ";")) {
			return wheel, '[', true
		}
		return nil, 0, false
	}
	return wheel, 0, true
}

// fragAfter reports whether msg, straight after the held key, is the rest
// of a sequence the key's ESC began: after Esc, a body that starts with [
// or ]; after alt+[ or alt+], the rest of the body.
func fragAfter(held, msg tea.KeyMsg) ([]tea.MouseEvent, byte, bool) {
	if msg.Type != tea.KeyRunes || msg.Alt || msg.Paste || len(msg.Runes) == 0 {
		return nil, 0, false
	}
	s := string(msg.Runes)
	var intro byte
	switch {
	case held.Type == tea.KeyEsc && (s[0] == '[' || s[0] == ']'):
		intro, s = s[0], s[1:]
	case held.Type == tea.KeyRunes:
		intro = byte(held.Runes[0])
	default:
		return nil, 0, false
	}
	if intro == ']' {
		// The number alone, such as 11 of 11;rgb:..., is still open.
		if oscRest.MatchString(s) {
			return nil, ']', true
		}
		return nil, 0, false
	}
	if s == "" || csiParams.MatchString(s) {
		return nil, '[', true
	}
	if s == "I" || s == "O" {
		// ESC [ I and ESC [ O: focus reports, which Kyro asks for.
		return nil, 0, true
	}
	// A whole sequence, then maybe more bodies. Any other single letter
	// straight after alt+[ may have been typed, so it is let through.
	loc := csiTail.FindStringIndex(s)
	if loc == nil || loc[1] == 1 && len(msg.Runes) == 1 {
		return nil, 0, false
	}
	wheel, _, _ := seqBody("["+s[:loc[1]], false)
	more, open, ok := seqBody(s[loc[1]:], true)
	if !ok {
		return nil, 0, false
	}
	return append(wheel, more...), open, true
}

// fragMore reports whether msg goes on with a dropped piece cut before its
// end (open), what comes after the piece once it ends, and whether it is
// still open. A CSI ends with its final byte; an OSC with BEL (ctrl+g) or
// ESC \ (alt+\).
func fragMore(open byte, msg tea.KeyMsg) (rest string, still byte, ok bool) {
	if msg.Paste {
		return "", 0, false
	}
	switch open {
	case '[':
		if msg.Type != tea.KeyRunes || msg.Alt {
			return "", 0, false
		}
		s := string(msg.Runes)
		if csiParams.MatchString(s) {
			return "", '[', true
		}
		if loc := csiTail.FindStringIndex(s); loc != nil {
			return s[loc[1]:], 0, true
		}
	case ']':
		switch {
		case msg.Type == tea.KeyCtrlG, msg.Type == tea.KeyRunes && msg.Alt && string(msg.Runes) == `\`:
			return "", 0, true
		case msg.Type == tea.KeyRunes && !msg.Alt:
			return "", ']', true
		}
	}
	return "", 0, false
}

// wheelEvent is the scroll a mouse report's body stands for; other
// reports (buttons, moves) give none.
func wheelEvent(m []string) (tea.MouseEvent, bool) {
	b, _ := strconv.Atoi(m[1])
	x, _ := strconv.Atoi(m[2])
	y, _ := strconv.Atoi(m[3])
	if b&64 == 0 || b&128 != 0 {
		return tea.MouseEvent{}, false
	}
	buttons := [4]tea.MouseButton{tea.MouseButtonWheelUp, tea.MouseButtonWheelDown, tea.MouseButtonWheelLeft, tea.MouseButtonWheelRight}
	return tea.MouseEvent{
		X: x - 1, Y: y - 1,
		Shift: b&4 != 0, Alt: b&8 != 0, Ctrl: b&16 != 0,
		Action: tea.MouseActionPress, Button: buttons[b&3],
	}, true
}
