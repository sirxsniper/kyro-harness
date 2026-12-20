package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
)

// The reason given with "No, and tell Kyro what to do instead" is a field
// like the others: Left and Home move the cursor and typing goes in there,
// a paste is drawn on one line with no escape sequence reaching the screen,
// and a long reason shows the part around the cursor.
func TestPermissionReasonHasACursor(t *testing.T) {
	m := memoryModel(t)
	reply := make(chan agent.PermissionAnswer, 1)
	m.Update(permMsg{req: agent.PermissionRequest{Tool: "run_shell_command", Summary: "git push", Args: map[string]any{"command": "git push"}, Remember: "`git push`"}, reply: reply})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("3")})
	typeIn(m, "use rebase")
	for range len("rebase") {
		m.Update(keyOf(tea.KeyLeft))
	}
	typeIn(m, "git ")
	m.Update(keyOf(tea.KeyHome))
	typeIn(m, "no, ")
	m.Update(keyOf(tea.KeyEnd))
	m.Update(pasteOf(" then\x1b]0;owned\x07 push"))
	if v := m.View(); strings.Contains(v, "]0;owned") || !strings.Contains(ansi.Strip(v), "› no, use git rebase then push█") {
		t.Fatalf("the reason as drawn:\n%q", ansi.Strip(v))
	}

	long := strings.Repeat("keep going with the tests ", 12)
	m.Update(pasteOf(long))
	m.Update(keyOf(tea.KeyHome))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "› no, use git") || !strings.Contains(v, "…") {
		t.Fatalf("a long reason shows the part with the cursor:\n%s", v)
	}
	m.Update(keyOf(tea.KeyEnd))
	if v := ansi.Strip(m.View()); !strings.Contains(v, "› …") || !strings.Contains(v, "the tests █") {
		t.Fatalf("and its end with the cursor at the end:\n%s", v)
	}
	m.Update(keyOf(tea.KeyEnter))
	select {
	case ans := <-reply:
		if ans.Allow || ans.Reason != "no, use git rebase then push"+long {
			t.Fatalf("answered %+v", ans)
		}
	default:
		t.Fatal("Enter sends the reason")
	}
}
