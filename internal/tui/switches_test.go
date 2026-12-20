package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// consoleInfo is a model of Kyro's console that offers the switches said.
func consoleInfo(id string, ultracode, filters bool) provider.ModelInfo {
	return provider.ModelInfo{ID: id, Context: 1_048_576, Controls: map[string]provider.Control{
		"filters":   {Type: provider.ControlToggle, Field: "filters", Default: true, Available: filters, Description: "The model's filter."},
		"ultracode": {Type: provider.ControlToggle, Field: "ultracode", Default: false, Available: ultracode, Description: "Extra passes."},
	}}
}

// switchScene is the frame scene on the console's model, with the settings
// the agent reads the switches from.
func switchScene(t *testing.T, w, h int, info provider.ModelInfo) *model {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	m := frameScene(t, w, h, t.TempDir())
	s := &config.Settings{Providers: []config.Provider{{Name: "console", Kind: "openai", BaseURL: "http://127.0.0.1:1/v1"}}}
	if err := s.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ = config.Load()
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "console", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: info}, Options: s.Options}, NewBridge())
	m.a, m.o.Agent, m.o.Settings = a, a, s
	m.dirty()
	return m
}

func setSwitches(m *model, ultra, filters bool) {
	m.o.Settings.SetOption("console", "ultracode", ultra, false)
	m.o.Settings.SetOption("console", "filters", filters, true)
	m.dirty()
}

// The chips show only what differs from normal: Ultracode on, the filter
// off. Beside the sidebar (203 and 160 columns) the context gauge is gone,
// as the sidebar shows it; at 80 columns, with no sidebar, it stays, and
// the wave is three cells.
func TestSwitchChipsOnTheStatusBar(t *testing.T) {
	for _, w := range []int{203, 160, 80} {
		m := switchScene(t, w, 45, consoleInfo("kyro", true, true))
		m.View()
		for _, st := range []struct{ ultra, filters bool }{{false, true}, {true, true}, {false, false}, {true, false}} {
			setSwitches(m, st.ultra, st.filters)
			raw := m.statusBar()
			bar := ansi.Strip(raw)
			if strings.Contains(bar, "\n") {
				t.Fatalf("%d: two lines: %q", w, bar)
			}
			if got := strings.Contains(bar, " ULTRACODE "); got != st.ultra {
				t.Errorf("%d %+v: Ultracode chip %v: %q", w, st, got, bar)
			}
			if got := strings.Contains(bar, " ▲ UNCENSORED "); got != !st.filters {
				t.Errorf("%d %+v: uncensored chip %v: %q", w, st, got, bar)
			}
			if gauge := strings.Contains(bar, ctxBlock); gauge != (w == 80) {
				t.Errorf("%d %+v: gauge %v: %q", w, st, gauge, bar)
			}
			if !strings.Contains(bar, "ASK") || ansi.StringWidth(raw) > w-1 {
				t.Errorf("%d %+v: %d wide: %q", w, st, ansi.StringWidth(raw), bar)
			}
			if st.ultra {
				cells := 7
				if w == 80 {
					cells = 3
				}
				i := strings.Index(bar, " ULTRACODE ")
				wave := []rune(bar[i+len(" ULTRACODE "):])[:cells+1]
				for _, r := range wave[:cells] {
					if r < 0x2800 || r > 0x28FF {
						t.Fatalf("%d: the wave is not %d cells: %q", w, cells, string(wave))
					}
				}
				if wave[cells] != ' ' {
					t.Fatalf("%d: the wave is not %d cells: %q", w, cells, string(wave))
				}
			}
		}
	}
	// A model that does not offer them shows neither, whatever was chosen.
	m := switchScene(t, 160, 45, consoleInfo("nova", false, false))
	setSwitches(m, true, false)
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "ULTRACODE") || strings.Contains(bar, "UNCENSORED") {
		t.Fatalf("chips for a model without the switches: %q", bar)
	}
}

