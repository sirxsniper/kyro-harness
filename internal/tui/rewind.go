package tui

import (
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// /rewind goes back to before an earlier message: the files, the
// conversation, or both. The message goes back into the input box.

// escRewindGap is how quickly a second Esc must follow to open /rewind.
const escRewindGap = 700 * time.Millisecond

func (m *model) cmdRewind() tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first, or press Esc to stop it.", "warn")
	}
	turns := m.a.Turns()
	if len(turns) == 0 {
		return m.say("Nothing to go back to yet.", "info")
	}
	labelMax := min(max(m.width-40, 20), 70)
	var items []pickItem
	for i := len(turns) - 1; i >= 0 && len(items) < 30; i-- {
		t := turns[i]
		detail := whenText(t.When)
		switch {
		case !t.HasFiles() && !t.HasConversation():
			detail += " · cannot be rewound"
		case !t.HasFiles():
			detail += " · conversation only"
		case !t.HasConversation():
			detail += " · files only"
		}
		items = append(items, pickItem{Label: truncate(firstLineOf(t.Text), labelMax), Detail: detail, Value: i})
	}
	m.pick = &picker{title: "Go back to before which message?", items: items, labelMax: labelMax, turns: true, onPick: func(it pickItem) tea.Cmd {
		return m.rewindChoose(it.Value.(int))
	}}
	return nil
}

type rewindWhat struct{ files, conversation, note bool }

func (m *model) rewindChoose(i int) tea.Cmd {
	turns := m.a.Turns()
	if i < 0 || i >= len(turns) {
		return m.say("That message is no longer in this session.", "warn")
	}
	t := turns[i]
	var items []pickItem
	if t.HasFiles() && t.HasConversation() {
		items = append(items, pickItem{"Files and conversation", "put the files back and remove this message and all after it", rewindWhat{true, true, false}})
	}
	if t.HasConversation() && m.a.HasModel() {
		if t.HasFiles() {
			items = append(items, pickItem{"Files and conversation, keeping a note", "as files and conversation, and keep a short note of what was tried after it", rewindWhat{true, true, true}})
		}
		// the files kept as they are, the note kept too
		items = append(items, pickItem{"Conversation, keeping a note", "as conversation only, and keep a short note of what was tried after it", rewindWhat{false, true, true}})
	}
	if t.HasConversation() {
		items = append(items, pickItem{"Conversation only", "remove this message and all after it; keep the files as they are", rewindWhat{false, true, false}})
	}
	if t.HasFiles() {
		items = append(items, pickItem{"Files only", "put the files back as they were; keep the conversation", rewindWhat{true, false, false}})
	}
	if len(items) == 0 {
		return m.say("That message can no longer be rewound: its part of the conversation was summarised and no snapshot of the files was taken before it.", "warn")
	}
	// When it was sent and how far this goes back, under the choices.
	sent := "Sent at " + whenText(t.When)
	if t.When.IsZero() {
		sent = "Sent in an earlier session"
	}
	note := sent + " · goes back " + plural1(len(turns)-i, "turn", "turns")
	if t.HasFiles() {
		note += " · its files can change back"
	}
	m.pick = &picker{title: "Rewind to before: " + truncate(drawableLine(firstLineOf(t.Text)), max(m.width-30, 20)), items: items, note: note, onPick: func(it pickItem) tea.Cmd {
		w := it.Value.(rewindWhat)
		if w.note {
			return m.startRewindNote(i, t.Text, w.files)
		}
		return m.doRewind(i, t.Text, w.files, w.conversation)
	}}
	return nil
}

func (m *model) doRewind(i int, text string, files, conversation bool) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	msg, err := m.a.Rewind(i, files, conversation)
	return m.rewound(i, text, conversation, msg, err, nil)
}

