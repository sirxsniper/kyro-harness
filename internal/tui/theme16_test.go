package tui

import (
	"regexp"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var re16 = regexp.MustCompile(`\x1b\[(?:\d+;)*(3[0-7]|9[0-7])m`)

// On a 16-colour terminal, light or dark, only the bad role is red: a
// change that went through (Edit and Write are orange) never reads as a
// failure, in any built-in theme.
func TestOnlyFailuresAreRedIn16Colours(t *testing.T) {
	for _, th := range builtinThemes {
		for _, dark := range []bool{false, true} {
			applyTheme(th)
			withProfile(t, termenv.ANSI, dark)
			for _, r := range themeRoles {
				if r.name == "bad" {
					continue
				}
				for _, side := range []lipgloss.CompleteColor{r.c.Light, r.c.Dark} {
					if side.ANSI == "1" || side.ANSI == "9" {
						t.Errorf("%s: %s is red on 16 colours", th.Name, r.name)
					}
				}
			}
			icon, col := toolLook("edit")
			out := lipgloss.NewStyle().Foreground(col).Render(icon)
			if m := re16.FindStringSubmatch(out); m == nil || m[1] == "31" || m[1] == "91" {
				t.Errorf("%s dark=%v: the Edit mark is %q", th.Name, dark, out)
			}
		}
	}
}
