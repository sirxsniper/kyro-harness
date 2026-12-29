package config

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Skills turned off are kept in the user's settings, in any case, sorted,
// each once; another process's save of them is what a reload takes.
func TestSkillsDisabledSaveAndTake(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if s.SkillDisabled("pdf") || s.SetSkillEnabled("pdf", true) {
		t.Fatal("skills are on unless listed")
	}
	if !s.SetSkillEnabled("xlsx", false) || !s.SetSkillEnabled("PDF", false) || s.SetSkillEnabled("pdf", false) {
		t.Fatalf("turning off: %v", s.SkillsDisabled)
	}
	if !s.SkillDisabled("Pdf") || !slices.Equal(s.SkillsDisabled, []string{"PDF", "xlsx"}) {
		t.Fatalf("sorted, any case, once: %v", s.SkillsDisabled)
	}
	if !s.SetProgramsOn("hookify", true) || !s.ProgramsOn("HOOKIFY") || s.SetProgramsOn("hookify", true) {
		t.Fatalf("programs: %v", s.PluginPrograms)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(SettingsPath())
	if !strings.Contains(string(b), `"skills_disabled": [`) || !strings.Contains(string(b), `"plugin_programs_on": [`) {
		t.Fatalf("saved:\n%s", b)
	}

	// Another process turns pdf on again and xlsx stays off; this one takes it.
	other, _ := Load()
	other.SetSkillEnabled("pdf", true)
	other.SetPluginEnabled("bundle", false)
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	before := SkillSettingsText()
	fresh, _ := Load()
	s.TakeSkillSettings(fresh)
	if s.SkillDisabled("pdf") || !s.SkillDisabled("xlsx") || !s.PluginDisabled("bundle") {
		t.Fatalf("taken: %v %v", s.SkillsDisabled, s.PluginsDisabled)
	}
	// Taken as read: this process's next save does not write them back.
	s.Effort = "low"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(); again.SkillDisabled("pdf") || !again.SkillDisabled("xlsx") {
		t.Fatalf("after save: %v", again.SkillsDisabled)
	}
	if SkillSettingsText() != before {
		t.Fatalf("the skill settings did not change, their text did:\n%s\n%s", before, SkillSettingsText())
	}
	if !s.SetSkillEnabled("xlsx", true) || s.SkillsDisabled != nil {
		t.Fatalf("the last one on leaves none: %v", s.SkillsDisabled)
	}
}

// /reload takes the new keys as it takes the old ones, as read from the file.
func TestTakeExtensionsNewKeys(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	os.WriteFile(SettingsPath(), []byte(`{"skills_disabled": ["a"], "plugin_programs_on": ["p"], "memory": "off", "memory_auto": "off", "share_with_kyro_code": false}`), 0o600)
	s, _ := Load()
	if s.MemoryOn() || s.MemoryAutoOn() || s.SharesWithCode() || !s.SkillDisabled("A") || !s.ProgramsOn("p") {
		t.Fatalf("read: %+v", s)
	}
	os.WriteFile(SettingsPath(), []byte(`{"skills_disabled": ["b"], "memory": "on"}`), 0o600)
	fresh, _ := Load()
	s.TakeExtensions(fresh)
	if !s.MemoryOn() || !s.MemoryAutoOn() || !s.SharesWithCode() || s.SkillDisabled("a") || !s.SkillDisabled("b") || s.ProgramsOn("p") {
		t.Fatalf("taken: %+v", s)
	}
	for _, k := range []string{"skills_disabled", "plugin_programs_on", "memory", "memory_auto", "share_with_kyro_code"} {
		if string(s.synced[k]) != string(fresh.synced[k]) {
			t.Errorf("%s not taken as read: %s vs %s", k, s.synced[k], fresh.synced[k])
		}
	}
	// None of them is a project's to set.
	var nilS *Settings
	if !nilS.MemoryOn() || !nilS.MemoryAutoOn() || !nilS.SharesWithCode() || nilS.ProgramsOn("p") {
		t.Fatal("defaults")
	}
}

// Kyro Code keeps memory in its home; Kyro Desktop in Kyro Code's when it
// shares and may, and in its own when it runs on a home of its own only.
func TestMemoryRootSharing(t *testing.T) {
	code, desk := t.TempDir(), t.TempDir()
	os.WriteFile(filepath.Join(code, "settings.json"), []byte("{}"), 0o600) // Kyro Code is on this computer
	t.Setenv("KYRO_HOME", code)
	t.Setenv("KYRO_DESKTOP_HOME", desk)
	s := &Settings{}
	if got := MemoryRoot(s); got != filepath.Join(code, "memory") {
		t.Fatalf("Kyro Code: %s", got)
	}
	if SharedPluginsDir(s) != "" || ImportsDir(s) != filepath.Join(code, "plugins") {
		t.Fatalf("Kyro Code imports: %q %q", SharedPluginsDir(s), ImportsDir(s))
	}
	if h, ok := CodeHome(); !ok || h != code {
		t.Fatalf("CodeHome from Kyro Code: %q %v", h, ok)
	}

	product.Set(product.KyroDesktop)
	defer product.Set(product.KyroCode)
	if got := MemoryRoot(s); got != filepath.Join(code, "memory") {
		t.Fatalf("Kyro Desktop shared: %s", got)
	}
	if SharedPluginsDir(s) != filepath.Join(code, "plugins") || ImportsDir(s) != filepath.Join(code, "plugins") {
		t.Fatalf("Kyro Desktop imports: %q %q", SharedPluginsDir(s), ImportsDir(s))
	}
	off := false
	s.ShareWithCode = &off
	if got := MemoryRoot(s); got != filepath.Join(desk, "memory") || SharedPluginsDir(s) != "" || ImportsDir(s) != filepath.Join(desk, "plugins") {
		t.Fatalf("Kyro Desktop not sharing: %s %q %q", got, SharedPluginsDir(s), ImportsDir(s))
	}
	s.ShareWithCode = nil
	// A test or portable home of its own, with no KYRO_HOME: never ~/.kyro.
	t.Setenv("KYRO_HOME", "")
	if _, ok := CodeHome(); ok {
		t.Fatal("CodeHome must not be ok for an isolated Kyro Desktop home")
	}
	if got := MemoryRoot(s); got != filepath.Join(desk, "memory") || SharedPluginsDir(s) != "" {
		t.Fatalf("isolated Kyro Desktop: %s %q", got, SharedPluginsDir(s))
	}
}

func TestPluginDataDir(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	d := PluginDataDir("pdf")
	if st, err := os.Stat(d); err != nil || !st.IsDir() || d != Path("plugins-data", "pdf") {
		t.Fatalf("made on first use: %s %v", d, err)
	}
	if got := PluginDataDir("../x"); filepath.Dir(got) != Path("plugins-data") {
		t.Fatalf("stays inside plugins-data: %s", got)
	}
}

// The memory switches another process saved (kyro memory off, kyro memory
// auto off) are taken alone, at a new conversation, never with the skill
// settings (loaded again in the middle of one); either way this process's
// next save keeps what the file has.
func TestTakeMemorySwitches(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	s, _ := Load()
	if !s.MemoryOn() || !s.MemoryAutoOn() {
		t.Fatal("on by default")
	}
	other, _ := Load()
	other.Memory, other.MemoryAuto = "off", "off"
	other.SkillsDisabled = []string{"foo"}
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	fresh, _ := Load()
	s.TakeSkillSettings(fresh)
	if !s.MemoryOn() || !s.MemoryAutoOn() || !s.SkillDisabled("foo") {
		t.Fatalf("taken with the skill settings: %q %q, skills off %v", s.Memory, s.MemoryAuto, s.SkillsDisabled)
	}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(); again.MemoryOn() || again.MemoryAutoOn() {
		t.Fatalf("a save after the skill settings wrote the switches back: %q %q", again.Memory, again.MemoryAuto)
	}
	other.Memory, other.MemoryAuto = "", "off"
	if err := other.Save(); err != nil {
		t.Fatal(err)
	}
	fresh, _ = Load()
	s.TakeMemorySettings(fresh)
	if !s.MemoryOn() || s.MemoryAutoOn() {
		t.Fatalf("not taken alone: %q %q", s.Memory, s.MemoryAuto)
	}
	s.Effort = "low"
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	if again, _ := Load(); !again.MemoryOn() || again.MemoryAutoOn() {
		t.Fatalf("this process's save wrote them back: %q %q", again.Memory, again.MemoryAuto)
	}
	// They are no part of what decides the skills a conversation lists.
	if strings.Contains(SkillSettingsText(), "memory") {
		t.Fatalf("in the skills' fingerprint: %s", SkillSettingsText())
	}
}

// Without Kyro Code on this computer (no settings.json and no bin folder
// in its home), Kyro Desktop shares nothing: it keeps its own memory and
// imports, and makes no ~/.kyro. Once Kyro Code is there, it shares.
func TestNoSharingWithoutKyroCode(t *testing.T) {
	user, desk := t.TempDir(), t.TempDir()
	t.Setenv("KYRO_HOME", "")
	t.Setenv("KYRO_DESKTOP_HOME", "")
	t.Setenv("USERPROFILE", user)
	t.Setenv("HOME", user)
	t.Setenv("APPDATA", desk)
	product.Set(product.KyroDesktop)
	defer product.Set(product.KyroCode)
	s := &Settings{}
	code := filepath.Join(user, ".kyro")
	if _, ok := CodeHome(); ok {
		t.Fatal("CodeHome is ok with no Kyro Code")
	}
	if got := MemoryRoot(s); strings.HasPrefix(got, code) || SharedPluginsDir(s) != "" || strings.HasPrefix(ImportsDir(s), code) {
		t.Fatalf("shares with no Kyro Code: %s %q %q", got, SharedPluginsDir(s), ImportsDir(s))
	}
	if _, err := os.Stat(code); err == nil {
		t.Fatal("~/.kyro was made")
	}
	// An empty ~/.kyro (made by something else) is not Kyro Code either.
	os.MkdirAll(filepath.Join(code, "memory"), 0o700)
	if _, ok := CodeHome(); ok {
		t.Fatal("CodeHome is ok for a ~/.kyro Kyro Code never made")
	}
	os.MkdirAll(filepath.Join(code, "bin"), 0o700)
	if got := MemoryRoot(s); got != filepath.Join(code, "memory") {
		t.Fatalf("Kyro Code installed later: %s", got)
	}
}
