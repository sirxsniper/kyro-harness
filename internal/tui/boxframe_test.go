package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The question, permission and picker boxes span columns 1 to w-2, as the
// rest of the frame does, also in a window of 40 columns.
func TestBoxesShareTheFrameEdges(t *testing.T) {
	for _, w := range []int{160, 80, 44, 42, 40} {
		m := fullModel(t, w, 45)
		check := func(what, box string) {
			t.Helper()
			for i, row := range strings.Split(ansi.Strip(box), "\n") {
				first := len(row) - len(strings.TrimLeft(row, " "))
				last := ansi.StringWidth(strings.TrimRight(row, " ")) - 1
				if first != 1 || last != w-2 {
					t.Fatalf("%d wide, %s row %d spans %d to %d, want 1 to %d:\n%s", w, what, i, first, last, w-2, ansi.Strip(box))
				}
			}
		}
		askPerm(m, agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}})
		check("permission", m.viewPermission())
		m.perm = nil
		m.ask = newAsk(tools.Question{Text: "Which way?", Options: []string{"A", "B"}, Recommended: 0}, make(chan string, 1))
		check("ask", m.viewAsk())
		m.ask = nil
		m.cmdConfig()
		check("picker", m.viewPicker())
		m.pick = nil
		m.input = &inputState{label: "Status line command"}
		check("input", m.viewInput())
	}
}

// In a narrow window the permission box's Undo rows wrap under their
// text, never back to the box's edge.
func TestNarrowPermissionBoxWrapsUndoUnderItsText(t *testing.T) {
	const undo = "what is sent off this machine cannot be undone from here"
	for _, w := range []int{40, 41, 42, 44, 60} {
		m := fullModel(t, w, 30)
		askPerm(m, agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"},
			Verdict: permission.Verdict{Decision: permission.AskUser, Category: permission.CatLeave, Reason: "sends something off this machine"}})
		v := ansi.Strip(m.viewPermission())
		rows := strings.Split(v, "\n")
		// body is a row's text inside the border and the padding, and col
		// the column it starts at.
		body := func(row string) (col int, text string) {
			text = strings.Trim(strings.TrimSpace(row), "│")
			text = strings.TrimSpace(text)
			if text == "" {
				return -1, ""
			}
			return ansi.StringWidth(row[:strings.Index(row, text)]), text
		}
		at := -1
		for i, row := range rows {
			if _, text := body(row); strings.HasPrefix(text, "Undo ") {
				at = i
				break
			}
		}
		if at < 0 {
			t.Fatalf("%d wide: no Undo row:\n%s", w, v)
		}
		_, first := body(rows[at])
		first = strings.TrimSpace(strings.TrimPrefix(first, "Undo"))
		col := ansi.StringWidth(rows[at][:strings.Index(rows[at], first)])
		words := []string{first}
		for _, row := range rows[at+1:] {
			c, text := body(row)
			if text == "" {
				break
			}
			if c != col {
				t.Fatalf("%d wide: an Undo row starts at column %d, not %d under the text:\n%s", w, c, col, v)
			}
			words = append(words, text)
		}
		if got := strings.Join(words, " "); got != undo {
			t.Fatalf("%d wide: the Undo rows read %q:\n%s", w, got, v)
		}
	}
}

// In a narrow window the picker's keys stay on one row and end with what
// Esc does.
func TestNarrowPickerKeepsItsKeysOnOneRow(t *testing.T) {
	for _, w := range []int{40, 42, 80} {
		m := fullModel(t, w, 45)
		m.cmdConfig()
		v := ansi.Strip(m.viewPicker())
		rows := strings.Split(v, "\n")
		var last string
		for _, row := range rows {
			if text := strings.TrimSpace(strings.Trim(strings.TrimSpace(row), "│")); text != "" && !strings.HasPrefix(text, "╭") && !strings.HasPrefix(text, "╰") {
				last = text
			}
		}
		if !strings.HasPrefix(last, "↑↓ choose · ") && !strings.HasPrefix(last, "enter select · ") || !strings.HasSuffix(last, " · esc close") {
			t.Fatalf("%d wide: the picker's keys are one row ending with what Esc does:\n%s", w, v)
		}
	}
}

// In a narrow window the question box's keys end with what Esc does, whole:
// the key that picks by number goes first.
func TestNarrowQuestionBoxKeepsEsc(t *testing.T) {
	for _, sc := range []struct {
		w    int
		want string
	}{{40, "enter confirm · esc skip"}, {42, "enter confirm · esc skip"}, {44, "1-3 pick · enter confirm · esc skip"}, {80, "↑↓ choose · 1-3 pick · enter confirm · esc skip"}} {
		m := fullModel(t, sc.w, 45)
		m.ask = newAsk(tools.Question{Text: "Which way?", Options: []string{"A", "B"}, Recommended: 0}, make(chan string, 1))
		v := ansi.Strip(m.viewAsk())
		if !endsARow(v, sc.want) || strings.Contains(v, "…") {
			t.Fatalf("%d wide: the keys row is %q:\n%s", sc.w, sc.want, v)
		}
	}
}
