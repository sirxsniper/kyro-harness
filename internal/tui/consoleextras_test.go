package tui

import (
	"context"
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
	"github.com/charmbracelet/x/ansi"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// answerServer streams a reply whose head names the request and which
// thinks until answering now is asked (or two seconds pass); answer_now
// answers status.
func answerServer(t *testing.T, status int) (string, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var asks []string
	asked := make(chan struct{}, 4)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/answer_now":
			var b map[string]string
			json.NewDecoder(r.Body).Decode(&b)
			mu.Lock()
			asks = append(asks, b["request_id"])
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			if status == http.StatusConflict {
				fmt.Fprint(w, `{"error":{"type":"not_thinking","message":"not thinking"}}`)
			} else {
				fmt.Fprint(w, `{"object":"answer_now","state":"thinking"}`)
			}
			asked <- struct{}{}
		case "/v1/chat/completions":
			io.Copy(io.Discard, r.Body)
			w.Header().Set("Content-Type", "text/event-stream")
			w.Header().Set("X-Kyro-Request-Id", "kr_00aa")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"Thinking it over.\"}}]}\n\n")
			w.(http.Flusher).Flush()
			select {
			case <-asked:
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
				return
			}
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1", func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), asks...)
	}
}

// thinkingReplyScreen is a screen whose agent is part way through a reply that
// thinks on the server at base.
func thinkingReplyScreen(t *testing.T, base string) (*model, chan error) {
	t.Helper()
	a := agent.New(agent.Config{Root: t.TempDir(), Main: agent.Model{Provider: "console", Client: provider.New(base, ""), Info: provider.ModelInfo{ID: "kyro", Context: 262144}},
		Mode: permission.Full, Headless: true, System: "test", TmpDir: t.TempDir(), MemDir: t.TempDir()}, NewBridge())
	m := newModel(Options{Agent: a, Root: t.TempDir(), Settings: &config.Settings{}, MemDir: t.TempDir()})
	m.Update(teaSize(120, 40))
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "hi") }()
	deadline := time.Now().Add(5 * time.Second)
	for a.AnswerNowState() != agent.AnswerNowReady {
		if time.Now().After(deadline) {
			t.Fatal("the reply never could answer now")
		}
		time.Sleep(5 * time.Millisecond)
	}
	m.running, m.agentTurn, m.thinking = true, true, true
	m.started = time.Now()
	return m, done
}