// With no sidebar the gauge stays: the two-line bar of a window under 118
// columns and of the classic screen carry the chips after it.
func TestSwitchChipsWithoutTheSidebar(t *testing.T) {
	for _, sz := range []struct {
		w    int
		full bool
	}{{110, true}, {160, false}} {
		m := switchScene(t, sz.w, 45, consoleInfo("kyro", true, true))
		m.full = sz.full
		setSwitches(m, true, false)
		bar := ansi.Strip(m.statusBar())
		first := strings.SplitN(bar, "\n", 2)[0]
		g, u, f := strings.Index(first, ctxBlock), strings.Index(first, " ULTRACODE "), strings.Index(first, "UNCENSORED")
		if g < 0 || u < g || f < u {
			t.Errorf("%d full %v: the gauge, then the chips: %q", sz.w, sz.full, bar)
		}
	}
	// Beside a sidebar with no room for the context, the gauge stays too.
	m := switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	m.sideNoCtx = true
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, ctxBlock) {
		t.Fatalf("no gauge with the context left out of the sidebar: %q", bar)
	}
}

// The sidebar says when the work in progress leaves it no room for the
// context, and the status bar keeps the gauge then.
func TestCrowdedSidebarKeepsTheGauge(t *testing.T) {
	m := buildScene(t, 160, 18)
	m.View()
	if !m.sideNoCtx {
		t.Skip("the sidebar had room for the context at this height")
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, ctxBlock) {
		t.Fatalf("no gauge: %q", bar)
	}
	m.Update(teaSize(160, 60))
	m.sideAt = m.sideAt.AddDate(-1, 0, 0)
	m.View()
	if m.sideNoCtx {
		t.Fatal("a tall window has room for the context")
	}
}

// Every frame of the wave is as wide as the last: nineteen cells with seven
// of the wave, fifteen with three. It moves one cell a frame, in the
// theme's colours: the 256 colours of a terminal that has no more, nothing
// but its own colours and no background with 16.
func TestWaveFramesKeepTheirWidth(t *testing.T) {
	for f := range 40 {
		if w := ansi.StringWidth(ultraChip(f, 7)); w != 19 {
			t.Fatalf("frame %d: %d wide", f, w)
		}
		if w := ansi.StringWidth(ultraChip(f, 3)); w != 15 {
			t.Fatalf("frame %d narrow: %d wide", f, w)
		}
		now, next := []rune(ansi.Strip(ultraChip(f, 7))), []rune(ansi.Strip(ultraChip(f+1, 7)))
		for i := 11; i < 17; i++ {
			if next[i] != now[i+1] {
				t.Fatalf("frame %d: the wave did not move one cell: %q then %q", f, string(now), string(next))
			}
		}
	}
	withProfile(t, termenv.TrueColor, true)
	chip := ultraChip(0, 7)
	for _, hex := range []string{"#B48CFF", "#1A1438", "#F08A5D", "#E07BB0", "#8FA8FF", "#5ED3E0"} {
		if !hasRGB(chip, hex) {
			t.Errorf("no %s in %q", hex, chip)
		}
	}
	if !hasRGB(uncensoredChip(), "#F5B547") || !hasRGB(uncensoredChip(), "#3A2A0E") {
		t.Errorf("the uncensored chip: %q", uncensoredChip())
	}
	withProfile(t, termenv.ANSI256, true)
	if chip := ultraChip(3, 7); strings.Contains(chip, "8;2;") || len(indices(chip, "4")) == 0 {
		t.Errorf("256 colours: %q", chip)
	}
	withProfile(t, termenv.ANSI, true)
	if chip := ultraChip(3, 7); strings.Contains(chip, "8;5;") || strings.Contains(chip, "8;2;") || ansi.StringWidth(chip) != 19 {
		t.Errorf("16 colours: %q", chip)
	}
}

