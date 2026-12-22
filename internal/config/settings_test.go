package config

import (
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
)

// Two Kyro processes each hold their own copy of the settings: a save writes
// only what that process changed, so the other's changes are kept.
func TestSaveKeepsAnotherInstancesChanges(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	if err := (&Settings{Providers: []Provider{{Name: "spark", BaseURL: "http://a/v1"}}}).Save(); err != nil {
		t.Fatal(err)
	}
	running, _ := Load() // a Kyro screen open since this morning
	other, _ := Load()   // kyro setup or kyro plugin disable in another terminal
	other.UpsertProvider(Provider{Name: "cloud", BaseURL: "http://b/v1"})
	other.PluginsDisabled = []string{"noisy"}
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	running.Mode = "auto" // shift+tab in the open screen
	if err := running.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ := Load()
	if _, ok := got.Provider("cloud"); !ok || len(got.PluginsDisabled) != 1 || got.Mode != "auto" {
		t.Fatalf("after both saves: %+v", got)
	}

	// The other instance turns the plugin on again; a second save of the
	// open screen, of something else, does not bring the old list back.
	other.PluginsDisabled = nil
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	running.SetSubagents(3)
	if err := running.Save(); err != nil {
		t.Fatal(err)
	}
	got, _ = Load()
	if len(got.PluginsDisabled) != 0 || got.Subagents() != 3 || got.Mode != "auto" || len(got.Providers) != 2 {
		t.Fatalf("after the second round: %+v", got)
	}
	// What this process changes and then empties is removed from the file.
	running.SetSubagents(1)
	running.Save()
	running.MaxSubagents = nil
	running.Save()
	if got, _ = Load(); got.MaxSubagents != nil {
		t.Fatalf("an emptied setting stays: %v", *got.MaxSubagents)
	}
	// Defaults filled in on load are not written as if chosen.
	b, _ := os.ReadFile(SettingsPath())
	if strings.Contains(string(b), `"effort"`) || strings.Contains(string(b), "idle_timeout_sec") {
		t.Fatalf("defaults were written:\n%s", b)
	}
}

// After /reload took the extensions from the file, a save of something else
// does not write them back over a newer change made elsewhere.
func TestSaveAfterReloadKeepsNewerExtensions(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	(&Settings{PluginsDisabled: []string{"a"}}).Save()
	running, _ := Load()
	other, _ := Load()
	other.PluginsDisabled = []string{"a", "b"}
	other.Save()
	fresh, _ := Load() // /reload in the open screen
	running.TakeExtensions(fresh)
	if len(running.PluginsDisabled) != 2 {
		t.Fatalf("reload took %v", running.PluginsDisabled)
	}
	other.PluginsDisabled = nil // enabled again elsewhere
	other.Save()
	running.Mode = "auto"
	running.Save()
	if got, _ := Load(); len(got.PluginsDisabled) != 0 || got.Mode != "auto" {
		t.Fatalf("plugins %v, mode %q", got.PluginsDisabled, got.Mode)
	}
}

// Saves that overlap each use a temporary file of their own: none fails and
// settings.json is always whole.
func TestConcurrentSavesLeaveAReadableFile(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	var wg sync.WaitGroup
	errs := make(chan error, 40)
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := &Settings{Mode: "ask", Permissions: Rules{Allow: []string{strings.Repeat(fmt.Sprint(i), 1+i*200)}}}
			if i%2 == 1 {
				s, _ = Load()
				s.Permissions.Allow = []string{strings.Repeat(fmt.Sprint(i), 1+i*200)}
			}
			if err := s.Save(); err != nil {
				errs <- err
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("save failed: %v", err)
	}
	if _, err := Load(); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(Dir())
	for _, e := range entries {
		if e.Name() != "settings.json" {
			t.Errorf("left behind: %s", e.Name())
		}
	}
}

// A settings.json that another program broke is not replaced by a save.
func TestSaveRefusesBrokenSettingsFile(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, _ := Load()
	os.WriteFile(SettingsPath(), []byte(`{"providers": [],}`), 0o600)
	s.Mode = "auto"
	if err := s.Save(); err == nil || !strings.Contains(err.Error(), "nothing was saved") {
		t.Fatalf("save over a broken file: %v", err)
	}
	if b, _ := os.ReadFile(SettingsPath()); string(b) != `{"providers": [],}` {
		t.Fatalf("the file was replaced: %s", b)
	}
}

