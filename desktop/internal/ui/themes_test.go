package ui

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sirxsniper/kyro-harness/desktop/internal/api"
)

// A Kyro Code theme imports with its terminal roles drawn as the window's;
// it is listed among the user's own, before a plugin's, by name.
func TestImportAndListThemes(t *testing.T) {
	d := testDesktop(t, nil)
	src := filepath.Join(t.TempDir(), "dusk.json")
	os.WriteFile(src, []byte(`{"name": "Dusk", "description": "warm evening", "colours": {
		"accent": {"light": "#a0522d", "dark": "#f4a460"}, "text": {"light": "#222", "dark": "#EEE"},
		"panel_bg": {"dark": "#1a1410"}, "nonsense": {"dark": "#123456"}, "dim": {"dark": "blue"}}}`), 0o644)
	th, err := d.ImportTheme(src)
	if err != nil {
		t.Fatal(err)
	}
	if th.ID != "dusk" || th.Name != "Dusk" || th.Dark["accent"] != "#f4a460" || th.Dark["accent-text"] != "#f4a460" ||
		th.Light["text"] != "#222222" || th.Dark["text"] != "#eeeeee" || th.Dark["surface-1"] != "#1a1410" || th.Dark["text-2"] != "" {
		t.Fatalf("imported: %+v", th)
	}
	// the same file again: a name of its own
	if again, err := d.ImportTheme(src); err != nil || again.ID != "dusk-2" {
		t.Fatalf("again: %+v %v", again, err)
	}
	// a file with no colour the window can use
	bad := filepath.Join(t.TempDir(), "x.json")
	os.WriteFile(bad, []byte(`{"name": "x", "colours": {"nothing": {"dark": "#000000"}}}`), 0o644)
	if _, err := d.ImportTheme(bad); err == nil {
		t.Fatal("a theme with no usable colour was imported")
	}
	// a plugin's theme, after the user's own
	plug := filepath.Join(d.Paths.Home, "plugins", "homelab-kit", "themes")
	os.MkdirAll(plug, 0o755)
	os.WriteFile(filepath.Join(plug, "homelab-night.json"), []byte(`{"name": "Homelab Night", "window": {"dark": {"bg": "#101820", "--bad": "#ff0000"}}}`), 0o644)
	list, err := d.Themes()
	if err != nil || len(list) != 3 {
		t.Fatalf("themes: %+v %v", list, err)
	}
	if list[0].ID != "dusk" || list[1].ID != "dusk-2" || list[2].ID != "homelab-night" || list[2].From != "homelab-kit" || list[2].Dark["bg"] != "#101820" || len(list[2].Dark) != 1 {
		t.Fatalf("order and plugin: %+v", list)
	}
}

// Edited colour roles are saved over the user's own theme (Kyro Code's
// terminal roles kept); a plugin's theme is saved as a copy of the user's.
func TestSaveTheme(t *testing.T) {
	d := testDesktop(t, nil)
	src := filepath.Join(t.TempDir(), "dusk.json")
	os.WriteFile(src, []byte(`{"name": "Dusk", "colours": {"accent": {"dark": "#f4a460"}}}`), 0o644)
	th, _ := d.ImportTheme(src)
	th.Dark["bg"] = "#0A0A0A"
	th.Dark["evil;}"] = "#ffffff"
	th.Light = map[string]string{"bg": "not a colour"}
	saved, err := d.SaveTheme(th)
	if err != nil || saved.ID != "dusk" || saved.Dark["bg"] != "#0a0a0a" || saved.Dark["evil;}"] != "" || len(saved.Light) != 0 {
		t.Fatalf("saved: %+v %v", saved, err)
	}
	f, _ := readTheme(filepath.Join(d.Paths.Home, "themes", "dusk.json"))
	if f.Colours["accent"].Dark != "#f4a460" {
		t.Fatalf("the terminal roles were lost: %+v", f)
	}
	copyOf, err := d.SaveTheme(api.UserTheme{ID: "homelab-night", Name: "Homelab Night", From: "homelab-kit", Dark: map[string]string{"bg": "#101820"}})
	if err != nil || copyOf.ID != "homelab-night" || copyOf.From != "" {
		t.Fatalf("copy: %+v %v", copyOf, err)
	}
	if _, err := d.SaveTheme(api.UserTheme{Name: "  "}); err == nil {
		t.Fatal("a theme with no name was saved")
	}
}

// The palette pref takes a theme of the user's own by its id.
func TestOwnPalettePref(t *testing.T) {
	for v, want := range map[string]string{"own:dusk": "own:dusk", "own:": "kyro", "own:../x": "kyro", "mono": "mono", "purple": "kyro"} {
		p := api.DefaultPrefs()
		p.Palette = v
		p.Normalise()
		if p.Palette != want {
			t.Errorf("palette %q normalised to %q, want %q", v, p.Palette, want)
		}
	}
}
