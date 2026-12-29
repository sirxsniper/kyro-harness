package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/remote"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
)

// skillScreen is a screen with skills loaded as a session loads them, a
// real import engine, and a ReloadSkills that loads them again (counted).
type skillScreen struct {
	m       *model
	b       *Bridge
	s       *config.Settings
	ex      *ext.Extensions
	reloads int
	// multi answers a pick list of the engine's (nil: none expected).
	multi func(m *model)
}

func newSkillScreen(t *testing.T) *skillScreen {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	s, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	m := memoryModel(t)
	m.o.Settings = s
	b := NewBridge()
	m.bridge = b
	ex := ext.New(m.o.Root, t.TempDir(), "sh")
	ss := &skillScreen{m: m, b: b, s: s, ex: ex}
	m.o.Ext = ex
	ss.load()
	m.o.ReloadSkills = func() (Reloaded, error) {
		ss.reloads++
		ss.load()
		return Reloaded{}, nil
	}
	m.o.Importer = skillimport.New(skillimport.Options{Settings: s, UserDir: config.PluginsDir(), ProjectDir: config.ProjectPluginsDir,
		Trusted: config.IsTrusted, Home: t.TempDir(), HTTP: nil})
	return ss
}

// load loads the plugins and skills as main.go's loadSkills does.
func (ss *skillScreen) load() {
	s := ss.s
	ss.ex.Plugins.LoadWith(ext.LoadOptions{UserDir: config.PluginsDir(), Disabled: s.PluginsDisabled, ProgramsOn: s.ProgramsOn})
	srcs := append(ext.OtherSkillSources(s.OtherSkills), ss.ex.Plugins.SkillSources()...)
	ss.ex.Skills.Load(config.SkillsDir(), "", srcs...)
	ss.ex.Skills.SetDisabled(s.SkillsDisabled)
}

func writeSkill(t *testing.T, dir, name, front, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "SKILL.md"), []byte("---\nname: "+name+"\n"+front+"---\n"+body+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// run runs cmd in the background as the program does, taking what the
// bridge brings into the screen meanwhile, and answering each question
// box with answer (the option's label; "" presses Esc) and each pick list
// with pick; it returns the messages cmd ended with.
func (ss *skillScreen) run(t *testing.T, cmd tea.Cmd, answer func(q string) string) {
	t.Helper()
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	deadline := time.After(20 * time.Second)
	for {
		select {
		case msg := <-ss.b.q:
			ss.update(t, msg)
		case msg := <-done:
			ss.update(t, msg)
			// What it said after it ended.
			for {
				select {
				case msg := <-ss.b.q:
					ss.update(t, msg)
				default:
					return
				}
			}
		case <-deadline:
			t.Fatalf("the command did not end; ask %v, pick %v, said:\n%s", ss.m.ask != nil, ss.m.pick != nil, strings.Join(printedText(ss.m), "\n"))
		}
		if p := ss.m.pick; p != nil && ss.multi != nil && strings.Contains(p.title, "space or enter ticks one") {
			ss.multi(ss.m)
		}
		if a := ss.m.ask; a != nil {
			want := answer(a.q.Text)
			if want == "" {
				ss.m.Update(tea.KeyMsg{Type: tea.KeyEsc})
				ss.m.Update(heldKeyMsg{id: ss.m.guard.heldID}) // the Esc is held to see what follows it
				continue
			}
			for i, o := range a.q.Options {
				if o == want {
					a.sel = i
				}
			}
			ss.m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		}
	}
}

func (ss *skillScreen) update(t *testing.T, msg tea.Msg) {
	if msg != nil {
		ss.m.Update(msg) // what a message does to the screen is done at once; its commands only print
	}
}

// /skills: grouped rows, enter turns one off and on (saved, loaded again
// once when idle); while Kyro works the change waits for its end.
func TestSkillsPickerToggles(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	writeSkill(t, config.SkillsDir(), "release", "description: Cut a release.\n", "Bump the version.")
	ss.load()
	m.slash("/skills")
	if m.pick == nil || m.pick.title != "Skills · enter turns one on or off · new conversations use the change" {
		t.Fatalf("no list: %v", m.pick)
	}
	got := labels(m.pick)
	if strings.Join(got[:3], "|") != "+ Add from a link|Found on this computer|Other apps' skill folders" {
		t.Fatalf("first rows %q", got)
	}
	groups := map[string]bool{}
	for _, g := range m.pick.groups {
		groups[g] = true
	}
	if !groups["Yours"] || !groups["Built into Kyro"] {
		t.Fatalf("groups %v", m.pick.groups)
	}
	pickRow(t, m, "● release")
	if !ss.s.SkillDisabled("release") || ss.reloads != 1 {
		t.Fatalf("off: %v, reloads %d", ss.s.SkillsDisabled, ss.reloads)
	}
	if fresh, _ := config.Load(); !fresh.SkillDisabled("release") {
		t.Fatal("not saved")
	}
	if !strings.Contains(lastSaid(m), "Turned release off. New conversations use the change.") {
		t.Fatal(lastSaid(m))
	}
	if m.pick == nil || !strings.Contains(strings.Join(labels(m.pick), "|"), "○ release") {
		t.Fatalf("the list again: %q", labels(m.pick))
	}
	m.running = true
	pickRow(t, m, "○ release")
	if ss.s.SkillDisabled("release") || ss.reloads != 1 || !m.skillsWait {
		t.Fatalf("on while working: %v reloads %d", ss.s.SkillsDisabled, ss.reloads)
	}
	if !strings.Contains(lastSaid(m), "It applies when Kyro finishes") {
		t.Fatal(lastSaid(m))
	}
	for _, it := range m.pick.items {
		if strings.HasSuffix(it.Label, " release") && !strings.Contains(it.Detail, "applies when Kyro finishes") {
			t.Fatalf("the row says the change waits: %+v", it)
		}
	}
	m.running = false
	m.skillsAfterTurn()
	if ss.reloads != 2 || m.skillsWait {
		t.Fatalf("after the turn: reloads %d", ss.reloads)
	}
	// d shows the skill's details.
	m.slash("/skills")
	for i, it := range m.pick.items {
		if strings.HasSuffix(it.Label, " release") {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("d")})
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "folder") || !strings.Contains(out, "Cut a release.") {
		t.Fatalf("details:\n%s", out)
	}
}

