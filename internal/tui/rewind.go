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
	m.pick = &picker{title: "Go back to before which message?", items: items, labelMax: labelMax, onPick: func(it pickItem) tea.Cmd {
		return m.rewindChoose(it.Value.(int))
	}}
	return nil
}

type rewindWhat struct{ files, conversation bool }

func (m *model) rewindChoose(i int) tea.Cmd {
	turns := m.a.Turns()
	if i < 0 || i >= len(turns) {
		return m.say("That message is no longer in this session.", "warn")
	}
	t := turns[i]
	var items []pickItem
	if t.HasFiles() && t.HasConversation() {
		items = append(items, pickItem{"Files and conversation", "put the files back and remove this message and all after it", rewindWhat{true, true}})
	}
	if t.HasConversation() {
		items = append(items, pickItem{"Conversation only", "remove this message and all after it; keep the files as they are", rewindWhat{false, true}})
	}
	if t.HasFiles() {
		items = append(items, pickItem{"Files only", "put the files back as they were; keep the conversation", rewindWhat{true, false}})
	}
	if len(items) == 0 {
		return m.say("That message can no longer be rewound: its part of the conversation was summarised and no snapshot of the files was taken before it.", "warn")
	}
	m.pick = &picker{title: "Rewind to before: " + truncate(firstLineOf(t.Text), max(m.width-30, 20)), items: items, onPick: func(it pickItem) tea.Cmd {
		w := it.Value.(rewindWhat)
		return m.doRewind(i, t.Text, w.files, w.conversation)
	}}
	return nil
}

func (m *model) doRewind(i int, text string, files, conversation bool) tea.Cmd {
	if m.running {
		return m.say("Wait for Kyro to finish first.", "warn")
	}
	msg, err := m.a.Rewind(i, files, conversation)
	if err != nil {
		return m.say("Cannot rewind: "+err.Error(), "error")
	}
	m.stats = m.a.Stats()
	var redraw tea.Cmd
	if conversation {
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
	m.setInput([]rune(text), len([]rune(text)))
	m.histIdx = -1
	note := m.say(msg+" Your message is back in the input box to edit and send.", "ok")
	return tea.Sequence(redraw, note)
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
