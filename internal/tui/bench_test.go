package tui

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bench"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// benchReply is one scripted answer of the fake model: a text, or a tool
// call; hold makes it wait until the test lets it go.
type benchReply struct {
	text, tool, args string
	hold             bool
	judge            bool // the judge's reply, in place of benchVerdict; put it last
}

// benchServer answers each request with the reply for the number of
// assistant messages so far, so the script follows the run's own steps.
func benchServer(t *testing.T, replies []benchReply) (url string, held <-chan struct{}, release func()) {
	t.Helper()
	heldCh, go_ := make(chan struct{}), make(chan struct{})
	var once, relOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		io.Copy(io.Discard, r.Body) // lets the server notice the client leaving
		n, first := 0, ""
		for _, m := range body.Messages {
			if m.Role == "assistant" {
				n++
			}
			if m.Role == "user" && first == "" {
				first = fmt.Sprint(m.Content)
			}
		}
		rep := benchReply{text: "Done."}
		if n < len(replies) {
			rep = replies[n]
		}
		if strings.Contains(first, "You are a judge with a fresh, clean context.") {
			rep = benchReply{text: benchVerdict} // the judge's request
			for _, r := range replies {
				if r.judge {
					rep = r
				}
			}
		}
		if rep.hold {
			once.Do(func() { close(heldCh) })
			select {
			case <-go_:
			case <-r.Context().Done():
				return
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		if rep.text != "" {
			b, _ := json.Marshal(rep.text)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		}
		if rep.tool != "" {
			tc := map[string]any{"index": 0, "id": "call_" + rep.tool, "type": "function", "function": map[string]any{"name": rep.tool, "arguments": rep.args}}
			b, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{"tool_calls": []any{tc}}}}})
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":40,\"prompt_tokens_details\":{\"cached_tokens\":800}}}\n\n", 1000+100*n)
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(func() {
		relOnce.Do(func() { close(go_) })
		srv.Close()
	})
	return srv.URL, heldCh, func() { relOnce.Do(func() { close(go_) }) }
}

// benchVerdict is what the fake model answers the judge: three
// requirements, two met and one in part, and it works.
const benchVerdict = "Checked.\n```json\n" + `{"checklist": [{"requirement": "A first screen", "result": "met", "evidence": "index.html: a hero"}, {"requirement": "Light and dark looks", "result": "partial", "evidence": "no dark colours"}, {"requirement": "A way to contact me", "result": "met", "evidence": "a form"}], "works": {"starts": true}, "run": ""}` + "\n```"

// benchModel is a screen whose model is the fake server at url, with
// Kyro's home in a folder of the test's own.
func benchModel(t *testing.T, url string, w, h int) *model {
	t.Helper()
	t.Setenv("KYRO_HOME", t.TempDir())
	root := t.TempDir()
	c := provider.New(url, "test-key")
	info := provider.ModelInfo{ID: "qwen-test", Context: 262144, EffortLevels: []string{"low", "medium", "high"}}
	a := agent.New(agent.Config{Root: root, Main: agent.Model{Provider: "fake", Client: c, Info: info}}, NewBridge())
	m := newModel(Options{Agent: a, Root: root, Settings: &config.Settings{}, MemDir: t.TempDir(), FullWindow: true})
	m.full = true
	m.Update(teaSize(w, h))
	return m
}

// startCmds runs cmd and the commands it batches, each in its own
// goroutine as the program would, and hands on the bench's end.
func startCmds(cmd tea.Cmd) <-chan benchDoneMsg {
	ch := make(chan benchDoneMsg, 1)
	var run func(c tea.Cmd)
	run = func(c tea.Cmd) {
		go func() {
			switch v := c().(type) {
			case tea.BatchMsg:
				for _, cc := range v {
					if cc != nil {
						run(cc)
					}
				}
			case benchDoneMsg:
				ch <- v
			}
		}()
	}
	if cmd != nil {
		run(cmd)
	}
	return ch
}

func waitDone(t *testing.T, ch <-chan benchDoneMsg) benchDoneMsg {
	t.Helper()
	select {
	case d := <-ch:
		return d
	case <-time.After(30 * time.Second):
		t.Fatal("the bench did not end")
	}
	return benchDoneMsg{}
}

func waitHeld(t *testing.T, held <-chan struct{}) {
	t.Helper()
	select {
	case <-held:
	case <-time.After(30 * time.Second):
		t.Fatal("the run never reached the held step")
	}
}

// lastPrinted is the last block in the conversation, drawn at w.
func lastPrinted(m *model, w int) string { return ansi.Strip(m.printed[len(m.printed)-1](w)) }

func TestBenchPickerGroupsYourTestsAndOwnPrompt(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 120, 40)
	os.MkdirAll(filepath.Join(m.o.Root, ".kyro", "bench"), 0o755)
	os.WriteFile(filepath.Join(m.o.Root, ".kyro", "bench", "api.md"), []byte("---\nname: API health\ncategory: Ops\n---\nCheck every endpoint answers."), 0o644)
	os.MkdirAll(benchHome(), 0o755)
	os.WriteFile(filepath.Join(benchHome(), "rome.md"), []byte("Plan a weekend in Rome."), 0o644)

	m.slash("/bench")
	p := m.pick
	if p == nil || p.title != "Bench: pick a test, or type your own prompt" {
		t.Fatalf("picker: %+v", p)
	}
	var headings []string
	for i := range p.items {
		if h, ok := p.groups[i]; ok {
			headings = append(headings, h)
		}
	}
	want := []string{"Web design", "Apps", "Games", "Homelab", "Bug fix", "Servers", "Research", "Your tests", "Your prompt"}
	if strings.Join(headings, "|") != strings.Join(want, "|") {
		t.Fatalf("headings: %v", headings)
	}
	var labels []string
	for _, it := range p.items[:10] {
		labels = append(labels, it.Label)
	}
	if strings.Join(labels, "|") != "Landing page|Chef demo|Seating planner|Sudoku|Sand physics|Dungeon crawler|Homelab dashboard|Failing tests|Server hardening|Backups compared" {
		t.Fatalf("the ten ready-made tests: %v", labels)
	}
	if p.items[0].Label != "Landing page" || !strings.HasPrefix(p.items[0].Detail, "Make a landing page that presents me") {
		t.Fatalf("a row is the name and the start of the prompt: %+v", p.items[0])
	}
	if p.items[10].Label != "API health" || p.items[10].Detail != "Ops · Check every endpoint answers." || p.items[11].Label != "Rome" {
		t.Fatalf("your tests: %+v %+v", p.items[10], p.items[11])
	}
	last := p.items[len(p.items)-1]
	if last.Label != "Type your own prompt" || len(p.items) != 13 {
		t.Fatalf("the last row: %+v of %d", last, len(p.items))
	}
	view := ansi.Strip(m.View())
	for _, s := range []string{"Bench: pick a test, or type your own prompt", "WEB DESIGN", "Landing page", "Make a landing page that presents me"} {
		if !strings.Contains(view, s) {
			t.Errorf("the picker shows %q", s)
		}
	}
	// The last row leaves the prompt to the user, in the input box.
	p.sel = len(p.items) - 1
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.pick != nil || m.ta.Value() != "/bench " || m.bn != nil {
		t.Fatalf("own prompt: pick %v, input %q, bench %v", m.pick, m.ta.Value(), m.bn)
	}
}

