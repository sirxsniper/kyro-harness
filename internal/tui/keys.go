package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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
	{"output", "ctrl+o", "the last tool output in full"},
	{"redraw", "ctrl+l", "redraw the screen"},
	{"mode", "shift+tab", "cycle Ask, Auto and Bypass"},
	{"paste_image", "ctrl+v", "attach a picture from the clipboard"},
	{"take_back", "alt+up", "take back what Kyro has not read yet"},
	{"stop", "esc", "stop Kyro"},
	{"history_search", "ctrl+r", "search the messages you sent"},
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

// resolve is the key the handlers see for a key pressed.
func (km keyMap) resolve(k string) string {
	if to, ok := km[k]; ok {
		return to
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

// cmdHotkeys lists every action, its key and what it does.
func (m *model) cmdHotkeys() tea.Cmd {
	var b strings.Builder
	b.WriteString("  " + sBold.Render("Keys") + sDim.Render("  · change them in "+keysFile()+`, for example {"editor": "ctrl+e"}`) + "\n")
	for _, a := range keyActions {
		k := a.def
		if u := m.userKeys[a.name]; u != "" {
			k = u
			if a.def != "" {
				k += sDim.Render(" (and " + a.def + ")")
			}
		}
		if k == "" {
			k = sDim.Render("none")
		}
		pad := strings.Repeat(" ", max(26-lipgloss.Width(k), 1)) // by what shows, colours aside
		fmt.Fprintf(&b, "  %-12s %s%s%s\n", a.name, k, pad, sDim.Render(a.what))
	}
	return m.emit(static(b.String()))
}
