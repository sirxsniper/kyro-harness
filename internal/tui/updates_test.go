package tui

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// updateChecks counts the screen's checks and what each was asked.
type updateChecks struct {
	mu      sync.Mutex
	startup []bool
	st      UpdateState
}

func (u *updateChecks) check(ctx context.Context, startup bool) UpdateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.startup = append(u.startup, startup)
	return u.st
}

func (u *updateChecks) asked() []bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return append([]bool(nil), u.startup...)
}

// updateModel is a screen whose checks go to u, its first size not yet
// given.
func updateModel(t *testing.T, u *updateChecks) *model {
	c := provider.New("http://127.0.0.1:1", "")
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Client: c, Info: provider.ModelInfo{ID: "m", Context: 262144}}}, NewBridge())
	return newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir(), UpdateCheck: u.check})
}

// feed runs cmd and every command it batches, giving the screen what each
// returns that is an update's.
func feedUpdates(m *model, cmd tea.Cmd) {
	for _, msg := range runAll(cmd) {
		switch msg.(type) {
		case updateMsg, updateTickMsg:
			m.Update(msg)
		}
	}
}

func saidLines(m *model, part string) int {
	n := 0
	for _, l := range printedText(m) {
		if strings.Contains(l, part) {
			n++
		}
	}
	return n
}

// "Tell me": the start's check finds a new version: a line, and a chip in
// every layout of the status bar.
func TestUpdateChipNotify(t *testing.T) {
	old := updateEvery
	updateEvery = time.Hour
	t.Cleanup(func() { updateEvery = old })
	u := &updateChecks{st: UpdateState{Latest: "v0.1.67"}}
	m := updateModel(t, u)
	_, cmd := m.Update(teaSize(120, 40))
	for _, msg := range runAllButTicks(cmd) {
		if um, ok := msg.(updateMsg); ok {
			m.Update(um)
		}
	}
	if got := u.asked(); len(got) != 1 || !got[0] {
		t.Fatalf("the start's check: %v", got)
	}
	if saidLines(m, "Kyro v0.1.67 is out. Run kyro update, or set Updates to automatic in /settings.") != 1 {
		t.Fatalf("the line: %q", printedText(m))
	}
	for _, w := range []int{90, 120} {
		m.Update(teaSize(w, 40))
		if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "v0.1.67 available") {
			t.Fatalf("%d wide: %q", w, bar)
		}
	}
	f := frameScene(t, 160, 45, t.TempDir())
	f.Update(updateMsg{st: UpdateState{Latest: "v0.1.67"}})
	if bar := ansi.Strip(f.statusBar()); !strings.Contains(bar, "v0.1.67 available") {
		t.Fatalf("beside the sidebar: %q", bar)
	}
	// Up to date: no chip.
	m.Update(updateMsg{})
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "available") {
		t.Fatalf("no new version: %q", bar)
	}
}

// runAllButTicks runs cmd's commands, leaving out the timers.
func runAllButTicks(cmd tea.Cmd) []tea.Msg {
	old := updateEvery
	updateEvery = time.Millisecond
	defer func() { updateEvery = old }()
	var out []tea.Msg
	for _, msg := range runAllQuick(cmd) {
		if _, tick := msg.(updateTickMsg); !tick {
			out = append(out, msg)
		}
	}
	return out
}

// runAllQuick is runAll for a start's commands, some of which never end
// (watchers): those still running after a second are left.
func runAllQuick(cmd tea.Cmd) []tea.Msg {
	ch := make(chan []tea.Msg, 1)
	var mu sync.Mutex
	var out []tea.Msg
	go func() {
		var run func(c tea.Cmd, depth int)
		run = func(c tea.Cmd, depth int) {
			if c == nil || depth > 3 {
				return
			}
			done := make(chan tea.Msg, 1)
			go func() { done <- c() }()
			select {
			case msg := <-done:
				switch v := msg.(type) {
				case tea.BatchMsg:
					for _, cc := range v {
						run(cc, depth+1)
					}
				case nil:
				default:
					mu.Lock()
					out = append(out, v)
					mu.Unlock()
				}
			case <-time.After(300 * time.Millisecond):
			}
		}
		run(cmd, 0)
		mu.Lock()
		ch <- append([]tea.Msg(nil), out...)
		mu.Unlock()
	}()
	return <-ch
}

// Installed in the background: the chip says to restart, and the line says
// it once.
func TestUpdateChipRestart(t *testing.T) {
	m := memoryModel(t)
	m.Update(updateMsg{st: UpdateState{Latest: "v0.1.67", Installed: true}})
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "restart to use v0.1.67") || strings.Contains(bar, "available") {
		t.Fatalf("the chip: %q", bar)
	}
	if saidLines(m, "Kyro v0.1.67 was installed in the background. Restart Kyro to use it.") != 1 {
		t.Fatalf("the line: %q", printedText(m))
	}
	// Updates turned off: no chip.
	m.o.Settings.Updates = "off"
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "v0.1.67") {
		t.Fatalf("off: %q", bar)
	}
}

