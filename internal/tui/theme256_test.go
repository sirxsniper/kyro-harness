package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// withProfile draws with profile p on a dark or light terminal until the
// test ends, then puts the profile, the background and the kyro theme back.
func withProfile(t *testing.T, p termenv.Profile, dark bool) {
	t.Helper()
	profile, wasDark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(p)
	lipgloss.SetHasDarkBackground(dark)
	buildStyles()
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(wasDark)
		applyTheme(builtinThemes[0])
	})
}

var re256 = regexp.MustCompile(`([34])8;5;(\d+)`)

// indices are the 256-colour indices s sets, foreground ("3") or
// background ("4").
func indices(s, side string) []int {
	var out []int
	for _, m := range re256.FindAllStringSubmatch(s, -1) {
		if m[1] == side {
			n, _ := strconv.Atoi(m[2])
			out = append(out, n)
		}
	}
	return out
}

// bgIndex is the background index a colour renders as.
func bgIndex(t *testing.T, c lipgloss.TerminalColor) int {
	t.Helper()
	got := indices(lipgloss.NewStyle().Background(c).Render("x"), "4")
	if len(got) != 1 {
		t.Fatalf("no 256-colour background in %q", lipgloss.NewStyle().Background(c).Render("x"))
	}
	return got[0]
}

var backgroundRoles = []string{"user_bg", "selection_bg", "info_bg", "warn_bg", "panel_bg", "code_bg",
	"diff_add_bg", "diff_remove_bg", "full_bg", "auto_bg", "ask_bg"}

func roleColour(name string) *lipgloss.CompleteAdaptiveColor {
	for _, r := range themeRoles {
		if r.name == name {
			return r.c
		}
	}
	return nil
}

// eachShade runs f for every built-in theme on a dark and a light terminal
// with 256 colours.
func eachShade(t *testing.T, f func(t *testing.T, th Theme, dark bool)) {
	for _, th := range builtinThemes {
		for _, dark := range []bool{true, false} {
			name := th.Name + "/light"
			if dark {
				name = th.Name + "/dark"
			}
			t.Run(name, func(t *testing.T) {
				withProfile(t, termenv.ANSI256, dark)
				applyTheme(th)
				f(t, th, dark)
			})
		}
	}
}

func TestTheBandsStayApartIn256Colours(t *testing.T) {
	eachShade(t, func(t *testing.T, th Theme, dark bool) {
		user, sel, panel := bgIndex(t, cUserBG), bgIndex(t, cSelBG), bgIndex(t, cPanelBG)
		if user == sel || user == panel || sel == panel {
			t.Errorf("user_bg %d, selection_bg %d and panel_bg %d must differ", user, sel, panel)
		}
		for _, name := range backgroundRoles {
			n := bgIndex(t, roleColour(name))
			if n == 16 || n == 231 || n == 232 {
				t.Errorf("%s is %d: black or white blocks", name, n)
			}
			if !dark && n == 15 {
				t.Errorf("%s is 15 on a light terminal: it vanishes", name)
			}
		}
	})
}

func TestNoRoleTurnsBlackIn256Colours(t *testing.T) {
	eachShade(t, func(t *testing.T, th Theme, dark bool) {
		for _, r := range themeRoles {
			src := th.Colours[r.name].Light
			if dark {
				src = th.Colours[r.name].Dark
			}
			if n := bgIndex(t, r.c); n == 232 && luminance(src) >= luminance("#0d0d0d") {
				t.Errorf("%s (%s) is 232, darker than it is", r.name, src)
			}
		}
	})
}

func TestUserBandAndBarsIn256Colours(t *testing.T) {
	eachShade(t, func(t *testing.T, th Theme, dark bool) {
		band := renderUser("Add tags to notes", 60)
		if strings.Contains(band, "48;5;17m") || strings.Contains(band, "48;5;17;") {
			t.Errorf("the user band is navy: %q", band)
		}
		if strings.Contains(band, "8;2;") {
			t.Errorf("true colour codes on a 256-colour terminal: %q", band)
		}
		for name, s := range map[string]string{"bar": gradientBar(40, .5, 0), "busy bar": gradientBar(40, .5, 7), "rule": headerRule(80, "")} {
			for _, n := range indices(s, "3") {
				if n == 23 || n == 232 {
					t.Errorf("%s draws %d (teal or black): %q", name, n, s)
				}
			}
			if strings.Contains(s, "8;2;") {
				t.Errorf("%s has true colour codes: %q", name, s)
			}
		}
	})
}

