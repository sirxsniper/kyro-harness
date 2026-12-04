package tui

import (
	"os"
	"regexp"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func undoKey(m *model) { m.Update(tea.KeyMsg{Type: tea.KeyCtrlZ}) }
func redoKey(m *model) { m.Update(tea.KeyMsg{Type: tea.KeyCtrlCloseBracket}) }
func yankKey(m *model) { m.Update(tea.KeyMsg{Type: tea.KeyCtrlY}) }

// Typing is taken back a word at a time, the space before a word with it,
// and done again in the same steps.
func TestUndoTakesTypingBackAWordAtATime(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "fix the login")
	for _, want := range []string{"fix the", "fix", ""} {
		undoKey(m)
		if got := m.ta.Value(); got != want {
			t.Fatalf("after undo the box holds %q, want %q", got, want)
		}
	}
	undoKey(m) // nothing more to take back
	if m.ta.Value() != "" {
		t.Fatalf("an undo past the start changed the box: %q", m.ta.Value())
	}
	for _, want := range []string{"fix", "fix the", "fix the login"} {
		redoKey(m)
		if got := m.ta.Value(); got != want {
			t.Fatalf("after redo the box holds %q, want %q", got, want)
		}
	}
	if m.cursorOffset() != len("fix the login") {
		t.Fatalf("the cursor is at %d after redo, want the end", m.cursorOffset())
	}
}

// ctrl+_ (ctrl+- or ctrl+/ in most terminals) undoes too.
func TestCtrlUnderscoreUndoes(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "hello")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlUnderscore})
	if m.ta.Value() != "" {
		t.Fatalf("ctrl+_ left %q", m.ta.Value())
	}
}

// A paragraph wiped with ctrl+u comes back with undo, and ctrl+y puts the
// cut text back at the cursor.
func TestCtrlUComesBackWithUndoAndYank(t *testing.T) {
	m := memoryModel(t)
	text := "a long and careful prompt about the release notes"
	typeIn(m, text)
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	if m.ta.Value() != "" {
		t.Fatalf("ctrl+u left %q", m.ta.Value())
	}
	undoKey(m)
	if m.ta.Value() != text || m.cursorOffset() != len(text) {
		t.Fatalf("undo gave %q, cursor %d", m.ta.Value(), m.cursorOffset())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	typeIn(m, "Now: ")
	yankKey(m)
	if got := m.ta.Value(); got != "Now: "+text {
		t.Fatalf("yank gave %q", got)
	}
	undoKey(m) // the yank is one change
	if got := m.ta.Value(); got != "Now: " {
		t.Fatalf("undoing the yank gave %q", got)
	}
}

// Words cut one after another with ctrl+w are kept together, in order;
// ctrl+k after the cursor too.
func TestCutsInARowAreKeptTogether(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "one two three")
	for range 2 {
		m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	}
	if m.ta.Value() != "one " {
		t.Fatalf("two ctrl+w left %q", m.ta.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	yankKey(m)
	if got := m.ta.Value(); got != "one two three" {
		t.Fatalf("yank after two ctrl+w gave %q", got)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlK})
	if m.ta.Value() != "" {
		t.Fatalf("ctrl+k left %q", m.ta.Value())
	}
	yankKey(m)
	if got := m.ta.Value(); got != "one two three" {
		t.Fatalf("yank after ctrl+k gave %q", got)
	}
}

// A run of backspaces is one change, and a paste is one change.
func TestBackspacesAndPastesAreOneChangeEach(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "keep this")
	for range 4 {
		m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	undoKey(m)
	if m.ta.Value() != "keep this" {
		t.Fatalf("undoing four backspaces gave %q", m.ta.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" and that"), Paste: true})
	if m.ta.Value() != "keep this and that" {
		t.Fatalf("the paste gave %q", m.ta.Value())
	}
	undoKey(m)
	if m.ta.Value() != "keep this" {
		t.Fatalf("undoing the paste gave %q", m.ta.Value())
	}
	redoKey(m)
	if m.ta.Value() != "keep this and that" {
		t.Fatalf("redoing the paste gave %q", m.ta.Value())
	}
	// A new change after an undo ends what redo could do.
	undoKey(m)
	typeIn(m, "!")
	redoKey(m)
	if m.ta.Value() != "keep this!" {
		t.Fatalf("redo after a new change gave %q", m.ta.Value())
	}
}

// What ctrl+c cleared comes back with undo too.
func TestUndoBringsBackWhatCtrlCCleared(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "draft")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.ta.Value() != "" {
		t.Fatalf("ctrl+c left %q", m.ta.Value())
	}
	undoKey(m)
	if m.ta.Value() != "draft" {
		t.Fatalf("undo after ctrl+c gave %q", m.ta.Value())
	}
}

// A message sent is gone from the undo: the box starts again.
func TestSendingStartsTheUndoAgain(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "/help")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.ta.Value() != "" {
		t.Fatalf("the box holds %q after sending", m.ta.Value())
	}
	undoKey(m)
	if m.ta.Value() != "" {
		t.Fatalf("undo after sending brought back %q", m.ta.Value())
	}
	typeIn(m, "x")
	m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	yankKey(m) // nothing cut yet
	if m.ta.Value() != "" {
		t.Fatalf("yank with nothing cut gave %q", m.ta.Value())
	}
}