// The wave's timer runs only while Ultracode is on, one at a time, and a
// frame of it redraws the status bar alone, never the whole screen.
func TestWaveRunsOnlyWhileUltracodeIsOn(t *testing.T) {
	m := switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	if m.waveOn() != nil {
		t.Fatal("a timer with Ultracode off")
	}
	setSwitches(m, true, true)
	if m.waveOn() == nil || m.waveOn() != nil {
		t.Fatal("one timer once it is on")
	}
	m.View()
	m.View()
	before := ansi.Strip(m.statusBar())
	for range 3 {
		if _, cmd := m.Update(waveMsg{}); cmd == nil {
			t.Fatal("the timer stopped while on")
		}
		if v := m.View(); strings.HasPrefix(v, tea.PaintAll) {
			t.Fatal("a frame of the wave drew the whole screen")
		}
	}
	if m.wave != 3 || ansi.Strip(m.cachedStatus()) == before {
		t.Fatalf("frame %d: the bar did not move", m.wave)
	}
	setSwitches(m, false, true)
	if _, cmd := m.Update(waveMsg{}); cmd != nil || m.waving {
		t.Fatal("the timer runs on with Ultracode off")
	}
}

// /ultracode and /filter: on, off, or alone to switch, each kept for the
// server and said with what changes; for a model that does not offer one,
// a plain line and nothing changes. The menu lists them only then.
func TestSwitchCommands(t *testing.T) {
	m := switchScene(t, 160, 45, consoleInfo("nova", false, false))
	m.slash("/ultracode")
	m.slash("/filter off")
	out := strings.Join(printedText(m), "\n")
	if !strings.Contains(out, "Ultracode is not available for nova.") || !strings.Contains(out, "Filter is not available for nova.") {
		t.Fatalf("not available:\n%s", out)
	}
	if o := m.o.Settings.Options("console"); o != nil {
		t.Fatalf("saved for a model without them: %v", o)
	}
	m.ta.SetValue("/")
	for _, it := range m.menuItems() {
		if it.Name == "ultracode" || it.Name == "filter" {
			t.Fatalf("/%s offered for a model without it", it.Name)
		}
	}
	m.ta.SetValue("")

	m = switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	say := func(cmd, want string) {
		t.Helper()
		n := len(m.printed)
		m.slash(cmd)
		got := strings.Join(printedText(m)[n:], "\n")
		if !strings.Contains(got, want) {
			t.Fatalf("%s said:\n%s", cmd, got)
		}
	}
	say("/ultracode", "Ultracode on: extra passes, slower and smarter. The next reply re-reads the conversation once.")
	say("/ultracode on", "Ultracode is already on.")
	say("/filter off", "Filter off: the replies are uncensored. The next reply re-reads the conversation once.")
	say("/ultracode maybe", "Use /ultracode on, /ultracode off, or /ultracode alone to switch it.")
	saved, _ := config.Load()
	if o := saved.Options("console"); !o["ultracode"] || o["filters"] {
		t.Fatalf("kept: %v", o)
	}
	say("/ultracode off", "Ultracode off. The next reply re-reads the conversation once.")
	say("/filter", "Filter on. The next reply re-reads the conversation once.")
	saved, _ = config.Load()
	if o := saved.Options("console"); o != nil {
		t.Fatalf("the defaults kept as choices: %v", o)
	}
	m.ta.SetValue("/")
	names := map[string]bool{}
	for _, it := range m.menuItems() {
		names[it.Name] = true
	}
	if !names["ultracode"] || !names["filter"] {
		t.Fatalf("the menu: %v", names)
	}
	m.ta.SetValue("")
	if h := ansi.Strip(m.helpBlock()(160)); !strings.Contains(h, "/ultracode") || !strings.Contains(h, "/filter") {
		t.Fatalf("the help:\n%s", h)
	}
}

