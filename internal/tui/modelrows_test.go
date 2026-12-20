package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The console's five models as its cards give them, with the descriptions
// it gives each family.
var consoleCards = []struct {
	id, name, desc string
	chats, ctx     int
}{
	{"velo", "Velo", "Quickest for everyday questions, drafts and chat; runs 4 chats at once.", 4, 0},
	{"kyro", "Kyro", "Daily all-rounder: code, web design from screenshots, research with search; 2 chats with 256K each.", 2, 262_144},
	{"nova", "Nova", "Long reader: up to 1M tokens in one chat for whole codebases and long documents, careful answers, reads pictures.", 1, 1_048_576},
	{"kryo", "Kryo", "The smartest and the slowest: hard problems, tricky bugs and deep reasoning when speed does not matter.", 1, 1_048_576},
	{"lyra", "Lyra", "Fast coder: writing and fixing code and agent work, quick replies, reads pictures.", 2, 1_048_576},
}

// rowsConsole is a Kyro console serving the five cards, Velo loaded.
func rowsConsole(t *testing.T, loaded string) *provider.Client {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		var rows []string
		for _, c := range consoleCards {
			par := fmt.Sprintf(`{"chats":%d,"pool":{"shared":true}}`, c.chats)
			if c.ctx > 0 {
				par = fmt.Sprintf(`{"chats":%d,"context_per_chat":%d,"pool":{"shared":false}}`, c.chats, c.ctx)
			}
			rows = append(rows, fmt.Sprintf(`{"id":%q,"object":"model","display_name":%q,"description":%q,"context_length":1048576,"loaded":%v,"capabilities":{"tools":true,"vision":true},"reasoning":{"supported_efforts":["xhigh","high","low","none"],"default":"high"},"max_output_tokens":1048576,"parallel":%s}`,
				c.id, c.name, c.desc, c.id == loaded, par))
		}
		fmt.Fprintf(w, `{"object":"list","data":[%s]}`, strings.Join(rows, ","))
	}))
	t.Cleanup(srv.Close)
	c := provider.New(srv.URL+"/v1", "key")
	c.Preset = provider.KyroPreset
	return c
}

// rowsScreen is a screen whose model in use is Velo on the console, its
// /model listing the console's models as Kyro lists them.
func rowsScreen(t *testing.T, w, h int, extra ...ModelChoice) *model {
	t.Setenv("KYRO_HOME", t.TempDir())
	c := rowsConsole(t, "velo")
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var choices []ModelChoice
	for _, mi := range ms {
		choices = append(choices, ModelChoice{Provider: "kyro", Info: mi, Console: true})
	}
	choices = append(choices, extra...)
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "kyro", Client: c, Info: ms[0]}, MaxSubagents: -1}, NewBridge())
	a.SetSubagents(-1)
	s := &config.Settings{Providers: []config.Provider{{Name: "kyro", Kind: "openai", BaseURL: c.BaseURL, Preset: "kyro"}}, Model: config.ModelRef{Provider: "kyro", Model: "velo"}}
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: s, MemDir: t.TempDir(),
		ListModels: func(context.Context) []ModelChoice { return choices },
		UseModel:   func(c ModelChoice) (agent.Model, error) { return agent.Model{Provider: c.Provider, Info: c.Info}, nil },
	})
	m.Update(teaSize(w, h))
	return m
}

// openModels opens /model and gives the picker's box, without colours.
func openModels(t *testing.T, m *model) string {
	t.Helper()
	m.Update(m.cmdModel("")())
	if m.pick == nil {
		t.Fatal("no picker")
	}
	return ansi.Strip(m.viewPicker())
}

// pickRows are the rows inside a picker's box, after its border and its two
// cells of padding, with the spaces at their ends taken off.
func pickRows(box string) []string {
	var out []string
	for _, l := range strings.Split(box, "\n") {
		l = strings.TrimSpace(l)
		if !strings.HasPrefix(l, "│") {
			continue
		}
		l = strings.TrimSuffix(strings.TrimPrefix(l, "│"), "│")
		out = append(out, strings.TrimRight(strings.TrimPrefix(l, "  "), " "))
	}
	return out
}

func checkRows(t *testing.T, box string, want []string) {
	t.Helper()
	got := pickRows(box)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("rows:\n%s\nwant:\n%s\nbox:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"), box)
	}
}