func TestBenchMenuAndHelpNameIt(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 120, 40)
	m.ta.SetValue("/ben")
	items := m.menuItems()
	if len(items) == 0 || items[0].Name != "bench" {
		t.Fatalf("menu: %+v", items)
	}
	if v := ansi.Strip(m.viewMenu(items)); !strings.Contains(v, "/bench [prompt] · empty: pick a test · /bench rate <1-10> [note]") {
		t.Fatalf("the menu's hint: %s", v)
	}
	m.ta.SetValue("")
	if help := ansi.Strip(m.helpBlock()(160)); !strings.Contains(help, "/bench") || !strings.Contains(help, "Test Kyro on a task; /bench rate: your own score") {
		t.Fatalf("/help lists /bench and /bench rate:\n%s", help)
	}
}

// At 80 columns the menu's /bench row and its hint name /bench rate whole,
// with the name column as wide as it gets and with the whole menu.
func TestBenchMenuAt80Columns(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 80, 24)
	m.o.Commands = map[string]*commands.Command{"bench-a-very-long-name": {Name: "bench-a-very-long-name", Description: "Mine", Source: "user"}}
	for _, typed := range []string{"/bench", "/be", "/"} {
		m.ta.SetValue(typed)
		items := m.menuItems()
		for i, it := range items {
			if it.Name == "bench" {
				m.menuSel = i
			}
		}
		lines := strings.Split(ansi.Strip(m.viewMenu(items)), "\n")
		row, hint := "", lines[len(lines)-1]
		for _, l := range lines {
			if strings.Contains(l, "/bench ") && strings.Contains(l, "Test Kyro") {
				row = l
			}
		}
		if !strings.Contains(row, "Test Kyro on a task; /bench rate: your own score") || !strings.Contains(hint, "/bench rate <1-10> [note]") {
			t.Errorf("%s at 80 columns:\n%s", typed, strings.Join(lines, "\n"))
		}
		for _, l := range lines {
			if w := ansi.StringWidth(l); w > 80 {
				t.Errorf("%s: a line of %d columns: %q", typed, w, l)
			}
		}
	}
}

