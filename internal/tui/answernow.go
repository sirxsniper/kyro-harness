package tui

import (
	"context"
	"errors"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// Answering now: while the reply thinks on a Kyro console, one key ends the
// thinking and has the model answer at once. The thinking line names the
// key only while it applies: a reply of the main conversation, thinking on
// a server whose answer named the request (X-Kyro-Request-Id). A refusal
// says why in one plain line.

// answerNowKey is the key that answers now, unless the user binds another:
// ctrl+s is free in Kyro, and reaches it in the terminals of macOS, Windows
// and Linux, as the terminal's flow control is off while Kyro runs.
const answerNowKey = "ctrl+s"

// answerKeyName is the key to name in the hint: the user's binding when
// there is one, else ctrl+s, "" when the user gave ctrl+s to another action.
func (m *model) answerKeyName() string {
	if k := m.userKeys["answer_now"]; k != "" {
		return k
	}
	if m.keys.resolve(answerNowKey) != answerNowKey {
		return ""
	}
	return answerNowKey
}

// answerNowHint is what the thinking line says of answering now: the key
// while it applies, that it was asked once it was, "" otherwise.
func (m *model) answerNowHint() string {
	if m.a == nil || !m.thinking {
		return ""
	}
	switch m.a.AnswerNowState() {
	case agent.AnswerNowReady:
		if k := m.answerKeyName(); k != "" {
			return k + " to answer now"
		}
	case agent.AnswerNowAsked:
		return "answering now"
	}
	return ""
}

// answerNow is the key: it asks the console to end the thinking, in the
// background. A refusal is one plain line; when nothing applies the key
// does nothing.
func (m *model) answerNow() tea.Cmd {
	if m.a == nil || m.a.AnswerNowState() != agent.AnswerNowReady {
		return nil
	}
	a := m.a
	return func() tea.Msg {
		err := a.AnswerNow(context.Background())
		if err == nil || errors.Is(err, agent.ErrNoAnswerNow) {
			return nil
		}
		line := err.Error()
		return funcMsg(func(m *model) tea.Cmd { return m.say(line, "warn") })
	}
}
