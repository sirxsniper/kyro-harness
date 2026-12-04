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
)

// Two servers: a console whose card says one chat for the main model, and
// a llama.cpp server whose /props says how many slots it runs, for the
// helpers.

// chatReply streams text as a server's whole answer.
func chatReply(w http.ResponseWriter, text string) {
	w.Header().Set("Content-Type", "text/event-stream")
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
	fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":20}}\n\ndata: [DONE]\n\n")
}

// chatOf is a chat request as a test server reads it: whether a helper sent
// it (its first message gives it a role), whether it carries a tool's
// result, and its conversation's id.
func chatOf(r *http.Request) (helper, tool bool, session string) {
	var body struct {
		Messages []provider.Message `json:"messages"`
	}
	json.NewDecoder(r.Body).Decode(&body)
	helper = len(body.Messages) > 1 && strings.Contains(fmt.Sprint(body.Messages[1].Content), "# Your role")
	for _, m := range body.Messages {
		tool = tool || m.Role == "tool"
	}
	return helper, tool, r.Header.Get("x-session-affinity")
}

// mainConsole is the main model's server.
type mainConsole struct {
	mu       sync.Mutex
	helpers  int    // chat requests from helpers
	mains    int    // chat requests of the main conversation
	sessions string // the main conversation's id, as sent
}

func newMainConsole(t *testing.T) (*mainConsole, Model) {
	t.Helper()
	mc := &mainConsole{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"big","object":"model","loaded":true,"context_length":262144,"parallel":{"chats":1,"context_per_chat":262144}}]}`)
			return
		case "/v1/chat/completions":
		default:
			http.NotFound(w, r)
			return
		}
		helper, _, session := chatOf(r)
		mc.mu.Lock()
		if helper {
			mc.helpers++
		} else {
			mc.mains++
			mc.sessions = session
		}
		mc.mu.Unlock()
		if helper {
			chatReply(w, "Report: done on the main model.")
			return
		}
		chatReply(w, "Done.")
	}))
	t.Cleanup(srv.Close)
	c := provider.New(srv.URL+"/v1", "")
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return mc, Model{Provider: "console", Client: c, Info: ms[0]}
}

func (mc *mainConsole) counts() (helpers, mains int) {
	mc.mu.Lock()
	defer mc.mu.Unlock()
	return mc.helpers, mc.mains
}

// llamaServer is the helpers' server: a llama.cpp server with slots slots,
// whose chat answers wait while held, and which can go down (it then
// closes every connection unanswered).
type llamaServer struct {
	slots     atomic.Int64
	down      atomic.Bool
	toolFirst atomic.Bool // a helper's first call is answered with a tool call
	file      string      // the file that tool call reads
	client    *provider.Client

	mu       sync.Mutex
	hold     chan struct{} // chat answers wait until it is closed (nil: none wait)
	now      int           // chat requests being answered
	most     int           // the most answered at once
	calls    int
	sessions map[string]bool
	mains    int // chat requests that were not a helper's
}

func newLlama(t *testing.T, slots int) *llamaServer {
	t.Helper()
	ls := &llamaServer{sessions: map[string]bool{}, file: filepath.Join(t.TempDir(), "notes.txt")}
	os.WriteFile(ls.file, []byte("the notes\n"), 0o644)
	ls.slots.Store(int64(slots))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ls.down.Load() {
			if hj, ok := w.(http.Hijacker); ok {
				if conn, _, err := hj.Hijack(); err == nil {
					conn.Close()
				}
			}
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"small","object":"model","owned_by":"llamacpp","meta":{"n_ctx_train":131072}}]}`)
			return
		case "/props":
			fmt.Fprintf(w, `{"default_generation_settings":{"n_ctx":65536},"n_parallel":%d}`, ls.slots.Load())
			return
		case "/v1/chat/completions":
		default:
			http.NotFound(w, r)
			return
		}
		helper, tool, session := chatOf(r)
		ls.mu.Lock()
		ls.calls++
		ls.now++
		ls.most = max(ls.most, ls.now)
		ls.sessions[session] = true
		if !helper {
			ls.mains++
		}
		hold := ls.hold
		ls.mu.Unlock()
		if hold != nil {
			select {
			case <-hold:
			case <-r.Context().Done():
			case <-time.After(10 * time.Second):
			}
		}
		ls.mu.Lock()
		ls.now--
		ls.mu.Unlock()
		if ls.toolFirst.Load() && !tool {
			chatReply(w, call("read_file", map[string]string{"file_path": ls.file}))
			return
		}
		chatReply(w, "Report: done on the helpers' server.")
	}))
	t.Cleanup(srv.Close)
	ls.client = provider.New(srv.URL+"/v1", "")
	return ls
}

