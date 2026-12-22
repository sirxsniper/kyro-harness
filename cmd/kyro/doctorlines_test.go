package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

func TestDoctorPlatformLines(t *testing.T) {
	none := func() string { t.Error("Python looked for off Windows"); return "" }
	got := platformLines("linux", "256 colours (TERM=xterm-256color, no COLORTERM)", false, "/usr/bin/bash", none)
	want := [][2]string{
		{"ok", "terminal: 256 colours (TERM=xterm-256color, no COLORTERM)"},
		{"dim", "if your terminal shows true colour, use /settings → Colours or COLORTERM=truecolor (over SSH: SendEnv COLORTERM in ssh_config and AcceptEnv COLORTERM on the server)"},
		{"ok", "shell: /usr/bin/bash"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("line %d: %q, want %q", i, got[i], want[i])
		}
	}
	got = platformLines("windows", "true colour (Windows console)", true, `C:\Program Files\Git\bin\bash.exe`, func() string { return "py -3" })
	text := ""
	for _, l := range got {
		text += l[0] + " " + l[1] + "\n"
	}
	if strings.Contains(text, "if your terminal") || !strings.Contains(text, "ok terminal: true colour") || !strings.Contains(text, "ok Python: py -3") {
		t.Errorf("windows lines: %s", text)
	}
	if got := platformLines("windows", "16 colours (TERM=xterm)", false, "powershell", func() string { return "" }); got[0][0] != "warn" || !strings.Contains(got[len(got)-1][1], "Python not found") {
		t.Errorf("16 colours and no Python: %q", got)
	}
}

func TestDoctorColourHintFitsWhatChoseTheColours(t *testing.T) {
	none := func() string { return "" }
	hint := func(colours string) string {
		for _, l := range platformLines("linux", colours, false, "bash", none) {
			if strings.HasPrefix(l[1], "if your terminal") {
				return l[1]
			}
		}
		return ""
	}
	cases := []struct{ colours, want string }{
		{"256 colours (KYRO_COLOURS=256)", "if your terminal shows true colour, unset KYRO_COLOURS or set it to truecolor"},
		{"256 colours (/settings → Colours)", "if your terminal shows true colour, set /settings → Colours to true colour"},
		{"no colour (NO_COLOR is set)", ""},
		{"no colour (not a terminal)", ""},
		{"16 colours (CLICOLOR_FORCE, not a terminal)", ""},
		{"256 colours (TERM=screen, COLORTERM=truecolor)", "if your terminal shows true colour, use /settings → Colours"},
		{"256 colours (inside tmux, which does not report RGB)", "if your terminal shows true colour, use /settings → Colours or COLORTERM=truecolor (over SSH: SendEnv COLORTERM in ssh_config and AcceptEnv COLORTERM on the server)"},
	}
	for _, c := range cases {
		if got := hint(c.colours); got != c.want {
			t.Errorf("%s: got %q, want %q", c.colours, got, c.want)
		}
	}
}

func TestFindPython(t *testing.T) {
	works := map[string]bool{"python -c 0": true, "py -3 -c 0": true}
	runs := func(name string, args ...string) bool { return works[name+" "+strings.Join(args, " ")] }
	if got := findPython(runs); got != "python" {
		t.Errorf("python3 is the Store stub: got %q", got)
	}
	delete(works, "python -c 0")
	if got := findPython(runs); got != "py -3" {
		t.Errorf("only the launcher: got %q", got)
	}
	if got := findPython(func(string, ...string) bool { return false }); got != "" {
		t.Errorf("none: got %q", got)
	}
}

// The doctor names the glyphs the logo is drawn with, and why they are the
// safe ones.
func TestDoctorGlyphLine(t *testing.T) {
	for _, c := range []struct {
		safe       bool
		face, kind string
		text       string
	}{
		{false, "", "ok", "logo: full glyphs"},
		{true, "Consolas", "dim", "logo: safe glyphs (Consolas has no quadrant blocks; Cascadia Mono shows the full logo)"},
		{true, "", "dim", "logo: safe glyphs (KYRO_GLYPHS=safe; KYRO_GLYPHS=full draws the full logo)"},
	} {
		if kind, text := glyphLine(c.safe, c.face); kind != c.kind || text != c.text {
			t.Errorf("%v %q: %s %q", c.safe, c.face, kind, text)
		}
	}
}

// The keys stay in keys.json while a version that reads only that file runs,
// and a version that knows no hold gets Updates turned off instead.
func TestOldKyro(t *testing.T) {
	for v, want := range map[string]bool{
		"v0.1.9": true, "v0.1.72": true, "v0.1.73": true, "v0.1.74": false, "v0.2.0": false, "0.1.0-dev": false, "": false,
	} {
		if got := oldKyro(v); got != want {
			t.Errorf("%q: %v", v, got)
		}
	}
}

func TestDoctorNamesTheInstructionFile(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	if got := notesLine(root); got != "" {
		t.Fatalf("none: %q", got)
	}
	os.WriteFile(filepath.Join(root, "CLAUDE.md"), []byte("Run make lint."), 0o644)
	if got := notesLine(root); got != "instructions in this folder: CLAUDE.md (there is no KYRO.md or AGENTS.md), read once you trust the folder" {
		t.Fatalf("not trusted yet: %q", got)
	}
	if err := config.Trust(root); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte("Shared."), 0o644)
	if got := notesLine(root); got != "instructions in this folder: AGENTS.md" {
		t.Fatalf("trusted: %q", got)
	}
}
