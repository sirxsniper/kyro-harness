package api

import (
	"os"
	"reflect"
	"regexp"
	"sort"
	"testing"
)

// TestContractMatchesTypeScript checks that the frontend's Backend calls
// exactly the Go methods Backend has (frontend/src/lib/contract/api.ts,
// goMethods), so neither side gains a method the other lacks.
func TestContractMatchesTypeScript(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/contract/api.ts")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)export const goMethods[^{]*\{(.*?)\n\};`).FindSubmatch(b)
	if block == nil {
		t.Fatal("goMethods not found in api.ts")
	}
	var ts []string
	for _, m := range regexp.MustCompile(`:\s*"([A-Za-z]+)"`).FindAllSubmatch(block[1], -1) {
		ts = append(ts, string(m[1]))
	}
	var gos []string
	typ := reflect.TypeOf((*Backend)(nil)).Elem()
	for i := 0; i < typ.NumMethod(); i++ {
		gos = append(gos, typ.Method(i).Name)
	}
	sort.Strings(ts)
	sort.Strings(gos)
	if !reflect.DeepEqual(ts, gos) {
		t.Fatalf("the TypeScript contract calls %v\nGo's Backend has %v", ts, gos)
	}
}

// TestEventNamesMatchTypeScript checks the event names both sides use.
func TestEventNamesMatchTypeScript(t *testing.T) {
	b, err := os.ReadFile("../../frontend/src/lib/contract/sessions.ts")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{EvFrame, EvSession, EvAlert, EvProjects, EvPrefs, EvWindow, EvUpdate, EvOpen} {
		if !regexp.MustCompile(`"` + regexp.QuoteMeta(name) + `"`).Match(b) {
			t.Errorf("event %s is not in sessions.ts", name)
		}
	}
}

// TestPrefsNormalise keeps every pref in range.
func TestPrefsNormalise(t *testing.T) {
	p := Prefs{Theme: "purple", FontSize: 99, SidebarWidth: 10, Updates: "sometimes", Motion: "off", RightTab: "session"}
	p.Normalise()
	if p.Theme != "system" || p.FontSize != 20 || p.SidebarWidth != 200 || p.Keys == nil || p.Updates != "notify" || p.Motion != "off" || p.RightTab != "session" {
		t.Fatalf("normalised prefs = %+v", p)
	}
	d := DefaultPrefs()
	dark := "dark"
	PrefsPatch{Theme: &dark, Keys: map[string]string{"send": "Ctrl+Enter"}}.Apply(&d)
	if d.Theme != "dark" || d.Keys["send"] != "Ctrl+Enter" {
		t.Fatalf("patched prefs = %+v", d)
	}
	// Settings' newer rows: their defaults, kept in range, patched.
	n := DefaultPrefs()
	if n.OnStart != "reopen" || !n.Pictures || n.PictureSize != "medium" || !n.TaskbarProgress || n.Browser != "" {
		t.Fatalf("default prefs = %+v", n)
	}
	n.OnStart, n.PictureSize = "sometimes", "huge"
	n.Normalise()
	if n.OnStart != "reopen" || n.PictureSize != "medium" {
		t.Fatalf("normalised prefs = %+v", n)
	}
	off, small, edge := false, "small", `C:\Edge\msedge.exe`
	PrefsPatch{Pictures: &off, PictureSize: &small, TaskbarProgress: &off, Browser: &edge}.Apply(&n)
	if n.Pictures || n.PictureSize != "small" || n.TaskbarProgress || n.Browser != edge {
		t.Fatalf("patched prefs = %+v", n)
	}
}
