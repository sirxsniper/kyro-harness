package product

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultIsKyroCode(t *testing.T) {
	if got := Get(); got.ID != "kyro-code" || got.Name != "Kyro Code" || !got.Terminal || got.HomeEnv != "KYRO_HOME" {
		t.Fatalf("default identity = %+v", got)
	}
}

func TestHomeFollowsTheApp(t *testing.T) {
	defer Set(KyroCode)
	t.Setenv("KYRO_HOME", filepath.Join(t.TempDir(), "code"))
	t.Setenv("KYRO_DESKTOP_HOME", filepath.Join(t.TempDir(), "desk"))
	if d, _ := Home(); d != os.Getenv("KYRO_HOME") {
		t.Fatalf("Kyro Code home = %s", d)
	}
	Set(KyroDesktop)
	if d, _ := Home(); d != os.Getenv("KYRO_DESKTOP_HOME") {
		t.Fatalf("Kyro Desktop home = %s, want $KYRO_DESKTOP_HOME", d)
	}
	t.Setenv("KYRO_DESKTOP_HOME", "")
	d, ok := Home()
	if !ok || d == "" || filepath.Base(d) == ".kyro" {
		t.Fatalf("Kyro Desktop default home = %q, %v", d, ok)
	}
}

// TestSayIsKyroCodesWordsUntouched: Kyro Code's lines are character for
// character what they were; Kyro Desktop's never name Kyro Code or the
// terminal's kyro login.
func TestSayIsKyroCodesWordsUntouched(t *testing.T) {
	defer Set(KyroCode)
	lines := []string{
		"Remote control needs the Kyro account sign-in. Sign in with kyro login (or /connect › Sign in with your Kyro account), then turn it on again.",
		"The console did not take this device's sign-in. Sign in again with kyro login.",
		"This conversation's chat is in use by another Kyro Code. Close it there.",
		"Kyro Code has no model x.",
		"fake has no model \"m\". Change the server in the terminal (/settings › Servers and keys).",
		"",
	}
	for _, l := range lines {
		if got := Say(l); got != l {
			t.Fatalf("Kyro Code's line changed: %q -> %q", l, got)
		}
	}
	Set(KyroDesktop)
	for _, l := range lines {
		got := Say(l)
		if strings.Contains(got, "Kyro Code") || strings.Contains(got, "kyro login") {
			t.Fatalf("Kyro Desktop says %q", got)
		}
	}
	if got := Say(lines[0]); got != "Remote control needs the Kyro account sign-in. Sign in with /connect › Sign in with your Kyro account, then turn it on again." {
		t.Fatalf("desktop words = %q", got)
	}
	// a window has no terminal: the server is changed in Settings
	if got := Say(lines[4]); got != `fake has no model "m". Change the server in Settings › Models and servers.` {
		t.Fatalf("desktop words = %q", got)
	}
	// the permission rules and the goal's verbs where the window has them
	for in, want := range map[string]string{
		"Kyro will not ask again for editing files in this project. /settings → Permission rules to undo it.":                   "Kyro will not ask again for editing files in this project. Undo it in Settings › Permissions and safety › Permission rules.",
		"Goal paused: two automatic turns in a row ended with the same reply. /goal resume carries it on; /goal clear ends it.": "Goal paused: two automatic turns in a row ended with the same reply. Resume carries it on and Clear ends it, in the Work tab.",
		"Goal blocked: the tests need a database. /goal resume tries again once that is fixed; /goal clear ends it.":            "Goal blocked: the tests need a database. Resume in the Work tab tries again once that is fixed; Clear ends it.",
	} {
		if got := Say(in); got != want {
			t.Fatalf("desktop words = %q, want %q", got, want)
		}
		Set(KyroCode)
		if got := Say(in); got != in {
			t.Fatalf("Kyro Code's line changed: %q -> %q", in, got)
		}
		Set(KyroDesktop)
	}
	// nor raw Markdown in a notice
	checks := `This folder has no build or tests Kyro can run, so the model proves each change itself: it runs it, tests it or pictures it. A "## Checks" list in KYRO.md tells Kyro what to run.`
	if got := Say(checks); got != "This folder has no build or tests Kyro can run, so the model proves each change itself: it runs it, tests it or pictures it. A Checks section in KYRO.md tells Kyro what to run." {
		t.Fatalf("desktop words = %q", got)
	}
	Set(KyroCode)
	if got := Say(checks); got != checks {
		t.Fatalf("Kyro Code's line changed: %q", got)
	}
}

func TestOnSetMakesValuesAgain(t *testing.T) {
	defer Set(KyroCode)
	n := 0
	OnSet(func() { n++ })
	Set(KyroDesktop)
	if n != 1 || Name() != "Kyro Desktop" || Terminal() {
		t.Fatalf("after Set: n=%d %s", n, Name())
	}
}

func TestHomeOfKyroCodeFromTheDesktop(t *testing.T) {
	defer Set(KyroCode)
	t.Setenv("KYRO_HOME", filepath.Join(t.TempDir(), "code"))
	Set(KyroDesktop)
	if d, ok := HomeOf(KyroCode); !ok || d != os.Getenv("KYRO_HOME") {
		t.Fatalf("Kyro Code's home from the desktop = %s", d)
	}
}

// Kyro Desktop with no config folder to be found keeps a folder of its own,
// never Kyro Code's ~/.kyro.
func TestDesktopNeverFallsBackToKyroCodesHome(t *testing.T) {
	t.Setenv("KYRO_DESKTOP_HOME", "")
	id := KyroDesktop
	id.HomeDefault = func() string { return "" }
	d, ok := HomeOf(id)
	if !ok {
		t.Skip("no user folder here")
	}
	if filepath.Base(d) != ".kyro-desktop" {
		t.Fatalf("home = %s", d)
	}
}
