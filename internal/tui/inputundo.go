package tui

import (
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// The message box keeps its own undo. Each change to what is typed can be
// taken back (ctrl+z, or ctrl+_ which is ctrl+- or ctrl+/ in most
// terminals) and done again (ctrl+]): typing a word at a time, a run of
// backspaces or deletes at once, and a paste, a cut or any other change on
// its own. The text last cut with ctrl+k, ctrl+u or ctrl+w (alt+backspace
// and alt+d too) is kept, and ctrl+y puts it back at the cursor; cuts made
// one after another are kept together, as in a shell. The keys can be
// bound to others in keybindings.json (undo_input, redo_input, yank).

// boxSnap is the box as it was: its text and the cursor's rune offset.
type boxSnap struct {
	text string
	cur  int
}

// boxEdits is the box's undo and redo, and the text last cut.
type boxEdits struct {
	undo, redo []boxSnap
	last       editKind // the last change, for grouping the next one with it
	cut        string   // what ctrl+y puts back
	gen        int      // counts the times the stacks were emptied
}

// editKind is what a key did to the box, for grouping changes.
type editKind int

const (
	editOther editKind = iota // a change of its own
	editWord                  // a letter typed: one word is one change
	editBack                  // backspaces in a row are one change
	editDel                   // deletes in a row are one change
	editCut                   // each cut is a change, and cuts in a row are kept together
)

// boxUndoKeep is how many changes the box can take back.
const boxUndoKeep = 200

// The keys the box's undo answers to, as the handlers see them.
const (
	keyUndo    = "ctrl+z"
	keyUndoAlt = "ctrl+_"
	keyRedo    = "ctrl+]"
	keyYank    = "ctrl+y"
)

// reset empties the undo and redo, when what the box held has gone
// somewhere (sent, kept for after the turn, swapped for an earlier
// message). The text last cut stays.
func (e *boxEdits) reset() {
	e.undo, e.redo, e.last = nil, nil, editOther
	e.gen++
}

func (e *boxEdits) push(s boxSnap) {
	e.undo = append(e.undo, s)
	if len(e.undo) > boxUndoKeep {
		e.undo = append([]boxSnap(nil), e.undo[len(e.undo)-boxUndoKeep:]...)
	}
}

// boxState is the box as it is.
func (m *model) boxState() boxSnap { return boxSnap{m.ta.Value(), m.cursorOffset()} }

// keyMain takes a key for the message box. Undo, redo and yank are the
// box's own; every other key is handled by keyBox, and the change it made,
// if any, is kept so it can be taken back.
func (m *model) keyMain(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	k := m.keys.resolve(msg.String())
	if !msg.Paste {
		switch k {
		case keyUndo, keyUndoAlt:
			return m, m.undoBox()
		case keyRedo:
			return m, m.redoBox()
		case keyYank:
			return m, m.yankBox()
		}
	}
	before, gen, hist := m.boxState(), m.edits.gen, m.histIdx
	mm, cmd := m.keyBox(msg)
	m.noteEdit(msg, k, before, gen, hist)
	return mm, cmd
}

// noteEdit keeps what the box held before a key changed it, grouped with
// the change before when both are typing, backspaces or deletes. k is the
// key as the handlers saw it.
func (m *model) noteEdit(msg tea.KeyMsg, k string, before boxSnap, gen, hist int) {
	e := &m.edits
	switch {
	case e.gen != gen: // what the box held went somewhere
		return
	case m.histIdx != hist: // an earlier message took its place
		e.reset()
		return
	}
	after := m.boxState()
	if after.text == before.text {
		e.last = editOther // the cursor moved: the next change is a new one
		return
	}
	kind, space := keyEdit(msg, k)
	if kind == editCut {
		cut, back := cutText(before, after)
		switch {
		case e.last != editCut:
			e.cut = cut
		case back:
			e.cut = cut + e.cut
		default:
			e.cut += cut
		}
	}
	if kind != e.last || kind == editOther || kind == editCut || space {
		e.push(before)
	}
	e.redo, e.last = nil, kind
}

// keyEdit is the kind of change a key makes, and whether it typed a space
// (a space starts a new word, so it goes with the word after it).
func keyEdit(msg tea.KeyMsg, k string) (editKind, bool) {
	switch {
	case msg.Paste:
		return editOther, false
	case msg.Type == tea.KeySpace:
		return editWord, true
	case msg.Type == tea.KeyRunes && !msg.Alt && len(msg.Runes) == 1 && k == string(msg.Runes):
		return editWord, unicode.IsSpace(msg.Runes[0])
	}
	switch k {
	case "backspace", "ctrl+h":
		return editBack, false
	case "delete", "ctrl+d":
		return editDel, false
	case "ctrl+k", "ctrl+u", "ctrl+w", "alt+backspace", "alt+d", "alt+delete":
		return editCut, false
	}
	return editOther, false
}

// cutText is the text a cut took out of the box, and whether it was before
// the cursor. It is read at the cursor: what went from before it, when the
// cursor moved back, or else from after it. Only when the box does not
// match that is it the part the box before and after do not share.
func cutText(before, after boxSnap) (string, bool) {
	b, a := []rune(before.text), []rune(after.text)
	if n := len(b) - len(a); n > 0 {
		s, e := before.cur, before.cur+n // after the cursor
		if after.cur < before.cur {
			s, e = after.cur, before.cur // before it
		}
		if s >= 0 && e <= len(b) && e-s == n && string(b[:s])+string(b[e:]) == after.text {
			return string(b[s:e]), after.cur < before.cur
		}
	}
	p := 0
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	s := 0
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	return string(b[p : len(b)-s]), after.cur < before.cur
}

// undoBox takes back the box's last change.
func (m *model) undoBox() tea.Cmd {
	e := &m.edits
	if len(e.undo) == 0 {
		return nil
	}
	s := e.undo[len(e.undo)-1]
	e.undo = e.undo[:len(e.undo)-1]
	e.redo = append(e.redo, m.boxState())
	return m.restoreBox(s)
}

// redoBox does again the change undo last took back.
func (m *model) redoBox() tea.Cmd {
	e := &m.edits
	if len(e.redo) == 0 {
		return nil
	}
	s := e.redo[len(e.redo)-1]
	e.redo = e.redo[:len(e.redo)-1]
	e.push(m.boxState())
	return m.restoreBox(s)
}

// restoreBox puts s in the box. What Ctrl+C cleared is under the undo now,
// so Up goes to the earlier messages again.
func (m *model) restoreBox(s boxSnap) tea.Cmd {
	m.edits.last = editOther
	if m.draftBack {
		m.draftBack, m.draft = false, ""
	}
	m.setInput([]rune(s.text), s.cur)
	return m.refreshMention()
}

// yankBox puts the text last cut back at the cursor, as one change.
func (m *model) yankBox() tea.Cmd {
	e := &m.edits
	if e.cut == "" {
		return nil
	}
	e.push(m.boxState())
	e.redo, e.last = nil, editOther
	m.ta.InsertString(e.cut)
	m.fitInput()
	return m.refreshMention()
}

// boxReplaced keeps what the box held before something other than a key
// put new text in it (the editor's), so undo brings it back.
func (m *model) boxReplaced(before boxSnap) {
	if m.ta.Value() == before.text {
		return
	}
	m.edits.push(before)
	m.edits.redo, m.edits.last = nil, editOther
}
