package tui

import (
	"go/ast"
	"go/parser"
	"go/token"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// useKyro puts the default theme back when a test ends.
func useKyro(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { applyTheme(builtinThemes[0]) })
}

func TestBuiltinThemesLoad(t *testing.T) {
	useKyro(t)
	t.Setenv("KYRO_HOME", t.TempDir())
	for _, name := range []string{"kyro", "mono", "ember", "Ember"} {
		th, err := loadTheme(name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		for _, r := range themeRoles {
			if _, ok := th.Colours[r.name]; !ok {
				t.Errorf("%s has no %s", th.Name, r.name)
			}
		}
	}
	if th, err := loadTheme(""); err != nil || th.Name != "kyro" {
		t.Errorf("empty name: %v %v", th.Name, err)
	}
	for _, bad := range []string{"nosuch", "../settings", "a/b", ".hidden"} {
		if _, err := loadTheme(bad); err == nil {
			t.Errorf("%q loaded", bad)
		}
	}
	if err := setTheme("nosuch"); err == nil || activeTheme != "kyro" {
		t.Errorf("an unknown theme changed the theme: %v, %s", err, activeTheme)
	}
}

func TestSavedThemeAppliesAtStart(t *testing.T) {
	useKyro(t)
	t.Setenv("KYRO_HOME", t.TempDir())
	m := statusModelWith(t, &config.Settings{Theme: "mono"})
	if activeTheme != "mono" || m.o.StartNotice != "" {
		t.Errorf("saved theme not applied: %s %q", activeTheme, m.o.StartNotice)
	}
	applyTheme(builtinThemes[0])
	m = statusModelWith(t, &config.Settings{Theme: "gone"})
	if activeTheme != "kyro" || !strings.Contains(m.o.StartNotice, "no theme called gone; using the kyro theme.") {
		t.Errorf("a missing theme should say so and keep kyro: %s %q", activeTheme, m.o.StartNotice)
	}
}

func TestDefaultThemeKeepsTheKyroColours(t *testing.T) {
	useKyro(t)
	applyTheme(builtinThemes[2])
	applyTheme(builtinThemes[0])
	want := map[*lipgloss.CompleteAdaptiveColor]lipgloss.AdaptiveColor{
		&cAccent: {Light: "#1E56F0", Dark: "#7FA5FF"},
		&cFaint:  {Light: "#8A97B0", Dark: "#5D6B8A"},
		&cInfoBG: {Light: "#E3EBFF", Dark: "#13265A"},
		&cOrange: {Light: "#C2410C", Dark: "#F08A5D"},
		&cText:   {Light: "#0B1530", Dark: "#E3E8F2"},
	}
	for c, w := range want {
		if trueColours(*c) != w {
			t.Errorf("got %v, want %v", *c, w)
		}
	}
}

func TestUserThemeFallsBackToKyro(t *testing.T) {
	useKyro(t)
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	dir := filepath.Join(home, "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	sea := `{"description": "deep sea", "colours": {"accent": {"light": "#005F73", "dark": "#94D2BD"}, "ok": {"light": "not a colour", "dark": "#0A9396"}}}`
	us := `{"colors": {"accent": {"light": "#123456", "dark": "#ABCDEF"}}}`
	for name, body := range map[string]string{"sea.json": sea, "us.json": us, "broken.json": "{", "mono.json": us, "notes.txt": us} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := setTheme("sea"); err != nil {
		t.Fatal(err)
	}
	if activeTheme != "sea" || trueColours(cAccent) != (lipgloss.AdaptiveColor{Light: "#005F73", Dark: "#94D2BD"}) {
		t.Errorf("accent not from the file: %s %v", activeTheme, cAccent)
	}
	if trueColours(cOK) != (lipgloss.AdaptiveColor{Light: "#0F7B55", Dark: "#0A9396"}) {
		t.Errorf("a bad shade should fall back on its own: %v", cOK)
	}
	if trueColours(cWarn) != (lipgloss.AdaptiveColor{Light: "#A15C00", Dark: "#F5B547"}) || trueColours(cInfoBG) != (lipgloss.AdaptiveColor{Light: "#E3EBFF", Dark: "#13265A"}) {
		t.Errorf("missing roles should come from kyro: %v %v", cWarn, cInfoBG)
	}
	if err := setTheme("us"); err != nil || cAccent.Light.TrueColor != "#123456" {
		t.Errorf("American spelling: %v %v", err, cAccent)
	}
	if err := setTheme("broken"); err == nil || !strings.Contains(err.Error(), "cannot read theme broken") {
		t.Errorf("broken file: %v", err)
	}
	var names []string
	for _, th := range listThemes() {
		names = append(names, th.Name+":"+th.Description)
	}
	got := strings.Join(names, " ")
	if !strings.HasPrefix(got, "kyro:") || !strings.Contains(got, "sea:deep sea") || !strings.Contains(got, "us:your theme") {
		t.Errorf("list: %s", got)
	}
	if strings.Count(got, "mono:") != 1 || strings.Contains(got, "broken") || strings.Contains(got, "notes") {
		t.Errorf("list should skip broken files, other files and shadowed built-ins: %s", got)
	}
}

func TestSwitchingThemeRebuildsStyles(t *testing.T) {
	useKyro(t)
	profile, dark := lipgloss.ColorProfile(), lipgloss.HasDarkBackground()
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	t.Cleanup(func() {
		lipgloss.SetColorProfile(profile)
		lipgloss.SetHasDarkBackground(dark)
	})
	if got := sAccent.Render("x"); !hasRGB(got, "#7FA5FF") {
		t.Fatalf("kyro accent: %q", got)
	}
	if got := Logo()[0]; !hasRGB(got, "#7FA5FF") {
		t.Fatalf("kyro logo: %q", got)
	}
	if err := setTheme("ember"); err != nil {
		t.Fatal(err)
	}
	for name, got := range map[string]string{
		"accent": sAccent.Render("x"), "faint": sFaint.Render("x"), "code": sCode.Render("x"),
		"link": sLinkTxt.Render("x"), "full pill": pillFull.Render("x"), "logo": Logo()[0],
	} {
		want := map[string]string{"accent": "#F5A524", "faint": "#A08572", "code": "#71C9BB", "link": "#F5A524", "full pill": "#FF8A73", "logo": "#F5A524"}[name]
		if !hasRGB(got, want) {
			t.Errorf("%s after the switch: %q, want %s", name, got, want)
		}
	}
	lipgloss.SetHasDarkBackground(false)
	if got := sAccent.Render("x"); !hasRGB(got, "#A34A06") {
		t.Errorf("ember accent on a light terminal: %q", got)
	}
}

// Package-level values are set before the theme is applied, so none may be
// made from a theme colour or style: it would keep the zero value.
func TestNoPackageValueReadsTheTheme(t *testing.T) {
	names, _ := filepath.Glob("*.go")
	fset := token.NewFileSet()
	var files []*ast.File
	for _, n := range names {
		if strings.HasSuffix(n, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, n, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	vars := func(f *ast.File, each func(*ast.ValueSpec)) {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && g.Tok == token.VAR {
				for _, sp := range g.Specs {
					each(sp.(*ast.ValueSpec))
				}
			}
		}
	}
	themed := map[string]bool{}
	reThemed := regexp.MustCompile(`^(c|s|pill)[A-Z]`)
	for _, f := range files {
		vars(f, func(vs *ast.ValueSpec) {
			for _, n := range vs.Names {
				if reThemed.MatchString(n.Name) && len(vs.Values) == 0 {
					themed[n.Name] = true // declared without a value: filled by the theme
				}
			}
		})
	}
	if !themed["cAccent"] || !themed["sAccent"] {
		t.Fatalf("theme variables not found: %v", themed)
	}
	for _, f := range files {
		vars(f, func(vs *ast.ValueSpec) {
			for _, v := range vs.Values {
				ast.Inspect(v, func(n ast.Node) bool {
					switch x := n.(type) {
					case *ast.FuncLit:
						return false // runs later
					case *ast.UnaryExpr:
						return x.Op != token.AND // a pointer the theme fills in is fine
					case *ast.Ident:
						if themed[x.Name] {
							t.Errorf("%s: a package value reads %s before the theme is applied", fset.Position(x.Pos()), x.Name)
						}
					}
					return true
				})
			}
		})
	}
}

// trueColours is a colour's true-colour values on light and dark terminals.
func trueColours(c lipgloss.CompleteAdaptiveColor) lipgloss.AdaptiveColor {
	return lipgloss.AdaptiveColor{Light: c.Light.TrueColor, Dark: c.Dark.TrueColor}
}

var reRGB = regexp.MustCompile(`[34]8;2;(\d+);(\d+);(\d+)`)

// hasRGB reports whether s sets the #rrggbb colour (true colour, allowing
// the converter's rounding of one step).
func hasRGB(s, hex string) bool {
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	want := []int{int(v >> 16), int(v >> 8 & 0xff), int(v & 0xff)}
	for _, m := range reRGB.FindAllStringSubmatch(s, -1) {
		ok := true
		for i := range 3 {
			n, _ := strconv.Atoi(m[i+1])
			ok = ok && n >= want[i]-1 && n <= want[i]+1
		}
		if ok {
			return true
		}
	}
	return false
}

// The new themes keep every text colour readable (WCAG AA, 4.5:1) on light
// and dark terminals and on the bands they are drawn over.
func TestNewThemesAreReadable(t *testing.T) {
	text := []string{"accent", "light", "text", "dim", "faint", "ok", "bad", "warn", "cyan", "purple", "orange"}
	pairs := [][2]string{
		{"light", "code_bg"}, {"ok", "diff_add_bg"}, {"bad", "diff_remove_bg"}, {"light", "info_bg"},
		{"warn", "warn_bg"}, {"ok", "auto_bg"}, {"accent", "info_bg"}, {"full_pill_fg", "full_pill_bg"},
		{"text", "user_bg"}, {"text", "selection_bg"}, {"dim", "panel_bg"}, {"faint", "selection_bg"}, {"dim", "user_bg"},
	}
	for _, th := range builtinThemes[1:] {
		c := th.Colours
		for _, r := range text {
			for _, bg := range []string{"#FFFFFF", "#F5F5F5"} {
				if k := contrast(c[r].Light, bg); k < 4.5 {
					t.Errorf("%s %s on %s: %.2f", th.Name, r, bg, k)
				}
			}
			for _, bg := range []string{"#000000", "#1E1E1E"} {
				if k := contrast(c[r].Dark, bg); k < 4.5 {
					t.Errorf("%s %s on %s: %.2f", th.Name, r, bg, k)
				}
			}
		}
		for _, p := range pairs {
			if k := contrast(c[p[0]].Light, c[p[1]].Light); k < 4.5 {
				t.Errorf("%s %s on %s (light): %.2f", th.Name, p[0], p[1], k)
			}
			if k := contrast(c[p[0]].Dark, c[p[1]].Dark); k < 4.5 {
				t.Errorf("%s %s on %s (dark): %.2f", th.Name, p[0], p[1], k)
			}
		}
	}
}

func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (math.Max(la, lb) + 0.05) / (math.Min(la, lb) + 0.05)
}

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
