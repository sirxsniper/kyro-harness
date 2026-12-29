package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	memstore "github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// testSlug is the project's name in memory in these tests.
const testSlug = "proj-0a1b2c3d"

func memoryModel(t *testing.T) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	st := memstore.Open(t.TempDir(), memstore.Options{SSHConfig: "-"})
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir(), Memory: st, MemProject: testSlug})
	m.Update(teaSize(120, 40))
	return m
}

func typeIn(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
}

// pickRow moves the open list to the row whose label starts with label
// and presses enter.
func pickRow(t *testing.T, m *model, label string) {
	t.Helper()
	if m.pick == nil {
		t.Fatalf("no list to pick %q from; said %q", label, lastSaid(m))
	}
	for i, it := range m.pick.items {
		if strings.HasPrefix(it.Label, label) {
			m.pick.sel = i
			m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			return
		}
	}
	t.Fatalf("no %q in %q", label, labels(m.pick))
}

// /memory: add a note (whose it is asked), change it, undo the change,
// delete it, each from the list; the notes are memory's.
func TestMemoryScreenAddChangeDelete(t *testing.T) {
	m := memoryModel(t)
	m.slash("/memory")
	if m.pick == nil || m.pick.items[0].Label != "+ Add a memory" {
		t.Fatal("the list opens with a way to add one")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input == nil || m.input.label != "New memory" {
		t.Fatal("adding asks for the text")
	}
	typeIn(m, "Deploys go through make release.")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pickRow(t, m, "This project's")
	notes := m.o.Memory.Notes(memstore.Project, testSlug)
	if len(notes) != 1 || notes[0].Text != "Deploys go through make release." || m.o.MemoryCount != 1 || notes[0].Source != "user" {
		t.Fatalf("saved: %+v (count %d)", notes, m.o.MemoryCount)
	}
	m.slash("/memory")
	pickRow(t, m, "Project: Deploys")
	pickRow(t, m, "Change it")
	if m.input == nil || m.input.text != "Deploys go through make release." {
		t.Fatal("changing starts from its text")
	}
	m.input.text = "Deploys go through make ship."
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := m.o.Memory.Notes(memstore.Project, testSlug)[0]; got.Text != "Deploys go through make ship." || got.Previous != "Deploys go through make release." {
		t.Fatalf("changed: %+v", got)
	}
	m.slash("/memory")
	pickRow(t, m, "Project: Deploys")
	pickRow(t, m, "Undo the last change")
	if got := m.o.Memory.Notes(memstore.Project, testSlug)[0].Text; got != "Deploys go through make release." {
		t.Fatalf("undone: %q", got)
	}
	m.slash("/memory")
	pickRow(t, m, "Project: Deploys")
	pickRow(t, m, "Delete it")
	if m.pick == nil || !strings.Contains(m.pick.title, "Delete this memory?") {
		t.Fatal("deleting asks first")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if len(m.o.Memory.Notes(memstore.Project, testSlug)) != 0 || m.o.MemoryCount != 0 {
		t.Fatal("deleted")
	}
	out := strings.Join(printedText(m), "\n")
	for _, want := range []string{"Memory saved (this project's): Deploys", "Memory changed:", "Memory back to:", "Memory deleted:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("%q is not said:\n%s", want, out)
		}
	}
}

// The list's groups: the counts first, the four first rows, then yours,
// this project's and the machines, each under its heading.
func TestMemoryScreenGroups(t *testing.T) {
	m := memoryModel(t)
	st := m.o.Memory
	if _, err := st.Save(memstore.Note{Text: "The charades page runs in CT 132 on 192.0.2.4.", Subject: "ct132 charades", Kind: "host", Hosts: []string{"192.0.2.4", "CT 132"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Save(memstore.Note{Text: "Releases are cut from main.", Kind: "project", Project: testSlug}); err != nil {
		t.Fatal(err)
	}
	if err := st.Record([]memstore.HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.4"}}, memstore.Activity{At: time.Now(), Project: m.o.Root, Commands: []string{"systemctl status nginx"}, OK: true}); err != nil {
		t.Fatal(err)
	}
	m.slash("/memory")
	p := m.pick
	if p.title != "Memory · 1 yours · 1 this project · 1 machine · search, add, change or delete" {
		t.Fatalf("title %q", p.title)
	}
	got := labels(p)
	want := []string{"+ Add a memory", "Search memory…", "Memory: on", "Automatic saving: on"}
	if len(got) < 7 || strings.Join(got[:4], "|") != strings.Join(want, "|") {
		t.Fatalf("rows %q", got)
	}
	if p.groups[4] != "Yours (every project)" || p.groups[5] != "This project" || p.groups[6] != "Machines" {
		t.Fatalf("groups %v", p.groups)
	}
	if !strings.HasPrefix(got[4], "Machine · ct132 charades: The charades page") || !strings.HasPrefix(got[5], "Project: Releases") || !strings.HasPrefix(got[6], "192.0.2.4 (root)") {
		t.Fatalf("rows %q", got)
	}
	view := ansi.Strip(m.View())
	for _, w := range []string{"YOURS (EVERY PROJECT)", "THIS PROJECT", "MACHINES", "last used"} {
		if !strings.Contains(view, w) {
			t.Fatalf("the screen lacks %q:\n%s", w, view)
		}
	}
	// A machine: what was done there.
	pickRow(t, m, "192.0.2.4")
	pickRow(t, m, "Show what was done")
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "systemctl status nginx") {
		t.Fatalf("activity:\n%s", out)
	}
	// Search finds the note by its container, written another way.
	m.slash("/memory")
	pickRow(t, m, "Search memory")
	typeIn(m, "lxc 132")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || !strings.Contains(strings.Join(labels(m.pick), "\n"), "ct132 charades") {
		t.Fatalf("search: %v %q", m.pick != nil, lastSaid(m))
	}
}

// A note moves between yours and this project's, and one that says how to
// work moves to KYRO.md after a question (yours: ~/.kyro/KYRO.md).
func TestMemoryMoveScopeAndToKyroMD(t *testing.T) {
	home := t.TempDir()
	t.Setenv("KYRO_HOME", home)
	m := memoryModel(t)
	st := m.o.Memory
	st.Save(memstore.Note{Text: "The NAS is at 192.0.2.9.", Kind: "project", Project: testSlug})
	m.slash("/memory")
	pickRow(t, m, "Project: The NAS")
	pickRow(t, m, "Move to yours")
	if u := st.Notes(memstore.User, ""); len(u) != 1 || len(st.Notes(memstore.Project, testSlug)) != 0 {
		t.Fatalf("moved to yours: %+v", u)
	}
	m.slash("/memory")
	pickRow(t, m, "Project: The NAS")
	pickRow(t, m, "Move to this project")
	if len(st.Notes(memstore.Project, testSlug)) != 1 {
		t.Fatal("moved back")
	}
	st.Save(memstore.Note{Text: "Always use pnpm, never npm.", Kind: "user"})
	m.slash("/memory")
	pickRow(t, m, "About you: Always use pnpm")
	pickRow(t, m, "Move to KYRO.md")
	if m.pick == nil || !strings.Contains(m.pick.title, "Move this to your KYRO.md (every project)?") {
		t.Fatalf("asks first: %v", m.pick)
	}
	pickRow(t, m, "Move it")
	b, _ := os.ReadFile(filepath.Join(home, "KYRO.md"))
	if !strings.Contains(string(b), "- Always use pnpm, never npm.\n") || len(st.Notes(memstore.User, "")) != 0 {
		t.Fatalf("KYRO.md:\n%s", b)
	}
	if !strings.Contains(lastSaid(m), "Moved to your KYRO.md") {
		t.Fatal(lastSaid(m))
	}
}

// The switches: enter turns each off and on, saved to the settings, said;
// automatic saving reads off while memory is off; --no-memory says so.
func TestMemoryToggleRows(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m := memoryModel(t)
	s, _ := config.Load()
	m.o.Settings = s
	m.slash("/memory")
	pickRow(t, m, "Memory: on")
	if fresh, _ := config.Load(); fresh.MemoryOn() {
		t.Fatal("memory off is saved")
	}
	if m.pick == nil || !strings.Contains(strings.Join(labels(m.pick), "|"), "Memory: off|Automatic saving: off (memory is off)") {
		t.Fatalf("the list again: %q", labels(m.pick))
	}
	pickRow(t, m, "Memory: off")
	pickRow(t, m, "Automatic saving: on")
	if fresh, _ := config.Load(); !fresh.MemoryOn() || fresh.MemoryAutoOn() {
		t.Fatal("memory on, automatic saving off, saved")
	}
	if !strings.Contains(lastSaid(m), "Automatic saving is off") {
		t.Fatal(lastSaid(m))
	}
	// /settings has the same switches.
	var rows []string
	for _, sec := range m.settingsSections() {
		if sec.name == "Memory" {
			for _, it := range sec.items {
				rows = append(rows, it.Label+": "+it.Detail)
			}
		}
	}
	if strings.Join(rows, "|") != "Memory: on|Automatic saving: off|Notes: 0 yours · 0 this project · 0 machines · search, add, change or delete" {
		t.Fatalf("settings rows %q", rows)
	}
	m.o.NoMemory = true
	if got := m.memorySwitchLine(false); got != "off for this session (--no-memory)" {
		t.Fatal(got)
	}
}

// Memory is outside the prompt: a change in /memory loads nothing again.
func TestMemoryEditNoReload(t *testing.T) {
	m := memoryModel(t)
	reloads := 0
	m.o.Reload = func() (Reloaded, error) { reloads++; return Reloaded{}, nil }
	m.o.ReloadSkills = func() (Reloaded, error) { reloads++; return Reloaded{}, nil }
	m.slash("/memory")
	pickRow(t, m, "+ Add a memory")
	typeIn(m, "The build needs Go 1.27.")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pickRow(t, m, "Yours")
	if len(m.o.Memory.Notes(memstore.User, "")) != 1 {
		t.Fatal("not saved")
	}
	m.slash("/memory")
	pickRow(t, m, "About you: The build")
	pickRow(t, m, "Delete it")
	pickRow(t, m, "Delete it")
	if reloads != 0 || len(m.o.Memory.Notes(memstore.User, "")) != 0 {
		t.Fatalf("loaded again %d times", reloads)
	}
}

// /host with no words offers the machines memory recorded, newest first,
// each as /host takes it (a container: the machine it runs on).
func TestHostPickerOffersMachines(t *testing.T) {
	m := memoryModel(t)
	st := m.o.Memory
	st.Record([]memstore.HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.4"}}, memstore.Activity{At: time.Now().Add(-time.Hour), OK: true})
	st.Record([]memstore.HostUse{{Kind: "pct", User: "root", Address: "192.0.2.4", CT: "132", Via: "192.0.2.4"}}, memstore.Activity{At: time.Now(), OK: true})
	m.slash("/host")
	if m.pick == nil || !strings.HasPrefix(m.pick.title, "Host mode · the machines Kyro worked on") {
		t.Fatalf("no list: %q", lastSaid(m))
	}
	got := labels(m.pick)
	if len(got) != 3 || got[0] != "root@192.0.2.4" || got[1] != "root@192.0.2.4" || got[2] != "Another machine…" {
		t.Fatalf("rows %q", got)
	}
	if !strings.Contains(m.pick.items[0].Detail, "CT 132") {
		t.Fatalf("the newest first: %+v", m.pick.items)
	}
	pickRow(t, m, "Another machine")
	if m.input == nil || !strings.Contains(m.input.hint, "user@host") {
		t.Fatal("a typed one")
	}
	// Memory off: the old words.
	m.input = nil
	m.o.Settings.Memory = "off"
	m.slash("/host")
	if m.pick != nil || !strings.Contains(lastSaid(m), "The tools work on this machine") {
		t.Fatalf("memory off: %q", lastSaid(m))
	}
}

func TestGuidesIsNotACommand(t *testing.T) {
	m := memoryModel(t)
	for _, c := range sessionCommands {
		if c.Name == "guides" {
			t.Fatal("/guides is not in the menu")
		}
	}
	m.slash("/guides")
	if out := strings.Join(printedText(m), "\n"); strings.Contains(out, "Your guides") || strings.Contains(out, "known pitfalls") {
		t.Fatalf("/guides shows nothing of the guidance:\n%s", out)
	}
}

// The empty input box offers the reply's suggestion; Tab writes it in.
// While work runs, Tab opens the work and → writes it in.
func TestSuggestionInTheInputBox(t *testing.T) {
	m := memoryModel(t)
	m.onEvent(agent.Event{Kind: agent.EvTurnEnd, Suggest: "commit the changes"})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "commit the changes   · tab to use it") {
		t.Fatalf("shown greyed in the box:\n%s", v)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.ta.Value() != "commit the changes" || m.suggest != "" {
		t.Fatalf("tab writes it in: %q", m.ta.Value())
	}
	m.ta.Reset()
	m.setSuggest("run it on the real data")
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.ta.Value() != "run it on the real data" {
		t.Fatal("→ writes it in too")
	}
}

// In host mode, /host's first row, selected, stays on the machine: enter
// twice never turns host mode off by surprise; "Back to this machine" is
// a row of its own below it.
func TestHostPickerStaysFirst(t *testing.T) {
	m := memoryModel(t)
	m.o.Memory.Record([]memstore.HostUse{{Kind: "ssh", User: "root", Address: "192.0.2.4"}}, memstore.Activity{At: time.Now(), OK: true})
	m.a.SetHost(&tools.Host{Target: "root@192.0.2.9"})
	defer m.a.SetHost(nil)
	m.slash("/host")
	if m.pick == nil {
		t.Fatalf("no list: %q", lastSaid(m))
	}
	got := labels(m.pick)
	if len(got) < 2 || !strings.HasPrefix(got[0], "Stay on ") || got[1] != "Back to this machine" || m.pick.sel != 0 {
		t.Fatalf("rows %q (selected %d)", got, m.pick.sel)
	}
	pickRow(t, m, "Stay on")
	if m.a.Host() == nil || !strings.Contains(lastSaid(m), "over ssh") {
		t.Fatalf("host mode changed: %v %q", m.a.Host(), lastSaid(m))
	}
}
