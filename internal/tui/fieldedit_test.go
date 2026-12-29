package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// keyOf is a key as the terminal gives it; altOf the same with alt.
func keyOf(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t} }
func altOf(t tea.KeyType) tea.KeyMsg { return tea.KeyMsg{Type: t, Alt: true} }
func altRune(r rune) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}, Alt: true}
}

// sendKeys sends keys to the screen one by one, as they are pressed.
func sendKeys(m *model, keys ...tea.KeyMsg) {
	for _, k := range keys {
		m.Update(k)
	}
}

// openField opens a one-line field holding text, as Settings does, and
// returns where Enter puts what it saves.
func openField(m *model, text string, mask bool) *string {
	got := new(string)
	*got = "(not saved)"
	m.input = &inputState{label: "Field", text: text, mask: mask, onSubmit: func(v string) tea.Cmd { *got = v; return nil }}
	return got
}

// fieldAt is the field's text with a | where the cursor is.
func fieldAt(in *inputState) string {
	rs := []rune(in.text)
	c := in.cursor()
	return string(rs[:c]) + "|" + string(rs[c:])
}

// The address of a saved server is changed in place: the cursor moves to
// the port a word at a time, the port is changed there, and what is saved
// is the whole address.
func TestServerAddressIsEditedInPlace(t *testing.T) {
	m, _ := connectModel(t)
	s := m.o.Settings
	s.UpsertProvider(config.Provider{Name: "spark", BaseURL: "http://192.168.1.20:8080/v1", Preset: "llamacpp"})
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	m.configServers()
	m.pick.onPick(pickItem{Value: "spark"})
	m.pick.onPick(pickItem{Value: "addr"})
	if m.input == nil || fieldAt(m.input) != "http://192.168.1.20:8080/v1|" {
		t.Fatalf("the field opens with the cursor after the address: %+v", m.input)
	}
	sendKeys(m, keyOf(tea.KeyCtrlLeft), keyOf(tea.KeyCtrlLeft))
	if got := fieldAt(m.input); got != "http://192.168.1.20:|8080/v1" {
		t.Fatalf("two words back: %s", got)
	}
	sendKeys(m, keyOf(tea.KeyCtrlRight), keyOf(tea.KeyBackspace), keyOf(tea.KeyBackspace))
	typeIn(m, "00")
	if got := fieldAt(m.input); got != "http://192.168.1.20:8000|/v1" {
		t.Fatalf("the port changed: %s", got)
	}
	m.Update(keyOf(tea.KeyEnter))
	saved, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := saved.Provider("spark"); p.BaseURL != "http://192.168.1.20:8000/v1" {
		t.Fatalf("saved %q", p.BaseURL)
	}
}

// The arrows move a character, Home and End (and ctrl+a, ctrl+e) to the
// ends; typing goes in at the cursor, Backspace deletes before it and
// Delete after it.
func TestFieldCursorKeys(t *testing.T) {
	m := memoryModel(t)
	openField(m, "kyro.example.com", false)
	in := m.input
	steps := []struct {
		keys []tea.KeyMsg
		typed,
		want string
	}{
		{[]tea.KeyMsg{keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft)}, "", "kyro.example|.com"},
		{[]tea.KeyMsg{keyOf(tea.KeyRight)}, "", "kyro.example.|com"},
		{[]tea.KeyMsg{keyOf(tea.KeyHome)}, "https://", "https://|kyro.example.com"},
		{[]tea.KeyMsg{keyOf(tea.KeyEnd)}, "/v1", "https://kyro.example.com/v1|"},
		{[]tea.KeyMsg{keyOf(tea.KeyCtrlA), keyOf(tea.KeyDelete)}, "", "|ttps://kyro.example.com/v1"},
		{[]tea.KeyMsg{keyOf(tea.KeyRight), keyOf(tea.KeyBackspace)}, "h", "h|tps://kyro.example.com/v1"},
		{[]tea.KeyMsg{keyOf(tea.KeyCtrlE), keyOf(tea.KeyBackspace)}, "2", "htps://kyro.example.com/v2|"},
		{[]tea.KeyMsg{keyOf(tea.KeyHome), keyOf(tea.KeyLeft), keyOf(tea.KeyBackspace)}, "", "|htps://kyro.example.com/v2"},
		{[]tea.KeyMsg{keyOf(tea.KeyEnd), keyOf(tea.KeyRight), keyOf(tea.KeyDelete)}, "", "htps://kyro.example.com/v2|"},
	}
	for i, s := range steps {
		sendKeys(m, s.keys...)
		typeIn(m, s.typed)
		if got := fieldAt(in); got != s.want {
			t.Fatalf("step %d: %s, want %s", i+1, got, s.want)
		}
	}
	m.input.moveTo(4)
	got := new(string)
	m.input.onSubmit = func(v string) tea.Cmd { *got = v; return nil }
	m.Update(keyOf(tea.KeyEnter))
	if *got != "htps://kyro.example.com/v2" || m.input != nil {
		t.Fatalf("enter saves the whole text wherever the cursor is: %q", *got)
	}
}

