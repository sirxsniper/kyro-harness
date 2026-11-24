package tui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Shade is one colour role's value on a light and on a dark terminal.
type Shade struct {
	Light string `json:"light"`
	Dark  string `json:"dark"`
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
	c    *lipgloss.AdaptiveColor
}{
	{"accent", &cAccent}, {"brand", &cBrand}, {"light", &cLight}, {"text", &cText},
	{"dim", &cDim}, {"faint", &cFaint}, {"ok", &cOK}, {"bad", &cBad}, {"warn", &cWarn},
	{"line", &cLine}, {"track", &cTrack},
	{"user_bg", &cUserBG}, {"selection_bg", &cSelBG}, {"info_bg", &cInfoBG}, {"warn_bg", &cWarnBG},
	{"panel_bg", &cPanelBG}, {"code_bg", &cCodeBG}, {"diff_add_bg", &cAddBG}, {"diff_remove_bg", &cDelBG},
	{"full_bg", &cFullBG}, {"auto_bg", &cAutoBG}, {"ask_bg", &cAskBG},
	{"full_pill_bg", &cPillFullBG}, {"full_pill_fg", &cPillFullFG},
	{"cyan", &cCyan}, {"purple", &cPurple}, {"orange", &cOrange},
}

// activeTheme is the name of the theme in use.
var activeTheme = "kyro"

func sh(light, dark string) Shade { return Shade{light, dark} }