func TestBenchTypedRunsAtOnceOneAtATime(t *testing.T) {
	url, held, release := benchServer(t, []benchReply{
		{tool: "write_file", args: `{"file_path": "haiku.txt", "content": "old pond\n"}`},
		{text: "Here is the haiku.", hold: true},
	})
	m := benchModel(t, url, 160, 45)
	m.a.SetEffort("high")
	done := startCmds(m.slash("/bench Write a haiku about Proxmox."))
	if m.bn == nil || !m.benchRunning() {
		t.Fatal("/bench with words runs them at once")
	}
	waitHeld(t, held)
	s, _ := m.benchNow()
	if s.Test.Prompt != "Write a haiku about Proxmox." || s.Test.Category != "Your prompt" || s.Dir == "" {
		t.Fatalf("the run: %+v", s)
	}
	if !strings.HasPrefix(s.Dir, filepath.Join(config.Path("bench"), "runs")+string(filepath.Separator)) {
		t.Fatalf("the run's folder: %s", s.Dir)
	}
	if b, err := os.ReadFile(filepath.Join(s.Dir, "haiku.txt")); err != nil || string(b) != "old pond\n" {
		t.Fatalf("the run wrote in its folder: %q %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(m.o.Root, "haiku.txt")); !os.IsNotExist(err) {
		t.Fatal("the project is not the run's folder")
	}

	// One at a time: a second /bench says so and starts nothing.
	before := m.bn
	m.slash("/bench Something else.")
	if m.bn != before || !strings.Contains(lastPrinted(m, 160), "A bench is running already: Write a haiku about Proxmox.") {
		t.Fatalf("a second bench: %q", lastPrinted(m, 160))
	}
	m.slash("/bench")
	if m.pick != nil || !strings.Contains(lastPrinted(m, 160), "One runs at a time") {
		t.Fatal("the picker does not open while one runs")
	}

	// The conversation is free: the main agent is not busy.
	if m.running {
		t.Fatal("the bench is not the conversation's turn")
	}
	release()
	d := waitDone(t, done)
	m.Update(d)
	card := lastPrinted(m, 160)
	for _, want := range []string{"BENCH", "Write a haiku about Proxmox.", "Finished", "qwen-test · high reasoning · Auto", "2 model calls · 1 tool call",
		"1 made: haiku.txt", "none: this is the first run of this test"} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	if m.benchRunning() {
		t.Fatal("it ended")
	}
	if h := bench.History(benchHome()); len(h) != 1 || h[0].Outcome != bench.Finished {
		t.Fatalf("history: %+v", h)
	}

	// The same words again: the card sets it against the last run.
	url2, _, _ := benchServer(t, []benchReply{{text: "Again."}})
	m.a.SetModel(agent.Model{Provider: "fake", Client: provider.New(url2, ""), Info: provider.ModelInfo{ID: "qwen-test", Context: 262144}})
	d = waitDone(t, startCmds(m.slash("/bench Write a haiku about   Proxmox.")))
	m.Update(d)
	if card := lastPrinted(m, 160); !strings.Contains(card, "Last run") || !strings.Contains(card, "fewer tokens") || strings.Contains(card, "first run") {
		t.Fatalf("the second card:\n%s", card)
	}
}

func TestBenchShowsInSidebarJobsAndWorkViewAndStops(t *testing.T) {
	url, held, _ := benchServer(t, []benchReply{
		{tool: "write_file", args: `{"file_path": "index.html", "content": "<h1>Sam</h1>\n"}`},
		{tool: "run_shell_command", args: `{"command": "ls"}`},
		{text: "", hold: true},
	})
	m := benchModel(t, url, 160, 45)
	done := startCmds(m.startBench(bench.Presets()[0]))
	waitHeld(t, held)
	m.sideAt = time.Time{}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "bench · Landing page") || !strings.Contains(view, "RUNNING") {
		t.Fatalf("the sidebar shows the bench:\n%s", view)
	}
	m.slash("/jobs")
	if jobs := lastPrinted(m, 160); !strings.Contains(jobs, "bench · Landing page · ") || !strings.Contains(jobs, "/jobs stop bench") {
		t.Fatalf("/jobs: %s", jobs)
	}
	items := m.workItems()
	if len(items) != 1 || items[0].kind != "bench" {
		t.Fatalf("work items: %+v", items)
	}
	// Kyro Desktop's work view lists what it has done, as this one does.
	if b := m.deskBench(); b == nil {
		t.Fatal("no bench in the desktop part")
	} else if steps, _ := b["steps"].([]any); len(steps) < 2 || fmt.Sprint(steps) == "" || !strings.Contains(fmt.Sprint(steps), "index.html") {
		t.Fatalf("the desktop part's steps: %v", b["steps"])
	}
	m.openWork()
	onAltScreen(m)
	wv := ansi.Strip(m.View())
	for _, want := range []string{"BENCH  Landing page", "THE PROMPT", "Make a landing page that presents me", "WHAT IT HAS DONE", "index.html", "ls", "1 running", "s stops the bench"} {
		if !strings.Contains(wv, want) {
			t.Errorf("the work view lacks %q:\n%s", want, wv)
		}
	}
	m.copyWork(workItem{kind: "tasks"})
	if m.work.note != "c copies an agent's report, a job's output or the bench's folder: choose one." {
		t.Errorf("with a bench in the list, c names its folder too: %q", m.work.note)
	}
	m.work.note = ""
	// s twice stops it, as it stops an agent.
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	if !strings.Contains(ansi.Strip(m.View()), "Stop the bench (Landing page)?") {
		t.Fatal("s asks first")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	d := waitDone(t, done)
	m.closeWork()
	m.Update(d)
	card := lastPrinted(m, 160)
	for _, want := range []string{"Stopped", "Outcome     Stopped: you stopped it", "not run, as the run was stopped", "1 made: index.html"} {
		if !strings.Contains(card, want) {
			t.Errorf("the stopped card lacks %q:\n%s", want, card)
		}
	}
	m.slash("/jobs stop bench")
	if !strings.Contains(lastPrinted(m, 160), "No bench is running.") {
		t.Fatal("nothing left to stop")
	}
}

func TestBenchJobsStopAllStopsIt(t *testing.T) {
	url, held, _ := benchServer(t, []benchReply{{hold: true}})
	m := benchModel(t, url, 120, 40)
	done := startCmds(m.slash("/bench Wait for me."))
	waitHeld(t, held)
	if what, _ := m.workRunning(); !strings.Contains(what, "the bench (Wait for me.)") {
		t.Fatalf("quitting warns of the bench: %q", what)
	}
	m.slash("/jobs stop all")
	if !strings.Contains(lastPrinted(m, 120), "Stopping the bench (Wait for me.)") {
		t.Fatalf("stop all: %s", lastPrinted(m, 120))
	}
	m.Update(waitDone(t, done))
	if m.benchRunning() {
		t.Fatal("stopped")
	}
}

func TestBenchBugFixRunsOnACopy(t *testing.T) {
	url, _, _ := benchServer(t, []benchReply{
		{tool: "read_file", args: `{"file_path": "calc.py"}`},
		{tool: "write_file", args: `{"file_path": "calc.py", "content": "def add(a, b):\n    return a + b\n"}`},
		{text: "Fixed add."},
	})
	m := benchModel(t, url, 120, 40)
	os.WriteFile(filepath.Join(m.o.Root, "calc.py"), []byte("def add(a, b):\n    return a - b\n"), 0o644)
	os.MkdirAll(filepath.Join(m.o.Root, ".git"), 0o755)
	os.WriteFile(filepath.Join(m.o.Root, ".git", "HEAD"), []byte("ref: refs/heads/main\n"), 0o644)
	m.slash("/bench")
	pickFailingTests(m)
	d := waitDone(t, startCmds(m.keyPicker(tea.KeyMsg{Type: tea.KeyEnter})))
	if b, _ := os.ReadFile(filepath.Join(m.o.Root, "calc.py")); !strings.Contains(string(b), "a - b") {
		t.Fatal("the project is never touched")
	}
	if b, _ := os.ReadFile(filepath.Join(d.r.Dir, "calc.py")); !strings.Contains(string(b), "a + b") {
		t.Fatalf("the copy was fixed: %q", b)
	}
	if _, err := os.Stat(filepath.Join(d.r.Dir, ".git")); !os.IsNotExist(err) {
		t.Fatal("the copy has no .git")
	}
	m.Update(d)
	if card := lastPrinted(m, 120); !strings.Contains(card, "1 made or changed: calc.py") || !strings.Contains(card, "Failing tests · Bug fix") {
		t.Fatalf("card:\n%s", card)
	}
}

// A test on a copy of the project is set against its last run on the same
// project, so the first run on a second project says it is the first on
// this project, not the first of the test, in the card and the work view.
func TestBenchCopyFirstRunOnAnotherProject(t *testing.T) {
	url, _, _ := benchServer(t, []benchReply{{text: "Fixed."}})
	ma := benchModel(t, url, 160, 45)
	home := os.Getenv("KYRO_HOME")
	run := func(m *model) string {
		t.Helper()
		m.slash("/bench")
		pickFailingTests(m)
		m.Update(waitDone(t, startCmds(m.keyPicker(tea.KeyMsg{Type: tea.KeyEnter}))))
		return lastPrinted(m, 160)
	}
	if card := run(ma); !strings.Contains(card, "none: this is the first run of this test on this project") {
		t.Fatalf("the first run on a:\n%s", card)
	}

	mb := benchModel(t, url, 160, 45)
	t.Setenv("KYRO_HOME", home) // the same history, another project
	card := run(mb)
	if !strings.Contains(card, "none: this is the first run of this test on this project") {
		t.Fatalf("the first run on b, after one on a:\n%s", card)
	}
	if h := bench.History(benchHome()); len(h) != 2 || h[0].Project == h[1].Project {
		t.Fatalf("two runs, one on each project: %+v", h)
	}
	mb.openWork()
	onAltScreen(mb)
	if wv := ansi.Strip(mb.View()); !strings.Contains(wv, "WHAT IT CAME TO") || !strings.Contains(wv, "first run of this test on this project") {
		t.Fatalf("the work view:\n%s", wv)
	}
	mb.closeWork()
	if card := run(mb); strings.Contains(card, "first run") || !strings.Contains(card, "the same tokens") {
		t.Fatalf("the second run on b is set against the first on b:\n%s", card)
	}

	// A typed prompt runs in a fresh folder: its first run is the test's.
	d := waitDone(t, startCmds(mb.slash("/bench Write the notes.")))
	mb.Update(d)
	if card := lastPrinted(mb, 160); !strings.Contains(card, "none: this is the first run of this test") || strings.Contains(card, "on this project") {
		t.Fatalf("a typed prompt's first run:\n%s", card)
	}
}

// cardResult is a full result for drawing the card.
func cardResult() *bench.PromptResult {
	home, _ := os.UserHomeDir()
	return &bench.PromptResult{
		ID: "landing-page", Name: "Landing page", Category: "Web design",
		Prompt: "Make me a landing page that presents me as an AI solutions specialist: state-of-the-art design, smooth tasteful animation, works perfectly on phone and desktop.",
		Model:  "qwen3.8-27b", Effort: "high", Outcome: bench.Finished,
		AgentMS: 252_000, CheckMS: 21_000, ModelCalls: 38, ToolCalls: 61,
		PromptTokens: 1_240_000, CachedTokens: 1_100_000, CompletionTokens: 18_400,
		Questions: 2, Refused: 1, ToolErrors: 3,
		Files: []string{"index.html", "README.md", "css/site.css", "js/motion.js", "img/hero.svg"}, FileCount: 5,
		Dir:       filepath.Join(home, ".kyro", "bench", "runs", "2026-11-29-140512-landing-page"),
		Checks:    []bench.CheckRun{{Command: "npm run build", OK: true}, {Command: "npm run test", OK: false, Tail: "1 failed"}},
		ChecksRun: true,
		Previous:  &bench.PromptResult{ID: "landing-page", Outcome: bench.Finished, AgentMS: 301_000, PromptTokens: 1_400_000, CompletionTokens: 68_400},
	}
}

func TestBenchCardFields(t *testing.T) {
	card := ansi.Strip(renderBenchCard(cardResult(), 120, 0))
	for _, want := range []string{
		"BENCH  Landing page · Web design", "✓ Finished", "Make me a landing page",
		"Time        4m 12s · the checks 21s",
		"Model       qwen3.8-27b · high reasoning · Auto",
		"Calls       38 model calls · 61 tool calls",
		"Tokens      1.2M read (1.1M from the cache) · 18k written",
		"Questions   2 answered with a default",
		"Refused     1 action that needed approval",
		"Tool errors 3",
		"Files       5 made: index.html, README.md, css/site.css, js/motion.js and 1 more",
		"Folder      " + filepath.Join("~", ".kyro", "bench", "runs", "2026-11-29-140512-landing-page"), // with \ on Windows
		"Checks      1 of 2 passed: ✓ npm run build · ✗ npm run test (1 failed)",
		"Last run    5m 1s, 1.5M tokens · now 49s faster and 210k fewer tokens",
	} {
		if !strings.Contains(card, want) {
			t.Errorf("the card lacks %q:\n%s", want, card)
		}
	}
	if strings.Contains(card, "Outcome") {
		t.Error("a finished run needs no outcome row")
	}
	r := cardResult()
	r.Effort = "none"
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Model       qwen3.8-27b · no reasoning · Auto") || strings.Contains(card, "none reasoning") {
		t.Errorf("a run with no reasoning:\n%s", card)
	}
	r.Effort = ""
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Model       qwen3.8-27b · Auto") {
		t.Errorf("a run with no level named:\n%s", card)
	}
	r = cardResult()
	r.Outcome, r.Reason, r.Previous, r.Questions, r.Refused, r.ToolErrors, r.Checks = bench.Failed, "the server did not answer", nil, 0, 0, 0, nil
	r.FileCount, r.Files, r.FromProject = 0, nil, true
	card = ansi.Strip(renderBenchCard(r, 120, 0))
	for _, want := range []string{"✗ Failed", "Outcome     Failed: the server did not answer", "Questions   none", "Refused     none", "Tool errors none",
		"Files       none made or changed", "none found: no tests or build Kyro can run in the folder", "none: this is the first run of this test"} {
		if !strings.Contains(card, want) {
			t.Errorf("the failed card lacks %q:\n%s", want, card)
		}
	}
	r.Project = "/home/sam/code/b"
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Last run    none: this is the first run of this test on this project") {
		t.Errorf("the first run on this project, maybe not of the test:\n%s", card)
	}
	if card := ansi.Strip(renderBenchCard(r, 80, 0)); !strings.Contains(card, "on this project") {
		t.Errorf("at 80 the words wrap, whole:\n%s", card)
	}
	r.Previous = &bench.PromptResult{AgentMS: 100_000, PromptTokens: 1000, Outcome: bench.Stopped}
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "1m 40s, 1.0k tokens, stopped · now 2m 32s slower and") {
		t.Errorf("against a stopped run:\n%s", card)
	}

	// Checks never looked for are not said to be missing.
	r = cardResult()
	r.Outcome, r.Reason, r.AgentMS, r.Checks, r.ChecksRun = bench.Failed, "the project could not be copied: it has more than 200000 files", 0, nil, false
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Checks      not run, as the run failed before the work started") || strings.Contains(card, "none found") {
		t.Errorf("a run that failed before the work:\n%s", card)
	}
	r = cardResult()
	r.Outcome, r.Reason, r.Checks, r.ChecksRun, r.ChecksStopped = bench.Stopped, "you stopped it while the checks ran", nil, false, true
	card = ansi.Strip(renderBenchCard(r, 120, 0))
	for _, want := range []string{"■ Stopped", "Outcome     Stopped: you stopped it while the checks ran", "Checks      stopped while they ran"} {
		if !strings.Contains(card, want) {
			t.Errorf("a run stopped while its checks ran lacks %q:\n%s", want, card)
		}
	}
	r.Reason, r.ChecksStopped = "you stopped it", false
	if card := ansi.Strip(renderBenchCard(r, 120, 0)); !strings.Contains(card, "Checks      not run, as the run was stopped") {
		t.Errorf("a run stopped in its work:\n%s", card)
	}
}