// A word at a time: ctrl or alt with an arrow, alt+b and alt+f. A word
// stops at punctuation, so an address moves part by part.
func TestFieldWordMoves(t *testing.T) {
	m := memoryModel(t)
	openField(m, "https://kyro.skynest.uk/v1", false)
	in := m.input
	for _, back := range []tea.KeyMsg{keyOf(tea.KeyCtrlLeft), altOf(tea.KeyLeft), altRune('b')} {
		in.back = 0
		var stops []string
		for i := 0; i < 6; i++ {
			m.Update(back)
			stops = append(stops, fieldAt(in))
		}
		want := []string{"https://kyro.skynest.uk/|v1", "https://kyro.skynest.|uk/v1", "https://kyro.|skynest.uk/v1", "https://|kyro.skynest.uk/v1", "|https://kyro.skynest.uk/v1", "|https://kyro.skynest.uk/v1"}
		if strings.Join(stops, " ") != strings.Join(want, " ") {
			t.Errorf("%s:\n%s\nwant\n%s", back, strings.Join(stops, "\n"), strings.Join(want, "\n"))
		}
	}
	for _, fwd := range []tea.KeyMsg{keyOf(tea.KeyCtrlRight), altOf(tea.KeyRight), altRune('f')} {
		in.moveTo(0)
		var stops []string
		for i := 0; i < 3; i++ {
			m.Update(fwd)
			stops = append(stops, fieldAt(in))
		}
		want := []string{"https|://kyro.skynest.uk/v1", "https://kyro|.skynest.uk/v1", "https://kyro.skynest|.uk/v1"}
		if strings.Join(stops, " ") != strings.Join(want, " ") {
			t.Errorf("%s:\n%s", fwd, strings.Join(stops, "\n"))
		}
	}
}

// ctrl+u and ctrl+k cut before and after the cursor; ctrl+w and
// alt+backspace the word before it, alt+d the word after it.
func TestFieldCuts(t *testing.T) {
	m := memoryModel(t)
	openField(m, "http://10.0.0.20:8080/v1", false)
	in := m.input
	in.moveTo(len("http://10.0.0.20"))
	m.Update(keyOf(tea.KeyCtrlK))
	if got := fieldAt(in); got != "http://10.0.0.20|" {
		t.Fatalf("ctrl+k: %s", got)
	}
	m.Update(keyOf(tea.KeyCtrlW))
	if got := fieldAt(in); got != "http://10.0.0.|" {
		t.Fatalf("ctrl+w: %s", got)
	}
	m.Update(altOf(tea.KeyBackspace))
	if got := fieldAt(in); got != "http://10.0.|" {
		t.Fatalf("alt+backspace: %s", got)
	}
	in.moveTo(len("http://"))
	m.Update(altRune('d'))
	if got := fieldAt(in); got != "http://|.0." {
		t.Fatalf("alt+d: %s", got)
	}
	m.Update(keyOf(tea.KeyCtrlU))
	if got := fieldAt(in); got != "|.0." {
		t.Fatalf("ctrl+u: %s", got)
	}
}

// A paste goes in at the cursor, as it is drawn on one line: escape
// sequences out, a line end a space. Letters that come together, such as
// "end", are text, never a key.
func TestFieldPasteAtTheCursor(t *testing.T) {
	m := memoryModel(t)
	openField(m, "http://10.0.0.20/v1", false)
	in := m.input
	in.moveTo(len("http://10.0.0.20"))
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(":8443"), Paste: true})
	if got := fieldAt(in); got != "http://10.0.0.20:8443|/v1" {
		t.Fatalf("a paste: %s", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("\x1b[31mred\x1b[0m\nline"), Paste: true})
	if got := fieldAt(in); got != "http://10.0.0.20:8443red line|/v1" {
		t.Fatalf("what cannot be drawn: %s", got)
	}
	if in.text != drawableLine(in.text) {
		t.Fatalf("the field holds what it cannot draw: %q", in.text)
	}
	in.moveTo(0)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("end")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("home")})
	if got := fieldAt(in); got != "endhome|http://10.0.0.20:8443red line/v1" {
		t.Fatalf("letters that came together: %s", got)
	}
	m.Update(keyOf(tea.KeySpace))
	m.Update(altRune('x'))
	if got := fieldAt(in); !strings.HasPrefix(got, "endhome x|") {
		t.Fatalf("a space and alt with another letter type as before: %s", got)
	}
}

