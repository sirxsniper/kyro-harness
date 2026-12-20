package tui

import (
	"fmt"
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
	"diff_add_bg", "diff_remove_bg", "diff_add_word_bg", "diff_remove_word_bg", "full_bg", "auto_bg", "ask_bg"}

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
		if got := pillFull.Render("BYPASS"); !strings.Contains(got, "33m") || strings.Contains(got, red) {
			t.Errorf("the bypass pill is orange, never red: %q", got)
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

// fgIndex is the foreground index a style draws with, -1 for none.
func fgIndex(t *testing.T, st lipgloss.Style) int {
	t.Helper()
	if got := indices(st.Render("x"), "3"); len(got) > 0 {
		return got[0]
	}
	return -1
}

// run256 is a piece of drawn text and the 256-colour indices it is drawn
// in (-1: the terminal's own).
type run256 struct {
	fg, bg int
	text   string
}

// runs256 splits drawn text into its pieces, each with its colours.
func runs256(s string) []run256 {
	var out []run256
	fg, bg := -1, -1
	for s != "" {
		if strings.HasPrefix(s, "\x1b[") {
			end := strings.IndexByte(s, 'm')
			p := strings.Split(s[2:end], ";")
			for k := 0; k < len(p); k++ {
				switch {
				case p[k] == "" || p[k] == "0":
					fg, bg = -1, -1
				case (p[k] == "38" || p[k] == "48") && k+2 < len(p) && p[k+1] == "5":
					n, _ := strconv.Atoi(p[k+2])
					if p[k] == "38" {
						fg = n
					} else {
						bg = n
					}
					k += 2
				}
			}
			s = s[end+1:]
			continue
		}
		next := strings.Index(s, "\x1b[")
		if next < 0 {
			next = len(s)
		}
		out = append(out, run256{fg, bg, s[:next]})
		s = s[next:]
	}
	return out
}

// On 256 colours a changed line reads in every theme: the code's colours
// on the bands at 3:1 at least (one that cannot is drawn in the text
// colour), the changed words in the text colour on fills set apart from
// the bands, with that text readable on them.
func TestDiffRowsReadIn256Colours(t *testing.T) {
	kinds := []hlKind{hlPlain, hlString, hlNumber, hlKeyword, hlComment, hlAdd, hlDel, hlHunk, hlHead}
	var spans []hlSpan
	var text string
	for k, kind := range kinds {
		w := fmt.Sprintf("w%d", k)
		spans = append(spans, hlSpan{w, kind}, hlSpan{" ", hlPlain})
		text += w + " "
	}
	hot := [][2]int{{0, 2}, {strings.Index(text, "w4"), strings.Index(text, "w6") + 2}} // w0, and w4 to w6
	eachShade(t, func(t *testing.T, th Theme, dark bool) {
		look := diffLookFor("a.go", []string{"-7 " + text, "+7 " + text})
		textIdx := fgIndex(t, sWhite)
		need := 4.5
		if dark {
			need = 3.5
		}
		for i, c := range [][2]lipgloss.TerminalColor{{cDelBG, cDelWordBG}, {cAddBG, cAddWordBG}} {
			look.paint[i] = diffPaint{spans: spans, hot: hot}
			band, word := bgIndex(t, c[0]), bgIndex(t, c[1])
			if k := contrast(xterm256(word), xterm256(band)); k < 1.2 {
				t.Errorf("row %d: word fill %d is %.2f:1 from band %d", i, word, k, band)
			}
			if k := contrast(xterm256(textIdx), xterm256(word)); k < need {
				t.Errorf("row %d: text %d on word fill %d is %.2f:1", i, textIdx, word, k)
			}
			onBand, onWord := 0, 0
			for _, r := range runs256(look.row(i, 100)) {
				if !strings.Contains(r.text, "w") {
					continue // the number, the sign and the room after the code
				}
				switch r.bg {
				case band:
					onBand++
					if k := contrast(xterm256(r.fg), xterm256(band)); r.fg < 0 || k < 3 {
						t.Errorf("row %d: %q in %d on band %d is %.2f:1", i, r.text, r.fg, band, k)
					}
				case word:
					onWord++
					if r.fg != textIdx {
						t.Errorf("row %d: lit %q in %d, not the text's %d", i, r.text, r.fg, textIdx)
					}
				default:
					t.Errorf("row %d: %q on %d", i, r.text, r.bg)
				}
			}
			if onBand < 5 || onWord < 2 {
				t.Errorf("row %d: %d pieces on the band, %d lit", i, onBand, onWord)
			}
		}
	})

	// A theme of the user's that gives its own bands gets word fills apart
	// from them in 256 colours too.
	for _, c := range []struct{ name, addL, addD, okL, okD, delL, delD, badL, badD string }{
		{"github-ish", "#E6FFEC", "#12261E", "#1A7F37", "#3FB950", "#FFEBE9", "#25171C", "#CF222E", "#F85149"},
		{"solarized-ish", "#EEF5DB", "#0B3A2E", "#859900", "#859900", "#FBE7E3", "#3B1F1E", "#DC322F", "#DC322F"},
		{"dracula-ish", "#E9FBEF", "#1F3A2A", "#50FA7B", "#50FA7B", "#FDECEC", "#3A2024", "#FF5555", "#FF5555"},
		{"subtle", "#F4FAF4", "#141C16", "#2E7D32", "#66BB6A", "#FBF3F3", "#1E1414", "#C62828", "#EF5350"},
	} {
		for _, dark := range []bool{true, false} {
			withProfile(t, termenv.ANSI256, dark)
			applyTheme(Theme{Name: c.name, Colours: map[string]Shade{
				"diff_add_bg": sh(c.addL, c.addD), "ok": sh(c.okL, c.okD), "diff_remove_bg": sh(c.delL, c.delD), "bad": sh(c.badL, c.badD)}})
			for _, f := range [][2]lipgloss.TerminalColor{{cAddBG, cAddWordBG}, {cDelBG, cDelWordBG}} {
				band, word := bgIndex(t, f[0]), bgIndex(t, f[1])
				if word == band || contrast(xterm256(word), xterm256(band)) < 1.1 {
					t.Errorf("%s dark=%v: word fill %d on band %d", c.name, dark, word, band)
				}
			}
		}
	}
}
