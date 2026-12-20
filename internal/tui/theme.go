package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Shade is one colour role's value on a light and on a dark terminal. A
// terminal with 256 colours gets Light256 and Dark256 (an index, 0 to 255),
// or the nearest of its colours when they are not given.
type Shade struct {
	Light    string `json:"light"`
	Dark     string `json:"dark"`
	Light256 string `json:"light_256,omitempty"`
	Dark256  string `json:"dark_256,omitempty"`
}

// Theme names a colour for every role the screen uses. A user theme is a
// JSON file in ~/.kyro/themes/<name>.json; any role it leaves out comes from
// the kyro theme.
type Theme struct {
	Name        string           `json:"name,omitempty"`
	Description string           `json:"description,omitempty"`
	Colours     map[string]Shade `json:"colours"`
	Colors      map[string]Shade `json:"colors,omitempty"` // the same, American spelling
}

// themeRoles ties each role name to the colour variable it fills.
var themeRoles = []struct {
	name string
	c    *lipgloss.CompleteAdaptiveColor
}{
	{"accent", &cAccent}, {"brand", &cBrand}, {"light", &cLight}, {"text", &cText},
	{"dim", &cDim}, {"faint", &cFaint}, {"ok", &cOK}, {"bad", &cBad}, {"warn", &cWarn},
	{"line", &cLine}, {"track", &cTrack},
	{"user_bg", &cUserBG}, {"selection_bg", &cSelBG}, {"info_bg", &cInfoBG}, {"warn_bg", &cWarnBG},
	{"panel_bg", &cPanelBG}, {"code_bg", &cCodeBG}, {"diff_add_bg", &cAddBG}, {"diff_remove_bg", &cDelBG},
	{"diff_add_word_bg", &cAddWordBG}, {"diff_remove_word_bg", &cDelWordBG},
	{"full_bg", &cFullBG}, {"auto_bg", &cAutoBG}, {"ask_bg", &cAskBG},
	{"full_pill_bg", &cPillFullBG}, {"full_pill_fg", &cPillFullFG},
	{"cyan", &cCyan}, {"purple", &cPurple}, {"orange", &cOrange},
	{"pink", &cPink}, {"blue", &cBlue}, {"ultra_bg", &cUltraBG},
}

// activeTheme is the name of the theme in use.
var activeTheme = "kyro"

func sh(light, dark string) Shade { return Shade{Light: light, Dark: dark} }

