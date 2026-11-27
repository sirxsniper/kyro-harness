package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

func fakeGetenv(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestDetectProfile(t *testing.T) {
	noTmux := func() string { t.Error("tmux asked outside tmux"); return "" }
	cases := []struct {
		name string
		vars map[string]string
		env  termenv.Profile
		tmux func() string
		want termenv.Profile
		why  string
	}{
		{"COLORTERM", map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor"}, termenv.TrueColor, noTmux, termenv.TrueColor, "true colour (COLORTERM=truecolor)"},
		{"ssh", map[string]string{"TERM": "xterm-256color"}, termenv.ANSI256, noTmux, termenv.ANSI256, "256 colours (TERM=xterm-256color, no COLORTERM)"},
		{"iTerm2 over ssh", map[string]string{"TERM": "xterm-256color", "LC_TERMINAL": "iTerm2"}, termenv.ANSI256, noTmux, termenv.TrueColor, "true colour (LC_TERMINAL=iTerm2)"},
		{"tmux with RGB", map[string]string{"TERM": "tmux-256color", "TMUX": "/tmp/tmux-1/default,1,0"}, termenv.ANSI256, func() string { return "256,RGB,title" }, termenv.TrueColor, "true colour (tmux reports RGB)"},
		{"tmux without", map[string]string{"TERM": "screen", "TMUX": "/tmp/tmux-1/default,1,0"}, termenv.Ascii, func() string { return "256,title" }, termenv.ANSI256, "256 colours (inside tmux, which does not report RGB)"},
		{"plain xterm", map[string]string{"TERM": "xterm"}, termenv.ANSI, noTmux, termenv.ANSI256, "256 colours (TERM=xterm, no COLORTERM)"},
		{"screen", map[string]string{"TERM": "screen"}, termenv.Ascii, noTmux, termenv.ANSI256, "256 colours (TERM=screen, no COLORTERM)"},
		{"linux console", map[string]string{"TERM": "linux"}, termenv.ANSI, noTmux, termenv.ANSI, "16 colours (TERM=linux, no COLORTERM)"},
		{"NO_COLOR", map[string]string{"TERM": "xterm-256color", "NO_COLOR": "1"}, termenv.Ascii, noTmux, termenv.Ascii, "no colour (NO_COLOR is set)"},
		{"kitty", map[string]string{"TERM": "xterm-kitty"}, termenv.TrueColor, noTmux, termenv.TrueColor, "true colour (TERM=xterm-kitty)"},
	}
	for _, c := range cases {
		p, why := detectProfile(fakeGetenv(c.vars), c.env, c.tmux)
		if p != c.want || why != c.why {
			t.Errorf("%s: got %v %q, want %v %q", c.name, p, why, c.want, c.why)
		}
	}
}

func TestColourSettingWins(t *testing.T) {
	auto := func() (termenv.Profile, string) {
		return termenv.ANSI256, "256 colours (TERM=xterm-256color, no COLORTERM)"
	}
	none := fakeGetenv(nil)
	if p, why := colourProfile("truecolor", none, true, auto); p != termenv.TrueColor || why != "true colour (/settings → Colours)" {
		t.Errorf("setting: %v %q", p, why)
	}
	if p, _ := colourProfile("256", fakeGetenv(map[string]string{"KYRO_COLOURS": "truecolor"}), true, auto); p != termenv.TrueColor {
		t.Errorf("KYRO_COLOURS should win over the setting: %v", p)
	}
	if p, why := colourProfile("auto", fakeGetenv(map[string]string{"KYRO_COLOURS": "256"}), true, auto); p != termenv.ANSI256 || why != "256 colours (KYRO_COLOURS=256)" {
		t.Errorf("KYRO_COLOURS: %v %q", p, why)
	}
	if p, why := colourProfile("", none, true, auto); p != termenv.ANSI256 || !strings.Contains(why, "TERM=xterm-256color") {
		t.Errorf("auto: %v %q", p, why)
	}
	if p, why := colourProfile("", none, false, auto); p != termenv.EnvColorProfile() || !strings.Contains(why, "not a terminal") {
		t.Errorf("not a terminal: %v %q", p, why)
	}
}

func TestSetColourModeAtRunTime(t *testing.T) {
	useKyro(t)
	t.Setenv("KYRO_HOME", t.TempDir())
	t.Setenv("KYRO_COLOURS", "")
	was := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(was); buildStyles() })
	setColourMode("256")
	if lipgloss.ColorProfile() != termenv.ANSI256 || !strings.Contains(sAccent.Render("x"), "38;5;") {
		t.Fatalf("256 was not applied: %v %q", lipgloss.ColorProfile(), sAccent.Render("x"))
	}
	if why, full := TerminalColours(); full || why != "256 colours (/settings → Colours)" {
		t.Errorf("doctor line: %q %v", why, full)
	}
	setColourMode("truecolor")
	if why, full := TerminalColours(); !full || !strings.Contains(why, "true colour") {
		t.Errorf("true colour: %q %v", why, full)
	}
}
