package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Choices the model leaves at the end of a turn (Bypass) show as a box once
// the turn is over; a pick is sent as the user's message, Esc only closes it.
func TestChoicesAfterATurnAreSentAsYourMessage(t *testing.T) {
	m := thinkingModel(t)
	q := &tools.Question{Text: "The workflow is blocked on a broken check. What now?", Header: "Workflow", Recommended: 0,
		Options: []string{"Fix the check and carry on", "Stop the workflow"}, Details: []string{"verify runs the corrected check", "keep the page as it is"}}
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: q})
	if m.ask != nil {
		t.Fatal("not while the turn is still ending")
	}
	m.Update(turnDoneMsg{id: 1})
	if m.ask == nil || !m.ask.offer {
		t.Fatal("the choices show once the turn is over")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "Stop the workflow") || !strings.Contains(v, "enter sends it as your message") {
		t.Fatalf("the box says a pick is sent as a message:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("2")})
	if m.ask != nil || !m.running {
		t.Fatal("the pick starts a turn")
	}
	found := false
	for _, b := range m.printed {
		if strings.Contains(ansi.Strip(b(m.width)), "Stop the workflow") {
			found = true
		}
	}
	if !found {
		t.Fatal("the pick shows as the user's message")
	}
}

func TestEscClosesChoicesWithoutAMessage(t *testing.T) {
	m := thinkingModel(t)
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which?", Options: []string{"A", "B"}, Recommended: -1}})
	m.Update(turnDoneMsg{id: 1})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.ask != nil || m.running {
		t.Fatal("Esc closes the choices and sends nothing")
	}
}

// answerBand is the printed user band that holds text.
func answerBand(t *testing.T, m *model, text string) string {
	t.Helper()
	for _, b := range m.printed {
		if s := b(m.width); strings.Contains(ansi.Strip(s), "› "+text) {
			return s
		}
	}
	t.Fatalf("no band holds %q", text)
	return ""
}

// A pick from the choices offered after a turn is drawn as the answer it
// is: the band keeps the text and adds, dim, which question it answers, by
// its header or its first words. The model gets the pick alone.
func TestAPickIsDrawnAsAnAnswer(t *testing.T) {
	inColour(t)
	for _, c := range []struct {
		q    tools.Question
		key  string
		pick string
		want string
	}{
		{tools.Question{Text: "How often should the city budget be paid out?", Header: "Budget", Options: []string{"5 days per month", "Every week"}, Recommended: 0}, "1", "5 days per month", "· your answer to: Budget"},
		{tools.Question{Text: "Should the traffic lights follow a fixed cycle or react to queues?", Options: []string{"Fixed cycle", "React to queues"}, Recommended: -1}, "2", "React to queues", "· your answer to: Should the traffic lights follow a…"},
		{tools.Question{Text: "Which map size?", Options: []string{"Small", "Large"}, Recommended: -1}, "1", "Small", "· your answer to: Which map size?"},
	} {
		m := thinkingModel(t)
		m.running, m.turnID = true, 1
		m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &c.q})
		m.Update(turnDoneMsg{id: 1})
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(c.key)})
		if m.ask != nil || !m.running {
			t.Fatal("the pick starts a turn")
		}
		band := answerBand(t, m, c.pick)
		if got := ansi.Strip(band); !strings.Contains(got, "› "+c.pick+" "+c.want+" ") {
			t.Errorf("the band says what it answers:\n%s", got)
		}
		faint := lipgloss.NewStyle().Background(cUserBG).Foreground(cDim)
		if !strings.Contains(band, sgrOf(faint)+" "+c.want) {
			t.Errorf("the note is dim: %q", band)
		}
		if m.sentInput.Text != c.pick {
			t.Errorf("the model gets the pick alone: %q", m.sentInput.Text)
		}
	}
}

// An answer typed under "Something else" is an answer all the same; a
// message typed into the input over the choices is not.
func TestATypedAnswerIsDrawnAsAnAnswer(t *testing.T) {
	m := thinkingModel(t)
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which map size?", Header: "Map", Options: []string{"Small", "Large"}, Recommended: -1}})
	m.Update(turnDoneMsg{id: 1})
	for _, k := range []tea.KeyType{tea.KeyDown, tea.KeyDown, tea.KeyEnter} { // to "Something else"
		m.Update(tea.KeyMsg{Type: k})
	}
	if m.ask == nil || !m.ask.typing {
		t.Fatal("the text field is open")
	}
	m.ask.field.SetValue("Medium, 64 by 64")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := ansi.Strip(answerBand(t, m, "Medium, 64 by 64")); !strings.Contains(got, "· your answer to: Map") {
		t.Fatalf("a typed answer says what it answers:\n%s", got)
	}

	m = thinkingModel(t)
	m.running, m.turnID = true, 1
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Offer: &tools.Question{Text: "Which map size?", Header: "Map", Options: []string{"Small", "Large"}, Recommended: -1}})
	m.Update(turnDoneMsg{id: 1})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("make it bigger")})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	for _, b := range m.printed {
		if strings.Contains(ansi.Strip(b(m.width)), "your answer to") {
			t.Fatal("a message of your own is no answer")
		}
	}
}

// The note reads on from the message after one space, and from the
// attached files when there are any; the files keep their wider gap.
func TestAnswerNoteSpacing(t *testing.T) {
	for _, c := range []struct{ text, extra, want string }{
		{"5 days per month", answerNote(tools.Question{Header: "Budget"}), " › 5 days per month · your answer to: Budget "},
		{"look at this", "@main.go 2 KB " + answerNote(tools.Question{Header: "Budget"}), " › look at this  @main.go 2 KB · your answer to: Budget "},
		{"look at this", "@main.go 2 KB", " › look at this  @main.go 2 KB "},
	} {
		if got := ansi.Strip(renderUserWith(c.text, c.extra, 80)); !strings.HasPrefix(got, c.want) {
			t.Errorf("%q: %q, want it to start %q", c.text, got, c.want)
		}
	}
}

// The note names a question by its header, or by its first words.
func TestAnswerNote(t *testing.T) {
	for _, c := range []struct {
		q    tools.Question
		want string
	}{
		{tools.Question{Header: "Scope", Text: "How far should it go?"}, "· your answer to: Scope"},
		{tools.Question{Text: "Keep the old save files, or start them again?"}, "· your answer to: Keep the old save files, or…"},
		{tools.Question{Text: "Go on?"}, "· your answer to: Go on?"},
		{tools.Question{}, ""},
	} {
		if got := answerNote(c.q); got != c.want {
			t.Errorf("%+v: %q, want %q", c.q, got, c.want)
		}
	}
}
