package api

import "regexp"

// Themes of the user's own and the plugins' (Settings › Appearance › Your
// own…, SettingsAppearance board): colours for the window's roles, in dark
// and in light. A theme is a file in the home's themes folder, in Kyro
// Code's format (its terminal roles under "colours"), with the window's
// own roles under "window"; a role a theme leaves out keeps Kyro's colour.

// UserTheme is one theme as the window draws it.
type UserTheme struct {
	// ID is the file's name without .json; the palette pref names it as
	// "own:<id>".
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// From is the plugin that brings it ("" for the user's own).
	From string `json:"from,omitempty"`
	// Dark and Light are the window's roles (its CSS tokens without the
	// leading --: bg, surface-1, text, accent …) as #rrggbb.
	Dark  map[string]string `json:"dark"`
	Light map[string]string `json:"light"`
}

// OwnPalette is the palette pref of a theme of the user's own or a
// plugin's: "own:" and its id.
var OwnPalette = regexp.MustCompile(`^own:[A-Za-z0-9][A-Za-z0-9._ -]{0,63}$`)

// ThemeRoles are the window's roles a theme may set, the ones the colour
// editor lists first.
var ThemeRoles = []string{
	"chrome", "bg", "surface-1", "surface-2", "surface-3", "user", "selection", "line", "line-soft",
	"text", "text-2", "text-3", "accent", "cyan", "ok", "warn", "bad", "code-bg",
	"accent-text", "cyan-text", "cyan-hover", "ok-text", "warn-text", "user-line", "info-bg", "warn-bg", "ok-bg",
	"track", "code-line", "code-box", "diff-add", "diff-remove", "diff-add-word", "diff-remove-word",
	"purple", "orange", "orange-text", "pink", "blue", "light", "brand-a", "brand-b",
}