// A key shows as dots, the cursor among them where it is; a word move
// goes to the start or the end, so it tells nothing of the key.
func TestMaskedFieldCursor(t *testing.T) {
	m := memoryModel(t)
	openField(m, "", true)
	typeIn(m, "sk-live-123")
	in := m.input
	sendKeys(m, keyOf(tea.KeyLeft), keyOf(tea.KeyLeft), keyOf(tea.KeyLeft))
	if got := fieldAt(in); got != "sk-live-|123" {
		t.Fatalf("%s", got)
	}
	if v := ansi.Strip(m.viewInput()); !strings.Contains(v, "› "+strings.Repeat("•", 11)+" ") || strings.Contains(v, "sk-") || strings.Contains(v, "█") {
		t.Fatalf("the key shows as dots with the cursor among them:\n%s", v)
	}
	m.Update(keyOf(tea.KeyCtrlLeft))
	if got := fieldAt(in); got != "|sk-live-123" {
		t.Fatalf("a word back in a key: %s", got)
	}
	m.Update(altRune('f'))
	if got := fieldAt(in); got != "sk-live-123|" {
		t.Fatalf("a word on in a key: %s", got)
	}
	if v := ansi.Strip(m.viewInput()); !strings.Contains(v, "› "+strings.Repeat("•", 11)+"█") {
		t.Fatalf("at the end the cursor is the block after the dots:\n%s", v)
	}
	in.moveTo(3)
	m.Update(keyOf(tea.KeyCtrlW))
	if got := fieldAt(in); got != "|live-123" {
		t.Fatalf("ctrl+w in a key cuts to the start: %s", got)
	}
}

// The cursor is drawn where it is: the character it is on in reverse, or
// a block after the text. The row keeps its width either way.
func TestFieldCursorIsDrawnWhereItIs(t *testing.T) {
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	m := memoryModel(t)
	openField(m, "kyro.skynest.uk", false)
	row := func() string {
		for _, l := range strings.Split(m.viewInput(), "\n") {
			if strings.Contains(ansi.Strip(l), "› ") {
				return l
			}
		}
		t.Fatal("no field row")
		return ""
	}
	end := row()
	if !strings.Contains(ansi.Strip(end), "› kyro.skynest.uk█") {
		t.Fatalf("at the end: %q", ansi.Strip(end))
	}
	m.input.moveTo(5)
	mid := row()
	if s := ansi.Strip(mid); !strings.Contains(s, "› kyro.skynest.uk ") || strings.Contains(s, "█") {
		t.Fatalf("in the middle: %q", s)
	}
	if !strings.Contains(mid, "\x1b[7ms") {
		t.Fatalf("the character under the cursor is drawn in reverse: %q", mid)
	}
	if ansi.StringWidth(mid) != ansi.StringWidth(end) {
		t.Fatalf("the row is %d cells, at the end %d", ansi.StringWidth(mid), ansi.StringWidth(end))
	}
}

// Enter saves and Esc cancels, as before, wherever the cursor is.
func TestFieldEnterAndEscAsBefore(t *testing.T) {
	m := memoryModel(t)
	got := openField(m, "  name  ", false)
	m.input.moveTo(1)
	m.Update(keyOf(tea.KeyEnter))
	if *got != "name" || m.input != nil {
		t.Fatalf("enter: %q", *got)
	}
	got = openField(m, "draft", false)
	m.input.moveTo(2)
	m.keyInput(keyOf(tea.KeyEsc))
	if *got != "(not saved)" || m.input != nil {
		t.Fatalf("esc: %q", *got)
	}
}

// A field whose hint says its keys shows them once, not a second time
// under the field; one whose hint does not gets the plain keys line.
func TestFieldKeysSaidOnce(t *testing.T) {
	m := memoryModel(t)
	m.input = &inputState{label: "Add skills from a link", hint: "a link · enter adds · esc cancels"}
	if v := ansi.Strip(m.viewInput()); strings.Count(v, "enter") != 1 || strings.Contains(v, "enter save") {
		t.Fatalf("two key hints:\n%s", v)
	}
	m.input = &inputState{label: "A name", hint: "a short name"}
	if v := ansi.Strip(m.viewInput()); !strings.Contains(v, "enter save · esc cancel") {
		t.Fatalf("no key hint:\n%s", v)
	}
}