// /skills add <folder>: the engine's preview shown, one question, the
// result line; installed, listed and loaded again. Esc installs nothing.
func TestSkillsAddFlow(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	src := writeSkill(t, t.TempDir(), "pdf", "description: Use this skill whenever the user wants to do anything with PDF files.\n", "Read the PDF with pypdf.")
	// Esc first: nothing is written.
	cmd := m.cmdSkills("add " + src)
	ss.run(t, cmd, func(string) string { return "" })
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "pdf")); err == nil {
		t.Fatal("installed with no answer")
	}
	if !strings.Contains(lastSaid(m), "Nothing was installed.") || m.skillBusy {
		t.Fatal(lastSaid(m))
	}
	asked := ""
	cmd = m.cmdSkills("add " + src)
	ss.run(t, cmd, func(q string) string { asked = q; return "Install" })
	if asked != "Install it?" {
		t.Fatalf("asked %q", asked)
	}
	out := strings.Join(printedText(m), "\n")
	for _, w := range []string{"Skill pdf", "It adds instructions only; nothing in it runs by itself.", "Installed pdf. New conversations list it; this one can load it now."} {
		if !strings.Contains(out, w) {
			t.Fatalf("%q not shown:\n%s", w, out)
		}
	}
	if _, err := os.Stat(filepath.Join(config.PluginsDir(), "pdf", "skills", "pdf", "SKILL.md")); err != nil {
		t.Fatal("not installed")
	}
	if ss.reloads != 1 {
		t.Fatalf("reloads %d", ss.reloads)
	}
	m.slash("/skills")
	found := false
	for i, it := range m.pick.items {
		if it.Label == "● pdf" && m.groupOf(i) == "Installed (from links)" {
			found = true
		}
	}
	if !found {
		t.Fatalf("not listed as installed: %q %v", labels(m.pick), m.pick.groups)
	}
	// While Kyro works, an install waits.
	m.pick = nil
	m.running = true
	if m.cmdSkills("add " + src); !strings.Contains(lastSaid(m), "Wait for Kyro to finish first") {
		t.Fatal(lastSaid(m))
	}
}

// groupOf is the heading item i is under.
func (m *model) groupOf(i int) string {
	g := ""
	for j := 0; j <= i; j++ {
		if h, ok := m.pick.groups[j]; ok {
			g = h
		}
	}
	return g
}

