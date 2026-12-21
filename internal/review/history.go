// Package review reads what changed, for /diff and kyro diff: in a turn or
// a session, from the snapshots, or not committed yet, from the project's
// own git. It only looks: nothing in the project or its git is written.
package review

import (
	"encoding/json"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/session"
)

// Kind is what a session log calls the lines of its file history.
const Kind = "files"

// What a line of the file history says happened.
const (
	Start  = "start"  // a turn began: Snap is the snapshot taken before it
	End    = "end"    // it ended: Tree is the files as it left them
	Undo   = "undo"   // /undo put the files back to before the turn of Snap: Tree is what they were
	Redo   = "redo"   // /redo took that back: Tree is the files again
	Rewind = "rewind" // /rewind put the files back to before the turn of Snap
)

// Event is one line of a session's file history.
type Event struct {
	Op    string `json:"op"`
	Snap  string `json:"snap,omitempty"`
	Tree  string `json:"tree,omitempty"`
	Text  string `json:"text,omitempty"`  // start: the message, its first line
	Files int    `json:"files,omitempty"` // end: how many files the turn changed
	Cut   bool   `json:"cut,omitempty"`   // rewind: the conversation went back too
}

// Turn is a turn as the snapshots saw it.
type Turn struct {
	Text  string
	When  time.Time
	From  string // the snapshot before it
	To    string // the files as it left them ("": not known, see Open)
	Files int    // how many files it changed (-1: not known)
	// Open says the end of the turn was never seen: Kyro was stopped, or
	// agents worked on behind it. To is then the start of the next turn.
	Open   bool
	Undone bool // /undo or /rewind put its files back

	gaps int // how many gaps there were when it began
}

// Gap is what changed between two of Kyro's turns, by someone else.
type Gap struct{ From, To string }

// History is what a session's turns did to the files, oldest first.
type History struct {
	Turns []Turn
	Gaps  []Gap
	// Last is the files as Kyro last left them ("": the last turn is open).
	Last string
}

// Read is the file history a session log holds.
func Read(path string) History {
	var h History
	for _, e := range session.Events(path, Kind) {
		var ev Event
		if json.Unmarshal(e.Data, &ev) == nil {
			h.Add(e.T, ev)
		}
	}
	return h
}

// Copy is h apart from the one it came from.
func (h History) Copy() History {
	h.Turns, h.Gaps = append([]Turn(nil), h.Turns...), append([]Gap(nil), h.Gaps...)
	return h
}

// Add takes in the next line of the history.
func (h *History) Add(at time.Time, e Event) {
	switch e.Op {
	case Start:
		if n := len(h.Turns); n > 0 && h.Last == "" {
			h.Turns[n-1].To = e.Snap // nothing tells its own changes from later ones
		} else {
			h.gap(e.Snap)
		}
		h.Turns = append(h.Turns, Turn{Text: e.Text, When: at, From: e.Snap, Files: -1, Open: true, gaps: len(h.Gaps)})
		h.Last = ""
	case End:
		if n := len(h.Turns); n > 0 && h.Turns[n-1].From == e.Snap {
			t := &h.Turns[n-1]
			t.To, t.Files, t.Open = e.Tree, e.Files, false
			h.Last = e.Tree
		}
	case Undo:
		if i := h.find(e.Snap); i >= 0 {
			h.back(i, e.Tree)
		}
	case Redo:
		if i := h.find(e.Snap); i >= 0 {
			h.Turns[i].Undone, h.Last = false, h.Turns[i].To
			h.gap(e.Tree)
			h.Last = e.Tree
		}
	case Rewind:
		i := h.find(e.Snap)
		if i < 0 {
			return
		}
		h.back(i, "")
		if e.Cut {
			h.Turns = h.Turns[:i]
			if i == 0 {
				*h = History{}
			}
		}
	}
}

// OpenAt reports whether the last turn is the one that began at snap, and
// has not ended.
func (h History) OpenAt(snap string) bool {
	n := len(h.Turns)
	return n > 0 && h.Turns[n-1].From == snap && h.Turns[n-1].Open && !h.Turns[n-1].Undone
}

// back puts the files back to before turn i: it and the turns after it are
// undone, and what others changed since went with them. were is the files
// until then, which is all that is known of how an open turn left them.
func (h *History) back(i int, were string) {
	t := h.Turns[i]
	for k := i; k < len(h.Turns); k++ {
		h.Turns[k].Undone = true
		if h.Turns[k].To == "" {
			h.Turns[k].To = were
		}
	}
	h.Gaps, h.Last = h.Gaps[:min(t.gaps, len(h.Gaps))], t.From
}

// gap notes that the files went from how Kyro left them to to.
func (h *History) gap(to string) {
	if h.Last != "" && to != "" && h.Last != to {
		h.Gaps = append(h.Gaps, Gap{h.Last, to})
	}
}

// find is the newest turn that began at snap (-1: none).
func (h *History) find(snap string) int {
	for i := len(h.Turns) - 1; i >= 0; i-- {
		if snap != "" && h.Turns[i].From == snap {
			return i
		}
	}
	return -1
}