// rewound shows a rewind that has happened (or why it could not): the
// rewound part comes off the screen, the message goes back into the input
// box, and shown (a note kept, when there is one) goes above the notice.
func (m *model) rewound(i int, text string, conversation bool, msg string, err error, shown block) tea.Cmd {
	if err != nil {
		return m.say("Cannot rewind: "+err.Error(), "error")
	}
	m.stats = m.a.Stats()
	var redraw tea.Cmd
	if conversation {
		m.rcRewound(i + 1)
		// Take the rewound part off the screen too, when it is still there.
		if abs, ok := m.turnAt[i]; ok {
			if rel := abs - m.dropped; rel >= 0 && rel <= len(m.printed) {
				m.printed = m.printed[:rel]
				redraw = m.reflow()
			}
		}
		for k := range m.turnAt {
			if k >= i {
				delete(m.turnAt, k)
			}
		}
	}
	m.recall(text)
	m.deskBack(text)
	m.histIdx = -1
	var kept tea.Cmd
	if shown != nil {
		kept = m.emit(shown)
	}
	note := m.say(msg+" Your message is back in the input box to edit and send.", "ok")
	return tea.Sequence(redraw, kept, note)
}

// markTurn remembers where on screen the next user message starts, so a
// rewind can take what follows off the screen.
func (m *model) markTurn() {
	m.lastKind = kindOther // a new turn starts on its own line
	if m.turnAt == nil {
		m.turnAt = map[int]int{}
	}
	m.turnAt[len(m.a.Turns())] = m.dropped + len(m.printed)
}

func whenText(t time.Time) string {
	switch {
	case t.IsZero():
		return "earlier session"
	case t.YearDay() == time.Now().YearDay() && t.Year() == time.Now().Year():
		return t.Format("15:04")
	}
	return t.Format("Mon 2 Jan 15:04")
}

func firstLineOf(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i] + " …"
	}
	return s
}

// /fork starts a new session from an earlier message (or a copy of all of
// this one), so another way can be tried while this session stays as it
// is: /resume opens it again. The files are not touched.
func (m *model) cmdFork() tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first, or press Esc to stop it.", "warn")
	}
	turns := m.a.Turns()
	if len(turns) == 0 {
		return m.say("Nothing to fork yet: send a message first.", "info")
	}
	labelMax := min(max(m.width-50, 20), 56)
	items := []pickItem{{Label: "All of it", Detail: "a copy of the whole conversation", Value: len(turns)}}
	for i := len(turns) - 1; i >= 0 && len(items) < 31; i-- {
		t := turns[i]
		if !t.HasConversation() {
			continue
		}
		items = append(items, pickItem{Label: "Before " + truncate(firstLineOf(t.Text), labelMax), Detail: whenText(t.When), Value: i})
	}
	m.pick = &picker{title: "Fork a new session from where? (from before a message, it comes back to change)", items: items, labelMax: labelMax + 7, turns: true, onPick: func(it pickItem) tea.Cmd {
		return m.doFork(it.Value.(int))
	}}
	return nil
}

func (m *model) doFork(i int) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	turns := m.a.Turns()
	msgs, keep, err := m.a.ForkPoint(i)
	if err != nil {
		return m.say("Cannot fork: "+err.Error(), "error")
	}
	if m.o.NewSession == nil {
		return m.say("Cannot fork: sessions are not saved here.", "error")
	}
	if err := m.o.NewSession(); err != nil {
		return m.say("Cannot fork: "+err.Error(), "error")
	}
	stopped := m.a.Fork(msgs, keep)
	git := m.clearConversation()
	m.rcReset("fork")
	if h := m.reopenedHistory(); h != nil {
		m.printed = append(m.printed, h)
	}
	text := "Forked into a new session with the whole conversation. The original is kept: /resume opens it."
	if i < len(turns) {
		t := turns[i].Text
		text = "Forked into a new session from before “" + truncate(firstLineOf(t), 60) + "”; the message is in the input box to change and send. The original is kept: /resume opens it. The files are as they are now."
		m.recall(t)
		m.deskBack(t)
	}
	m.printed = append(m.printed, notice(text+stoppedNote(stopped), "ok"))
	return tea.Batch(m.reflow(), git)
}