// /settings has a row for each switch the model offers, which turns it on
// or off for the server.
func TestSwitchesInSettings(t *testing.T) {
	m := switchScene(t, 160, 45, consoleInfo("kyro", false, true))
	m.slash("/settings")
	var labels []string
	for _, it := range m.pick.items {
		labels = append(labels, it.Label)
	}
	all := strings.Join(labels, ",")
	if strings.Contains(all, "Ultracode") || !strings.Contains(all, "Filter") {
		t.Fatalf("rows: %s", all)
	}
	m.configItem("filters")
	if m.pick == nil || !strings.Contains(m.pick.title, "Filter for kyro") {
		t.Fatal("no picker")
	}
	for i, it := range m.pick.items {
		if it.Label == "Off" {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, on, _ := m.a.Toggle("filters"); on {
		t.Fatal("still on")
	}
	if saved, _ := config.Load(); saved.Options("console")["filters"] {
		t.Fatal("not kept")
	}
}

// A choice kept in the settings comes back at the next start: the chips
// show and the wave starts.
func TestSwitchesRestoredAtStart(t *testing.T) {
	m := switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	setSwitches(m, true, false)
	if err := m.o.Settings.Save(); err != nil {
		t.Fatal(err)
	}
	s, _ := config.Load()
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "console", Client: provider.New("http://127.0.0.1:1/v1", ""), Info: consoleInfo("kyro", true, true)}, Options: s.Options}, NewBridge())
	m.a, m.o.Agent, m.o.Settings = a, a, s
	m.dirty()
	bar := ansi.Strip(m.statusBar())
	if !strings.Contains(bar, " ULTRACODE ") || !strings.Contains(bar, "UNCENSORED") {
		t.Fatalf("not restored: %q", bar)
	}
	if _, cmd := m.Update(weekMsg{}); cmd == nil || !m.waving {
		t.Fatal("the wave did not start")
	}
}

// A click on a chip turns its option off: Ultracode goes off, the filter
// comes back on. A click beside them changes nothing.
func TestClickingAChipTurnsItOff(t *testing.T) {
	m := switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	setSwitches(m, true, false)
	click := func(text string) {
		t.Helper()
		m.dirty()
		m.View()
		rows := strings.Split(m.statusTextBar, "\n")
		row := ansi.Strip(rows[len(rows)-1])
		i := strings.Index(row, text)
		if i < 0 {
			t.Fatalf("no %q: %q", text, row)
		}
		m.Update(tea.MouseMsg{X: ansi.StringWidth(row[:i]) + 2, Y: m.height - 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	}
	click("ASK")
	if !m.ultraOn() {
		t.Fatal("a click on the pill changed a switch")
	}
	click("ULTRACODE")
	if m.ultraOn() {
		t.Fatal("Ultracode stays on")
	}
	click("UNCENSORED")
	if _, on, _ := m.a.Toggle("filters"); !on {
		t.Fatal("the filter stays off")
	}
	if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "ULTRACODE") || strings.Contains(bar, "UNCENSORED") {
		t.Fatalf("chips left: %q", bar)
	}
}

// The model picker marks the model the console has loaded, and says what
// picking another does; choosing one that is not loaded does not load it
// (no load here): it is refused with the line that names the loaded one.
func TestModelPickerShowsNotLoaded(t *testing.T) {
	m := memoryModel(t)
	used := 0
	m.o.UseModel = func(c ModelChoice) (agent.Model, error) { used++; return agent.Model{}, nil }
	m.o.ListModels = func(context.Context) []ModelChoice {
		return []ModelChoice{
			{Provider: "console", Info: provider.ModelInfo{ID: "kyro", LoadReported: true, Loaded: true}},
			{Provider: "console", Info: provider.ModelInfo{ID: "nova", LoadReported: true}},
		}
	}
	m.Update(m.cmdModel("")())
	if m.pick == nil || !strings.Contains(m.pick.cells[0].Mark, "●") || m.pick.cells[1].Mark != " " ||
		m.pick.note != "● loaded now · picking a model that is not loaded loads it in place of kyro" {
		t.Fatalf("the picker: %+v", m.pick)
	}
	m.pick.sel = 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	useFor(t, m, "main")
	if used != 0 {
		t.Fatal("an unloaded model was chosen")
	}
	if out := strings.Join(printedText(m), "\n"); !strings.Contains(out, "nova is not loaded on the server; kyro is. Nothing was sent: switch with /model.") {
		t.Fatalf("said:\n%s", out)
	}
}

// While Kyro is idle the list of a server that says which model is loaded
// is read again on a timer, so the switches and the loaded model follow
// it; while it works, and for any other server, nothing is asked.
func TestListReadAgainWhileIdle(t *testing.T) {
	var mu sync.Mutex
	reads := 0
	loaded := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("a request to %s", r.URL.Path)
			return
		}
		mu.Lock()
		reads++
		l := loaded
		mu.Unlock()
		fmt.Fprintf(w, `{"data":[{"id":"kyro","loaded":true,"context_length":1048576,"controls":{"ultracode":{"type":"toggle","field":"ultracode","default":false,"available":%v}}}]}`, l)
	}))
	defer srv.Close()
	m := switchScene(t, 160, 45, consoleInfo("kyro", false, false))
	c := provider.New(srv.URL+"/v1", "")
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	mm := m.a.Model()
	mm.Client = c
	m.a.SetModel(mm)
	m.o.Settings.SetOption("console", "ultracode", true, false)
	if !m.ultraOn() {
		t.Fatal("the list read on connecting offers ultracode")
	}
	// A model switch reads the list again in the background: count from
	// once that read, if any, has come.
	base := -1
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		mu.Lock()
		n := reads
		mu.Unlock()
		if n == base {
			break
		}
		base = n
	}
	mu.Lock()
	loaded = false
	mu.Unlock()
	m.running = true
	if _, cmd := m.Update(listMsg{}); cmd == nil {
		t.Fatal("the timer stopped")
	}
	mu.Lock()
	if reads != base {
		t.Fatalf("read while working: %d, %d before", reads, base)
	}
	mu.Unlock()
	m.running = false
	msg := m.readList()()
	if _, ok := msg.(listedMsg); !ok {
		t.Fatalf("idle: %T", msg)
	}
	mu.Lock()
	if reads != base+1 {
		t.Fatalf("reads: %d, %d before", reads, base)
	}
	mu.Unlock()
	if _, cmd := m.Update(msg); cmd == nil || m.ultraOn() {
		t.Fatal("the switch did not follow the list, or the timer stopped")
	}
}

