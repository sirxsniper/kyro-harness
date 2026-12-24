package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/permission"
)

// messageBox is the message box's rows of the bottom area as drawn now,
// from its top border to its bottom one.
func messageBox(m *model) string {
	var rows []string
	in := false
	for _, l := range strings.Split(m.bottomArea(), "\n") {
		plain := ansi.Strip(l)
		if strings.Contains(plain, "╭") {
			in = true
		}
		if in {
			rows = append(rows, l)
		}
		if strings.Contains(plain, "╰") {
			break
		}
	}
	return strings.Join(rows, "\n")
}

// The message box is drawn once and kept while nothing it is drawn from
// changes, and drawn afresh, as drawing it anew gives it, with each change:
// a key, a blink of the cursor, a step of the border in Bypass, a change of
// the border's colour, of the window's width and of the theme.
func TestMessageBoxKeptBetweenFrames(t *testing.T) {
	paintIn(t, termenv.TrueColor)
	m, _ := frameModel(t, nil)
	m.running, m.agentTurn = true, true
	fresh := func() string {
		bw := max(m.width-4, 22)
		box := boxLook{border: cLine, width: bw, padX: 1, margin: 1, from: 1, flow: m.messageBorder()}
		if strings.HasPrefix(m.ta.Value(), "/") {
			box.border = cAccent
		}
		return box.draw(m.promptMark() + m.inputText(bw-4))
	}
	check := func(what string) {
		t.Helper()
		if got, want := messageBox(m), fresh(); got != want {
			t.Fatalf("%s: the box kept is not the box drawn anew:\n%s\n%s", what, got, want)
		}
	}
	check("empty")
	first := m.bottomArea()
	if m.bottomArea() != first {
		t.Fatal("two frames of the same box differ")
	}
	// A frame of the same box allocates nothing for it: the box and the
	// placeholder's view are kept, not drawn again (reading the empty
	// message is the one allocation).
	bw := max(m.width-4, 22)
	box := boxLook{border: cLine, width: bw, padX: 1, margin: 1, from: 1, flow: m.messageBorder()}
	body := m.promptMark() + m.inputText(bw-4)
	if n := testing.AllocsPerRun(10, func() { m.drawMessage(box, body) }); n != 0 {
		t.Fatalf("a frame of a box that did not change draws it again: %.0f allocations", n)
	}
	if n := testing.AllocsPerRun(10, func() { m.taView() }); n > 1 {
		t.Fatalf("the placeholder's view is laid out again: %.0f allocations", n)
	}

	m.ta.Cursor.Blink = !m.ta.Cursor.Blink
	blinked := messageBox(m)
	check("the cursor blinked")
	if blinked == first {
		t.Fatal("the blink changed nothing")
	}
	typeIn(m, "hello")
	check("typed")
	if !strings.Contains(ansi.Strip(messageBox(m)), "hello") {
		t.Fatal("what was typed is in the box")
	}
	m.ta.SetValue("/help")
	check("a command: the accent border")
	m.ta.SetValue("")
	m.Update(teaSize(120, 40))
	check("narrower")
	m.setMode(permission.Full)
	check("Bypass")
	before := messageBox(m)
	m.Update(flowMsg{})
	check("a step of the border")
	if messageBox(m) == before {
		t.Fatal("the step moved nothing")
	}
	applyTheme(builtinThemes[1])
	check("another theme")
	m.restyle() // the placeholder takes the theme's dim: the view kept of it is drawn anew
	if m.taView() != m.ta.View() {
		t.Fatal("the placeholder's view kept is not the placeholder drawn anew in the new style")
	}
	check("restyled")
	lipgloss.SetColorProfile(termenv.ANSI)
	check("fewer colours")
	m.setMode(permission.Auto)
	check("out of Bypass")
}