// What the editor writes in is one change undo takes back.
func TestUndoTakesBackTheEditorsText(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "short")
	f, err := os.CreateTemp(t.TempDir(), "msg-*.md")
	if err != nil {
		t.Fatal(err)
	}
	f.WriteString("a much longer message\nwritten in the editor\n")
	f.Close()
	m.editorRead(editorDoneMsg{path: f.Name()})
	if m.ta.Value() != "a much longer message\nwritten in the editor" {
		t.Fatalf("the editor's text: %q", m.ta.Value())
	}
	undoKey(m)
	if m.ta.Value() != "short" {
		t.Fatalf("undo after the editor gave %q", m.ta.Value())
	}
}

// The keys can be bound to others, like every action, and are listed in
// /hotkeys and /help.
func TestUndoKeysAreRebindableAndListed(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.MkdirAll(config.Path(), 0o700)
	os.WriteFile(keysFile(), []byte(`{"undo_input": "alt+z", "redo_input": "alt+r", "yank": "alt+y"}`), 0o600)
	m := memoryModel(t)
	typeIn(m, "one two")
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}, Alt: true})
	if m.ta.Value() != "one" {
		t.Fatalf("alt+z gave %q", m.ta.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}, Alt: true})
	if m.ta.Value() != "one two" {
		t.Fatalf("alt+r gave %q", m.ta.Value())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}, Alt: true})
	if m.ta.Value() != "one two" {
		t.Fatalf("alt+y gave %q", m.ta.Value())
	}
	undoKey(m) // the action's own key keeps working
	if m.ta.Value() != "one " {
		t.Fatalf("ctrl+z gave %q", m.ta.Value())
	}

	m.cmdHotkeys()
	keys := ansi.Strip(m.printed[len(m.printed)-1](120))
	flat := strings.Join(strings.Fields(keys), " ")
	for _, want := range []string{"undo_input alt+z (and ctrl+z, ctrl+_)", "redo_input alt+r (and ctrl+])", "yank alt+y (and ctrl+y) put back the text last cut"} {
		if !strings.Contains(flat, want) {
			t.Errorf("/hotkeys leaves out %q:\n%s", want, keys)
		}
	}
	m.keys, m.userKeys = keyMap{}, map[string]string{}
	m.cmdHotkeys()
	if keys := ansi.Strip(m.printed[len(m.printed)-1](120)); !strings.Contains(keys, "ctrl+z, ctrl+_") {
		t.Errorf("/hotkeys leaves out ctrl+_:\n%s", keys)
	}
	help := ansi.Strip(m.helpBlock()(120))
	if !strings.Contains(help, "ctrl+z / ctrl+]") || !strings.Contains(help, "ctrl+y") {
		t.Errorf("/help leaves out the undo keys:\n%s", help)
	}
}

// A cut is read at the cursor, so ctrl+y puts back what was cut even when
// the text after it starts the same: one of a doubled word taken out with
// the cursor between the two.
func TestYankGivesBackWhatWasCutBeforeTheSameWord(t *testing.T) {
	m := memoryModel(t)
	typeIn(m, "test test")
	for range 4 {
		m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	if m.ta.Value() != "test" || m.edits.cut != "test " {
		t.Fatalf("ctrl+w left %q and kept %q, want %q and %q", m.ta.Value(), m.edits.cut, "test", "test ")
	}
	yankKey(m)
	if got := m.ta.Value(); got != "test test" {
		t.Fatalf("yank gave %q", got)
	}

	m = memoryModel(t)
	typeIn(m, "fix fix the bug")
	for range len("fix the bug") {
		m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlU})
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	yankKey(m)
	if got := m.ta.Value(); got != "fix the bugfix " {
		t.Fatalf("ctrl+u, end, yank gave %q", got)
	}

	m = memoryModel(t)
	typeIn(m, "the the end")
	m.Update(tea.KeyMsg{Type: tea.KeyHome})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}, Alt: true})
	if m.ta.Value() != " the end" || m.edits.cut != "the" {
		t.Fatalf("alt+d left %q and kept %q", m.ta.Value(), m.edits.cut)
	}
}

// The README's example of keybindings.json binds no key the box or another
// action already has, so following it keeps ctrl+y's yank.
func TestReadmeKeysExampleKeepsTheDefaultKeys(t *testing.T) {
	b, err := os.ReadFile("../../README.md")
	if err != nil {
		t.Fatal(err)
	}
	ex := regexp.MustCompile("keybindings\\.json`, for example `(\\{[^`]*\\})`").FindSubmatch(b)
	if ex == nil {
		t.Fatal("no keybindings.json example in the README")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	os.MkdirAll(config.Path(), 0o700)
	os.WriteFile(keysFile(), ex[1], 0o600)
	km, user, problems := loadKeys()
	if len(problems) > 0 || len(user) == 0 {
		t.Fatalf("the example %s: %v", ex[1], problems)
	}
	for name, k := range user {
		for _, a := range keyActions {
			if a.name != name && (a.def == k || a.name == "undo_input" && k == keyUndoAlt) {
				t.Errorf("the example binds %s to %s, %s's own key", name, k, a.name)
			}
		}
	}
	m := memoryModel(t)
	m.keys, m.userKeys = km, user
	typeIn(m, "one two")
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlW})
	yankKey(m)
	if got := m.ta.Value(); got != "one two" {
		t.Fatalf("with the README's keys, ctrl+w then ctrl+y gave %q", got)
	}
}