// typedResult is a finished run of a long prompt typed after /bench.
func typedResult() *bench.PromptResult {
	r := cardResult()
	tt := bench.Typed("Write a bash script that lists every LXC on this Proxmox host with its IP.")
	r.ID, r.Name, r.Category, r.Prompt = tt.ID, tt.Name, tt.Category, tt.Prompt
	return r
}

// How a run ended shows on the title line whatever the name's length: the
// category goes first, then the name is cut. A typed prompt is said once:
// whole under "Your prompt", or on a short card as its name, cut.
func TestBenchCardTitleKeepsTheOutcome(t *testing.T) {
	r := typedResult()
	if n := len([]rune(r.Name)); n != 48 {
		t.Fatalf("the typed name is %d long", n)
	}
	for _, w := range []int{76, 78, 80, 100, 116, 118, 120, 160} {
		for _, room := range []int{0, 12} {
			card := ansi.Strip(renderBenchCard(r, w, room))
			first := strings.Split(card, "\n")[1]
			title := "BENCH  Your prompt"
			if room > 0 {
				title = "BENCH  Write a bash script"
			}
			if !strings.Contains(first, "✓ Finished") || !strings.Contains(first, title) {
				t.Errorf("%d, room %d: the title line: %q", w, room, first)
			}
			if n := strings.Count(card, "Write a bash script"); n != 1 {
				t.Errorf("%d, room %d: the prompt is said %d times:\n%s", w, room, n, card)
			}
			if whole := strings.Contains(card, "IP."); whole != (room == 0) {
				t.Errorf("%d, room %d: the whole prompt shows %v:\n%s", w, room, whole, card)
			}
			for _, o := range []struct{ outcome, word string }{{bench.Stopped, "■ Stopped"}, {bench.Failed, "✗ Failed"}} {
				r.Outcome = o.outcome
				if first := strings.Split(ansi.Strip(renderBenchCard(r, w, room)), "\n")[1]; !strings.Contains(first, o.word) {
					t.Errorf("%d, room %d: the title line of a run %s: %q", w, room, o.outcome, first)
				}
			}
			r.Outcome = bench.Finished
		}
	}
	if first := strings.Split(ansi.Strip(renderBenchCard(r, 160, 12)), "\n")[1]; !strings.Contains(first, "· Your prompt") {
		t.Errorf("with room, the category stays: %q", first)
	}
	if first := strings.Split(ansi.Strip(renderBenchCard(r, 80, 12)), "\n")[1]; strings.Contains(first, "Your pr") {
		t.Errorf("without room, the category goes whole: %q", first)
	}
	// A short typed prompt is its own name: the title says it whole.
	short := cardResult()
	tt := bench.Typed("Write a haiku about Proxmox.")
	short.ID, short.Name, short.Category, short.Prompt = tt.ID, tt.Name, tt.Category, tt.Prompt
	card := ansi.Strip(renderBenchCard(short, 120, 0))
	if !strings.Contains(strings.Split(card, "\n")[1], "BENCH  Write a haiku about Proxmox. · Your prompt") || strings.Count(card, "Write a haiku") != 1 {
		t.Errorf("a short typed prompt:\n%s", card)
	}
}