// At 80 columns every description goes on its own row under its model, cut
// at a word in a window too short for two rows each.
func TestModelRowsConsole80(t *testing.T) {
	m := rowsScreen(t, 80, 24)
	box := openModels(t, m)
	checkRows(t, box, []string{
		"",
		"Choose a model",
		"",
		"❯ ● Velo  current     1M  tools  3 subagents",
		"    Quickest for everyday questions, drafts and chat; runs 4 chats at…",
		"    Kyro            256K  tools  1 subagent",
		"    Daily all-rounder: code, web design from screenshots, research…",
		"    Nova              1M  tools  no subagents",
		"    Long reader: up to 1M tokens in one chat for whole codebases and…",
		"    Kryo              1M  tools  no subagents",
		"    The smartest and the slowest: hard problems, tricky bugs and deep…",
		"    Lyra              1M  tools  1 subagent",
		"    Fast coder: writing and fixing code and agent work, quick replies…",
		"",
		"  ● loaded · picking another model unloads Velo",
		"",
		"↑↓ choose · enter select · esc close",
		"",
	})
	lines := strings.Split(box, "\n")
	if w := ansi.StringWidth(lines[0]); w != 79 {
		t.Fatalf("the box is %d wide", w)
	}
	if m.pick.sel != 0 || m.pick.cur != 1 {
		t.Fatalf("selected %d, current %d", m.pick.sel, m.pick.cur)
	}
	// A page shows each row's figures, then its description.
	opts := m.rcPicker(m.pick)["options"].([]any)
	if d := opts[0].(map[string]any)["description"]; d != "1M · tools · 3 subagents · loaded. Quickest for everyday questions, drafts and chat; runs 4 chats at once." {
		t.Fatalf("the page's description: %q", d)
	}
	if d := opts[2].(map[string]any)["description"]; !strings.HasPrefix(d.(string), "1M · tools · no subagents. Long reader:") {
		t.Fatalf("the page's description: %q", d)
	}
	for _, gone := range []string{"not loaded", "output", "text and images", "reasoning", "native tool calls", "kyro ·", "xhigh"} {
		if strings.Contains(box, gone) {
			t.Errorf("%q is in the rows", gone)
		}
	}
}

// At 160 columns the descriptions stay on their rows, cut at a word when
// one is longer than its room.
func TestModelRowsConsole160(t *testing.T) {
	m := rowsScreen(t, 160, 45)
	checkRows(t, openModels(t, m), []string{
		"",
		"Choose a model",
		"",
		"❯ ● Velo  current     1M  tools  3 subagents    Quickest for everyday questions, drafts and chat; runs 4 chats at once.",
		"    Kyro            256K  tools  1 subagent     Daily all-rounder: code, web design from screenshots, research with search; 2 chats with 256K each.",
		"    Nova              1M  tools  no subagents   Long reader: up to 1M tokens in one chat for whole codebases and long documents, careful answers…",
		"    Kryo              1M  tools  no subagents   The smartest and the slowest: hard problems, tricky bugs and deep reasoning when speed does not matter.",
		"    Lyra              1M  tools  1 subagent     Fast coder: writing and fixing code and agent work, quick replies, reads pictures.",
		"",
		"  ● loaded · picking another model unloads Velo",
		"",
		"↑↓ choose · enter select · esc close",
		"",
	})
}

// In a window with room for them, the descriptions under the rows take two
// rows each and are read whole; the legend keeps to one row.
func TestModelRowsConsole80Tall(t *testing.T) {
	checkRows(t, openModels(t, rowsScreen(t, 80, 30)), []string{
		"",
		"Choose a model",
		"",
		"❯ ● Velo  current     1M  tools  3 subagents",
		"    Quickest for everyday questions, drafts and chat; runs 4 chats at",
		"    once.",
		"    Kyro            256K  tools  1 subagent",
		"    Daily all-rounder: code, web design from screenshots, research with",
		"    search; 2 chats with 256K each.",
		"    Nova              1M  tools  no subagents",
		"    Long reader: up to 1M tokens in one chat for whole codebases and",
		"    long documents, careful answers, reads pictures.",
		"    Kryo              1M  tools  no subagents",
		"    The smartest and the slowest: hard problems, tricky bugs and deep",
		"    reasoning when speed does not matter.",
		"    Lyra              1M  tools  1 subagent",
		"    Fast coder: writing and fixing code and agent work, quick replies,",
		"    reads pictures.",
		"",
		"  ● loaded · picking another model unloads Velo",
		"",
		"↑↓ choose · enter select · esc close",
		"",
	})
}

