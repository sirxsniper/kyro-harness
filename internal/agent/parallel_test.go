package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// planConsole is a console whose one model "m" has the parallel fields in
// parallel (changed with set), and whose helpers' calls each take a moment
// while it counts how many helpers it answers at once.
type planConsole struct {
	card    atomic.Value // the "parallel" object
	mu      sync.Mutex
	helpers map[string]bool
	most    int
	bodies  []map[string]json.RawMessage // every chat request, as sent
}

func newPlanConsole(t *testing.T, parallel string) (*planConsole, *provider.Client) {
	pc := &planConsole{helpers: map[string]bool{}}
	pc.card.Store(parallel)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			p, _ := pc.card.Load().(string)
			fmt.Fprintf(w, `{"object":"list","data":[{"id":"m","object":"model","context_length":1048576,"parallel":%s}]}`, p)
			return
		}
		var body map[string]json.RawMessage
		json.NewDecoder(r.Body).Decode(&body)
		var msgs []provider.Message
		json.Unmarshal(body["messages"], &msgs)
		session := r.Header.Get("x-session-affinity")
		helper := len(msgs) > 1 && strings.Contains(fmt.Sprint(msgs[1].Content), "# Your role")
		pc.mu.Lock()
		pc.bodies = append(pc.bodies, body)
		if helper {
			pc.helpers[session] = true
			pc.most = max(pc.most, len(pc.helpers))
		}
		pc.mu.Unlock()
		reply := "Done."
		if helper {
			time.Sleep(120 * time.Millisecond)
			pc.mu.Lock()
			delete(pc.helpers, session)
			pc.mu.Unlock()
			reply = "Report: nothing found."
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(reply)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":20}}\n\ndata: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	c := provider.New(srv.URL+"/v1", "")
	return pc, c
}

// planAgent is an agent on the console's model as the console lists it.
func planAgent(t *testing.T, c *provider.Client, ui UI) *Agent {
	t.Helper()
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a := New(Config{
		Root: t.TempDir(), Main: Model{Provider: "kyro", Client: c, Info: ms[0]},
		Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, ui)
	a.SetSubagents(4)
	return a
}

// Each chat's own window is every agent's window, as the console says it
// now: compaction keeps the reply's room inside it.
func TestEachChatsWindowIsTheAgentsWindow(t *testing.T) {
	pc, c := newPlanConsole(t, `{"chats":4,"context_per_chat":131072,"pool":{"shared":false}}`)
	a := planAgent(t, c, &recUI{})
	if w := a.Window(); w != 131072 {
		t.Fatalf("window = %d, want each chat's 131072", w)
	}
	if at := a.compactAt(); at >= 131072-replyRoom || at <= 0 {
		t.Fatalf("compacts at %d: room for the reply inside the chat's window", at)
	}
	pc.card.Store(`{"chats":8,"context_per_chat":65536,"pool":{"shared":false}}`)
	c.Models(context.Background())
	if w := a.Window(); w != 65536 {
		t.Fatalf("the window follows what the console says now: %d", w)
	}
	if line := a.PlanLine(); line != "8 chats at once · own 64k each" {
		t.Fatalf("plan line = %q", line)
	}
}

// Helpers wait for a free chat: on a two-chat model the main conversation
// is one of them, so helpers run one after another, and the one waiting
// says why; on four chats two run at once.
func TestHelpersWaitForAFreeChatOnTheServer(t *testing.T) {
	for _, c := range []struct {
		card string
		most int
		says string
	}{
		{`{"chats":2,"context_per_chat":524288}`, 1, "waiting for a free chat"},
		{`{"chats":1,"context_per_chat":1048576}`, 1, "waiting for its turn"},
		{`{"chats":4,"context_per_chat":262144,"pool":{"shared":false}}`, 2, ""},
	} {
		pc, cl := newPlanConsole(t, c.card)
		a := planAgent(t, cl, &recUI{})
		first, err := a.startAgent("reviewer", "review it", "", false)
		if err != nil {
			t.Fatal(err)
		}
		second, err := a.startAgent("critic", "break it", "", false)
		if err != nil {
			t.Fatal(err)
		}
		said := false
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			running := 0
			for _, r := range a.Runs() {
				said = said || c.says != "" && strings.Contains(r.Activity, c.says)
				if r.State == "running" {
					running++
				}
			}
			if running == 0 {
				break
			}
		}
		waitEnded(t, a, first.ID)
		waitEnded(t, a, second.ID)
		pc.mu.Lock()
		most := pc.most
		pc.mu.Unlock()
		if most != c.most {
			t.Fatalf("%s: %d helpers at once, want %d", c.card, most, c.most)
		}
		if c.says != "" && !said {
			t.Fatalf("%s: the waiting helper says %q", c.card, c.says)
		}
	}
}