// model is the helpers' model as the server lists it.
func (ls *llamaServer) model(t *testing.T) Model {
	t.Helper()
	ms, err := ls.client.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return Model{Provider: "llama", Client: ls.client, Info: ms[0]}
}

// holdCalls has chat answers wait until the function it gives is called.
func (ls *llamaServer) holdCalls() func() {
	ch := make(chan struct{})
	ls.mu.Lock()
	ls.hold = ch
	ls.mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			ls.mu.Lock()
			ls.hold = nil
			ls.mu.Unlock()
			close(ch)
		})
	}
}

// waitBusy waits until n chat requests are being answered at once.
func (ls *llamaServer) waitBusy(t *testing.T, n int) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(2 * time.Millisecond) {
		ls.mu.Lock()
		now := ls.now
		ls.mu.Unlock()
		if now >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d chat requests answered at once, want %d", now, n)
		}
	}
}

func (ls *llamaServer) counts() (calls, most int) {
	ls.mu.Lock()
	defer ls.mu.Unlock()
	return ls.calls, ls.most
}

// twoServers is an agent on the console's model whose helpers run on the
// llama.cpp server's, with the limit automatic.
func twoServers(t *testing.T, ui UI, slots int) (*Agent, *mainConsole, *llamaServer) {
	t.Helper()
	mc, big := newMainConsole(t)
	ls := newLlama(t, slots)
	a := New(Config{
		Root: t.TempDir(), Main: big, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: -1,
	}, ui)
	small := ls.model(t)
	a.SetSubagent("llama/small", &small, nil)
	return a, mc, ls
}

// saidTimes is how many times Kyro said this line.
func saidTimes(ui *recUI, text string) int {
	n := 0
	for _, e := range ui.snapshot() {
		if e.Kind == EvNotice && e.Text == text {
			n++
		}
	}
	return n
}

