package provider

import (
	"strings"
	"unicode"
)

// While a stream waits for a model switch, or for room in a memory pool the
// console's chats share, Kyro's console writes a note into the reasoning:
// it starts with U+2060 (WORD JOINER), its lines end with "\n", and it ends
// with U+2060 and a blank line ("Switching to Nova (Kyro is loaded).",
// "Loading Nova 40%... 32 s", "Nova is ready after 58 s."). It is status,
// not the model's thinking: the screen shows its lines as status (Delta.Note),
// while the reply's reasoning keeps it byte for byte, as the console finds it
// by its marks and cuts it out when the reasoning comes back. A note whose
// closing mark has not come by the end of the thinking was the model's own
// thinking, begun with the mark: it is shown as thinking after all (see
// unclosed), so the screen never hides the model's thinking for good.

// noteMark opens and closes a console note.
const noteMark = "\u2060"

// noteSplit splits the reasoning, as it streams, into thinking and the lines
// of notes. A mark opens a note only at the start of the reasoning or of a
// line, where the console writes one; a mark anywhere else is thinking.
type noteSplit struct {
	midLine bool            // the reasoning so far does not end a line
	in      bool            // inside a note
	line    strings.Builder // the note's line so far
	last    string          // the note's last whole line
	gap     bool            // a note just closed: the blank line after it is not thinking
	held    strings.Builder // the open note's text so far, without its mark
}

// split takes the next piece of the reasoning. It gives the thinking in it,
// and the lines of notes it holds, each once it is whole.
func (n *noteSplit) split(s string) (thinking string, notes []Delta) {
	var out strings.Builder
	for s != "" {
		if n.in {
			i := strings.Index(s, noteMark)
			seg := s
			if i >= 0 {
				seg = s[:i]
			}
			n.held.WriteString(seg)
			for {
				j := strings.IndexByte(seg, '\n')
				if j < 0 {
					n.line.WriteString(seg)
					break
				}
				n.line.WriteString(seg[:j])
				if l := noteLine(n.line.String()); l != "" {
					notes = append(notes, Delta{Note: l})
					n.last = l
				}
				n.line.Reset()
				seg = seg[j+1:]
			}
			if i < 0 {
				break
			}
			// The closing mark: the line before it ends the note.
			l := noteLine(n.line.String())
			if l == "" {
				l = n.last
			}
			if l != "" {
				notes = append(notes, Delta{Note: l, NoteDone: true})
			}
			n.line.Reset()
			n.held.Reset()
			n.in, n.last, n.gap, n.midLine = false, "", true, true
			s = s[i+len(noteMark):]
			continue
		}
		if n.gap {
			rest := strings.TrimLeft(s, "\r\n")
			if strings.Contains(s[:len(s)-len(rest)], "\n") {
				n.midLine = false
			}
			if s = rest; s == "" {
				break
			}
			n.gap = false
		}
		if !n.midLine && strings.HasPrefix(s, noteMark) {
			n.in = true
			s = s[len(noteMark):]
			continue
		}
		if i := strings.Index(s, "\n"+noteMark); i >= 0 {
			out.WriteString(s[:i+1])
			n.midLine = false
			s = s[i+1:]
			continue
		}
		out.WriteString(s)
		n.midLine = !strings.HasSuffix(s, "\n")
		break
	}
	return out.String(), notes
}

// unclosed ends a note still open when the thinking ends (the answer, a
// call or the end of the reply came): its closing mark never came, so it
// was the model's own thinking. It gives that text, without the mark, to
// show as thinking; ok is false when no note was open.
func (n *noteSplit) unclosed() (thinking string, ok bool) {
	if !n.in {
		return "", false
	}
	thinking = n.held.String()
	n.held.Reset()
	n.line.Reset()
	n.in, n.last = false, ""
	n.midLine = thinking != "" && !strings.HasSuffix(thinking, "\n")
	return thinking, true
}

// noteLine is a line of a note as the screen may show it: trimmed, with no
// control characters or stray marks.
func noteLine(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || r == '\u2060' {
			return -1
		}
		return r
	}, s))
}