// builtinThemes come with Kyro; the first is the default.
var builtinThemes = []Theme{
	{Name: "kyro", Description: "Kyro blue, sky and navy (default)", Colours: map[string]Shade{
		"accent": sh("#1E56F0", "#7FA5FF"), "brand": sh("#1E56F0", "#1E56F0"),
		"light": sh("#0B2E8A", "#BFD2FF"), "text": sh("#0B1530", "#E3E8F2"),
		"dim": sh("#5B6B8C", "#8B9AB8"), "faint": sh("#8A97B0", "#5D6B8A"),
		"ok": sh("#0F7B55", "#34C77B"), "bad": sh("#B42318", "#FF6B5E"), "warn": sh("#A15C00", "#F5B547"),
		"line": sh("#C9D3E6", "#2C3B5E"), "track": sh("#D5DCEA", "#26324F"),
		"user_bg": sh("#EEF3FF", "#12203D"), "selection_bg": sh("#E3E8F2", "#16274A"),
		"info_bg": sh("#E3EBFF", "#13265A"), "warn_bg": sh("#FFF1DB", "#3A2A0E"),
		"panel_bg": sh("#F5F8FE", "#0C1630"), "code_bg": sh("#EEF3FF", "#16223F"),
		"diff_add_bg": sh("#E7F6EF", "#0E2E22"), "diff_remove_bg": sh("#FDF1F0", "#3A1418"),
		"full_bg": sh("#FDF1F0", "#2A1013"), "auto_bg": sh("#E7F6EF", "#0F3A28"), "ask_bg": sh("#E3E8F2", "#1E2A47"),
		"full_pill_bg": sh("#FF6B5E", "#FF6B5E"), "full_pill_fg": sh("#1A0A0B", "#1A0A0B"),
		"cyan": sh("#0E7490", "#5ED3E0"), "purple": sh("#6D28D9", "#B48CFF"), "orange": sh("#C2410C", "#F08A5D"),
	}},
	{Name: "mono", Description: "quiet greys with one blue accent", Colours: map[string]Shade{
		"accent": sh("#0969DA", "#6CB6FF"), "brand": sh("#0969DA", "#0969DA"),
		"light": sh("#1F2937", "#E5E7EB"), "text": sh("#111827", "#F3F4F6"),
		"dim": sh("#454D59", "#A3AAB5"), "faint": sh("#5F6670", "#8A919C"),
		"ok": sh("#2F6B45", "#8CC79F"), "bad": sh("#A93A32", "#EE9389"), "warn": sh("#80571A", "#D9B36E"),
		"line": sh("#D4D7DD", "#363A42"), "track": sh("#E2E4E8", "#2B2E34"),
		"user_bg": sh("#F2F3F5", "#1E2125"), "selection_bg": sh("#E6E8EC", "#272A30"),
		"info_bg": sh("#EAF0FC", "#1A2236"), "warn_bg": sh("#F7F1E6", "#2A251B"),
		"panel_bg": sh("#F8F9FA", "#16181B"), "code_bg": sh("#F1F2F4", "#1C1E22"),
		"diff_add_bg": sh("#EBF4EE", "#16241B"), "diff_remove_bg": sh("#F8ECEB", "#2A1A19"),
		"full_bg": sh("#F8ECEB", "#261716"), "auto_bg": sh("#EBF4EE", "#1A2A20"), "ask_bg": sh("#E6E8EC", "#272A30"),
		"full_pill_bg": sh("#A93A32", "#EE9389"), "full_pill_fg": sh("#FFFFFF", "#1A0E0D"),
		"cyan": sh("#35657E", "#93BBCF"), "purple": sh("#57598C", "#ABADD9"), "orange": sh("#8A5530", "#D6A784"),
	}},
	{Name: "ember", Description: "warm amber on deep brown-black", Colours: map[string]Shade{
		"accent": sh("#A34A06", "#F5A524"), "brand": sh("#C2570C", "#C2570C"),
		"light": sh("#4A1D0A", "#FBE3C4"), "text": sh("#1E110A", "#F6EADD"),
		"dim": sh("#62463A", "#C2A794"), "faint": sh("#76584C", "#A08572"),
		"ok": sh("#3D6E1F", "#A6CF6B"), "bad": sh("#B1301C", "#FF8A73"), "warn": sh("#8A5A00", "#F2C94C"),
		"line": sh("#E6D4C4", "#3F2B1F"), "track": sh("#EFE2D5", "#2F2119"),
		"user_bg": sh("#FBF0E3", "#251810"), "selection_bg": sh("#F3E2D0", "#301F15"),
		"info_bg": sh("#FBEAD5", "#352312"), "warn_bg": sh("#FCF1D6", "#36290B"),
		"panel_bg": sh("#FDF8F1", "#1B120C"), "code_bg": sh("#F9EEE1", "#22170F"),
		"diff_add_bg": sh("#EEF5E6", "#1A2A15"), "diff_remove_bg": sh("#FBEBE7", "#3A1A12"),
		"full_bg": sh("#FBEBE7", "#33150E"), "auto_bg": sh("#EEF5E6", "#1E3316"), "ask_bg": sh("#F3E2D0", "#301F15"),
		"full_pill_bg": sh("#B1301C", "#FF8A73"), "full_pill_fg": sh("#FFFFFF", "#1E0B07"),
		"cyan": sh("#2F6F66", "#72C9BB"), "purple": sh("#8A2E7C", "#DDA3E3"), "orange": sh("#B8400E", "#FFA470"),
	}},
}

var reColour = regexp.MustCompile(`^(#[0-9A-Fa-f]{6}|#[0-9A-Fa-f]{3}|[0-9]{1,3})$`)

// applyTheme sets every colour from t (roles it lacks, or gives badly, come
// from the kyro theme) and rebuilds every style.
func applyTheme(t Theme) {
	base := builtinThemes[0].Colours
	for _, r := range themeRoles {
		v := base[r.name]
		if s, ok := t.role(r.name); ok {
			if reColour.MatchString(s.Light) {
				v.Light = s.Light
			}
			if reColour.MatchString(s.Dark) {
				v.Dark = s.Dark
			}
		}
		*r.c = lipgloss.AdaptiveColor{Light: v.Light, Dark: v.Dark}
	}
	activeTheme = t.Name
	if activeTheme == "" {
		activeTheme = "kyro"
	}
	buildStyles()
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