// A card taller than its room leaves out the prompt and the blank row
// under it; one that fits keeps them.
func TestBenchCardLeavesOutThePromptWhenShort(t *testing.T) {
	r := cardResult()
	whole := ansi.Strip(renderBenchCard(r, 80, 0))
	lines := strings.Split(whole, "\n")
	h := len(lines)
	if !strings.Contains(lines[2], "Make me a landing page") || !strings.Contains(lines[4], "phone and desktop.") || strings.TrimSpace(strings.Trim(lines[5], " │")) != "" {
		t.Fatalf("the whole card:\n%s", whole)
	}
	if fits := ansi.Strip(renderBenchCard(r, 80, h)); fits != whole {
		t.Fatalf("a card that fits its room is whole:\n%s", fits)
	}
	short := ansi.Strip(renderBenchCard(r, 80, h-1))
	lines = strings.Split(short, "\n")
	if strings.Contains(short, "Make me a landing page") || !strings.Contains(lines[1], "BENCH  Landing page · Web design") || !strings.Contains(lines[2], "Time ") {
		t.Fatalf("the short card:\n%s", short)
	}
	if len(lines) != h-4 { // three rows of the prompt and the blank one
		t.Fatalf("the short card is %d rows, the whole %d:\n%s", len(lines), h, short)
	}
}

