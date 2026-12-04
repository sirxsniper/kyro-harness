package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// A rewind that keeps a note: the model first writes a short note of what
// was tried after the message (one call, shown as a compaction is), then
// the rewind happens and the note goes in after it. Esc while the note is
// written rewinds at once, without it.

// rewindNoting is a rewind waiting for its note.
type rewindNoting struct {
	turn  int
	text  string
	files bool
	id    int
}

type rewindNoteMsg struct {
	id   int
	note string
	err  error
}

func (m *model) startRewindNote(i int, text string, files bool) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	a := m.a
	m.running = true
	m.stopping = false
	m.started = time.Now()
	m.turnStart = time.Now()
	m.turnID++
	id := m.turnID
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.noting = &rewindNoting{turn: i, text: text, files: files, id: id}
	b := m.bridge
	return tea.Batch(m.startTick(), func() tea.Msg {
		note, err := a.RewindNote(ctx, i)
		msg := rewindNoteMsg{id: id, note: note, err: err}
		if b == nil {
			return msg
		}
		b.q <- msg // behind the progress the call sent
		return nil
	})
}

// rewindNoteDone rewinds once the note is written; without it when it
// could not be.
func (m *model) rewindNoteDone(msg rewindNoteMsg) tea.Cmd {
	r := m.noting
	if r == nil || msg.id != r.id {
		return nil // stopped: rewound already
	}
	m.noting = nil
	m.endRun()
	m.lastActive = time.Now()
	if msg.err != nil {
		return m.rewindNoNote(r, "No note was kept: "+strings.TrimSuffix(msg.err.Error(), ".")+".")
	}
	out, err := m.a.RewindWithNote(r.turn, r.files, msg.note)
	note := msg.note
	shown := func(w int) string { return renderRewindNote(note, w) }
	return m.afterNote(r, out, err, shown)
}

// stopRewindNote is Esc while the note is written: the call is let go and
// the rewind happens at once, without the note.
func (m *model) stopRewindNote() tea.Cmd {
	r := m.noting
	m.noting = nil
	if m.cancel != nil {
		m.cancel()
	}
	m.endRun()
	m.lastActive = time.Now()
	return m.rewindNoNote(r, "Stopped before the note was written, so none was kept.")
}

func (m *model) rewindNoNote(r *rewindNoting, why string) tea.Cmd {
	out, err := m.a.RewindWithNote(r.turn, r.files, "")
	if err == nil {
		out += " " + why
	}
	return m.afterNote(r, out, err, nil)
}

// afterNote shows the rewind made once the note is written or let go. What
// the input box holds, typed while the note was written and not sent, is
// read first: the rewound message takes the box, and the text goes after it.
// A rewind that could not be made leaves the box as it was.
func (m *model) afterNote(r *rewindNoting, out string, err error, shown block) tea.Cmd {
	var typed string
	if err == nil {
		typed = m.ta.Value()
		if m.histIdx >= 0 {
			// An earlier message shown from the history is in the history
			// still; the draft put aside for it is what was being typed.
			typed, m.draft = m.draft, ""
		}
	}
	done := m.rewound(r.turn, r.text, true, out, err, shown)
	return tea.Sequence(done, m.waitingBack(typed), m.armIdle())
}

// waitingBack puts what was written while the note was written after the
// rewound message in the input box, the messages sent first and then typed,
// the text not sent: they were meant for after the rewind.
func (m *model) waitingBack(typed string) tea.Cmd {
	var parts []string
	if back := m.takeBack(); back != "" {
		parts = append(parts, back)
	}
	if t := strings.TrimSpace(typed); t != "" {
		parts = append(parts, t)
	}
	if len(parts) == 0 {
		return nil
	}
	v := strings.Join(parts, "\n\n")
	if cur := strings.TrimRight(m.ta.Value(), " \n"); cur != "" {
		v = cur + "\n\n" + v
	}
	m.setInput([]rune(v), len([]rune(v)))
	return m.emit(static(sDim.Render("  What you wrote meanwhile is in the input box too, after your message.")))
}

// renderRewindNote draws the note kept for the model, set apart from the
// conversation.
func renderRewindNote(text string, w int) string {
	body := renderDoc(text, max(w-6, 20))
	var b strings.Builder
	b.WriteString(sDim.Render("  ┌ note kept for Kyro · what was tried") + "\n")
	for _, l := range strings.Split(strings.TrimRight(body, "\n"), "\n") {
		b.WriteString(sDim.Render("  │ ") + l + "\n")
	}
	b.WriteString(sDim.Render("  └"))
	return b.String()
}