// builtinThemes come with Kyro; the first is the default.
var builtinThemes = []Theme{
	{Name: "kyro", Description: "Kyro blue, sky and navy (default)", Colours: with256(map[string]Shade{
		"accent": sh("#1E56F0", "#7FA5FF"), "brand": sh("#1E56F0", "#1E56F0"),
		"light": sh("#0B2E8A", "#BFD2FF"), "text": sh("#0B1530", "#E3E8F2"),
		"dim": sh("#5B6B8C", "#8B9AB8"), "faint": sh("#8A97B0", "#5D6B8A"),
		"ok": sh("#0F7B55", "#34C77B"), "bad": sh("#B42318", "#FF6B5E"), "warn": sh("#A15C00", "#F5B547"),
		"line": sh("#C9D3E6", "#2C3B5E"), "track": sh("#D5DCEA", "#26324F"),
		"user_bg": sh("#EEF3FF", "#12203D"), "selection_bg": sh("#E3E8F2", "#16274A"),
		"info_bg": sh("#E3EBFF", "#13265A"), "warn_bg": sh("#FFF1DB", "#3A2A0E"),
		"panel_bg": sh("#F5F8FE", "#0C1630"), "code_bg": sh("#EEF3FF", "#16223F"),
		"diff_add_bg": sh("#E7F6EF", "#0E2E22"), "diff_remove_bg": sh("#FDF1F0", "#3A1418"),
		"diff_add_word_bg": sh("#C4EBD5", "#16563B"), "diff_remove_word_bg": sh("#F8D3CF", "#6B1F26"),
		"full_bg": sh("#FDF1F0", "#2A1013"), "auto_bg": sh("#E7F6EF", "#0F3A28"), "ask_bg": sh("#E3E8F2", "#1E2A47"),
		"full_pill_bg": sh("#FF6B5E", "#FF6B5E"), "full_pill_fg": sh("#FFFFFF", "#1A0A0B"),
		"cyan": sh("#0E7490", "#5ED3E0"), "purple": sh("#6D28D9", "#B48CFF"), "orange": sh("#C2410C", "#F08A5D"),
		"pink": sh("#B8327A", "#E07BB0"), "blue": sh("#3451C7", "#8FA8FF"), "ultra_bg": sh("#EEE8FF", "#1A1438"),
	}, map[string][2]string{
		"accent": {"", "111"}, "light": {"19", ""}, "text": {"234", "254"}, "dim": {"", "103"}, "faint": {"", "60"},
		"ok": {"", "78"}, "bad": {"", "203"}, "warn": {"", "215"}, "line": {"252", "237"}, "track": {"253", "236"},
		"user_bg": {"254", "236"}, "selection_bg": {"253", "237"}, "info_bg": {"189", "17"}, "warn_bg": {"230", "58"},
		"panel_bg": {"255", "234"}, "code_bg": {"254", "235"}, "diff_add_bg": {"194", "22"}, "diff_remove_bg": {"224", "52"},
		"diff_add_word_bg": {"151", "28"}, "diff_remove_word_bg": {"217", "88"},
		"full_bg": {"224", "52"}, "auto_bg": {"194", "22"}, "ask_bg": {"253", "236"},
		"cyan": {"31", "80"}, "purple": {"", "141"}, "orange": {"166", "209"},
	})},
	{Name: "mono", Description: "quiet greys with one blue accent", Colours: with256(map[string]Shade{
		"accent": sh("#0969DA", "#6CB6FF"), "brand": sh("#0969DA", "#0969DA"),
		"light": sh("#1F2937", "#E5E7EB"), "text": sh("#111827", "#F3F4F6"),
		"dim": sh("#454D59", "#A3AAB5"), "faint": sh("#5F6670", "#8A919C"),
		"ok": sh("#2F6B45", "#8CC79F"), "bad": sh("#A93A32", "#EE9389"), "warn": sh("#80571A", "#D9B36E"),
		"line": sh("#D4D7DD", "#363A42"), "track": sh("#E2E4E8", "#2B2E34"),
		"user_bg": sh("#F2F3F5", "#1E2125"), "selection_bg": sh("#E6E8EC", "#272A30"),
		"info_bg": sh("#EAF0FC", "#1A2236"), "warn_bg": sh("#F7F1E6", "#2A251B"),
		"panel_bg": sh("#F8F9FA", "#16181B"), "code_bg": sh("#F1F2F4", "#1C1E22"),
		"diff_add_bg": sh("#EBF4EE", "#16241B"), "diff_remove_bg": sh("#F8ECEB", "#2A1A19"),
		"diff_add_word_bg": sh("#D3E8DA", "#24402E"), "diff_remove_word_bg": sh("#F1D9D6", "#4A2B29"),
		"full_bg": sh("#F8ECEB", "#261716"), "auto_bg": sh("#EBF4EE", "#1A2A20"), "ask_bg": sh("#E6E8EC", "#272A30"),
		"full_pill_bg": sh("#A93A32", "#EE9389"), "full_pill_fg": sh("#FFFFFF", "#1A0E0D"),
		"cyan": sh("#35657E", "#93BBCF"), "purple": sh("#57598C", "#ABADD9"), "orange": sh("#8A5530", "#D6A784"),
		"pink": sh("#8A4A6E", "#D9A3C2"), "blue": sh("#3F5694", "#A7B6E0"), "ultra_bg": sh("#EEEDF7", "#1E1D2B"),
	}, map[string][2]string{
		"light": {"236", "254"}, "faint": {"", "245"}, "line": {"252", "237"}, "track": {"253", "236"},
		"user_bg": {"254", "235"}, "selection_bg": {"253", "236"}, "info_bg": {"", "17"}, "warn_bg": {"230", "58"},
		"panel_bg": {"255", "233"}, "code_bg": {"254", "234"}, "diff_add_bg": {"194", "22"}, "diff_remove_bg": {"224", "52"},
		"diff_add_word_bg": {"151", "65"}, "diff_remove_word_bg": {"181", "95"},
		"full_bg": {"224", "52"}, "auto_bg": {"194", "22"}, "ask_bg": {"253", "236"}, "cyan": {"24", ""},
	})},
	{Name: "ember", Description: "warm amber on deep brown-black", Colours: with256(map[string]Shade{
		"accent": sh("#A34A06", "#F5A524"), "brand": sh("#C2570C", "#C2570C"),
		"light": sh("#4A1D0A", "#FBE3C4"), "text": sh("#1E110A", "#F6EADD"),
		"dim": sh("#62463A", "#C2A794"), "faint": sh("#76584C", "#A08572"),
		"ok": sh("#3D6E1F", "#A6CF6B"), "bad": sh("#B1301C", "#FF8A73"), "warn": sh("#8A5A00", "#F2C94C"),
		"line": sh("#E6D4C4", "#3F2B1F"), "track": sh("#EFE2D5", "#2F2119"),
		"user_bg": sh("#FBF0E3", "#251810"), "selection_bg": sh("#F3E2D0", "#301F15"),
		"info_bg": sh("#FBEAD5", "#352312"), "warn_bg": sh("#FCF1D6", "#36290B"),
		"panel_bg": sh("#FDF8F1", "#1B120C"), "code_bg": sh("#F9EEE1", "#22170F"),
		"diff_add_bg": sh("#EEF5E6", "#1A2A15"), "diff_remove_bg": sh("#FBEBE7", "#3A1A12"),
		"diff_add_word_bg": sh("#D8EAC4", "#2B4721"), "diff_remove_word_bg": sh("#F7DBD3", "#62291C"),
		"full_bg": sh("#FBEBE7", "#33150E"), "auto_bg": sh("#EEF5E6", "#1E3316"), "ask_bg": sh("#F3E2D0", "#301F15"),
		"full_pill_bg": sh("#B1301C", "#FF8A73"), "full_pill_fg": sh("#FFFFFF", "#1E0B07"),
		"cyan": sh("#2F6F66", "#72C9BB"), "purple": sh("#8A2E7C", "#DDA3E3"), "orange": sh("#B03D0D", "#FFA470"),
		"pink": sh("#A3346E", "#F0A0C8"), "blue": sh("#3F4FA0", "#A9B4F0"), "ultra_bg": sh("#F6E9F4", "#24131F"),
	}, map[string][2]string{
		"accent": {"130", ""}, "brand": {"172", ""}, "light": {"", "223"}, "text": {"", "230"}, "ok": {"64", ""},
		"bad": {"124", ""}, "line": {"", "238"},
		"user_bg": {"230", "235"}, "selection_bg": {"223", "236"}, "info_bg": {"187", "237"}, "warn_bg": {"229", "58"},
		"panel_bg": {"255", "233"}, "code_bg": {"230", "234"}, "diff_add_bg": {"194", "22"}, "diff_remove_bg": {"224", "52"},
		"diff_add_word_bg": {"151", "64"}, "diff_remove_word_bg": {"217", "88"},
		"full_bg": {"224", "52"}, "auto_bg": {"194", "22"}, "ask_bg": {"223", "236"},
		"full_pill_bg": {"124", ""}, "orange": {"166", ""},
	})},
}

