package tui

import (
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The screen measures every line the way the renderer cuts it (tea's
// CellWidth): the widest any terminal may draw it. A line laid out by
// another measure can be wider on the terminal than it was meant to be,
// wrap onto the next row and scroll the full window under the renderer.

// cells is how many cells a line takes on the terminal.
func cells(s string) int { return tea.CellWidth(s) }

// cellWidth is the width of a block: its widest line.
func cellWidth(s string) int {
	if strings.IndexByte(s, '\n') < 0 {
		return tea.CellWidth(s)
	}
	w := 0
	for _, l := range strings.Split(s, "\n") {
		w = max(w, tea.CellWidth(l))
	}
	return w
}

// cutTo cuts a line to w cells, ending it with tail when it was cut.
func cutTo(s string, w int, tail string) string { return tea.CutCells(s, w, tail) }

// lastCells is the end of a line that fits in w cells, keeping its
// styles.
func lastCells(s string, w int) string { return tea.LastCells(s, w) }

// hardCells breaks a line into pieces of at most w cells, between
// characters, keeping each style where it was: a style set just before
// the character a piece starts with starts that piece, so a style meant
// for one cell (the input's cursor) is drawn on it.
func hardCells(s string, w int) []string {
	var out []string
	var b, pend strings.Builder // pend: what takes no cells since the last character
	used := 0
	var state byte
	for s != "" {
		seq, _, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			break
		}
		s = s[n:]
		c := cells(seq)
		if c == 0 {
			pend.WriteString(seq)
			continue
		}
		if used > 0 && used+c > w {
			out = append(out, b.String())
			b.Reset()
			used = 0
		}
		b.WriteString(pend.String())
		pend.Reset()
		b.WriteString(seq)
		used += c
	}
	b.WriteString(pend.String())
	return append(out, b.String())
}

// drawable is text from outside Kyro (a tool's output, a file, a
// model's words, what was pasted) made safe to draw: escape sequences go
// (a colour of its own would leak into Kyro's, a cursor move would move
// Kyro's rows), a line written over itself with carriage returns keeps what
// was written last, tabs become spaces, other control characters and C1
// controls go, line separators become line breaks and bytes that are not
// UTF-8 become U+FFFD. Line breaks stay.
func drawable(s string) string {
	switch textKind(s) {
	case textSafe:
		return s
	case textTabs:
		return strings.ReplaceAll(s, "\t", "    ")
	}
	return clean(strings.ReplaceAll(tools.TerminalText(validUTF8(s)), "\t", "    "), false, false)
}

// drawableLine is drawable for a field drawn on one line: a line break
// becomes a space.
func drawableLine(s string) string {
	s = drawable(s)
	if strings.IndexByte(s, '\n') >= 0 {
		s = strings.ReplaceAll(s, "\n", " ")
	}
	return s
}

// drawableChunk is drawable for a piece of a reply as it streams: a
// carriage return goes (the rest of the line follows in the next piece),
// and tabs stay for the reply's own layout to widen.
func drawableChunk(s string) string {
	if textKind(s) != textOther {
		return s
	}
	return clean(strings.ReplaceAll(validUTF8(s), "\r", ""), true, false)
}

// drawableStyled is text Kyro styled whose parts from outside were made
// drawable before they were styled, such as a picker's title: Kyro's
// colours stay, and whatever else drawable takes out goes, so a part that
// was not made drawable still moves no cursor and leaves no link open.
func drawableStyled(s string) string {
	if textKind(s) == textSafe {
		return s
	}
	return clean(strings.ReplaceAll(validUTF8(s), "\t", "    "), false, true)
}

// clean takes escape sequences, control characters and C1 controls out of
// valid UTF-8 text. Line breaks stay, tabs with keepTabs, and colours with
// keepColours.
func clean(s string, keepTabs, keepColours bool) string {
	var b strings.Builder
	var state byte
	for s != "" {
		seq, _, n, st := ansi.DecodeSequence(s, state, nil)
		state = st
		if n <= 0 {
			break
		}
		s = s[n:]
		switch c := seq[0]; {
		case c == ansi.ESC:
			if keepColours && colourSequence(seq) {
				b.WriteString(seq)
			}
		case c == '\n' || c == '\t' && keepTabs:
			b.WriteByte(c)
		case c < 0x20 || c == 0x7f:
		case c < 0x80:
			b.WriteString(seq)
		default:
			for _, r := range seq {
				switch {
				case r >= 0x80 && r <= 0x9f:
				case r == 0x2028 || r == 0x2029:
					b.WriteByte('\n')
				default:
					b.WriteRune(r)
				}
			}
		}
	}
	return b.String()
}

// colourSequence reports whether seq sets a colour or a style (SGR) and
// nothing else.
func colourSequence(seq string) bool {
	if len(seq) < 3 || seq[1] != '[' || seq[len(seq)-1] != 'm' {
		return false
	}
	for i := 2; i < len(seq)-1; i++ {
		if c := seq[i]; !(c >= '0' && c <= '9' || c == ';' || c == ':') {
			return false
		}
	}
	return true
}

// What text from outside needs before it is drawn.
const (
	textSafe  = iota // nothing
	textTabs         // its tabs turned into spaces
	textOther        // cleaning
)

// textKind says what s needs: nothing when it is valid UTF-8 with no
// control character but the line break and no C1 control or line
// separator, its tabs widened when tabs are all it has besides.
func textKind(s string) int {
	kind := textSafe
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\n':
		case c == '\t':
			kind = textTabs
		case c < 0x20 || c == 0x7f:
			return textOther
		case c == 0xc2 && i+1 < len(s) && s[i+1] >= 0x80 && s[i+1] <= 0x9f:
			return textOther
		case c == 0xe2 && i+2 < len(s) && s[i+1] == 0x80 && (s[i+2] == 0xa8 || s[i+2] == 0xa9):
			return textOther
		}
	}
	if !utf8.ValidString(s) {
		return textOther
	}
	return kind
}

