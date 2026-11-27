package tui

import (
	"strings"
	"testing"

	"github.com/muesli/termenv"
)

// The diff bands colour only the background, so the code on them keeps the
// colour it is drawn in; the user's band is plain text, not bold.
func TestBandStyles(t *testing.T) {
	withProfile(t, termenv.TrueColor, true)
	for name, s := range map[string]string{"added": sAdd.Render("x"), "removed": sDel.Render("x")} {
		if strings.Contains(s, "38;") || !strings.Contains(s, "48;2;") {
			t.Errorf("%s band: %q", name, s)
		}
	}
	u := sUser.Render("x")
	if !hasRGB(u, "#12203D") || !hasRGB(u, "#E3E8F2") || strings.Contains(u, "[1;") || strings.Contains(u, ";1;") || strings.Contains(u, "[1m") {
		t.Errorf("user band: %q", u)
	}
}