// While the reply thinks on a console whose head named the request, the
// thinking line names the key (the user's own when bound), and the key asks
// the console to answer now with that request's id.
func TestAnswerNowKeyOnTheThinkingLine(t *testing.T) {
	base, asks := answerServer(t, http.StatusOK)
	m, done := thinkingReplyScreen(t, base)
	line := ansi.Strip(m.bottomArea())
	if !strings.Contains(line, "Thinking") || !strings.Contains(line, "ctrl+s to answer now") {
		t.Fatalf("the thinking line: %q", line)
	}
	m.userKeys = map[string]string{"answer_now": "ctrl+n"}
	m.keys = keyMap{"ctrl+n": answerNowKey}
	if line := ansi.Strip(m.bottomArea()); !strings.Contains(line, "ctrl+n to answer now") {
		t.Fatalf("bound to ctrl+n: %q", line)
	}
	// ctrl+s given to another action and none to answering now: no key to
	// name, so no hint.
	m.userKeys, m.keys = map[string]string{"copy_reply": "ctrl+s"}, keyMap{"ctrl+s": "action:copy_reply"}
	if line := ansi.Strip(m.bottomArea()); strings.Contains(line, "answer now") {
		t.Fatalf("a key named that does something else: %q", line)
	}
	m.userKeys = map[string]string{"answer_now": "ctrl+n"}
	m.keys = keyMap{"ctrl+n": answerNowKey}
	_, cmd := m.keyBox(tea.KeyMsg{Type: tea.KeyCtrlN})
	if cmd == nil {
		t.Fatal("the key did nothing")
	}
	if msg := cmd(); msg != nil {
		t.Fatalf("taken, yet: %v", msg)
	}
	if got := asks(); len(got) != 1 || got[0] != "kr_00aa" {
		t.Fatalf("asked %v", got)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if m.answerNowHint() != "" {
		t.Fatal("still offered after the reply")
	}
	if _, cmd := m.keyBox(tea.KeyMsg{Type: tea.KeyCtrlS}); cmd != nil {
		if msg := cmd(); msg != nil {
			t.Fatalf("the key acted with nothing to cut short: %v", msg)
		}
	}
}

// A refusal shows as one plain line.
func TestAnswerNowRefusalLine(t *testing.T) {
	base, _ := answerServer(t, http.StatusConflict)
	m, done := thinkingReplyScreen(t, base)
	time.Sleep(50 * time.Millisecond) // the first event has come
	_, cmd := m.keyBox(tea.KeyMsg{Type: tea.KeyCtrlS})
	if cmd == nil {
		t.Fatal("the key did nothing")
	}
	f, ok := cmd().(funcMsg)
	if !ok {
		t.Fatal("no line for the refusal")
	}
	f(m)
	last := ansi.Strip(m.printed[len(m.printed)-1](120))
	if !strings.Contains(last, "The reply was no longer thinking, so there was nothing to cut short.") || strings.Count(strings.TrimSpace(last), "\n") != 0 {
		t.Fatalf("%q", last)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// The key is in /hotkeys, rebindable, and in /help.
func TestAnswerNowKeyListed(t *testing.T) {
	m := memoryModel(t)
	found := false
	for _, a := range keyActions {
		if a.name == "answer_now" && a.def == "ctrl+s" {
			found = true
		}
	}
	if !found {
		t.Fatal("no answer_now action")
	}
	m.cmdHotkeys()
	keys := ansi.Strip(m.printed[len(m.printed)-1](120))
	if !strings.Contains(keys, "answer_now") || !strings.Contains(keys, "ctrl+s") {
		t.Fatalf("/hotkeys: %q", keys)
	}
	if help := ansi.Strip(m.helpBlock()(120)); !strings.Contains(help, "ctrl+s") || !strings.Contains(help, "answer now") {
		t.Fatal("/help leaves it out")
	}
	t.Setenv("KYRO_HOME", t.TempDir())
	if err := writeKeys(`{"answer_now": "ctrl+n"}`); err != nil {
		t.Fatal(err)
	}
	km, user, problems := loadKeys()
	if len(problems) != 0 || km.resolve("ctrl+n") != answerNowKey || user["answer_now"] != "ctrl+n" {
		t.Fatalf("%v %v %v", km, user, problems)
	}
}

// writeKeys writes the user's key bindings.
func writeKeys(s string) error {
	if err := os.MkdirAll(filepath.Dir(keysFile()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(keysFile(), []byte(s), 0o644)
}

// loadConsole is a console that runs kyro and loads nova when asked, its
// list saying which runs; status is what /kyro/load answers (200: it
// loads).
type loadConsole struct {
	mu     sync.Mutex
	status int
	body   string
	loaded string
	paths  []string
	gate   chan struct{} // the load waits for it after its progress, when set
}

func (f *loadConsole) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.paths = append(f.paths, r.Method+" "+r.URL.Path)
		loaded := f.loaded
		f.mu.Unlock()
		switch r.URL.Path {
		case "/v1/models":
			row := func(id, name string) map[string]any {
				return map[string]any{"id": id, "display_name": name, "loaded": id == loaded, "context_length": 524288}
			}
			json.NewEncoder(w).Encode(map[string]any{"data": []any{row("kyro", "Kyro"), row("nova", "Nova")}})
		case "/v1/kyro/load":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if f.status != http.StatusOK {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(f.status)
				fmt.Fprint(w, f.body)
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "event: progress\ndata: {\"s\":0,\"stage\":\"stop\",\"text\":\"Switching from Kyro\"}\n\n")
			fmt.Fprint(w, "event: progress\ndata: {\"s\":14,\"stage\":\"load\",\"text\":\"Loading Nova 40%\"}\n\n")
			w.(http.Flusher).Flush()
			if f.gate != nil {
				select {
				case <-f.gate:
				case <-r.Context().Done():
					return
				}
			}
			f.mu.Lock()
			f.loaded = b["model"].(string)
			f.mu.Unlock()
			fmt.Fprint(w, "event: done\ndata: {\"ok\":true,\"model\":\"nova\",\"switched\":true,\"seconds\":58.4}\n\n")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

// loadModelScreen is a screen on the console's kyro, wired to list, use and
// load its models.
func loadModelScreen(t *testing.T, base string) *model {
	t.Helper()
	m := memoryModel(t)
	main := provider.New(base, "")
	ms, err := main.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	m.a.SetModel(agent.Model{Provider: "console", Client: main, Info: ms[0]})
	m.o.ListModels = func(ctx context.Context) []ModelChoice {
		c := provider.New(base, "")
		ms, _ := c.Models(ctx)
		var out []ModelChoice
		for _, mi := range ms {
			out = append(out, ModelChoice{Provider: "console", Info: mi})
		}
		return out
	}
	m.o.UseModel = func(ch ModelChoice) (agent.Model, error) {
		c := provider.New(base, "")
		ms, err := c.Models(context.Background())
		if err != nil {
			return agent.Model{}, err
		}
		for _, mi := range ms {
			if mi.ID == ch.Info.ID {
				return agent.Model{Provider: "console", Client: c, Info: mi}, nil
			}
		}
		return agent.Model{}, fmt.Errorf("no %s", ch.Info.ID)
	}
	m.o.LoadModel = func(ctx context.Context, ch ModelChoice, progress func(string)) error {
		_, err := provider.New(base, "").Load(ctx, ch.Info.ID, progress)
		return err
	}
	m.bridge = NewBridge()
	return m
}

// pickNova opens /model and chooses nova, which is not loaded, for the
// main conversation (or as the vision model).
func pickNova(t *testing.T, m *model, vision bool) {
	t.Helper()
	args := ""
	if vision {
		args = "vision"
	}
	m.Update(m.cmdModel(args)())
	if m.pick == nil {
		t.Fatal("no picker")
	}
	for i, it := range m.pick.items {
		if c, ok := it.Value.(ModelChoice); ok && c.Info.ID == "nova" {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !vision {
		useFor(t, m, "main")
	}
}

// useFor answers what the model picked in /model is for.
func useFor(t *testing.T, m *model, what string) {
	t.Helper()
	if m.pick == nil || len(m.pick.items) == 0 || m.pick.items[0].Label != "Use for the main conversation" {
		t.Fatalf("no question of what the model is for: %+v", m.pick)
	}
	for i, it := range m.pick.items {
		if it.Value == what {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

// runCmds runs a command and what it batches, the messages each gives fed to
// the screen.
func runCmds(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			runCmds(m, c)
		}
	case funcMsg:
		runCmds(m, msg(m))
	}
}

// drain feeds the screen what the bridge holds, until the load is over.
func drain(t *testing.T, m *model, until func() bool) {
	t.Helper()
	deadline := time.After(5 * time.Second)
	for !until() {
		select {
		case msg := <-m.bridge.q:
			if f, ok := msg.(funcMsg); ok {
				f(m)
			}
		case <-deadline:
			t.Fatal("the load never ended")
		}
	}
}

// Choosing a model the console has not loaded asks first, saying what it
// costs; yes loads it, its progress on the working line, then Kyro uses it
// and the list is read again.
func TestLoadModelFromThePicker(t *testing.T) {
	f := &loadConsole{status: http.StatusOK, loaded: "kyro", gate: make(chan struct{})}
	base := f.serve(t)
	m := loadModelScreen(t, base)
	pickNova(t, m, false)
	if m.pick == nil || m.pick.title != "Load Nova on the console? It takes about a minute, and Kyro stops." {
		t.Fatalf("the box: %+v", m.pick)
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // Yes
	if m.loading == nil || !m.running {
		t.Fatal("not loading")
	}
	go runCmds(m, cmd)
	var line string
	drain(t, m, func() bool {
		if m.loading != nil && m.loading.line == "Loading Nova 40%" {
			line = ansi.Strip(m.bottomArea())
			return true
		}
		return false
	})
	if !strings.Contains(line, "Loading Nova 40%") || !strings.Contains(line, "esc to stop") {
		t.Fatalf("the working line: %q", line)
	}
	close(f.gate)
	drain(t, m, func() bool { return m.loading == nil })
	if m.running || m.a.Model().Info.ID != "nova" || !m.a.Model().Info.Loaded {
		t.Fatalf("running %v, model %+v", m.running, m.a.Model().Info)
	}
	var said []string
	for _, b := range m.printed {
		said = append(said, ansi.Strip(b(120)))
	}
	if !strings.Contains(strings.Join(said, "\n"), "Nova is loaded on the console.") {
		t.Fatalf("said %q", said)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	loadAt := -1
	listedAfter := false
	for i, p := range f.paths {
		switch {
		case p == "POST /v1/kyro/load":
			loadAt = i
		case p == "GET /v1/models" && loadAt >= 0 && i > loadAt:
			listedAfter = true
		}
	}
	if loadAt < 0 || !listedAfter {
		t.Fatalf("paths %v", f.paths)
	}
}

// No sends nothing; the vision model's picker never loads; and a load the
// console refuses says its message in one line.
func TestLoadModelDeclinedAndRefused(t *testing.T) {
	f := &loadConsole{status: http.StatusOK, loaded: "kyro"}
	m := loadModelScreen(t, f.serve(t))
	pickNova(t, m, false)
	m.pick.sel = 1 // No
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	pickNova(t, m, true)
	if m.pick != nil || m.loading != nil {
		t.Fatal("the vision picker offered a load")
	}
	f.mu.Lock()
	for _, p := range f.paths {
		if p == "POST /v1/kyro/load" {
			t.Fatal("loaded after no")
		}
	}
	f.mu.Unlock()
	if last := ansi.Strip(m.printed[len(m.printed)-1](120)); !strings.Contains(last, "nova is not loaded on the server; kyro is.") {
		t.Fatalf("vision: %q", last)
	}

	for _, tc := range []struct {
		status int
		body   string
		want   string
	}{
		{http.StatusForbidden, `{"error":{"message":"Only the owner loads models.","type":"permission_denied","code":"permission_denied"}}`, "Only the owner loads models."},
		{http.StatusTooManyRequests, `{"error":{"message":"Too many model switches in the last hour (20). Try again in 12 min, or switch in the console.","type":"rate_limit_exceeded"},"progress":[]}`, "Too many model switches in the last hour (20). Try again in 12 min, or switch in the console."},
		{http.StatusServiceUnavailable, `{"error":{"message":"Kyro is stopped - press Start in the console.","type":"engine_unavailable"},"progress":[]}`, "Kyro is stopped - press Start in the console."},
	} {
		f := &loadConsole{status: tc.status, body: tc.body, loaded: "kyro"}
		m := loadModelScreen(t, f.serve(t))
		pickNova(t, m, false)
		_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		go runCmds(m, cmd)
		drain(t, m, func() bool { return m.loading == nil })
		last := ansi.Strip(m.printed[len(m.printed)-1](120))
		if !strings.Contains(last, tc.want) || strings.Count(strings.TrimSpace(last), "\n") != 0 {
			t.Errorf("%d: %q", tc.status, last)
		}
		if m.running || m.a.Model().Info.ID != "kyro" {
			t.Errorf("%d: running %v on %s", tc.status, m.running, m.a.Model().Info.ID)
		}
	}
}

// Esc while the console loads stops waiting.
func TestLoadModelStopped(t *testing.T) {
	f := &loadConsole{status: http.StatusOK, loaded: "kyro", gate: make(chan struct{})}
	m := loadModelScreen(t, f.serve(t))
	pickNova(t, m, false)
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	go runCmds(m, cmd)
	drain(t, m, func() bool { return m.loading != nil && m.loading.line == "Loading Nova 40%" })
	m.stop()
	if m.loading != nil || m.running {
		t.Fatal("still waiting")
	}
	if last := ansi.Strip(m.printed[len(m.printed)-1](120)); !strings.Contains(last, "Stopped waiting for Nova.") {
		t.Fatalf("%q", last)
	}
	close(f.gate)
}

// While the reasoning level turns thinking off, Ultracode's chip stays (the
// setting is on) but is still and dim, and its wave's timer does not run;
// thinking on again starts the wave.
func TestUltracodeChipWhileThinkingIsOff(t *testing.T) {
	info := consoleInfo("kyro", true, true)
	c := info.Controls["ultracode"]
	c.NeedsThinking = true
	info.Controls["ultracode"] = c
	info.EffortLevels = []string{"none", "low", "high", "xhigh"}
	for _, w := range []int{160, 80} {
		m := switchScene(t, w, 45, info)
		setSwitches(m, true, true)
		m.setEffort("none")
		bar := ansi.Strip(m.statusBar())
		if !strings.Contains(bar, " ULTRACODE · thinking off ") {
			t.Fatalf("%d: %q", w, bar)
		}
		for _, r := range bar {
			if r >= 0x2800 && r <= 0x28FF {
				t.Fatalf("%d: a wave while thinking is off: %q", w, bar)
			}
		}
		if m.waving = false; m.waveOn() != nil || m.waving {
			t.Fatalf("%d: the wave's timer started", w)
		}
		m.waving = true
		if m.onWave() != nil || m.waving {
			t.Fatalf("%d: the wave's timer ticked on", w)
		}
		frame := m.wave
		if m.onWave(); m.wave != frame {
			t.Fatalf("%d: the wave moved", w)
		}
		// The still chip is a chip still: a click turns Ultracode off.
		m.statusTextBar = m.statusBar()
		rows := strings.Split(m.statusTextBar, "\n")
		for i, row := range rows {
			plain := ansi.Strip(row)
			if j := strings.Index(plain, " ULTRACODE · thinking off "); j >= 0 {
				x, y := ansi.StringWidth(plain[:j])+3, m.height-len(rows)+i
				if got := m.chipAt(x, y); got != "ultracode" {
					t.Fatalf("%d: the click found %q", w, got)
				}
			}
		}
		m.setEffort("high")
		if m.waveOn() == nil || !m.waving {
			t.Fatalf("%d: the wave did not start with thinking on", w)
		}
		if bar := ansi.Strip(m.statusBar()); strings.Contains(bar, "thinking off") || !strings.Contains(bar, " ULTRACODE ") {
			t.Fatalf("%d: thinking on: %q", w, bar)
		}
	}
}