func TestHandPickedIndicesAreUsed(t *testing.T) {
	withProfile(t, termenv.ANSI256, true)
	want := map[*lipgloss.CompleteAdaptiveColor]int{&cText: 254, &cUserBG: 236, &cInfoBG: 17, &cAddBG: 22, &cDelBG: 52, &cAccent: 111}
	for c, n := range want {
		if got := bgIndex(t, *c); got != n {
			t.Errorf("%v: got %d, want %d", *c, got, n)
		}
	}
	lipgloss.SetHasDarkBackground(false)
	if got := bgIndex(t, cDelBG); got != 224 {
		t.Errorf("diff_remove_bg on a light terminal: %d", got)
	}
	// The profile is read when drawing, so one theme serves every terminal.
	lipgloss.SetColorProfile(termenv.TrueColor)
	if got := sAccent.Render("x"); !hasRGB(got, "#1E56F0") {
		t.Errorf("true colour after 256: %q", got)
	}
}

func TestUserThemeGets256Colours(t *testing.T) {
	withProfile(t, termenv.ANSI256, true)
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	dir := filepath.Join(home, "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	body := `{"colours": {"accent": {"light": "#005F73", "dark": "#94D2BD"}, "ok": {"light": "#0F7B55", "dark": "#0A9396", "dark_256": "37"},
		"warn": {"light": "#A15C00", "dark": "#F5B547", "dark_256": "not a number"}, "cyan": {"light": "#0E7490", "dark": "212"}}}`
	if err := os.WriteFile(filepath.Join(dir, "sea.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := setTheme("sea"); err != nil {
		t.Fatal(err)
	}
	// #94D2BD has no index of its own: the nearest the terminal has, not
	// the kyro theme's 111.
	if got := bgIndex(t, cAccent); got != 115 {
		t.Errorf("accent: %d", got)
	}
	if got := bgIndex(t, cOK); got != 37 {
		t.Errorf("a given index: %d", got)
	}
	if got := bgIndex(t, cWarn); got != 215 {
		t.Errorf("a bad index falls back: %d", got)
	}
	if got := bgIndex(t, cCyan); got != 212 {
		t.Errorf("a colour given as an index: %d", got)
	}
	if got := bgIndex(t, cText); got != 254 {
		t.Errorf("a role the theme leaves out keeps kyro's: %d", got)
	}
}

func TestSixteenColours(t *testing.T) {
	for _, dark := range []bool{true, false} {
		withProfile(t, termenv.ANSI, dark)
		if got := sWhite.Render("x"); got != "x" {
			t.Errorf("text should be the terminal's own: %q", got)
		}
		if got := sUser.Render("x"); got != "x" {
			t.Errorf("no band in 16 colours: %q", got)
		}
		blue, red := "[34m", "31"
		if dark {
			blue, red = "[94m", "91"
		}
		if got := sAccent.Render("x"); !strings.Contains(got, blue) {
			t.Errorf("accent is blue, bright on a dark terminal: %q", got)
		}
		if got := sWarn.Render("x"); dark != strings.Contains(got, "[93m") {
			t.Errorf("warn is bright yellow only on a dark terminal: %q", got)
		}
		if got := sDim.Render("x"); !strings.Contains(got, "[90m") {
			t.Errorf("dim is grey: %q", got)
		}
		for name, p := range map[string]string{"ask": pillAsk.Render("ASK"), "auto": pillAuto.Render("AUTO"), "full": pillFull.Render("BYPASS")} {
			if !strings.Contains(p, "7") || strings.Contains(p, "[4") || strings.Contains(p, ";4") {
				t.Errorf("%s pill should be reversed, with no background: %q", name, p)
			}
		}
		if got := pillFull.Render("BYPASS"); !strings.Contains(got, red) {
			t.Errorf("the bypass pill is red: %q", got)
		}
		bar := gradientBar(20, .5, 9)
		if !strings.Contains(bar, blue[1:]+"━") || !strings.Contains(bar, "90m━") {
			t.Errorf("bar: accent then track: %q", bar)
		}
	}
	withProfile(t, termenv.TrueColor, true)
	if got := pillAsk.Render("ASK"); !hasRGB(got, "#1E2A47") {
		t.Errorf("true colour pills are back: %q", got)
	}
}