// Helpers run on their own server as many at once as its /props says,
// while the main conversation goes on at once on the main server, whose
// one chat they never take. The helpers past the server's slots wait to
// start and say why.
func TestHelpersRunOnTheirOwnServer(t *testing.T) {
	ui := &recUI{}
	a, mc, ls := twoServers(t, ui, 4)
	if n := a.HelpersAtOnce(); n != 4 {
		t.Fatalf("helpers at once %d, want the helpers' server's 4", n)
	}
	if line := a.HelpersLine(); line != "llama · small · 4 at once" {
		t.Fatalf("helpers line %q", line)
	}
	release := ls.holdCalls()
	defer release()
	var ids []int
	for i := range 6 {
		it, err := a.startAgent("explorer", fmt.Sprintf("look at part %d", i), "", false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	ls.waitBusy(t, 4)
	// The main conversation goes at once on its own server meanwhile.
	if err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	if helpers, mains := mc.counts(); helpers != 0 || mains == 0 {
		t.Fatalf("on the main server: %d helper calls, %d of the main conversation", helpers, mains)
	}
	time.Sleep(60 * time.Millisecond)
	said := false
	for _, r := range a.Runs() {
		if r.State == "running" && strings.Contains(r.Activity, "waiting for a free chat: the server runs 4 at once") {
			said = !strings.Contains(r.Activity, "main conversation")
		}
	}
	if !said {
		t.Fatal("a helper waiting to start says the helpers' server runs 4 at once, the main conversation not among them")
	}
	if _, most := ls.counts(); most != 4 {
		t.Fatalf("%d helpers at once on their server, want 4", most)
	}
	release()
	for _, id := range ids {
		waitEnded(t, a, id)
	}
	calls, most := ls.counts()
	if calls != 6 || most != 4 {
		t.Fatalf("%d helper calls, %d at once; want 6, 4 at once", calls, most)
	}
	ls.mu.Lock()
	main := ls.sessions["main"] || ls.mains > 0
	n := len(ls.sessions)
	ls.mu.Unlock()
	mc.mu.Lock()
	mainID := mc.sessions
	mc.mu.Unlock()
	if main || n != 6 || mainID == "" || ls.sessions[mainID] {
		t.Fatalf("each helper sends its own conversation's id to its server and the main conversation its own to the main server: %d ids, main %q", n, mainID)
	}
}

// How many helpers run at once follows their server's plan as it changes,
// never past a limit the user set lower; on the main model, the main
// conversation is one of its chats.
func TestTheHelpersLimitFollowsTheirServer(t *testing.T) {
	a, _, ls := twoServers(t, &recUI{}, 4)
	ls.slots.Store(2)
	if _, err := ls.client.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := a.HelpersAtOnce(); n != 2 {
		t.Fatalf("helpers at once %d, want the 2 the server says now", n)
	}
	release := ls.holdCalls()
	defer release()
	var ids []int
	for i := range 3 {
		it, err := a.startAgent("critic", fmt.Sprintf("break part %d", i), "", false)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, it.ID)
	}
	ls.waitBusy(t, 2)
	time.Sleep(60 * time.Millisecond)
	if _, most := ls.counts(); most != 2 {
		t.Fatalf("%d at once, want 2", most)
	}
	release()
	for _, id := range ids {
		waitEnded(t, a, id)
	}

	a.SetSubagents(1)
	if n := a.HelpersAtOnce(); n != 1 {
		t.Fatalf("a limit of 1 set: %d", n)
	}
	a.SetSubagents(8)
	if n := a.HelpersAtOnce(); n != 2 {
		t.Fatalf("a limit above the plan holds nothing: %d", n)
	}
	a.SetSubagents(-1)
	a.SetSubagent("", nil, nil)
	if n, line := a.HelpersAtOnce(), a.HelpersLine(); n != 1 || line != "same as main · 1 at a time" {
		t.Fatalf("on the main model's one chat: %d, %q", n, line)
	}
	a.SetSubagents(0)
	if line := a.HelpersLine(); line != "off" {
		t.Fatalf("subagents off: %q", line)
	}
}

// Choosing the subagent model takes effect at once, "same as main" too,
// and a helper running finishes on the model it started on.
func TestTheSubagentModelSwitchesLive(t *testing.T) {
	a, mc, ls := twoServers(t, &recUI{}, 4)
	ctx := context.Background()
	small := a.SubagentModel()
	a.SetSubagent("", nil, nil)
	if _, err := a.spawn(ctx, "explorer", "look around"); err != nil {
		t.Fatal(err)
	}
	if helpers, _ := mc.counts(); helpers != 1 {
		t.Fatalf("same as main: %d helper calls on the main server", helpers)
	}
	a.SetSubagent("llama/small", small, nil)
	if _, err := a.spawn(ctx, "explorer", "look around"); err != nil {
		t.Fatal(err)
	}
	if calls, _ := ls.counts(); calls != 1 {
		t.Fatalf("switched back: %d calls on the helpers' server", calls)
	}

	ls.toolFirst.Store(true)
	release := ls.holdCalls()
	defer release()
	it, err := a.startAgent("reviewer", "read the notes", "", false)
	if err != nil {
		t.Fatal(err)
	}
	ls.waitBusy(t, 1)
	a.SetSubagent("", nil, nil)
	release()
	waitEnded(t, a, it.ID)
	if calls, _ := ls.counts(); calls != 3 {
		t.Fatalf("%d calls on the helpers' server, want the running helper's tool call and report there too", calls)
	}
	if helpers, _ := mc.counts(); helpers != 1 {
		t.Fatalf("%d helper calls on the main server", helpers)
	}
}

// When the helpers' server does not answer, helpers run on the main model
// and the conversation says so once; when it answers again, they go back
// to it, which it says too.
func TestHelpersFallBackWhenTheirServerIsDown(t *testing.T) {
	ui := &recUI{}
	a, mc, ls := twoServers(t, ui, 4)
	ctx := context.Background()
	ls.down.Store(true)
	for _, role := range []string{"explorer", "critic"} {
		rep, err := a.spawn(ctx, role, "look around")
		if err != nil || !strings.Contains(rep, "on the main model") {
			t.Fatalf("%s: %q, %v", role, rep, err)
		}
	}
	if helpers, _ := mc.counts(); helpers != 2 {
		t.Fatalf("%d helper calls on the main server, want 2", helpers)
	}
	const fell = "Helpers run on the main model for now: llama does not answer."
	if n := saidTimes(ui, fell); n != 1 {
		t.Fatalf("said %d times: %s", n, fell)
	}
	if line := a.HelpersLine(); line != "same as main for now, llama does not answer · 1 at a time" {
		t.Fatalf("helpers line %q", line)
	}

	ls.down.Store(false)
	rep, err := a.spawn(ctx, "explorer", "look around")
	if err != nil || !strings.Contains(rep, "helpers' server") {
		t.Fatalf("back: %q, %v", rep, err)
	}
	if n := saidTimes(ui, "Helpers run on llama · small again."); n != 1 {
		t.Fatal("the line that helpers are back on their server")
	}
	if line := a.HelpersLine(); line != "llama · small · 4 at once" {
		t.Fatalf("helpers line %q", line)
	}
}

// A subagent model chosen but not connected (its server was down when Kyro
// started) is connected when a helper starts; until it can be, helpers run
// on the main model, said once.
func TestASubagentModelIsConnectedWhenAHelperStarts(t *testing.T) {
	ui := &recUI{}
	mc, big := newMainConsole(t)
	ls := newLlama(t, 4)
	connects := 0
	a := New(Config{
		Root: t.TempDir(), Main: big, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: -1, SubagentRef: "llama/small",
		Connect: func(ctx context.Context, ref string) (Model, error) {
			connects++
			if ref != "llama/small" {
				return Model{}, fmt.Errorf("no server named %q", ref)
			}
			ms, err := ls.client.Models(ctx)
			if err != nil {
				return Model{}, fmt.Errorf("llama does not answer (%w)", err)
			}
			return Model{Provider: "llama", Client: ls.client, Info: ms[0]}, nil
		},
	}, ui)
	ctx := context.Background()
	if line := a.HelpersLine(); line != "llama/small, not connected yet · 1 at a time" {
		t.Fatalf("before it is connected: %q", line)
	}
	ls.down.Store(true)
	a.spawn(ctx, "explorer", "look around")
	a.spawn(ctx, "explorer", "look around")
	if helpers, _ := mc.counts(); helpers != 2 || saidTimes(ui, "Helpers run on the main model for now: llama does not answer.") != 1 {
		t.Fatalf("%d helper calls on the main server", helpers)
	}
	ls.down.Store(false)
	a.spawn(ctx, "explorer", "look around")
	if calls, _ := ls.counts(); calls != 1 || a.SubagentModel() == nil {
		t.Fatalf("connected once it answers: %d calls", calls)
	}
	a.spawn(ctx, "explorer", "look around")
	if connects != 3 {
		t.Fatalf("connected %d times; once connected it is kept", connects)
	}
}

// A custom agent that names a model runs on it, whatever the subagent
// model; the others run on the subagent model.
func TestACustomAgentRunsOnItsOwnModel(t *testing.T) {
	mc, big := newMainConsole(t)
	ls := newLlama(t, 4)
	a := New(Config{
		Root: t.TempDir(), Main: big, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: -1,
		Connect: func(ctx context.Context, ref string) (Model, error) {
			ms, err := ls.client.Models(ctx)
			if err != nil {
				return Model{}, err
			}
			return Model{Provider: "llama", Client: ls.client, Info: ms[0]}, nil
		},
	}, &recUI{})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "docs.md"), []byte("---\nname: docs\ndescription: Writes the docs\nmodel: llama/small\n---\nYou write the docs.\n"), 0o644)
	list, problems := LoadAgents(dir)
	if len(problems) > 0 || len(list) != 1 || list[0].Model != "llama/small" {
		t.Fatalf("agents %+v, problems %v", list, problems)
	}
	a.SetAgents(list)
	ctx := context.Background()
	if _, err := a.spawn(ctx, "docs", "write the docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.spawn(ctx, "explorer", "look around"); err != nil {
		t.Fatal(err)
	}
	calls, _ := ls.counts()
	helpers, _ := mc.counts()
	if calls != 1 || helpers != 1 {
		t.Fatalf("the docs agent on its own model (%d calls there), the explorer on the main one (%d)", calls, helpers)
	}
}