// Where the descriptions go is decided once for the whole list: one that
// would fit beside its row goes under it when the others do (another
// server's short one), and they go under rather than be cut to the room
// left beside the figures (100 columns), with one cut at most where they
// stay beside (160).
func TestModelRowsOneLayout(t *testing.T) {
	small := ModelChoice{Provider: "lab", Info: provider.ModelInfo{ID: "small", Context: 32_768, Description: "Tiny model."}}
	rows := pickRows(openModels(t, rowsScreen(t, 80, 40, small)))
	all := strings.Join(rows, "\n")
	if !strings.Contains(all, "\n    small            32K\n    Tiny model.\n") {
		t.Fatalf("the short one:\n%s", all)
	}
	for _, w := range []int{100, 120, 140} {
		rows := pickRows(openModels(t, rowsScreen(t, w, 40)))
		for _, r := range rows {
			if strings.Contains(r, "subagent") && strings.Contains(r, ". ") || strings.Contains(r, "…") {
				t.Fatalf("%d: %q\n%s", w, r, strings.Join(rows, "\n"))
			}
		}
		if !strings.Contains(strings.Join(rows, "\n"), "\n    Quickest for everyday questions, drafts and chat; runs 4 chats at once.\n") {
			t.Fatalf("%d: Velo's not whole on its row:\n%s", w, strings.Join(rows, "\n"))
		}
	}
	cut := 0
	for _, r := range pickRows(openModels(t, rowsScreen(t, 160, 45))) {
		if strings.HasSuffix(r, "…") {
			cut++
		}
	}
	if cut != 1 {
		t.Fatalf("160: %d cut", cut)
	}
}

