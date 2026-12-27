package ui

// Themes of the user's own and the plugins' (Settings › Appearance › Your
// own…): files in the home's themes folder, and in each plugin's, in Kyro
// Code's format (its terminal roles under "colours", which the window maps
// onto its own) with the window's roles under "window". The window reads
// and writes them itself: they are small files, no session is needed.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// themeFile is a theme as it is kept.
type themeFile struct {
	Name        string                `json:"name,omitempty"`
	Description string                `json:"description,omitempty"`
	Colours     map[string]themeShade `json:"colours,omitempty"`
	Colors      map[string]themeShade `json:"colors,omitempty"` // the same, American spelling
	Window      *themeWindow          `json:"window,omitempty"`
}

type themeShade struct {
	Light string `json:"light,omitempty"`
	Dark  string `json:"dark,omitempty"`
}

type themeWindow struct {
	Dark  map[string]string `json:"dark,omitempty"`
	Light map[string]string `json:"light,omitempty"`
}

// terminalRoles map Kyro Code's theme roles onto the window's.
var terminalRoles = map[string][]string{
	"accent": {"accent", "accent-text", "brand-a"}, "light": {"light"}, "text": {"text"},
	"dim": {"text-2"}, "faint": {"text-3"}, "ok": {"ok", "ok-text"}, "bad": {"bad"},
	"warn": {"warn", "warn-text"}, "line": {"line", "code-line"}, "track": {"track"},
	"user_bg": {"user"}, "selection_bg": {"selection"}, "info_bg": {"info-bg"}, "warn_bg": {"warn-bg"},
	"panel_bg": {"surface-1"}, "code_bg": {"code-bg"}, "diff_add_bg": {"diff-add"},
	"diff_remove_bg": {"diff-remove"}, "diff_add_word_bg": {"diff-add-word"},
	"diff_remove_word_bg": {"diff-remove-word"}, "full_bg": {"full-bg"}, "auto_bg": {"ok-bg"},
	"ask_bg": {"ask-bg"}, "cyan": {"cyan", "cyan-text"}, "purple": {"purple"},
	"orange": {"orange", "orange-text"}, "pink": {"pink"}, "blue": {"blue"}, "ultra_bg": {"ultra-bg"},
}

var hexColour = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)

// colour is a #rgb or #rrggbb colour as #rrggbb, or "" for anything else.
func colour(s string) string {
	s = strings.TrimSpace(s)
	if !hexColour.MatchString(s) {
		return ""
	}
	if len(s) == 4 {
		s = "#" + strings.Repeat(s[1:2], 2) + strings.Repeat(s[2:3], 2) + strings.Repeat(s[3:4], 2)
	}
	return strings.ToLower(s)
}

// windowRole reports a role the window has (a token name, no --).
var windowRole = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// roles reads a theme's colours for the window: its terminal roles mapped,
// then its window roles over them.
func (f themeFile) roles() (dark, light map[string]string) {
	dark, light = map[string]string{}, map[string]string{}
	for _, set := range []map[string]themeShade{f.Colours, f.Colors} {
		for role, sh := range set {
			for _, to := range terminalRoles[role] {
				if c := colour(sh.Dark); c != "" {
					dark[to] = c
				}
				if c := colour(sh.Light); c != "" {
					light[to] = c
				}
			}
		}
	}
	if f.Window != nil {
		for k, v := range f.Window.Dark {
			if c := colour(v); c != "" && windowRole.MatchString(k) {
				dark[k] = c
			}
		}
		for k, v := range f.Window.Light {
			if c := colour(v); c != "" && windowRole.MatchString(k) {
				light[k] = c
			}
		}
	}
	return dark, light
}

// themeID is a theme's file name from its name: "Homelab Night" is
// homelab-night.
func themeID(name string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	id := strings.Trim(b.String(), "-._")
	if len(id) > 64 {
		id = strings.Trim(id[:64], "-._")
	}
	return id
}

func (d *Desktop) themesDir() string { return filepath.Join(d.Paths.Home, "themes") }

// readTheme reads one theme file (at most 256 KB).
func readTheme(path string) (themeFile, error) {
	var f themeFile
	st, err := os.Stat(path)
	if err != nil {
		return f, err
	}
	if st.Size() > 256<<10 {
		return f, errors.New("that file is too large for a theme")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, &f); err != nil {
		return f, fmt.Errorf("that is not a theme file: %v", err)
	}
	return f, nil
}

func themeOf(id, from string, f themeFile) api.UserTheme {
	dark, light := f.roles()
	name := strings.TrimSpace(f.Name)
	if name == "" {
		name = id
	}
	return api.UserTheme{ID: id, Name: name, Description: strings.TrimSpace(f.Description), From: from, Dark: dark, Light: light}
}