// A run that stopped while its checks ran was stopped by the user: no
// alert calls them to it.
func TestBenchStoppedInTheChecksSendsNoAlert(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 120, 40)
	m.bn = &benchState{live: bench.NewLive(failingTestsPreset()), cancel: func() {}, id: 1}
	r := cardResult()
	r.Outcome, r.Reason, r.Checks, r.ChecksStopped = bench.Stopped, "you stopped it while the checks ran", nil, true
	m.benchDone(benchDoneMsg{id: 1, r: r})
	if m.lastAlertText != "" {
		t.Fatalf("an alert for a run the user stopped: %q", m.lastAlertText)
	}
	r = cardResult()
	m.benchDone(benchDoneMsg{id: 1, r: r})
	if !strings.Contains(m.lastAlertText, "Landing page: finished") {
		t.Fatalf("a run that ended by itself calls the user: %q", m.lastAlertText)
	}
}

// With a bench in the work view, what c copies names its folder, and the
// note fits a window 80 wide.
func TestBenchCopyNoteFitsAt80(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 80, 24)
	m.bn = &benchState{live: bench.NewLive(bench.Presets()[0]), cancel: func() {}, id: 1}
	m.openWork()
	onAltScreen(m)
	m.copyWork(workItem{kind: "tasks"})
	if v := ansi.Strip(m.View()); !strings.Contains(v, "c copies an agent's report, a job's output or the bench's folder: choose one.") {
		t.Fatalf("the note at 80 columns:\n%s", v)
	}
}

// While the bench runs, the work view says so with the rule it runs by,
// whole: at 80 columns the words wrap in the pane instead of being cut.
func TestBenchRunningLineWrapsAt80(t *testing.T) {
	m := benchModel(t, "http://127.0.0.1:1", 80, 24)
	m.bn = &benchState{live: bench.NewLive(bench.Presets()[0]), cancel: func() {}, id: 1}
	s := m.bn.live.Brief()
	if !s.Running() {
		t.Fatal("a new bench is running")
	}
	for _, w := range []int{30, 44, 60} {
		lines := m.benchDetail(s, w)
		var said []string
		for _, l := range lines {
			plain := ansi.Strip(l)
			if lipgloss.Width(plain) > w {
				t.Errorf("at %d a line is %d wide: %q", w, lipgloss.Width(plain), plain)
			}
			if plain == "" && len(said) > 0 {
				break
			}
			if len(said) > 0 || strings.HasPrefix(plain, "running") {
				said = append(said, plain)
			}
		}
		if got := strings.Join(said, " "); got != benchRunningWords {
			t.Errorf("at %d the running words read %q", w, got)
		}
	}
	m.openWork()
	onAltScreen(m)
	v := ansi.Strip(m.View())
	if strings.Contains(v, "a questi…") || !strings.Contains(v, "running · Auto, with no one to answer:") || !strings.Contains(v, "sensible default") {
		t.Fatalf("the work view at 80 columns:\n%s", v)
	}
}

// A run is set up as the session is: the user's own permission rules,
// the vision model, the context limit, and a scratch folder of its own.
func TestBenchRunsAsTheSessionIs(t *testing.T) {
	url, _, _ := benchServer(t, []benchReply{
		{tool: "run_shell_command", args: `{"command": "touch denied.txt"}`},
		{tool: "run_shell_command", args: `{"command": "echo $KYRO_TMP > where.txt"}`},
		{text: "One was not allowed."},
	})
	m := benchModel(t, url, 120, 40)
	m.o.Settings.Permissions.Deny = []string{"run_shell_command(touch *)"}
	vision := agent.Model{Provider: "fake", Client: provider.New(url, ""), Info: provider.ModelInfo{ID: "seer", Vision: true}}
	m.a.SetHelpers(&vision, nil)
	m.a.SetContextLimit(64000)
	o := m.benchOptions(m.a.Model())
	if o.Vision == nil || o.Vision.Info.ID != "seer" || o.ContextLimit != 64000 || len(o.Rules.Deny) != 1 || o.TmpDir != config.Path("tmp", "bench") {
		t.Fatalf("options: vision %v, limit %d, rules %+v, tmp %s", o.Vision, o.ContextLimit, o.Rules, o.TmpDir)
	}
	d := waitDone(t, startCmds(m.slash("/bench Make a file.")))
	if _, err := os.Stat(filepath.Join(d.r.Dir, "denied.txt")); !os.IsNotExist(err) {
		t.Fatal("a command the user denies does not run in a bench")
	}
	if d.r.ToolErrors != 1 || d.r.ToolCalls != 2 {
		t.Fatalf("errors %d, calls %d", d.r.ToolErrors, d.r.ToolCalls)
	}
	b, _ := os.ReadFile(filepath.Join(d.r.Dir, "where.txt"))
	if want := filepath.Join(config.Path("tmp", "bench"), filepath.Base(d.r.Dir), "scratch"); strings.TrimSpace(string(b)) != want {
		t.Fatalf("the run's scratch: %q, want %s", b, want)
	}
}