// Bypass (once called Full) is never kept as the default mode: cycling
// through the modes leaves the saved default as it was, and a Bypass saved
// by an earlier version starts as Ask.
func TestBypassIsNeverTheSavedMode(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, _ := Load()
	for _, m := range []string{"auto", "bypass"} { // shift+tab, shift+tab
		s.Mode = m
		if err := s.Save(); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := Load(); got.Mode != "auto" {
		t.Fatalf("saved mode %q, want the auto chosen before Bypass", got.Mode)
	}
	for _, m := range []string{"bypass", "Full", "full"} {
		fresh := &Settings{Mode: m}
		if err := fresh.Save(); err != nil {
			t.Fatal(err)
		}
		if b, _ := os.ReadFile(SettingsPath()); strings.Contains(strings.ToLower(string(b)), `"mode"`) {
			t.Fatalf("%s was saved: %s", m, b)
		}
		os.WriteFile(SettingsPath(), []byte(`{"mode": "`+m+`"}`), 0o600)
		if got, _ := Load(); got.Mode != "ask" {
			t.Fatalf("a saved %q starts as %q", m, got.Mode)
		}
	}
	if s.Mode != "bypass" {
		t.Fatal("Save must not change the mode the session uses")
	}
}

// A server saved before Anthropic had its own kind (the Anthropic preset, or
// an address on api.anthropic.com, as OpenAI-compatible) is moved to kind
// anthropic when the settings load; the others keep theirs.
func TestOldAnthropicServerMovesToItsKind(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	old := `{"providers":[
 {"name":"anthropic","kind":"openai","base_url":"https://api.anthropic.com/v1","key_name":"anthropic","preset":"anthropic"},
 {"name":"claude","kind":"openai","base_url":"https://api.anthropic.com/v1","preset":"custom"},
 {"name":"plain","kind":"openai","base_url":"http://api.anthropic.com/v1","preset":"custom"},
 {"name":"spark","kind":"openai","base_url":"http://10.0.0.20:8888/v1","preset":"llamacpp"},
 {"name":"old","base_url":"http://10.0.0.21:8080/v1"}
]}`
	if err := os.MkdirAll(Path(""), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"anthropic": "anthropic", "claude": "anthropic", "plain": "anthropic", "spark": "openai", "old": "openai"}
	for name, kind := range want {
		if p, _ := s.Provider(name); p.Kind != kind {
			t.Errorf("%s: kind %q, want %q", name, p.Kind, kind)
		}
	}
	if p, _ := s.Provider("anthropic"); p.KeyName != "anthropic" || p.BaseURL != "https://api.anthropic.com/v1" {
		t.Errorf("the rest of the server is kept: %+v", p)
	}
	// Anthropic's API saved with http is reached over https; a local
	// server keeps its http.
	if p, _ := s.Provider("plain"); p.BaseURL != "https://api.anthropic.com/v1" {
		t.Errorf("Anthropic over http: %+v", p)
	}
	if p, _ := s.Provider("spark"); p.BaseURL != "http://10.0.0.20:8888/v1" {
		t.Errorf("a local server: %+v", p)
	}
}

// The kind follows the address both ways when the settings load. A server
// moved off api.anthropic.com is a server by address on the OpenAI
// chat completions API again, even one saved with Anthropic's preset; one
// moved onto it is Anthropic's. A server whose address was changed the way
// an earlier version's settings editor did it (address only) is set right
// at the next start.
func TestMovedServerKindFollowsItsAddress(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	old := `{"providers":[
 {"name":"claude","kind":"anthropic","base_url":"http://192.168.1.20:8080/v1","preset":"custom"},
 {"name":"anthropic","kind":"anthropic","base_url":"http://192.168.1.21:8080/v1","preset":"anthropic"},
 {"name":"lan","kind":"openai","base_url":"https://api.anthropic.com/v1","preset":"llamacpp"},
 {"name":"plain","kind":"openai","base_url":"https://api.anthropic.com/v1","preset":"custom"}
]}`
	if err := os.MkdirAll(Path(""), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(SettingsPath(), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"claude": "openai custom", "anthropic": "openai custom", "lan": "anthropic anthropic", "plain": "anthropic anthropic"}
	for name, w := range want {
		if p, _ := s.Provider(name); p.Kind+" "+p.Preset != w {
			t.Errorf("%s: %q %q, want %s", name, p.Kind, p.Preset, w)
		}
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}

	// The address alone changed, as the settings editor once did it.
	p, _ := s.Provider("plain")
	p.BaseURL = "http://192.168.1.22:8080/v1"
	s.UpsertProvider(p)
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ = Load()
	if p, _ := s.Provider("plain"); p.Kind != "openai" || p.Preset != "custom" || p.BaseURL != "http://192.168.1.22:8080/v1" {
		t.Errorf("moved off Anthropic: %+v", p)
	}
}

// Unset, the subagent limit is automatic; a number is a limit, and a
// negative one makes it automatic again.
func TestSubagentsAutomaticByDefault(t *testing.T) {
	var s Settings
	if s.Subagents() != SubagentsAuto {
		t.Fatalf("unset: %d", s.Subagents())
	}
	s.SetSubagents(12)
	if s.Subagents() != 8 {
		t.Fatalf("at most 8: %d", s.Subagents())
	}
	s.SetSubagents(0)
	if s.Subagents() != 0 || s.MaxSubagents == nil {
		t.Fatal("0 turns them off and is kept")
	}
	s.SetSubagents(SubagentsAuto)
	if s.MaxSubagents != nil || s.Subagents() != SubagentsAuto {
		t.Fatal("automatic is saved as nothing")
	}
}

// The reasoning level is "default" until the user picks one: nothing is
// then sent. A saved xhigh, the default Kyro once wrote with every save,
// counts as the default; any other saved level, and an xhigh the user
// picked, is the user's pick and stays.
func TestEffortDefaultAndPicks(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	load := func(file string) *Settings {
		t.Helper()
		if err := os.WriteFile(SettingsPath(), []byte(file), 0o600); err != nil {
			t.Fatal(err)
		}
		s, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	os.MkdirAll(Dir(), 0o700)
	for file, want := range map[string]struct {
		effort string
		picked bool
	}{
		`{}`:                   {"default", false},
		`{"effort":"xhigh"}`:   {"default", false},
		`{"effort":"high"}`:    {"high", true},
		`{"effort":"max"}`:     {"max", true},
		`{"effort":"default"}`: {"default", false},
		`{"effort":"xhigh","effort_picked":true}`: {"xhigh", true},
	} {
		if s := load(file); s.Effort != want.effort || s.EffortPicked != want.picked {
			t.Errorf("%s: effort %q, picked %v", file, s.Effort, s.EffortPicked)
		}
	}
	s := load(`{"effort":"xhigh"}`)
	s.PickEffort("xhigh")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(); again.Effort != "xhigh" || !again.EffortPicked {
		t.Fatalf("an xhigh picked: %q %v", again.Effort, again.EffortPicked)
	}
	s.PickEffort("default")
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if again, _ := Load(); again.Effort != "default" || again.EffortPicked || strings.Contains(string(b), "effort_picked") {
		t.Fatalf("back to the default: %q %v\n%s", again.Effort, again.EffortPicked, b)
	}
}

// A setting only a newer Kyro knows outlives a save by this one, at the top
// and inside what this save leaves alone; the known ones keep their order.
func TestSaveKeepsUnknownSettings(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.WriteFile(SettingsPath(), []byte(`{
  "zz_later": {"b": [1, 2.50], "a": "<x>"},
  "Updates": "auto",
  "providers": [{"name": "spark", "base_url": "http://a/v1", "later": 7}],
  "theme": "dark",
  "aa_later": null
}`), 0o600)
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	s.Theme = "light"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	at := -1
	for _, want := range []string{`"later": 7`, `"aa_later": null`, `"zz_later": {`, `2.50`, `"a": "<x>"`} {
		i := strings.Index(string(b), want)
		if i <= at {
			t.Fatalf("%s is lost or out of order:\n%s", want, b)
		}
		at = i
	}
	if s, err = Load(); err != nil || s.Theme != "light" || s.Updates != "auto" || len(s.Providers) != 1 || strings.Count(strings.ToLower(string(b)), `"updates"`) != 1 {
		t.Fatalf("%v, %+v:\n%s", err, s, b)
	}
}