// /settings: the Skills row counts them and opens /skills; Other tools'
// skill folders has its own row.
func TestSettingsSkillsRow(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	writeSkill(t, config.SkillsDir(), "release", "description: Cut a release.\n", "x")
	ss.s.SetSkillEnabled("release", false)
	ss.load()
	var row, folders string
	for _, sec := range m.settingsSections() {
		for _, it := range sec.items {
			switch it.Value {
			case "skills":
				row = it.Detail
			case "otherskills":
				folders = it.Label + " · " + it.Detail
			}
		}
	}
	on := len(ss.ex.Skills.List()) - 1
	if row != strings.Join([]string{itoa(on) + " on", "1 off", "turn on or off, add from a link"}, " · ") {
		t.Fatalf("Skills row %q", row)
	}
	if folders != "Other apps' skill folders · 0 · add or remove, or use another app's" {
		t.Fatalf("folders row %q", folders)
	}
	m.configItem("skills")
	if m.pick == nil || !strings.HasPrefix(m.pick.title, "Skills · ") {
		t.Fatal("the row opens /skills")
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// Other apps' skill folders: one added by its path after the engine's
// question, listed with its skills, then no longer used.
func TestOtherSkillFoldersRow(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	dir := t.TempDir()
	writeSkill(t, dir, "brave-search", "description: Search the web with Brave.\n", "x")
	m.configItem("otherskills")
	if m.pick == nil || labels(m.pick)[0] != "+ Add a folder" {
		t.Fatal("no list")
	}
	pickRow(t, m, "+ Add a folder")
	if m.input == nil {
		t.Fatal("no field")
	}
	in := m.input
	m.input = nil
	asked := ""
	ss.run(t, in.onSubmit(dir), func(q string) string { asked = q; return "Use them" })
	if asked != "Use these skills folders?" || len(ss.s.OtherSkills) != 1 || ss.reloads != 1 {
		t.Fatalf("asked %q, folders %v, reloads %d", asked, ss.s.OtherSkills, ss.reloads)
	}
	if fresh, _ := config.Load(); len(fresh.OtherSkills) != 1 {
		t.Fatal("not saved")
	}
	m.configItem("otherskills")
	if got := m.pick.items[len(m.pick.items)-1]; got.Detail != "1 skill" {
		t.Fatalf("the folder's row: %+v", got)
	}
	m.pick.sel = len(m.pick.items) - 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pickRow(t, m, "Stop using it")
	if len(ss.s.OtherSkills) != 0 || ss.reloads != 2 {
		t.Fatalf("still used: %v", ss.s.OtherSkills)
	}
}

// /skill:name starts a skill only the user starts, with its arguments put
// in; an off skill is refused, saying how to turn it on.
func TestSkillCommandUserOnly(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	writeSkill(t, config.SkillsDir(), "ship", "description: Ship a release.\ndisable-model-invocation: true\n", "Ship version $ARGUMENTS now.")
	writeSkill(t, config.SkillsDir(), "quiet", "description: Off.\n", "x")
	ss.s.SetSkillEnabled("quiet", false)
	ss.load()
	m.startSkill("ship", "1.2.0", "/skill:ship 1.2.0")
	if !m.running {
		t.Fatalf("not sent: %q", lastSaid(m))
	}
	got := m.sentInput.Prompt
	if !strings.Contains(got, "[Kyro] The user chose the skill «ship» for this message: use it as guidance for this task. Its instructions:") ||
		!strings.Contains(got, "Ship version 1.2.0 now.") {
		t.Fatalf("%q", got)
	}
	m.running = false
	m.startSkill("quiet", "", "/skill:quiet")
	if m.running || !strings.Contains(lastSaid(m), "turned off") || !strings.Contains(lastSaid(m), "/skills turns it on") {
		t.Fatalf("an off skill: %q", lastSaid(m))
	}
	// In the list, the user-only skill has its own mark.
	m.slash("/skills")
	if !strings.Contains(strings.Join(labels(m.pick), "|"), "◐ ship") {
		t.Fatalf("%q", labels(m.pick))
	}
}

// desktop.extensions' skill rows: their state as saved, what the loaded
// list says until a reload, the bundle and where they came from.
func TestDesktopExtensionsSkillRows(t *testing.T) {
	m, v := deskModel(t)
	dir := t.TempDir()
	writeSkill(t, dir, "pdf", "description: PDFs.\n", "x")
	writeSkill(t, dir, "ship", "description: Ship.\ndisable-model-invocation: true\n", "x")
	ex := ext.New(m.o.Root, t.TempDir(), "sh")
	ex.Skills.Load(dir, "")
	m.o.Ext = ex
	m.o.Settings.SetSkillEnabled("pdf", false) // saved, not loaded yet
	r := deskRun(t, m, v, remote.Command{Type: "desktop.extensions", ID: "e1"})
	res, _ := r["result"].(map[string]any)
	rows := map[string]map[string]any{}
	for _, s := range res["skills"].([]any) {
		row := s.(map[string]any)
		rows[row["name"].(string)] = row
	}
	if p := rows["pdf"]; p["state"] != "off" || p["after_reload"] != "off" || p["source"] != "user" {
		t.Fatalf("pdf %v", p)
	}
	if s := rows["ship"]; s["state"] != "user-only" || s["after_reload"] != nil {
		t.Fatalf("ship %v", s)
	}
	for _, k := range []string{"bundle", "origin", "from", "hidden"} {
		if _, ok := rows["pdf"][k]; !ok {
			t.Fatalf("no %s in %v", k, rows["pdf"])
		}
	}
	mem, _ := res["memory"].([]any)
	if mem == nil {
		t.Fatalf("memory rows: %v", res["memory"])
	}
}

// desktop.config set skills_disabled: saved, and loaded again at once
// when Kyro is idle.
func TestDeskConfigSkillsDisabled(t *testing.T) {
	m, v := deskModel(t)
	reloads := 0
	m.o.ReloadSkills = func() (Reloaded, error) { reloads++; return Reloaded{}, nil }
	r := deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "s1", Args: "set", Name: "skills_disabled", Value: json.RawMessage(`["xlsx"," ","PDF"]`)})
	if r["status"] == remote.Refused || !m.o.Settings.SkillDisabled("pdf") || !m.o.Settings.SkillDisabled("xlsx") || reloads != 1 {
		t.Fatalf("%v %v reloads %d", r, m.o.Settings.SkillsDisabled, reloads)
	}
	if fresh, _ := config.Load(); !fresh.SkillDisabled("xlsx") {
		t.Fatal("not saved")
	}
	got := asJSON(r["result"])
	if l, _ := got["skills_disabled"].([]any); len(l) != 2 {
		t.Fatalf("read back %v", got["skills_disabled"])
	}
	m.running = true
	deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "s2", Args: "set", Name: "skills_disabled", Value: json.RawMessage(`[]`)})
	if reloads != 1 || !m.skillsWait || len(m.o.Settings.SkillsDisabled) != 0 {
		t.Fatalf("while working: reloads %d", reloads)
	}
	if r := deskRun(t, m, v, remote.Command{Type: "desktop.config", ID: "s3", Args: "set", Name: "skills_disabled", Value: json.RawMessage(`"pdf"`)}); r["status"] != remote.Refused {
		t.Fatalf("not a list: %v", r)
	}
}