// with256 adds a theme's hand-picked 256-colour indices, light then dark;
// a side left "" gets the nearest colour.
func with256(c map[string]Shade, idx map[string][2]string) map[string]Shade {
	for name, i := range idx {
		s := c[name]
		s.Light256, s.Dark256 = i[0], i[1]
		c[name] = s
	}
	return c
}

// colours16 are the roles on a 16-colour terminal, light then dark: its own
// colours (the bright ones on a dark background, the plain ones, which read
// better on white, on a light one), and its own text colour ("") for the
// text and every background.
var colours16 = map[string][2]string{
	"accent": {"4", "12"}, "brand": {"4", "12"}, "dim": {"8", "8"}, "faint": {"8", "8"}, "line": {"8", "8"}, "track": {"8", "8"},
	"ok": {"2", "10"}, "bad": {"1", "9"}, "warn": {"3", "11"}, "cyan": {"6", "14"}, "purple": {"5", "13"}, "orange": {"3", "3"},
	"pink": {"5", "13"}, "blue": {"4", "12"},
}

var (
	reColour = regexp.MustCompile(`^(#[0-9A-Fa-f]{6}|#[0-9A-Fa-f]{3}|[0-9]{1,3})$`)
	reIndex  = regexp.MustCompile(`^[0-9]{1,3}$`)
)

// applyTheme sets every colour from t (roles it lacks, or gives badly, come
// from the kyro theme) and rebuilds every style.
func applyTheme(t Theme) {
	base := builtinThemes[0].Colours
	shades := map[string]Shade{}
	for _, r := range themeRoles {
		v := base[r.name]
		if s, ok := t.role(r.name); ok {
			if reColour.MatchString(s.Light) {
				v.Light, v.Light256 = s.Light, s.Light256
			}
			if reColour.MatchString(s.Dark) {
				v.Dark, v.Dark256 = s.Dark, s.Dark256
			}
		}
		shades[r.name] = v
	}
	wordFills(t, shades)
	for _, r := range themeRoles {
		v := shades[r.name]
		*r.c = lipgloss.CompleteAdaptiveColor{
			Light: lipgloss.CompleteColor{TrueColor: v.Light, ANSI256: index256(v.Light256, v.Light), ANSI: colours16[r.name][0]},
			Dark:  lipgloss.CompleteColor{TrueColor: v.Dark, ANSI256: index256(v.Dark256, v.Dark), ANSI: colours16[r.name][1]},
		}
	}
	activeTheme = t.Name
	if activeTheme == "" {
		activeTheme = "kyro"
	}
	buildStyles()
}