// validUTF8 is s with each byte that is not UTF-8 replaced by U+FFFD.
func validUTF8(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			b.WriteRune(utf8.RuneError)
		} else {
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

// drawableTodos is a task list ready to draw: each task on one line.
func drawableTodos(todos []tools.Todo) []tools.Todo {
	out := make([]tools.Todo, len(todos))
	for i, t := range todos {
		t.Content = drawableLine(t.Content)
		out[i] = t
	}
	return out
}

// drawableGoal is a goal ready to draw: its words, why it stopped and what
// was tried, and each criterion's check, what it proves and its last
// result, the model's or the user's words all.
func drawableGoal(g *tools.Goal) *tools.Goal {
	if g == nil {
		return nil
	}
	c := *g
	c.Text, c.Why, c.Tried = drawable(g.Text), drawableLine(g.Why), drawableLine(g.Tried)
	c.Criteria = make([]tools.Criterion, len(g.Criteria))
	for i, cr := range g.Criteria {
		cr.Check, cr.Proves, cr.Last = drawableLine(cr.Check), drawableLine(cr.Proves), drawableLine(cr.Last)
		c.Criteria[i] = cr
	}
	return &c
}

// drawableQuestion is a question ready to draw.
func drawableQuestion(q tools.Question) tools.Question {
	q.Text, q.Header, q.Show = drawable(q.Text), drawableLine(q.Header), drawable(q.Show)
	q.Other, q.OtherDetail = drawableLine(q.Other), drawableLine(q.OtherDetail)
	q.Options, q.Details = drawableLines(q.Options), drawableLines(q.Details)
	return q
}

// drawableEvent is an event from the agent ready to draw. A finished
// tool call stays as it came, for the output viewer to copy; its line
// makes its own text drawable (renderToolEnd).
func drawableEvent(e agent.Event) agent.Event {
	switch e.Kind {
	case agent.EvToolEnd:
		return e
	case agent.EvText, agent.EvReasoning:
		e.Text = drawableChunk(e.Text)
	default:
		e.Text = drawable(e.Text)
	}
	e.Summary, e.Display, e.ModelSummary = drawable(e.Summary), drawable(e.Display), drawable(e.ModelSummary)
	e.Diff, e.Output, e.Suggest = drawable(e.Diff), drawable(e.Output), drawableLine(e.Suggest)
	if e.Evidence != nil {
		e.Evidence = drawableLines(e.Evidence)
	}
	e.Refusal = drawableLine(e.Refusal)
	e.Goal = drawableGoal(e.Goal)
	return e
}