// Themes lists the user's own themes, then the plugins', each by name; a
// file that is not a theme is left out.
func (d *Desktop) Themes() ([]api.UserTheme, error) {
	out := []api.UserTheme{}
	own := map[string]bool{}
	files, _ := filepath.Glob(filepath.Join(d.themesDir(), "*.json"))
	for _, p := range files {
		id := strings.TrimSuffix(filepath.Base(p), ".json")
		if f, err := readTheme(p); err == nil && themeID(id) == id {
			out = append(out, themeOf(id, "", f))
			own[id] = true
		}
	}
	sort.Slice(out, func(i, j int) bool { return themeBefore(out[i], out[j]) })
	var plugins []api.UserTheme
	files, _ = filepath.Glob(filepath.Join(d.Paths.Home, "plugins", "*", "themes", "*.json"))
	for _, p := range files {
		id := strings.TrimSuffix(filepath.Base(p), ".json")
		if own[id] || themeID(id) != id {
			continue // the user's own of the same name wins, as in Kyro Code
		}
		if f, err := readTheme(p); err == nil {
			plugins = append(plugins, themeOf(id, filepath.Base(filepath.Dir(filepath.Dir(p))), f))
			own[id] = true
		}
	}
	sort.Slice(plugins, func(i, j int) bool { return themeBefore(plugins[i], plugins[j]) })
	return append(out, plugins...), nil
}

// themeBefore orders themes by name, then the first made first (dusk
// before dusk-2).
func themeBefore(a, b api.UserTheme) bool {
	if x, y := strings.ToLower(a.Name), strings.ToLower(b.Name); x != y {
		return x < y
	}
	if len(a.ID) != len(b.ID) {
		return len(a.ID) < len(b.ID)
	}
	return a.ID < b.ID
}

// freeID is id, or id-2, id-3 … when the user has a theme by that name.
func (d *Desktop) freeID(id string) string {
	for n, try := 2, id; ; n, try = n+1, fmt.Sprintf("%s-%d", id, n) {
		if _, err := os.Stat(filepath.Join(d.themesDir(), try+".json")); errors.Is(err, os.ErrNotExist) {
			return try
		}
	}
}

func (d *Desktop) writeTheme(id string, f themeFile) error {
	if err := os.MkdirAll(d.themesDir(), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(d.themesDir(), "."+id+".tmp")
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(d.themesDir(), id+".json"))
}

// ImportTheme reads a theme file (Kyro Desktop's, or Kyro Code's with its
// terminal roles) and keeps a copy among the user's own, under a name of
// its own.
func (d *Desktop) ImportTheme(path string) (api.UserTheme, error) {
	f, err := readTheme(path)
	if err != nil {
		return api.UserTheme{}, err
	}
	dark, light := f.roles()
	if len(dark)+len(light) == 0 {
		return api.UserTheme{}, errors.New("that file names no colour Kyro Desktop can use")
	}
	if strings.TrimSpace(f.Name) == "" {
		f.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	id := themeID(f.Name)
	if id == "" {
		id = "theme"
	}
	id = d.freeID(id)
	if err := d.writeTheme(id, f); err != nil {
		return api.UserTheme{}, err
	}
	return themeOf(id, "", f), nil
}

// SaveTheme writes a theme of the user's own with the window's roles it
// was given (Kyro Code's terminal roles a file had are kept). A new one,
// or a plugin's (saved as a copy), takes a name of its own.
func (d *Desktop) SaveTheme(t api.UserTheme) (api.UserTheme, error) {
	name := strings.TrimSpace(t.Name)
	if name == "" {
		return api.UserTheme{}, errors.New("give the theme a name")
	}
	var f themeFile
	id := t.ID
	if id == "" || t.From != "" || themeID(id) != id {
		base := themeID(name)
		if base == "" {
			base = "theme"
		}
		id = d.freeID(base)
	} else if old, err := readTheme(filepath.Join(d.themesDir(), id+".json")); err == nil {
		f.Colours, f.Colors = old.Colours, old.Colors
	}
	f.Name, f.Description = name, strings.TrimSpace(t.Description)
	w := &themeWindow{Dark: map[string]string{}, Light: map[string]string{}}
	for k, v := range t.Dark {
		if c := colour(v); c != "" && windowRole.MatchString(k) {
			w.Dark[k] = c
		}
	}
	for k, v := range t.Light {
		if c := colour(v); c != "" && windowRole.MatchString(k) {
			w.Light[k] = c
		}
	}
	f.Window = w
	if err := d.writeTheme(id, f); err != nil {
		return api.UserTheme{}, err
	}
	return themeOf(id, "", f), nil
}