// wordFills gives a theme that has diff bands of its own, but not the
// stronger fills for the words that changed on them, fills made from its
// bands: each moved towards the colour of its sign, a quarter of the way on
// a dark terminal and less on a light one, so the words stand out from the
// band they are on rather than from Kyro's.
func wordFills(t Theme, shades map[string]Shade) {
	for _, f := range [][3]string{{"diff_add_word_bg", "diff_add_bg", "ok"}, {"diff_remove_word_bg", "diff_remove_bg", "bad"}} {
		if _, given := t.role(f[0]); given {
			continue
		}
		if _, own := t.role(f[1]); !own {
			continue
		}
		band, sign, v := shades[f[1]], shades[f[2]], shades[f[0]]
		if _, ok := rgb(longHex(band.Light)); ok {
			if _, ok := rgb(longHex(sign.Light)); ok {
				v.Light = blend(longHex(band.Light), longHex(sign.Light), 0.15)
				v.Light256 = apart256(v.Light, index256(band.Light256, band.Light))
			}
		}
		if _, ok := rgb(longHex(band.Dark)); ok {
			if _, ok := rgb(longHex(sign.Dark)); ok {
				v.Dark = blend(longHex(band.Dark), longHex(sign.Dark), 0.25)
				v.Dark256 = apart256(v.Dark, index256(band.Dark256, band.Dark))
			}
		}
		shades[f[0]] = v
	}
}

// apart256 is the 256-colour index for a word fill made from a band whose
// index is band: "" (the nearest the terminal has to the fill) when that
// is apart from the band, else the nearest index to the fill that is at
// least 1.1:1 from the band, so the words still stand out on it.
func apart256(fill, band string) string {
	b, err := strconv.Atoi(band)
	p, ok := rgb(fill)
	if err != nil || !ok {
		return ""
	}
	if n, err := strconv.Atoi(index256("", fill)); err == nil && n != b && contrast(xterm256(n), xterm256(b)) >= 1.1 {
		return ""
	}
	best, far := -1, 0
	for n := 16; n < 256; n++ { // not 0 to 15: terminals set those their own way
		if contrast(xterm256(n), xterm256(b)) < 1.1 {
			continue
		}
		q, _ := rgb(xterm256(n))
		if d := (p[0]-q[0])*(p[0]-q[0]) + (p[1]-q[1])*(p[1]-q[1]) + (p[2]-q[2])*(p[2]-q[2]); best < 0 || d < far {
			best, far = n, d
		}
	}
	return strconv.Itoa(best)
}

