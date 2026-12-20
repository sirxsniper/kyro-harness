package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Keys can be changed in ~/.kyro/keybindings.json: {"editor": "ctrl+e"}.
// A key bound to an action does what the action's own key does; the
// action's own key keeps working too. /hotkeys lists them.

// keyAction is one action a key can be bound to.
type keyAction struct {
	name, def, what string
}

var keyActions = []keyAction{
	{"newline", "alt+enter", "a new line in the message"},
	{"editor", "ctrl+g", "write the message in your own editor"},
	{"thinking", "ctrl+t", "show or hide the last thinking in full"},
	{"output", "ctrl+o", "tool outputs in full (newest first; ← → for others)"},
	{"redraw", "ctrl+l", "redraw the whole screen at once"},
	{"mode", "shift+tab", "cycle Ask, Auto and Bypass"},
	{"paste_image", "ctrl+v", "attach a picture from the clipboard, or paste its text"},
	{"take_back", "alt+up", "take back what Kyro has not read yet"},
	{"stop", "esc", "stop Kyro"},
	{"answer_now", answerNowKey, "while the reply thinks on a Kyro console: answer now"},
	{"history_search", "ctrl+r", "search the messages you sent"},
	{"prev_message", "ctrl+up", "your earlier message (full window)"},
	{"next_message", "ctrl+down", "your later message (full window)"},
	{"undo_input", keyUndo, "undo the last change to the message"},
	{"redo_input", keyRedo, "redo what undo took back"},
	{"yank", keyYank, "put back the text last cut"},
	{"copy_reply", "", "copy the last reply"},
}

// keyMap is the user's bindings: the key pressed to the action's own key
// (or "action:<name>" for an action with no key of its own).
type keyMap map[string]string

func keysFile() string { return config.Path("keybindings.json") }

// loadKeys reads the user's bindings; problems are said, never fatal.
func loadKeys() (keyMap, map[string]string, []string) {
	km := keyMap{}
	user := map[string]string{}
	b, err := os.ReadFile(keysFile())
	if err != nil {
		return km, user, nil
	}
	var raw map[string]string
	if err := json.Unmarshal(b, &raw); err != nil {
		return km, user, []string{"keybindings.json is not valid JSON: " + err.Error()}
	}
	var problems []string
	for name, k := range raw {
		k = strings.ToLower(strings.TrimSpace(k))
		var act *keyAction
		for i := range keyActions {
			if keyActions[i].name == name {
				act = &keyActions[i]
			}
		}
		switch {
		case act == nil:
			problems = append(problems, fmt.Sprintf("keybindings.json: no action named %q (/hotkeys lists them)", name))
			continue
		case k == "" || k == "enter" || k == "ctrl+c":
			problems = append(problems, fmt.Sprintf("keybindings.json: %s cannot be bound to %q", name, k))
			continue
		}
		user[name] = k
		if act.def == "" {
			km[k] = "action:" + name
		} else if k != act.def {
			km[k] = act.def
		}
	}
	return km, user, problems
}

// pasteKeyOS is the system the keys are for. On Windows alt+v attaches a
// picture too: Windows Terminal and VS Code keep ctrl+v for their own paste.
var pasteKeyOS = runtime.GOOS

// resolve is the key the handlers see for a key pressed.
func (km keyMap) resolve(k string) string {
	if to, ok := km[k]; ok {
		return to
	}
	if k == "alt+v" && pasteKeyOS == "windows" {
		return "ctrl+v"
	}
	return k
}

// newlineBinding is the textarea's new-line keys, with the user's own.
func newlineBinding(user map[string]string) key.Binding {
	keys := []string{"alt+enter", "ctrl+j"}
	if k := user["newline"]; k != "" {
		keys = append(keys, k)
	}
	return key.NewBinding(key.WithKeys(keys...))
}

// cmdHotkeys lists every action, its key and what it does, each in one
// column for every row. A key too wide for its column has what it does on
// the row under it, as /help does, and what it does goes on under itself at
// its column when it is too long for the window.
func (m *model) cmdHotkeys() tea.Cmd {
	where, example := "  · change them in "+keysFile()+",", ` for example {"editor": "ctrl+e"}`
	// The keys start after the longest name; the meanings 24 columns on,
	// so on an 80-column window they keep 38 columns and the Mac note fits
	// whole.
	const keyW = 24
	nameW := 0
	for _, a := range keyActions {
		nameW = max(nameW, len(a.name))
	}
	col := 2 + nameW + 1 + keyW
	type row struct{ above, lead, what, note string } // above: a wide key's own row
	var rows []row
	for _, a := range keyActions {
		k, what, note := a.def, a.what, ""
		if a.name == "newline" {
			k, what, note = newlineHere()
		}
		if a.name == "undo_input" {
			k += ", " + keyUndoAlt
		}
		if u := m.userKeys[a.name]; u != "" {
			if k != "" {
				u += sDim.Render(" (and " + k + ")")
			}
			k = u
		}
		if a.name == "paste_image" && m.keys.resolve("alt+v") == "ctrl+v" && m.userKeys[a.name] == "" {
			k += ", alt+v"
		}
		if k == "" {
			k = sDim.Render("none")
		}
		r := row{lead: fmt.Sprintf("  %-*s %s", nameW, a.name, k), what: what, note: note}
		if kw := cellWidth(k); kw+2 <= keyW { // by what shows, colours aside
			r.lead += strings.Repeat(" ", keyW-kw)
		} else {
			r.above, r.lead = r.lead, strings.Repeat(" ", col)
		}
		rows = append(rows, r)
	}
	dim := func(s string) string { return sDim.Render(s) }
	return m.emit(func(w int) string {
		var b strings.Builder
		b.WriteString("  " + sBold.Render("Keys") + sDim.Render(where))
		if 6+cellWidth(where+example) > w { // the example whole on a row of its own, under "change"
			b.WriteString("\n         ")
		}
		b.WriteString(sDim.Render(example) + "\n")
		for _, r := range rows {
			if r.above != "" {
				b.WriteString(r.above + "\n")
			}
			hangRows(&b, r.lead, col, r.what, w, dim)
			if r.note != "" { // a row of its own under what, never left to the end of a long one
				hangRows(&b, strings.Repeat(" ", col), col, r.note, w, dim)
			}
		}
		return b.String()
	})
}