// With no mark column (a server that says nothing of what is loaded) the
// description under a row starts where its name does.
func TestModelRowsNoMarkLinesUp(t *testing.T) {
	m := memoryModel(t)
	m.Update(teaSize(80, 40))
	m.o.ListModels = func(context.Context) []ModelChoice {
		return []ModelChoice{
			{Provider: "lab", Info: provider.ModelInfo{ID: "qwen3.8-27b-instruct-q4", Context: 262_144, ToolsNative: true, Description: "A local coder for the everyday work of this repository, quick and steady, reads no pictures."}},
		}
	}
	rows := pickRows(openModels(t, m))
	if !strings.HasPrefix(rows[3], "❯ qwen3.8-27b-instruct-q4") || !strings.HasPrefix(rows[4], "  A local coder") {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

// The vision model's list says nothing of subagents, which it starts none
// of.
func TestVisionPickerHasNoSubagents(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	m.Update(m.cmdModel("vision")())
	if m.pick == nil {
		t.Fatal("no picker")
	}
	box := ansi.Strip(m.viewPicker())
	if strings.Contains(box, "subagent") || !strings.Contains(box, "Velo     1M  tools") {
		t.Fatalf("box:\n%s", box)
	}
}

// The legend under the list keeps to one row in a window of 60 columns.
func TestModelLegendOneRow(t *testing.T) {
	for _, w := range []int{60, 72} {
		rows := pickRows(openModels(t, rowsScreen(t, w, 40)))
		n := 0
		for _, r := range rows {
			if strings.Contains(r, "loaded") || strings.Contains(r, "unloads") {
				n++
			}
		}
		if n != 1 {
			t.Fatalf("%d: the legend takes %d rows:\n%s", w, n, strings.Join(rows, "\n"))
		}
	}
}

// A /model row says the subagents that would run with it picked: none
// beside a subagent model of another server that /agents turned off, the
// helpers' own number beside a subagent model of the console, and the
// model in use what /agents says.
func TestModelRowsFollowTheHelpers(t *testing.T) {
	row := func(m *model, name string) string {
		t.Helper()
		for i, it := range m.pick.items {
			if it.Label == name {
				return m.pick.cells[i].Cols[colSubagents]
			}
		}
		t.Fatalf("no %s", name)
		return ""
	}
	m := rowsScreen(t, 120, 40)
	m.a.SetSubagent("lab/m", &agent.Model{Provider: "lab", Info: provider.ModelInfo{ID: "m"}}, nil)
	m.a.SetSubagents(0)
	m.Update(m.cmdModel("")())
	if got := row(m, "Velo") + "," + row(m, "Kyro"); got != "no subagents,no subagents" || m.a.HelpersAtOnce() != 0 {
		t.Fatalf("helpers on lab, off: %s", got)
	}
	m = rowsScreen(t, 120, 40)
	ms, err := m.a.Model().Client.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, mi := range ms {
		if mi.ID == "nova" {
			nova := agent.Model{Provider: "kyro", Client: m.a.Model().Client, Info: mi}
			m.a.SetSubagent("kyro/nova", &nova, nil)
		}
	}
	m.Update(m.cmdModel("")())
	if got := row(m, "Velo") + "," + row(m, "Kyro") + "," + row(m, "Nova"); got != "1 subagent,1 subagent,no subagents" {
		t.Fatalf("helpers on Nova: %s", got)
	}
	if n, _, _ := m.a.SubagentsFixed(); n != 1 {
		t.Fatalf("/agents says %d", n)
	}
}

// A narrow window drops whole columns: tools first, then the subagents,
// then the context; the name and the marks stay.
func TestModelRowsDropColumns(t *testing.T) {
	row := func(w int) string {
		m := rowsScreen(t, w, 40)
		for _, r := range pickRows(openModels(t, m)) {
			if strings.Contains(r, "Velo") {
				return r
			}
		}
		t.Fatalf("%d: no Velo row", w)
		return ""
	}
	if r := row(54); !strings.Contains(r, "tools") || !strings.Contains(r, "3 subagents") {
		t.Fatalf("54: %q", r)
	}
	if r := row(50); strings.Contains(r, "tools") || !strings.Contains(r, "3 subagents") || !strings.Contains(r, "1M") {
		t.Fatalf("50: %q", r)
	}
	if r := row(44); strings.Contains(r, "tools") || strings.Contains(r, "subagent") || !strings.Contains(r, "1M") {
		t.Fatalf("44: %q", r)
	}
	// The box is never narrower than 36: the context still fits there.
	if r := row(32); r != "❯ ● Velo  current     1M" {
		t.Fatalf("32: %q", r)
	}
	// A name long enough leaves no room for even the context.
	c := ModelChoice{Provider: "kyro", Console: true, Info: provider.ModelInfo{ID: "x", Name: "A model with a very long name indeed", Context: 1 << 20, ToolsNative: true, Chats: 2}}
	m := rowsScreen(t, 40, 40)
	p := m.modelPick("Choose a model", []ModelChoice{c}, nil)
	line, _ := p.colRows(32, false)(0)
	if got := ansi.Strip(line); got != "A model with a very long name ind…" {
		t.Fatalf("long name: %q", got)
	}
}

// Server names show only when the list has models of more than one server:
// as headings, one before each server's first model.
func TestModelRowsTwoServers(t *testing.T) {
	one := openModels(t, rowsScreen(t, 120, 40))
	if strings.Contains(one, "KYRO") || strings.Contains(strings.ToLower(one), " kyro ·") {
		t.Fatalf("one server named:\n%s", one)
	}
	lab := ModelChoice{Provider: "lab", Info: provider.ModelInfo{ID: "qwen3-30b", Context: 131_072, ToolsNative: true, Chats: 4}}
	m := rowsScreen(t, 120, 40, lab)
	rows := pickRows(openModels(t, m))
	var heads []string
	for _, r := range rows {
		if r := strings.TrimSpace(r); r == "KYRO" || r == "LAB" {
			heads = append(heads, r)
		}
	}
	if strings.Join(heads, ",") != "KYRO,LAB" {
		t.Fatalf("headings %v:\n%s", heads, strings.Join(rows, "\n"))
	}
	var labRow string
	for _, r := range rows {
		if strings.Contains(r, "qwen3-30b") {
			labRow = r
		}
	}
	// The lab's model: its context and tools, and the subagents the
	// automatic limit gives on its 4 chats.
	if !strings.Contains(labRow, "128K  tools  3 subagents") {
		t.Fatalf("lab row %q", labRow)
	}
}

// A server that says nothing of what is loaded: no mark column, no note.
func TestModelRowsNoLoadState(t *testing.T) {
	m := memoryModel(t)
	m.a.SetSubagents(-1) // automatic, and the server says nothing of its chats: no figure
	m.o.ListModels = func(context.Context) []ModelChoice {
		return []ModelChoice{
			{Provider: "lab", Info: provider.ModelInfo{ID: "qwen3-30b", Context: 200_000, ToolsNative: true}},
			{Provider: "lab", Info: provider.ModelInfo{ID: "small", Context: 32_768}},
		}
	}
	rows := pickRows(openModels(t, m))
	if rows[3] != "❯ qwen3-30b   200K  tools" || rows[4] != "  small        32K" || m.pick.note != "" {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

// Another server's figure: the limit and the model's chats; blank when
// neither says.
func TestModelRowsOtherServer(t *testing.T) {
	m := memoryModel(t)
	choice := func(chats int) ModelChoice {
		return ModelChoice{Provider: "lab", Info: provider.ModelInfo{ID: "m", Context: 32_768, Chats: chats}}
	}
	for _, k := range []struct {
		limit, chats int
		want         string
	}{{-1, 4, "3 subagents"}, {2, 4, "2 subagents"}, {0, 4, "no subagents"}, {-1, 0, ""}, {3, 0, "3 subagents"}, {-1, 1, "1 subagent"}} {
		m.a.SetSubagents(k.limit)
		if got := m.modelFigures(choice(k.chats), false)[colSubagents]; got != k.want {
			t.Errorf("limit %d, %d chats: %q, want %q", k.limit, k.chats, got, k.want)
		}
	}
	// A member of a console: no subagents.
	m.a.SetSubagents(8)
	if got := m.modelFigures(ModelChoice{Provider: "kyro", Console: true, Member: true, Info: provider.ModelInfo{ID: "velo", Chats: 4}}, false)[colSubagents]; got != "no subagents" {
		t.Fatalf("member: %q", got)
	}
}

// The subagent model's picker: Same as main first, then the rows.
func TestSubagentPickerRows(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	runCmds(m, m.subModelPicker())
	if m.pick == nil {
		t.Fatal("no picker")
	}
	rows := pickRows(ansi.Strip(m.viewPicker()))
	if !strings.HasPrefix(rows[3], "❯   Same as main") || !strings.Contains(rows[4], "subagents use the main model") {
		t.Fatalf("first row %q %q", rows[3], rows[4])
	}
	if !strings.Contains(strings.Join(rows, "\n"), "  ● Velo                      1M  tools  3 subagents") {
		t.Fatalf("rows:\n%s", strings.Join(rows, "\n"))
	}
}

// Picking a model says it in the rows' words.
func TestModelConfirmationLine(t *testing.T) {
	m := rowsScreen(t, 120, 40)
	m.Update(m.cmdModel("")())
	m.pick.sel = 4 // Lyra, loaded or not: the screen here cannot load
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick == nil || m.pick.title != "Lyra" {
		t.Fatalf("what it is for: %+v", m.pick)
	}
	c := ModelChoice{Provider: "kyro", Console: true, Info: provider.ModelInfo{ID: "velo", Name: "Velo", Context: 1 << 20, ToolsNative: true, Chats: 4}}
	if got := m.modelSaid(c, []ModelChoice{c}); got != "Velo · 1M context · tools · 3 subagents" {
		t.Fatalf("line %q", got)
	}
	if got := m.modelSaid(c, []ModelChoice{c, {Provider: "lab"}}); got != "Velo on kyro · 1M context · tools · 3 subagents" {
		t.Fatalf("two servers %q", got)
	}
}

// The header and the status bar name the model by its display name.
func TestHeaderShowsDisplayName(t *testing.T) {
	setHome(t, "/home/sam")
	m := rowsScreen(t, 120, 40)
	m.full = true
	m.o.Root = "/home/sam/code/notes"
	head, _ := m.viewHeader(120, true)
	if h := ansi.Strip(head); !strings.Contains(h, "Velo · 1M context") || strings.Contains(h, "velo") {
		t.Fatalf("header:\n%s", h)
	}
	m.full = false
	if h := ansi.Strip(m.header(120)); !strings.Contains(h, "Velo · 1M context") {
		t.Fatalf("banner:\n%s", h)
	}
	if bar := ansi.Strip(m.statusBar()); !strings.Contains(bar, "Velo") {
		t.Fatalf("bar: %q", bar)
	}
}