// xterm256 is the colour a 256-colour terminal draws for index n, as
// xterm does.
func xterm256(n int) string {
	r, g, b, _ := ansi.IndexedColor(max(0, min(n, 255))).RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// index256Of is the index a theme colour is drawn with on a 256-colour
// terminal of this background; -1 when it is not a theme colour or has
// none.
func index256Of(c lipgloss.TerminalColor) int {
	a, ok := c.(lipgloss.CompleteAdaptiveColor)
	if !ok {
		return -1
	}
	v := a.Light.ANSI256
	if lipgloss.HasDarkBackground() {
		v = a.Dark.ANSI256
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 255 {
		return -1
	}
	return n
}

// readable256 says whether text in fg reads on bg: on a 256-colour
// terminal, at least 3:1 between the two as xterm draws them. Other
// terminals, and colours it cannot tell, count as readable: true colour is
// set by hand, and 16 colours are the terminal's own.
func readable256(fg, bg lipgloss.TerminalColor) bool {
	if lipgloss.ColorProfile() != termenv.ANSI256 {
		return true
	}
	f, b := index256Of(fg), index256Of(bg)
	return f < 0 || b < 0 || contrast(xterm256(f), xterm256(b)) >= 3
}

// contrast is the WCAG contrast ratio of two #rrggbb colours, 1 to 21.
func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

// luminance is a #rrggbb colour's relative luminance, 0 (black) to 1.
func luminance(hex string) float64 {
	v, _ := strconv.ParseUint(strings.TrimPrefix(hex, "#"), 16, 32)
	ch := func(x uint64) float64 {
		c := float64(x&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(v>>16) + 0.7152*ch(v>>8) + 0.0722*ch(v)
}

// index256 is a colour's index on a 256-colour terminal: given, when it is
// one, else the nearest of the terminal's colours to the colour itself.
func index256(given, colour string) string {
	if n, err := strconv.Atoi(given); err == nil && reIndex.MatchString(given) && n <= 255 {
		return strconv.Itoa(n)
	}
	if reIndex.MatchString(colour) {
		if n, _ := strconv.Atoi(colour); n <= 255 {
			return strconv.Itoa(n)
		}
		return ""
	}
	p, ok := rgb(longHex(colour))
	if !ok {
		return ""
	}
	return strconv.Itoa(int(ansi.Convert256(color.RGBA{R: uint8(p[0]), G: uint8(p[1]), B: uint8(p[2]), A: 0xff})))
}

// longHex writes a #rgb colour as #rrggbb; anything else comes back as it is.
func longHex(s string) string {
	if len(s) == 4 && s[0] == '#' {
		return "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
	}
	return s
}

func (t Theme) role(name string) (Shade, bool) {
	if s, ok := t.Colours[name]; ok {
		return s, true
	}
	s, ok := t.Colors[name]
	return s, ok
}

// themesDir holds the user's own themes.
func themesDir() string { return config.Path("themes") }

// pluginThemes gives the theme files of the plugins in use, each a
// themes/<name>.json in its plugin. They come after the user's own themes;
// a built-in or user theme of the same name wins.
var pluginThemes func() []string

// pluginThemeFile finds a plugin's theme file by the theme's name.
func pluginThemeFile(name string) string {
	if pluginThemes == nil {
		return ""
	}
	for _, f := range pluginThemes() {
		if filepath.Base(f) == name+".json" {
			return f
		}
	}
	return ""
}

// loadTheme finds a built-in theme or reads ~/.kyro/themes/<name>.json.
func loadTheme(name string) (Theme, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return builtinThemes[0], nil
	}
	for _, t := range builtinThemes {
		if strings.EqualFold(t.Name, name) {
			return t, nil
		}
	}
	if strings.ContainsAny(name, `/\`) || strings.HasPrefix(name, ".") {
		return Theme{}, errors.New("no theme called " + name)
	}
	b, err := os.ReadFile(filepath.Join(themesDir(), name+".json"))
	if f := pluginThemeFile(name); err != nil && f != "" {
		b, err = os.ReadFile(f)
	}
	if err != nil {
		return Theme{}, errors.New("no theme called " + name)
	}
	var t Theme
	if err := json.Unmarshal(b, &t); err != nil {
		return Theme{}, errors.New("cannot read theme " + name + ": " + err.Error())
	}
	t.Name = name
	return t, nil
}

// setTheme switches to the named theme; an unknown name keeps the current one.
func setTheme(name string) error {
	t, err := loadTheme(name)
	if err != nil {
		return err
	}
	applyTheme(t)
	return nil
}

// listThemes returns the built-in themes, then the user's own, by name, then
// the plugins'.
func listThemes() []Theme {
	out := append([]Theme(nil), builtinThemes...)
	entries, _ := os.ReadDir(themesDir())
	var user []Theme
	for _, e := range entries {
		n, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok || e.IsDir() || n == "" {
			continue
		}
		if t, err := loadTheme(n); err == nil && t.Name == n && !isBuiltinTheme(n) {
			if t.Description == "" {
				t.Description = "your theme"
			}
			user = append(user, t)
		}
	}
	sort.Slice(user, func(i, j int) bool { return user[i].Name < user[j].Name })
	out = append(out, user...)
	if pluginThemes != nil {
		for _, f := range pluginThemes() {
			n := strings.TrimSuffix(filepath.Base(f), ".json")
			if t, err := loadTheme(n); err == nil && pluginThemeFile(n) == f && !isBuiltinTheme(n) && !hasTheme(out, n) {
				from := "plugin " + filepath.Base(filepath.Dir(filepath.Dir(f)))
				if t.Description == "" {
					t.Description = from
				} else {
					t.Description += " · " + from
				}
				out = append(out, t)
			}
		}
	}
	return out
}

func hasTheme(list []Theme, name string) bool {
	for _, t := range list {
		if t.Name == name {
			return true
		}
	}
	return false
}

func isBuiltinTheme(name string) bool {
	for _, t := range builtinThemes {
		if strings.EqualFold(t.Name, name) {
			return true
		}
	}
	return false
}
