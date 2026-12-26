package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestArgs(t *testing.T) {
	a := parseArgs([]string{"/S", "/uninstall", "/purge", "/desktop", "/noupdates", `/D=C:\Apps\Kyro`, `/from=C:\x`})
	want := Args{Silent: true, Uninstall: true, Purge: true, Desktop: true, NoUpdates: true, Dir: `C:\Apps\Kyro`, From: `C:\x`}
	if a != want {
		t.Fatalf("%+v", a)
	}
	// Any case, and the long forms.
	for _, flag := range []string{"/NoUpdates", "/NOUPDATES", "--noupdates", "--no-updates"} {
		if !parseArgs([]string{"/S", flag}).NoUpdates {
			t.Fatalf("%s did not turn the update check off", flag)
		}
	}
	// Without it the check stays as it is; /D= keeps the folder's case.
	if a := parseArgs([]string{"/S", `/d=D:\Kyro Desktop`}); a.NoUpdates || a.Desktop || a.Dir != `D:\Kyro Desktop` {
		t.Fatalf("%+v", a)
	}
}

// The installer sets only "updates" in the app's prefs.json: the app's
// other settings stay, a missing folder and file are made, a broken file
// is replaced, and a value that is not one of the app's is refused.
func TestUpdatesPref(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "Kyro Desktop", "desktop", "prefs.json")
	if got := readUpdates(file); got != "" {
		t.Fatalf("no file read as %q", got)
	}
	if err := writeUpdates(file, "off"); err != nil {
		t.Fatal(err)
	}
	if got := readUpdates(file); got != "off" {
		t.Fatalf("a new file: %q", got)
	}

	os.WriteFile(file, []byte(`{"theme": "light", "fontSize": 16, "keys": {"send": "Ctrl+Enter"}, "updates": "auto"}`), 0o600)
	if got := readUpdates(file); got != "auto" {
		t.Fatalf("read %q", got)
	}
	if err := writeUpdates(file, "off"); err != nil {
		t.Fatal(err)
	}
	var p map[string]any
	b, _ := os.ReadFile(file)
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("not JSON: %s", b)
	}
	if p["updates"] != "off" || p["theme"] != "light" || p["fontSize"] != float64(16) || p["keys"].(map[string]any)["send"] != "Ctrl+Enter" {
		t.Fatalf("the other settings changed: %s", b)
	}
	if _, err := os.Stat(file + ".tmp"); err == nil {
		t.Fatal("the temporary file stayed")
	}

	os.WriteFile(file, []byte(`{"theme": "li`), 0o600)
	if got := readUpdates(file); got != "" {
		t.Fatalf("a broken file read as %q", got)
	}
	if err := writeUpdates(file, "notify"); err != nil {
		t.Fatal(err)
	}
	if got := readUpdates(file); got != "notify" {
		t.Fatalf("a broken file: %q", got)
	}

	os.WriteFile(file, []byte(`{"updates": "weekly"}`), 0o600)
	if got := readUpdates(file); got != "" {
		t.Fatalf("an unknown value read as %q", got)
	}
	if err := writeUpdates(file, "weekly"); err == nil {
		t.Fatal("an unknown value was written")
	}
}

// What an install writes: off when the check is turned off, notify when
// turned back on after off, and nothing when the choice stays (an update
// over an install keeps "auto").
func TestUpdatesChoice(t *testing.T) {
	for _, c := range []struct {
		check bool
		was   string
		want  string
	}{
		{true, "", ""},
		{true, "notify", ""},
		{true, "auto", ""},
		{true, "off", "notify"},
		{false, "", "off"},
		{false, "notify", "off"},
		{false, "auto", "off"},
		{false, "off", ""},
	} {
		if got := updatesChoice(c.check, c.was); got != c.want {
			t.Errorf("check %v after %q: %q, want %q", c.check, c.was, got, c.want)
		}
	}
}

// The first box lists every change the install makes, says what the
// update check does and how to turn it off, and links the privacy policy.
func TestFirstBoxText(t *testing.T) {
	link := func(text, url string) string { return "[" + text + "](" + url + ")" }
	ins, changes, updates := firstBoxText("0.2.0", "dana", `C:\Users\dana\AppData\Local\Programs\Kyro Desktop`, false, false, "untick Check for updates below", link)
	if ins != "Install Kyro Desktop 0.2.0?" {
		t.Fatalf("question %q", ins)
	}
	for _, want := range []string{
		"For dana only", `C:\Users\dana\AppData\Local\Programs\Kyro Desktop`, "no administrator rights",
		"to the Start menu", "a shortcut on your desktop, if you want one (asked next)",
		"\u201cOpen in Kyro Desktop\u201d on folders in Explorer", "kyro-desktop to Win+R",
		"Settings › Apps, where you uninstall it", "Uninstalling removes them all.",
	} {
		if !strings.Contains(changes, want) {
			t.Errorf("the changes do not say %q:\n%s", want, changes)
		}
	}
	for _, want := range []string{
		"asks GitHub whether a newer version is out", "every two hours", "nothing about you or your work",
		"untick Check for updates below", "Off later in Settings › Updates and about",
		"[Privacy policy](https://github.com/sirxsniper/kyro-harness/blob/main/docs/PRIVACY.md)",
	} {
		if !strings.Contains(updates, want) {
			t.Errorf("the update paragraph does not say %q:\n%s", want, updates)
		}
	}
	if _, c, _ := firstBoxText("0.2.0", "", "x", true, false, "", link); !strings.Contains(c, "For you only") || !strings.Contains(c, "•  a shortcut on your desktop\n") {
		t.Errorf("with /desktop:\n%s", c)
	}
	if _, c, _ := firstBoxText("0.2.0", "dana", "x", false, true, "", link); !strings.Contains(c, "your desktop shortcut, kept up to date") {
		t.Errorf("over an install with a shortcut:\n%s", c)
	}
}
