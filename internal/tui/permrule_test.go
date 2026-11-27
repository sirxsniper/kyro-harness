package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// The rule in "don't ask again" is drawn as code, without its backticks,
// on a plain row and on the selected one, whose band and bold hold after
// the code as well.
func TestDontAskAgainDrawsTheRuleAsCode(t *testing.T) {
	withProfile(t, termenv.TrueColor, true)
	for _, sz := range [][2]int{{160, 45}, {120, 40}, {100, 30}, {80, 24}} {
		m := fullModel(t, sz[0], sz[1])
		req := shellReq("git push")
		req.Remember = "`git push`"
		askPerm(m, req)
		row := func() string {
			for _, r := range strings.Split(m.View(), "\n") {
				if strings.Contains(ansi.Strip(r), "don't ask again") {
					return r
				}
			}
			return ""
		}
		plain := ansi.Strip(row())
		if !strings.Contains(plain, "2  Yes, and don't ask again for git push in this project") || strings.Contains(plain, "`") {
			t.Fatalf("%dx%d: %q", sz[0], sz[1], plain)
		}
		if !hasRGB(row(), "#5ED3E0") {
			t.Fatalf("%dx%d: the rule is drawn in the code colour: %q", sz[0], sz[1], row())
		}
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("j")})
		sel := row()
		_, after, ok := strings.Cut(sel, "git push")
		if !ok || !strings.Contains(ansi.Strip(sel), glyphSel+" 2  Yes, and don't ask again for git push in this project") {
			t.Fatalf("%dx%d selected: %q", sz[0], sz[1], ansi.Strip(sel))
		}
		rest, _, _ := strings.Cut(after, " in this project")
		if !hasRGB(rest, "#16274A") || !strings.Contains(rest, "1m") && !strings.Contains(rest, "[1;") {
			t.Fatalf("%dx%d selected: the band and the bold hold after the code: %q", sz[0], sz[1], rest)
		}
	}
}