// A helper the main agent waits for, on a one-chat model where another
// helper runs, waits its turn, and the working line says so.
func TestAWaitedForHelperSaysItWaitsItsTurn(t *testing.T) {
	pc, cl := newPlanConsole(t, `{"chats":1,"context_per_chat":1048576}`)
	ui := &recUI{}
	a := planAgent(t, cl, ui)
	bg, err := a.startAgent("reviewer", "review it", "", false)
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		pc.mu.Lock()
		asked := len(pc.helpers)
		pc.mu.Unlock()
		if asked > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the background helper never started")
		}
	}
	rep, err := a.spawn(context.Background(), "explorer", "look around")
	if err != nil || !strings.Contains(rep, "Report") {
		t.Fatalf("report %q, %v", rep, err)
	}
	waitEnded(t, a, bg.ID)
	found := false
	for _, e := range ui.snapshot() {
		if e.Kind == EvStats && strings.HasPrefix(e.Stats.Waiting, "The explorer is waiting for its turn") {
			found = true
		}
	}
	if !found {
		t.Fatal("the working line says the explorer waits its turn")
	}
}

// snapshot is a copy of the events so far.
func (r *recUI) snapshot() []Event {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Event(nil), r.events...)
}

// The system prompt and the tool list are sent byte for byte the same on
// every turn of a conversation, while KYRO.md changes, a tool becomes
// ready and another goes away: those arrive as notes. A new conversation
// starts with them.
func TestTheStartOfEveryRequestStaysTheSame(t *testing.T) {
	pc, cl := newPlanConsole(t, `{"chats":2,"context_per_chat":524288}`)
	a := planAgent(t, cl, &recUI{})
	notes := filepath.Join(t.TempDir(), "KYRO.md")
	os.WriteFile(notes, []byte("Use tabs."), 0o644)
	a.cfg.InstructionFiles = func() []string { return []string{notes} }
	a.cfg.Rebuild = func() string {
		b, _ := os.ReadFile(notes)
		return "test system\n# Project notes\n" + string(b) + "\n"
	}
	a.mu.Lock()
	a.cfg.System = a.cfg.Rebuild()
	a.mu.Unlock()
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(notes, []byte("Use spaces, four of them."), 0o644)
	later := time.Now().Add(2 * time.Second)
	os.Chtimes(notes, later, later)
	a.reg.Add(tools.CodeMode{})
	a.DropTools([]string{"glob"})
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	pc.mu.Lock()
	bodies := append([]map[string]json.RawMessage(nil), pc.bodies...)
	pc.mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("want 2 requests, got %d", len(bodies))
	}
	start := func(b map[string]json.RawMessage) (string, string, []provider.Message) {
		var msgs []provider.Message
		json.Unmarshal(b["messages"], &msgs)
		sys, _ := json.Marshal(msgs[0])
		return string(sys), string(b["tools"]), msgs
	}
	sys1, tools1, _ := start(bodies[0])
	sys2, tools2, msgs2 := start(bodies[1])
	if sys1 != sys2 {
		t.Fatalf("the system prompt changed between turns:\n%s\n%s", sys1, sys2)
	}
	if tools1 != tools2 {
		t.Fatal("the tool list changed between turns")
	}
	last := fmt.Sprint(msgs2[len(msgs2)-1].Content)
	for _, want := range []string{"Your instructions changed", "Use spaces, four of them.", "No longer available, though still listed: glob", "Ready now, and in your list once the conversation starts afresh", "codemode"} {
		if !strings.Contains(last, want) {
			t.Fatalf("the note says %q:\n%s", want, last)
		}
	}
	// The next step of the same turn is told nothing again.
	a.mu.Lock()
	again := a.toolsNoteLocked()
	a.mu.Unlock()
	if again != "" {
		t.Fatalf("a change is told once: %q", again)
	}
	a.Reset()
	if err := a.Run(context.Background(), "new conversation"); err != nil {
		t.Fatal(err)
	}
	pc.mu.Lock()
	b3 := pc.bodies[len(pc.bodies)-1]
	pc.mu.Unlock()
	sys3, tools3, _ := start(b3)
	if !strings.Contains(sys3, "Use spaces, four of them.") || strings.Contains(sys3, "Use tabs.") {
		t.Fatalf("a new conversation starts with the new instructions: %s", sys3)
	}
	var defs []provider.ToolDef
	json.Unmarshal([]byte(tools3), &defs)
	names := map[string]bool{}
	for _, d := range defs {
		names[d.Function.Name] = true
	}
	if !names["codemode"] || names["glob"] {
		t.Fatal("a new conversation starts with the tools as they are now")
	}
}