// desktop.memory works on memory's store: yours and this project's notes,
// named u-… and p-….
func TestDesktopMemoryScopes(t *testing.T) {
	m, v := deskModel(t)
	r := deskRun(t, m, v, remote.Command{Type: "desktop.memory", ID: "m1", Args: "add", Value: json.RawMessage(`{"text":"I use a Pixel 9.","scope":"user"}`)})
	res, _ := r["result"].(map[string]any)
	list, _ := res["memory"].([]any)
	if len(list) != 1 {
		t.Fatalf("added: %v", r)
	}
	row := list[0].(map[string]any)
	if !strings.HasPrefix(row["id"].(string), "u-") || row["scope"] != "user" || row["kind"] != "user" {
		t.Fatalf("row %v", row)
	}
	if n, _, _ := m.o.Memory.Count(testSlug); n != 1 {
		t.Fatal("not in the store")
	}
}

// A collection: the engine's "which?" in the question box, then its pick
// list, where space ticks a row and the first row installs the ticked.
func TestSkillsAddPickList(t *testing.T) {
	ss := newSkillScreen(t)
	m := ss.m
	src := t.TempDir()
	for _, n := range []string{"alpha", "beta", "gamma"} {
		writeSkill(t, filepath.Join(src, "skills"), n, "description: The "+n+" skill.\n", "Do "+n+".")
	}
	var rows []string
	ss.multi = func(m *model) {
		rows = labels(m.pick)
		for i, l := range rows {
			if l == "[ ] beta" {
				m.pick.sel = i
			}
		}
		m.Update(tea.KeyMsg{Type: tea.KeySpace}) // beta ticked
		m.pick.sel = 0
		m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // install the ticked one
	}
	asked := []string{}
	ss.run(t, m.cmdSkills("add "+src), func(q string) string {
		asked = append(asked, q)
		if strings.HasPrefix(q, "Install") {
			return "Install"
		}
		return "Choose"
	})
	if len(rows) != 4 || rows[0] != "Install nothing (tick some first)" || rows[1] != "[ ] alpha" {
		t.Fatalf("the pick list %q (asked %q)", rows, asked)
	}
	var got []string
	entries, _ := os.ReadDir(config.PluginsDir())
	for _, e := range entries {
		skills, _ := os.ReadDir(filepath.Join(config.PluginsDir(), e.Name(), "skills"))
		for _, sk := range skills {
			got = append(got, sk.Name())
		}
	}
	if strings.Join(got, ",") != "beta" {
		t.Fatalf("installed %v; said:\n%s", got, strings.Join(printedText(m), "\n"))
	}
}
