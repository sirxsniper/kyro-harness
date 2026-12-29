package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// crewServer scripts the main agent's replies and holds every subagent until
// released, so a test can act while one works.
type crewServer struct {
	mu       sync.Mutex
	main     []string
	requests [][]provider.Message
	release  chan struct{}
	started  chan struct{}
}

func newCrewServer(main ...string) *crewServer {
	return &crewServer{main: main, release: make(chan struct{}), started: make(chan struct{}, 8)}
}

func (s *crewServer) serve(t *testing.T) string {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []provider.Message `json:"messages"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		text := "Done."
		if len(body.Messages) > 1 && strings.Contains(fmt.Sprint(body.Messages[1].Content), "with a fresh, clean context") {
			s.started <- struct{}{}
			select {
			case <-s.release:
				text = "Review done: no findings."
			case <-r.Context().Done():
				return
			}
		} else {
			s.mu.Lock()
			i := len(s.requests)
			s.requests = append(s.requests, body.Messages)
			if i < len(s.main) {
				text = s.main[i]
			}
			s.mu.Unlock()
		}
		w.Header().Set("Content-Type", "text/event-stream")
		b, _ := json.Marshal(text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s}}]}\n\n", b)
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (s *crewServer) request(i int) []provider.Message {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i >= len(s.requests) {
		return nil
	}
	return s.requests[i]
}

func lastMsgText(msgs []provider.Message) string {
	if len(msgs) == 0 {
		return ""
	}
	return fmt.Sprint(msgs[len(msgs)-1].Content)
}

// What the user writes during a turn reaches the model at its next step,
// and the turn goes on.
func TestUserWritesDuringATurn(t *testing.T) {
	s := newCrewServer(
		call("run_shell_command", map[string]string{"command": "sleep 0.3"}),
		"Noted: I will add the README line too.",
	)
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t), permission.Full, ui, true)
	go func() { time.Sleep(100 * time.Millisecond); a.Tell("also add a README line") }()
	if err := a.Run(context.Background(), "do the thing"); err != nil {
		t.Fatal(err)
	}
	got := lastMsgText(s.request(1))
	if !strings.Contains(got, "The user wrote while you were working:\n«also add a README line»") {
		t.Fatalf("the next step does not carry it: %q", got)
	}
	if a.TakeInbox() != "" {
		t.Fatal("it was read")
	}
}

// A message that comes after the model's last step is left for the next turn.
func TestUnreadMessageWaitsForTheNextTurn(t *testing.T) {
	s := newCrewServer("All done.")
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, true)
	a.Run(context.Background(), "hi")
	a.Tell("one more thing")
	if got := a.TakeInbox(); got != "one more thing" {
		t.Fatalf("pending: %q", got)
	}
}

// While the main agent waits for a subagent, the user writes: the wait ends
// so it can answer, the subagent goes on in the background, and its report
// reaches the main agent when it ends.
func TestUserWritesWhileASubagentWorks(t *testing.T) {
	s := newCrewServer(
		call("agent", map[string]string{"role": "reviewer", "task": "review the change"}),
		"The reviewer is still at it; I will tell you when it reports.",
		"Thanks: the review found nothing.",
	)
	ui := &recUI{}
	a, _ := newTestAgent(t, s.serve(t), permission.Full, ui, false)
	a.SetSubagents(1)
	defer a.bg.StopAll()
	go func() { <-s.started; time.Sleep(50 * time.Millisecond); a.Tell("how is it going?") }()
	if err := a.Run(context.Background(), "review it"); err != nil {
		t.Fatal(err)
	}
	second := s.request(1)
	res := ""
	for _, m := range second {
		if m.Role == "tool" && m.Name == "agent" {
			res = fmt.Sprint(m.Content)
		}
	}
	if !strings.Contains(res, "Agent 1 (reviewer) is still working") || !strings.Contains(res, "the jobs tool (action wait, id 1)") || !strings.Contains(res, "«how is it going?»") {
		t.Fatalf("the agent tool's result: %q", res)
	}
	items := a.Background()
	if len(items) != 1 || !items[0].Running || items[0].Inline {
		t.Fatalf("it goes on in the background: %+v", items)
	}
	runs := a.Runs()
	if len(runs) != 1 || runs[0].BgID != 1 {
		t.Fatalf("one run, tracked: %+v", runs)
	}
	close(s.release)
	waitEnded(t, a, 1)
	if !a.bg.HasEnded() {
		t.Fatal("its end is waiting to be told")
	}
	if err := a.Run(context.Background(), "and?"); err != nil {
		t.Fatal(err)
	}
	all := ""
	s.mu.Lock()
	lastReq := s.requests[len(s.requests)-1]
	s.mu.Unlock()
	for _, m := range lastReq {
		all += fmt.Sprint(m.Content) + "\n"
	}
	if !strings.Contains(all, "Review done: no findings.") {
		t.Fatalf("the report reaches the main agent: %q", all)
	}
}

// Esc on the turn stops the subagent it was waiting for.
func TestEscStopsTheSubagentWaitedFor(t *testing.T) {
	s := newCrewServer(call("agent", map[string]string{"role": "critic", "task": "break it"}))
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-s.started; time.Sleep(30 * time.Millisecond); cancel() }()
	a.Run(ctx, "critique")
	it := waitEnded(t, a, 1)
	if it.State != "stopped" {
		t.Fatalf("%+v", it)
	}
}

// The user stops a subagent from the work view: the main agent is told and
// carries on.
func TestUserStopsASubagent(t *testing.T) {
	s := newCrewServer(
		call("agent", map[string]string{"role": "explorer", "task": "find the config"}),
		"The explorer was stopped; I looked myself.",
	)
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	go func() { <-s.started; time.Sleep(30 * time.Millisecond); a.StopBackground(1) }()
	if err := a.Run(context.Background(), "find it"); err != nil {
		t.Fatal(err)
	}
	res := ""
	for _, m := range s.request(1) {
		if m.Role == "tool" && m.Name == "agent" {
			res = fmt.Sprint(m.Content)
		}
	}
	if !strings.Contains(res, "Agent 1 (explorer) was stopped by the user before it finished") {
		s.mu.Lock()
		for i, rq := range s.requests {
			for _, m := range rq {
				t.Logf("req %d %s/%s: %.200q", i, m.Role, m.Name, fmt.Sprint(m.Content))
			}
		}
		t.Fatalf("told: %q", res)
	}
}

// Background work that ends while no turn runs: Kyro carries on by itself
// with a turn of its own, in which the model reads how it ended.
func TestContinueAfterBackgroundWork(t *testing.T) {
	s := newCrewServer(
		call("agent", map[string]string{"role": "reviewer", "task": "review it", "background": "true"}),
		"Started the reviewer; I will carry on when it reports.",
		"The reviewer found nothing: the change is ready.",
	)
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, false)
	a.SetSubagents(1)
	if err := a.Run(context.Background(), "review in the background"); err != nil {
		t.Fatal(err)
	}
	if a.BackgroundEnded() {
		t.Fatal("nothing has ended yet")
	}
	close(s.release)
	waitEnded(t, a, 1)
	if !a.BackgroundEnded() {
		t.Fatal("its end is reason to carry on")
	}
	before := len(s.requests)
	if err := a.Continue(context.Background()); err != nil {
		t.Fatal(err)
	}
	all := ""
	for _, m := range s.request(before) {
		all += fmt.Sprint(m.Content) + "\n"
	}
	if !strings.Contains(all, "Review done: no findings.") || !strings.Contains(all, "[Kyro] Background work you started has ended") {
		t.Fatalf("the turn of its own: %q", all)
	}
	if a.BackgroundEnded() {
		t.Fatal("told once")
	}
	if err := a.Continue(context.Background()); err != nil || len(s.requests) != before+1 {
		t.Fatal("nothing more to carry on with")
	}
}

// Work the user stopped is told at their next message, but does not wake
// Kyro.
func TestStoppedByTheUserDoesNotWake(t *testing.T) {
	s := newCrewServer(call("agent", map[string]string{"role": "critic", "task": "break it", "background": "true"}), "Started.")
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, false)
	a.SetSubagents(1)
	a.Run(context.Background(), "go")
	<-s.started
	a.StopBackground(1)
	waitEnded(t, a, 1)
	if a.BackgroundEnded() || !a.bg.HasEnded() {
		t.Fatal("no wake, but still told")
	}
}

// "Stop the workflow" from the user stops it at once; the model cannot stop
// it on its own where no one can be asked.
func TestUserStopsTheWorkflow(t *testing.T) {
	for _, tc := range []struct {
		said    string
		stopped bool
	}{{"how is it going?", false}, {"stop the workflow, I'll do it myself", true}} {
		var seen [][]provider.Message
		srv := fakeQwen(t, []string{
			call("workflow", map[string]string{"action": "stop", "reason": "the user asked"}),
			"Done.",
		}, &seen)
		a, _ := newTestAgent(t, srv.URL, permission.Full, &recUI{}, true)
		a.State().Workflow = &tools.Workflow{Goal: "g", Phase: "build", Started: time.Now(), PhaseStart: map[string]time.Time{}, PhaseEnd: map[string]time.Time{}}
		if err := a.RunInput(context.Background(), Input{Text: tc.said}); err != nil {
			t.Fatal(err)
		}
		srv.Close()
		_, wf := a.State().Snapshot()
		if got := wf.Stopped != ""; got != tc.stopped {
			t.Fatalf("%q: stopped = %v; result %q", tc.said, got, fmt.Sprint(last(seen[1]).Content))
		}
	}
}

// What the user writes during the turn counts as their words once read.
func TestUserWordsTakeTheInbox(t *testing.T) {
	a := &Agent{}
	a.words = []string{"build it"}
	a.Tell("actually, cancel that")
	if strings.Contains(strings.Join(a.userWords(), "\n"), "cancel") {
		t.Fatal("unread messages are not yet the turn's words")
	}
	a.takeInbox()
	if got := a.userWords(); strings.Join(got, "|") != "build it|actually, cancel that" {
		t.Fatalf("words = %q", got)
	}
}

// With one subagent slot, the second agent waits for it and says so; when
// both are stopped, the records the work view shows say stopped, never
// running or failed.
func TestStoppedAgentsReadAsStopped(t *testing.T) {
	s := newCrewServer()
	a, _ := newTestAgent(t, s.serve(t), permission.Full, &recUI{}, true)
	a.SetSubagents(1)
	first, err := a.startAgent("critic", "break it", "", false)
	if err != nil {
		t.Fatal(err)
	}
	<-s.started
	second, err := a.startAgent("reviewer", "review it", "", false)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		runs := a.Runs()
		if len(runs) == 2 && runs[1].Activity == "waiting for a free subagent slot" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the second agent says it waits for a slot: %+v", runs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	a.StopBackground(second.ID)
	a.StopBackground(first.ID)
	waitEnded(t, a, first.ID)
	waitEnded(t, a, second.ID)
	deadline = time.Now().Add(2 * time.Second)
	for {
		runs := a.Runs()
		ok := len(runs) == 2
		for _, r := range runs {
			ok = ok && r.State == "stopped" && !r.Ended.IsZero() && r.Activity == ""
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("both read as stopped: %+v", runs)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// A message the screen takes back (Alt+Up, or when the turn stops) was
// never read by the model, so it is not what the user said in this turn:
// stop_workflow reads that as the user's permission.
func TestTakenBackIsNotTheUsersWords(t *testing.T) {
	a := New(Config{Root: t.TempDir()}, &recUI{})
	a.inboxMu.Lock()
	a.words = []string{"build the login page"}
	a.inboxMu.Unlock()
	a.Tell("stop the workflow")
	_ = a.TakeInbox()
	if strings.Contains(strings.Join(a.userWords(), "\n"), "stop") {
		t.Fatalf("a message taken back counts as the user's words: %q", a.userWords())
	}
}

// runCheckUI notes each agent's start or change the screen is told of
// while no run has the agent's number yet: the screen (Kyro Desktop's
// work items) would make an item "bg<N>" for it beside the run's own
// "run<M>", the same agent twice, and the first left running for good.
type runCheckUI struct {
	recUI
	a      *Agent
	mu     sync.Mutex
	told   int
	orphan []string
}

func (u *runCheckUI) Event(e Event) {
	if e.Kind == EvBackground && e.Background != nil && e.Background.Kind == tools.KindAgent && u.a != nil {
		found := false
		for _, r := range u.a.Runs() {
			found = found || r.BgID == e.Background.ID
		}
		u.mu.Lock()
		u.told++
		if !found {
			u.orphan = append(u.orphan, fmt.Sprintf("agent %d: %q", e.Background.ID, e.Text))
		}
		u.mu.Unlock()
	}
	u.recUI.Event(e)
}

// An agent's run has its number before the screen hears of it, in the
// background and inline alike (the RC window run's work-app-agents flake:
// two RUNNING cards "agent 2", one from the start event, one from the run).
func TestAgentRunHasItsNumberBeforeItsStartIsTold(t *testing.T) {
	s := newCrewServer()
	ui := &runCheckUI{}
	a, _ := newTestAgent(t, s.serve(t), permission.Full, ui, false)
	ui.a = a
	a.SetSubagents(2)
	defer a.bg.StopAll()
	bgIt, err := a.spawnBackground("explorer", "Watch the beat slowly and report.", "Watch the beat")
	if err != nil {
		t.Fatal(err)
	}
	inIt, err := a.startTracked("explorer", "List the files quickly and report.", "List the files")
	if err != nil {
		t.Fatal(err)
	}
	close(s.release)
	waitEnded(t, a, bgIt.ID)
	waitEnded(t, a, inIt.ID)
	ui.mu.Lock()
	defer ui.mu.Unlock()
	if ui.told < 4 || len(ui.orphan) > 0 {
		t.Fatalf("%d told, without their run's number: %v", ui.told, ui.orphan)
	}
	for _, r := range a.Runs() {
		if r.BgID != bgIt.ID && r.BgID != inIt.ID {
			t.Fatalf("a run without its agent: %+v", r)
		}
	}
}