// A subagent starts with the tool list the main conversation is held to,
// so the two share the start of their prompts.
func TestASubagentStartsWithTheMainConversationsTools(t *testing.T) {
	pc, cl := newPlanConsole(t, `{"chats":4,"context_per_chat":262144}`)
	a := planAgent(t, cl, &recUI{})
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	a.reg.Add(tools.CodeMode{})
	if _, err := a.spawn(context.Background(), "explorer", "look around"); err != nil {
		t.Fatal(err)
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	first, last := pc.bodies[0], pc.bodies[len(pc.bodies)-1]
	if string(first["tools"]) != string(last["tools"]) {
		t.Fatal("the subagent's tool list is the main conversation's")
	}
}

// When a shared pool is short of room for a helper about to start, the
// largest helper running on the model is asked to compact, once, at its
// next step; one holding too little is left alone.
func TestTheLargestHelperCompactsForRoom(t *testing.T) {
	_, cl := newPlanConsole(t, `{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`)
	ui := &recUI{}
	a := planAgent(t, cl, ui)
	kid := func(role string, chars int) *Agent {
		c := a.child(role, &recUI{})
		c.msgs = []provider.Message{
			{Role: "user", Content: "task"}, {Role: "assistant", Content: "reading"},
			{Role: "tool", Content: strings.Repeat("x", chars)}, {Role: "assistant", Content: "more"},
		}
		r := a.newRun(role, "task", true)
		a.runChild(r, c)
		return c
	}
	small := kid("reviewer", 60000)  // about 17k tokens: not worth compacting
	mid := kid("critic", 200000)     // about 57k
	large := kid("explorer", 400000) // about 114k
	a.compactLargest(a.Model())
	if !large.poolAsk.Load() || mid.poolAsk.Load() || small.poolAsk.Load() {
		t.Fatalf("only the largest is asked: %v %v %v", large.poolAsk.Load(), mid.poolAsk.Load(), small.poolAsk.Load())
	}
	if !large.poolCompactDue() || large.poolCompactDue() {
		t.Fatal("the ask is used once")
	}
	said := false
	for _, e := range ui.snapshot() {
		said = said || e.Kind == EvNotice && strings.Contains(e.Text, "the explorer compacts its context")
	}
	if !said {
		t.Fatal("the screen says which helper compacts and why")
	}
	small.poolAsk.Store(true)
	if small.poolCompactDue() {
		t.Fatal("a helper holding little is not compacted")
	}
}

// The fresh part of a prompt is what the server has not read in this
// conversation: all of it before the first call, then what came since.
func TestFreshTokensAreWhatCameSinceTheLastCall(t *testing.T) {
	_, cl := newPlanConsole(t, `{"chats":4}`)
	a := planAgent(t, cl, &recUI{})
	a.msgs = []provider.Message{{Role: "user", Content: strings.Repeat("y", 35000)}}
	if f := a.freshTokens(); f < 10000 {
		t.Fatalf("before the first call all of it is fresh: %d", f)
	}
	a.msgs = append(a.msgs, provider.Message{Role: "assistant", Content: "reading"},
		provider.Message{Role: "tool", Content: strings.Repeat("z", 350000)})
	a.lastPrompt, a.charsPer = 12000, 3.5
	if f := a.freshTokens(); f < 99000 || f > 101000 {
		t.Fatalf("a large file read since the last call is the fresh part: %d", f)
	}
	if f := a.freshTokens(); f < provider.BigRead {
		t.Fatalf("it counts as a long read: %d", f)
	}
}