// The picker and the card fit the window at the usual sizes: every frame
// fills it exactly and no line is wider than it.
func TestBenchPickerAndCardFit(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {160, 45}} {
		m := benchModel(t, "http://127.0.0.1:1", sz[0], sz[1])
		check := func(what string) {
			lines := strings.Split(m.View(), "\n")
			if len(lines) != sz[1] {
				t.Fatalf("%dx%d %s: %d rows", sz[0], sz[1], what, len(lines))
			}
			for i, l := range lines {
				if ansi.StringWidth(l) > sz[0] {
					t.Fatalf("%dx%d %s: row %d is %d wide: %q", sz[0], sz[1], what, i, ansi.StringWidth(l), ansi.Strip(l))
				}
			}
		}
		m.slash("/bench")
		check("picker")
		for range 14 {
			m.Update(tea.KeyMsg{Type: tea.KeyDown})
			check("picker, moved down")
		}
		m.pick = nil
		// When a card lands, its title line, with the test and how it
		// ended, is on the screen.
		titled := func(what, outcome string, names ...string) {
			for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
				for _, name := range names {
					if strings.Contains(l, "BENCH  "+name) && strings.Contains(l, outcome) {
						return
					}
				}
			}
			t.Errorf("%dx%d: the %s's title line is not on the screen:\n%s", sz[0], sz[1], what, ansi.Strip(m.View()))
		}
		r := cardResult()
		m.printBenchCard(r)
		check("card")
		titled("card", "✓ Finished", "Landing page")
		typed := typedResult()
		m.printBenchCard(typed)
		check("typed card")
		titled("typed card", "✓ Finished", "Write a bash script", "Your prompt")
		failed := cardResult()
		failed.Outcome, failed.Reason = bench.Failed, "the server closed the connection before the reply ended, three times in a row"
		m.printBenchCard(failed)
		check("failed card")
		titled("failed card", "✗ Failed", "Landing page")
		for _, l := range strings.Split(renderBenchCard(r, sz[0]-4, 0), "\n") {
			if ansi.StringWidth(l) > sz[0]-4 {
				t.Fatalf("%d: the card is wider than its room: %q", sz[0], ansi.Strip(l))
			}
		}
	}
}

// At 80x24 a card lands with its title in sight, the JUST ENDED panel
// under the conversation or not: a short card fits, and one taller than
// the middle shows from its title until the view is moved or something
// comes after it.
func TestBenchCardLandsWithItsTitleInSight(t *testing.T) {
	url, _, _ := benchServer(t, []benchReply{{text: "Done."}})
	m := benchModel(t, url, 80, 24)
	for i := range 6 {
		m.emit(func(w int) string { return renderUser(fmt.Sprintf("Message %d before the bench.", i), w) })
		m.emit(static("  ◆ A reply of three lines.\n    The second.\n    The third."))
	}
	m.View()
	m.Update(waitDone(t, startCmds(m.startBench(bench.Presets()[0]))))
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "JUST ENDED") {
		t.Fatalf("the panel shows the bench that ended:\n%s", view)
	}
	inSight := func(what, title, outcome string) {
		t.Helper()
		for _, l := range strings.Split(ansi.Strip(m.View()), "\n") {
			if strings.Contains(l, title) && strings.Contains(l, outcome) {
				return
			}
		}
		t.Fatalf("%s: the title line is not in sight:\n%s", what, ansi.Strip(m.View()))
	}
	inSight("a run that ended", "BENCH  Landing page", "Finished")
	if strings.Contains(view, "Make a landing page that presents me") {
		t.Fatalf("a card taller than the middle leaves out the prompt:\n%s", view)
	}
	// The panel gone, more of it shows, still from its title: a judged
	// card, with its score and its report, is taller than the middle at
	// 80x24.
	m.bn, m.panelAt = nil, time.Time{}
	inSight("the panel gone", "BENCH  Landing page", "Finished")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Score       90") || !strings.Contains(view, "below") {
		t.Fatalf("the judged card shows from its title, the rest below:\n%s", view)
	}

	// Taller than the middle even without the prompt: it shows from the
	// top, the rest below.
	r := cardResult()
	r.Outcome, r.Reason = bench.Failed, "the server closed the connection before the reply ended, three times in a row, so the run could not go on"
	r.Checks = []bench.CheckRun{{Command: "npm run build", Tail: "error: the module css/site.css could not be found"}, {Command: "npm run test", Tail: "3 of 9 failed"}, {Command: "npm run lint", Tail: "12 problems"}}
	m.printBenchCard(r)
	inSight("a tall card", "BENCH  Landing page", "✗ Failed")
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "below") || strings.Contains(view, "Last run") {
		t.Fatalf("the rest of the card is below:\n%s", view)
	}
	// It stays so as the frames go by.
	for range 3 {
		m.View()
	}
	inSight("a tall card, frames later", "BENCH  Landing page", "✗ Failed")

	// PgDn reads on from its top, to its end, and the end is followed.
	m.fullKey("pgdown")
	m.View()
	m.fullKey("pgdown")
	view = ansi.Strip(m.View())
	if !strings.Contains(view, "Last run") || strings.Contains(view, "below") || !m.fv.follow {
		t.Fatalf("read on to the end:\n%s", view)
	}
	m.View()
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Last run") {
		t.Fatalf("once the view was moved, the end is followed:\n%s", view)
	}

	// Something printed after the card: the view follows the end.
	m.printBenchCard(r)
	inSight("a tall card again", "BENCH  Landing page", "✗ Failed")
	m.emit(static("  ◆ The next reply."))
	if view := ansi.Strip(m.View()); !strings.Contains(view, "The next reply.") || strings.Contains(view, "below") {
		t.Fatalf("what comes after the card is followed:\n%s", view)
	}

	// ctrl+end goes to the end at once.
	m.printBenchCard(r)
	m.View()
	m.fullKey("ctrl+end")
	if view := ansi.Strip(m.View()); !strings.Contains(view, "Last run") || strings.Contains(view, "below") {
		t.Fatalf("ctrl+end follows the end:\n%s", view)
	}
}