// A custom agent that names a model alone runs on that model on the main
// model's server as it starts: after the main model moves to another
// server, on that one, not on the one connected before.
func TestACustomAgentsModelAloneIsOnTheMainServer(t *testing.T) {
	_, onSpark := newMainConsole(t)
	_, onNova := newMainConsole(t)
	onSpark.Provider, onNova.Provider = "spark", "nova"
	servers := map[string]*llamaServer{"spark": newLlama(t, 4), "nova": newLlama(t, 4)}
	var asked []string
	a := New(Config{
		Root: t.TempDir(), Main: onSpark, Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: -1,
		Qualify: func(name, server string) string {
			if strings.Contains(name, "/") {
				return name
			}
			return server + "/" + name
		},
		Connect: func(ctx context.Context, ref string) (Model, error) {
			asked = append(asked, ref)
			p, name, _ := strings.Cut(ref, "/")
			ls := servers[p]
			if ls == nil || name != "small" {
				return Model{}, fmt.Errorf("no server named %q", p)
			}
			ms, err := ls.client.Models(ctx)
			if err != nil {
				return Model{}, err
			}
			return Model{Provider: p, Client: ls.client, Info: ms[0]}, nil
		},
	}, &recUI{})
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "docs.md"), []byte("---\nname: docs\ndescription: Writes the docs\nmodel: small\n---\nYou write the docs.\n"), 0o644)
	list, _ := LoadAgents(dir)
	a.SetAgents(list)
	ctx := context.Background()
	if _, err := a.spawn(ctx, "docs", "write the docs"); err != nil {
		t.Fatal(err)
	}
	a.SetModel(onNova)
	if _, err := a.spawn(ctx, "docs", "write the docs"); err != nil {
		t.Fatal(err)
	}
	spark, _ := servers["spark"].counts()
	nova, _ := servers["nova"].counts()
	if strings.Join(asked, " ") != "spark/small nova/small" || spark != 1 || nova != 1 {
		t.Fatalf("asked %v; %d calls on spark, %d on nova", asked, spark, nova)
	}
}