// Ultracode works only with thinking on: turning it on while the level set
// turns thinking off, or turning thinking off while it is on, says so in
// one plain line, by /effort and by its picker alike.
func TestUltracodeNeedsThinkingNote(t *testing.T) {
	info := consoleInfo("kyro", true, true)
	uc := info.Controls["ultracode"]
	uc.NeedsThinking = true
	info.Controls["ultracode"] = uc
	info.EffortLevels = []string{"none", "low", "medium", "xhigh"}
	m := switchScene(t, 160, 45, info)
	say := func(cmd, want string) {
		t.Helper()
		n := len(m.printed)
		m.slash(cmd)
		got := strings.Join(printedText(m)[n:], "\n")
		if !strings.Contains(got, want) || strings.Count(got, "works only with thinking on") > 1 ||
			!strings.Contains(want, "works only") && strings.Contains(got, "works only") {
			t.Fatalf("%s said:\n%s", cmd, got)
		}
	}
	say("/effort none", "Reasoning effort: none.")
	say("/ultracode on", "Ultracode on. Ultracode works only with thinking on, so it waits until /effort turns thinking on.")
	say("/ultracode on", "Ultracode is already on. Ultracode works only with thinking on, so it waits until /effort turns thinking on.")
	say("/effort xhigh", "Reasoning effort: xhigh.")
	say("/effort off", "Reasoning effort: none. Ultracode works only with thinking on, so it waits until thinking is on again.")
	say("/effort low", "Reasoning effort: low.")
	say("/ultracode off", "Ultracode off.")
	say("/effort none", "Reasoning effort: none.")
	say("/effort medium", "Reasoning effort: medium.")
	say("/ultracode on", "Ultracode on: extra passes, slower and smarter.")

	n := len(m.printed)
	m.effortPicker(false)
	for i, it := range m.pick.items {
		if it.Value == "none" {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if got := strings.Join(printedText(m)[n:], "\n"); !strings.Contains(got, "Reasoning effort: none. Ultracode works only with thinking on, so it waits until thinking is on again.") {
		t.Fatalf("the picker said:\n%s", got)
	}

	// A switch that needs no thinking says nothing of it.
	plain := switchScene(t, 160, 45, consoleInfo("kyro", true, true))
	plain.slash("/effort none")
	n = len(plain.printed)
	plain.slash("/ultracode on")
	if got := strings.Join(printedText(plain)[n:], "\n"); strings.Contains(got, "thinking") {
		t.Fatalf("said:\n%s", got)
	}
}