// Not a check: the picker, the menu, a run in the sidebar, the work view
// and the card drawn into recordings for screenshots (KYRO_SHOTS_BENCH=dir), at
// 80x24, 120x40 and 160x45.
func TestShotsBench(t *testing.T) {
	dir := os.Getenv("KYRO_SHOTS_BENCH")
	if dir == "" {
		t.Skip("set KYRO_SHOTS_BENCH")
	}
	home := filepath.Join(dir, "home")
	os.MkdirAll(home, 0o755)
	t.Setenv("HOME", home)
	lipgloss.SetColorProfile(termenv.TrueColor)
	lipgloss.SetHasDarkBackground(true)
	setTheme("kyro")
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii) })
	for _, sz := range [][2]int{{80, 24}, {120, 40}, {160, 45}} {
		w, h := sz[0], sz[1]
		name := func(s string) string { return fmt.Sprintf("bench-%s_%dx%d", s, w, h) }
		scene := func(url string) *model {
			m := benchModel(t, url, w, h)
			t.Setenv("KYRO_HOME", filepath.Join(home, ".kyro"))
			m.o.Version = "v0.1.47"
			m.o.Root = filepath.Join(home, "code", "notes")
			os.MkdirAll(m.o.Root, 0o755)
			m.git = gitState{branch: "main", dirty: 0}
			m.emit(func(w int) string { return renderUser("Tidy the notes CLI's help text.", w) })
			m.emit(static("  ◆ Done: the help text lists every command with one line each."))
			m.View() // drawn once, as a window is before anything lands
			return m
		}

		m := scene("http://127.0.0.1:1")
		os.MkdirAll(filepath.Join(home, ".kyro", "bench"), 0o755)
		os.WriteFile(filepath.Join(home, ".kyro", "bench", "api-health.md"), []byte("---\nname: API health\ncategory: Ops\n---\nCheck every endpoint of the notes API answers and report the slow ones."), 0o644)
		m.slash("/bench")
		shotWrite(t, dir, name("picker"), m)
		m.pick.sel = len(m.pick.items) - 1
		shotWrite(t, dir, name("pickerend"), m)

		m = scene("http://127.0.0.1:1")
		m.ta.SetValue("/bench")
		shotWrite(t, dir, name("menu"), m)

		m = scene("http://127.0.0.1:1")
		r := cardResult()
		r.Dir = filepath.Join(home, ".kyro", "bench", "runs", "2026-11-29-140512-landing-page")
		m.emit(func(w int) string { return renderUser("/bench", w) })
		m.printBenchCard(r)
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("card"), m)

		m = scene("http://127.0.0.1:1")
		scored := scoredResult()
		scored.Dir, scored.Previous = r.Dir, &bench.PromptResult{Outcome: bench.Finished, AgentMS: 301_000, PromptTokens: 1_400_000, CompletionTokens: 68_400, Score: &bench.Score{Total: 74}, Rating: &bench.Rating{Score: 6}}
		scored.Rating = &bench.Rating{Score: 7}
		m.emit(func(w int) string { return renderUser("/bench", w) })
		m.printBenchCardWith(scored, &benchOpen{try: "index.html, opened in the browser", report: "report.html, opened in a second tab"})
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("cardscore"), m)

		m = scene("http://127.0.0.1:1")
		typed := typedResult()
		typed.Dir = filepath.Join(home, ".kyro", "bench", "runs", "2026-11-29-141200-write-a-bash-script-that")
		m.emit(func(w int) string { return renderUser("/bench "+typed.Prompt, w) })
		m.printBenchCard(typed)
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("cardtyped"), m)

		m = scene("http://127.0.0.1:1")
		stopped := cardResult()
		stopped.Dir = r.Dir
		stopped.Outcome, stopped.Reason, stopped.Checks, stopped.ChecksRun, stopped.ChecksStopped = bench.Stopped, "you stopped it while the checks ran", nil, false, true
		m.emit(func(w int) string { return renderUser("/bench", w) })
		m.printBenchCard(stopped)
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("cardstopped"), m)

		m = scene("http://127.0.0.1:1")
		copied, ft := cardResult(), failingTestsPreset() // Failing tests
		copied.ID, copied.Name, copied.Category, copied.Prompt, copied.FromProject = ft.ID, ft.Name, ft.Category, ft.Prompt, true
		copied.Project, copied.Previous, copied.Effort = m.o.Root, nil, "none"
		copied.Dir = filepath.Join(home, ".kyro", "bench", "runs", "2026-11-29-142030-failing-tests")
		copied.Files, copied.FileCount = []string{"notes/cli.py"}, 1
		copied.Checks = []bench.CheckRun{{Command: "python3 -m pytest", OK: true}}
		m.emit(func(w int) string { return renderUser("/bench", w) })
		m.printBenchCard(copied)
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("cardcopy"), m)

		url, held, release := benchServer(t, []benchReply{
			{tool: "write_file", args: `{"file_path": "index.html", "content": "<!doctype html>\n<title>Sam Reed</title>\n<h1>Sam Reed</h1>\n"}`},
			{tool: "write_file", args: `{"file_path": "css/site.css", "content": "h1 { font: 600 3rem/1.1 system-ui; }\n"}`},
			{tool: "run_shell_command", args: `{"command": "ls -R"}`},
			{tool: "read_file", args: `{"file_path": "index.html"}`},
			{text: "", hold: true},
		})
		m = scene(url)
		m.a.SetEffort("high")
		done := startCmds(m.startBench(bench.Presets()[0]))
		waitHeld(t, held)
		m.frame = 3
		m.sideAt, m.panelAt = time.Time{}, time.Time{}
		shotWrite(t, dir, name("running"), m)
		m.openWork()
		onAltScreen(m)
		shotWrite(t, dir, name("work"), m)
		m.closeWork()
		m.slash("/jobs")
		shotWrite(t, dir, name("jobs"), m)
		release()
		m.Update(waitDone(t, done))
		m.sideAt = time.Time{}
		shotWrite(t, dir, name("ended"), m)
	}
}

// failingTestsPreset is the ready-made test that runs on a copy of the
// project.
func failingTestsPreset() bench.Test {
	for _, p := range bench.Presets() {
		if p.ID == "failing-tests" {
			return p
		}
	}
	panic("no failing-tests preset")
}

// pickFailingTests moves the bench picker to the Failing tests row.
func pickFailingTests(m *model) {
	for i, it := range m.pick.items {
		if it.Label == "Failing tests" {
			m.pick.sel = i
		}
	}
}