// The judge is a helper: it runs on the subagent model.
func TestTheJudgeRunsOnTheSubagentModel(t *testing.T) {
	a, mc, ls := twoServers(t, &recUI{}, 4)
	if _, err := a.Judge(context.Background(), "Judge this.", nil); err != nil {
		t.Fatal(err)
	}
	calls, _ := ls.counts()
	helpers, _ := mc.counts()
	if calls != 1 || helpers != 0 {
		t.Fatalf("the judge: %d calls on the helpers' server, %d on the main one", calls, helpers)
	}
}

// A subagent model chosen while its server does not answer: helpers run on
// the main model, which is said once for that reason, however often it is
// chosen or connected again.
func TestASubagentModelChosenWhileItsServerIsDown(t *testing.T) {
	ui := &recUI{}
	_, big := newMainConsole(t)
	a := New(Config{Root: t.TempDir(), Main: big, Mode: permission.Full, Headless: true, TmpDir: t.TempDir(), MemDir: t.TempDir(), MaxSubagents: -1}, ui)
	down := fmt.Errorf("llama does not answer (%w).", &provider.ConnError{Err: fmt.Errorf("connection refused")})
	if !a.SetSubagent("llama/small", nil, down) {
		t.Fatal("the line is said when it is chosen")
	}
	if a.SetSubagent("llama/small", nil, down) {
		t.Fatal("and not again for the same reason")
	}
	if n := saidTimes(ui, "Helpers run on the main model for now: llama does not answer."); n != 1 {
		t.Fatalf("said %d times", n)
	}
	if line := a.HelpersLine(); line != "same as main for now, llama does not answer · 1 at a time" {
		t.Fatalf("helpers line %q", line)
	}
	small := newLlama(t, 4).model(t)
	if !a.SetSubagent("llama/small", &small, nil) || saidTimes(ui, "Helpers run on llama · small again.") != 1 {
		t.Fatal("connected once it answers, the line that helpers run on it again")
	}
	if a.SetSubagent("llama/small", &small, nil) {
		t.Fatal("nothing more to say")
	}
}