// Each thing that happens to a version is said once a session, however
// often a check finds it.
func TestUpdateLineSaidOnce(t *testing.T) {
	m := memoryModel(t)
	for i := 0; i < 3; i++ {
		m.Update(updateMsg{st: UpdateState{Latest: "v0.1.67"}})
	}
	if n := saidLines(m, "Kyro v0.1.67 is out."); n != 1 {
		t.Fatalf("said %d times", n)
	}
	for i := 0; i < 2; i++ {
		m.Update(updateMsg{st: UpdateState{Latest: "v0.1.67", Failed: "checksum does not match"}})
	}
	if n := saidLines(m, "Kyro v0.1.67 could not be installed in the background: checksum does not match. Run kyro update."); n != 1 {
		t.Fatalf("the failure said %d times: %q", n, printedText(m))
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "v0.1.67 available") {
		t.Fatalf("a failed install keeps the chip: %q", bar)
	}
	m.Update(updateMsg{st: UpdateState{Latest: "v0.1.68"}})
	if n := saidLines(m, "Kyro v0.1.68 is out."); n != 1 {
		t.Fatal("a newer version is said too")
	}
}

// The tick checks with the running interval and arms the next one, with
// Updates off too; a check under way is not started twice.
func TestUpdateTickRearms(t *testing.T) {
	old := updateEvery
	updateEvery = 5 * time.Millisecond
	t.Cleanup(func() { updateEvery = old })
	u := &updateChecks{}
	m := memoryModel(t)
	m.o.UpdateCheck = u.check
	m.o.Settings.Updates = "off"
	_, cmd := m.Update(updateTickMsg{})
	msgs := runAll(cmd)
	ticks, checks := 0, 0
	for _, msg := range msgs {
		switch msg.(type) {
		case updateTickMsg:
			ticks++
		case updateMsg:
			checks++
		}
	}
	if ticks != 1 || checks != 1 {
		t.Fatalf("%d ticks, %d checks: %#v", ticks, checks, msgs)
	}
	if got := u.asked(); len(got) != 1 || got[0] {
		t.Fatalf("the tick's check: %v", got)
	}
	m.upd.checking = true
	_, cmd = m.Update(updateTickMsg{})
	for _, msg := range runAll(cmd) {
		if _, ok := msg.(updateMsg); ok {
			t.Fatal("a second check while one runs")
		}
	}
}

// Choosing "Tell me" or automatic in /settings checks at once; Off clears
// the chip.
func TestUpdatesSettingChecksAtOnce(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	u := &updateChecks{st: UpdateState{Latest: "v0.1.67", Installed: true}}
	m := memoryModel(t)
	m.o.UpdateCheck = u.check
	m.configItem("updates")
	if m.pick == nil || m.pick.items[0].Detail != "a chip and a line when a new version is out; checked at start and every 2 hours" ||
		m.pick.items[1].Detail != "downloaded, checked and installed in the background; restart Kyro to use it" {
		t.Fatalf("the picker: %+v", m.pick)
	}
	m.pick.sel = 1
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	feedUpdates(m, cmd)
	if m.o.Settings.Updates != "auto" {
		t.Fatalf("saved %q", m.o.Settings.Updates)
	}
	if got := u.asked(); len(got) != 1 || !got[0] {
		t.Fatalf("checked at once: %v", got)
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "restart to use v0.1.67") {
		t.Fatalf("chip: %q", bar)
	}
	m.configItem("updates")
	m.pick.sel = 2
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	feedUpdates(m, cmd)
	if len(u.asked()) != 1 || m.updateChip() != "" {
		t.Fatalf("off: %v %q", u.asked(), m.updateChip())
	}
}

// A version held in another terminal takes the chip away at once, and the
// Updates row says it.
func TestHeldVersionOnScreen(t *testing.T) {
	t.Setenv("KYRO_HOME", t.TempDir())
	m, _ := alertModel(t, "")
	m.upd.st = UpdateState{Latest: "v0.1.67"}
	if m.updateChip() == "" || strings.Contains(heldText(), "held") {
		t.Fatal("nothing is held yet")
	}
	if err := config.HoldVersion("v0.1.66", false); err != nil {
		t.Fatal(err)
	}
	if c := m.updateChip(); c != "" {
		t.Fatalf("chip: %q", c)
	}
	row := ""
	m.cmdConfig()
	for _, it := range m.pick.items {
		if it.Value == "updates" {
			row = it.Detail
		}
	}
	if row != "tell me · held at v0.1.66 until you run kyro update" {
		t.Fatalf("row: %q", row)
	}
}
