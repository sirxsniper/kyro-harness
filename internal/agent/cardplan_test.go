package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// cardServer is a fake console with one model "m" whose card is card (a
// JSON object's fields after the id), changed with set. Each chat request
// is kept, and answered by reply (nil: "Done.").
type cardServer struct {
	card   atomic.Value
	mu     sync.Mutex
	bodies []map[string]any
	reply  func(w http.ResponseWriter, body map[string]any) bool // false: answer "Done." after all
}

func newCardServer(t *testing.T, card string) (*cardServer, *provider.Client) {
	t.Helper()
	cs := &cardServer{}
	cs.card.Store(card)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"object":"list","data":[{"id":"m","object":"model",%s}]}`, cs.card.Load())
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		cs.mu.Lock()
		cs.bodies = append(cs.bodies, body)
		reply := cs.reply
		cs.mu.Unlock()
		if reply != nil && reply(w, body) {
			return
		}
		sseText(w, "Done.", 1000)
	}))
	t.Cleanup(srv.Close)
	return cs, provider.New(srv.URL+"/v1", "")
}

// sseText answers a chat request with text and the usage of a prompt of
// prompt tokens.
func sseText(w http.ResponseWriter, text string, prompt int) {
	w.Header().Set("Content-Type", "text/event-stream")
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", b)
	fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":10}}\n\ndata: [DONE]\n\n", prompt)
}

// requests are the chat requests the server was sent.
func (cs *cardServer) requests() []map[string]any {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return append([]map[string]any(nil), cs.bodies...)
}

// summaryAsked reports a request that asks for a compaction's summary.
func summaryAsked(body map[string]any) bool {
	return strings.Contains(lastUserText(body), "Summarise the conversation")
}

// cardAgent is an agent on the server's model as the server lists it,
// logging to log when it is given.
func cardAgent(t *testing.T, c *provider.Client, log *session.Log) *Agent {
	t.Helper()
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return New(Config{
		Root: t.TempDir(), Main: Model{Provider: "kyro", Client: c, Info: ms[0]}, Log: log,
		Mode: permission.Full, Headless: true, System: "test system", Checks: []string{"true"},
		TmpDir: t.TempDir(), MemDir: t.TempDir(),
	}, &recUI{})
}

// setPrompt has the agent take its last prompt to have been prompt tokens.
func setPrompt(a *Agent, prompt int) {
	a.mu.Lock()
	a.lastPrompt = prompt
	a.mu.Unlock()
}

// On a model whose window comes from its card, max_tokens is the room the
// prompt leaves in the window, less a margin, never more than the card's
// largest reply nor less than a floor; a console's card gives the whole
// context as its largest reply, which would always pass the window. Any
// other server is sent its largest reply as before.
func TestTheReplyCapIsTheRoomLeft(t *testing.T) {
	cs, c := newCardServer(t, `"context_length":131072,"max_output_tokens":131072,"parallel":{"chats":4,"context_per_chat":131072,"pool":{"shared":false}}`)
	a := cardAgent(t, c, nil)
	if !a.fromCard() || a.Window() != 131072 {
		t.Fatalf("the card's window: %d", a.Window())
	}
	margin, floor := cardMargin(131072), cardReplyRoom(131072)
	for _, tc := range []struct{ prompt, want int }{
		{20000, 131072 - 20000 - margin},
		{100000, 131072 - 100000 - margin},
		{125000, floor}, // little room left: the floor, and compaction comes first
	} {
		if got := a.replyCap(tc.prompt); got != tc.want {
			t.Fatalf("prompt %d: max_tokens %d, want %d", tc.prompt, got, tc.want)
		}
	}
	cs.card.Store(`"context_length":131072,"max_output_tokens":8192,"parallel":{"chats":4,"context_per_chat":131072}`)
	c.Models(context.Background())
	if got := a.replyCap(20000); got != 8192 {
		t.Fatalf("never more than the card's largest reply: %d", got)
	}
	cs.card.Store(`"context_length":131072,"max_output_tokens":131072,"parallel":{"chats":4,"context_per_chat":131072}`)
	c.Models(context.Background())
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	reqs := cs.requests()
	if len(reqs) == 0 {
		t.Fatal("no request")
	}
	sent, _ := reqs[len(reqs)-1]["max_tokens"].(float64)
	if sent <= float64(floor) || sent > float64(131072-margin) {
		t.Fatalf("max_tokens sent %v, want the room left under 131072", sent)
	}

	_, plain := newCardServer(t, `"context_length":131072,"max_output_tokens":32768`)
	p := cardAgent(t, plain, nil)
	if p.fromCard() {
		t.Fatal("another server's window is not a card's")
	}
	setPrompt(p, 100000)
	if got := p.replyCap(100000); got != 32768 {
		t.Fatalf("another server keeps its largest reply: %d", got)
	}
}

// On a model whose window comes from its card (its parallel fields, or a
// console card's own context when it says nothing of its chats), Kyro
// compacts when the next request and the room kept for the reply would
// pass 90% of the window; just under it, it does not.
func TestCompactsAtNinetyPercentOfTheCardsWindow(t *testing.T) {
	for _, tc := range []struct{ name, card string }{
		{"parallel fields", `"context_length":1048576,"parallel":{"chats":2,"context_per_chat":131072,"pool":{"shared":false}}`},
		{"a console card that says nothing of its chats", `"loaded":true,"meta":{"n_ctx":131072},"context_length":1048576`},
	} {
		cs, c := newCardServer(t, tc.card)
		cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
			if summaryAsked(body) {
				sseText(w, "SUMMARY-TEXT", 1000)
				return true
			}
			return false
		}
		a := cardAgent(t, c, nil)
		at := 131072*9/10 - cardReplyRoom(131072)
		if a.Window() != 131072 || a.compactAt() != at {
			t.Fatalf("%s: window %d, compacts at %d, want %d", tc.name, a.Window(), a.compactAt(), at)
		}
		a.LoadMessages(longHistory())
		setPrompt(a, at-2000) // the new message keeps it under
		if err := a.Run(context.Background(), "go on"); err != nil {
			t.Fatal(err)
		}
		for _, r := range cs.requests() {
			if summaryAsked(r) {
				t.Fatalf("%s: compacted under 90%%", tc.name)
			}
		}
		setPrompt(a, at+1)
		if err := a.Run(context.Background(), "and on"); err != nil {
			t.Fatal(err)
		}
		reqs := cs.requests()
		if len(reqs) < 3 || !summaryAsked(reqs[len(reqs)-2]) || summaryAsked(reqs[len(reqs)-1]) {
			t.Fatalf("%s: compacted first, then sent: %d requests", tc.name, len(reqs))
		}
	}
	_, plain := newCardServer(t, `"context_length":131072`)
	p := cardAgent(t, plain, nil)
	if p.compactAt() != 131072-reserveTokens-replyRoom {
		t.Fatalf("another server compacts as before: %d", p.compactAt())
	}
}

// A 400 that says the prompt exceeds the context window is compacted and
// sent again once; when the request after the compaction is refused too,
// the turn ends with the error instead of compacting again.
func TestAContextErrorCompactsAndSendsOnce(t *testing.T) {
	const refusal = `{"error":{"type":"invalid_request_error","message":"request exceeds the context window: prompt (140000 tokens) leaves no room to answer in the context (131072); requests are never truncated"}}`
	for _, always := range []bool{false, true} {
		var refused atomic.Int32
		cs, c := newCardServer(t, `"loaded":true,"context_length":131072,"max_output_tokens":131072,"parallel":{"chats":1,"context_per_chat":131072}`)
		cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
			switch {
			case summaryAsked(body):
				sseText(w, "SUMMARY-TEXT", 1000)
			case always || refused.Load() == 0:
				refused.Add(1)
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(400)
				fmt.Fprint(w, refusal)
			default:
				return false
			}
			return true
		}
		a := cardAgent(t, c, nil)
		a.LoadMessages(longHistory())
		err := a.Run(context.Background(), "go on")
		summaries, sends := 0, 0
		for _, r := range cs.requests() {
			if summaryAsked(r) {
				summaries++
			} else {
				sends++
			}
		}
		if summaries != 1 || sends != 2 {
			t.Fatalf("refused every time %v: %d summaries and %d sends, want 1 and 2", always, summaries, sends)
		}
		if always != (err != nil) {
			t.Fatalf("refused every time %v: %v", always, err)
		}
		if always && !strings.Contains(err.Error(), "exceeds the context window") {
			t.Fatalf("the error says why: %v", err)
		}
	}
}

// The session log says what the plan is when it is read, when it changes
// and when the model in use switches, and why each call that waited
// waited and for how long; the latest waits are kept for /context.
func TestTheDecisionLog(t *testing.T) {
	oldLease := provider.Lease
	provider.Lease = 50 * time.Millisecond
	t.Cleanup(func() { provider.Lease = oldLease })
	mainIn := make(chan struct{}, 1)
	cs, c := newCardServer(t, `"loaded":true,"context_length":1048576,"parallel":{"chats":1,"context_per_chat":1048576,"pool":{"shared":false}},"parallel_live":{"chats_busy":0}`)
	cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
		if strings.Contains(fmt.Sprint(body["messages"]), "# Your role") {
			sseText(w, "Report: nothing found.", 1000)
			return true
		}
		select {
		case mainIn <- struct{}{}:
		default:
		}
		time.Sleep(300 * time.Millisecond) // the main conversation's call holds the one chat
		sseText(w, "Done.", 1000)
		return true
	}
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	a := cardAgent(t, c, log)
	a.SetSubagents(2)
	done := make(chan error, 1)
	go func() { done <- a.Run(context.Background(), "hello") }()
	select {
	case <-mainIn:
	case <-time.After(3 * time.Second):
		t.Fatal("the main conversation's call never went")
	}
	if _, err := a.startAgent("reviewer", "review it", "", false); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		r := a.Runs()
		if len(r) == 1 && r[0].State != "running" && r[0].State != "waiting" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the reviewer never ended: %+v", r)
		}
	}
	plans := logEvents(t, log.Path, "plan")
	if len(plans) == 0 {
		t.Fatal("no plan in the log")
	}
	p := plans[0]
	if p["model"] != "m" || p["change"] != provider.NoteFirst || p["chats"] != float64(1) || p["window"] != float64(1048576) ||
		p["mode"] != "own" || p["chats_busy"] != float64(0) || p["pool_used"] != nil || p["pool_size"] != nil {
		t.Fatalf("the plan as read: %v", p)
	}
	waits := logEvents(t, log.Path, "agent_wait")
	found := false
	for _, w := range waits {
		if w["agent"] == "reviewer" && strings.Contains(fmt.Sprint(w["why"]), "the main conversation has the server") && w["waited_ms"].(float64) > 0 {
			found = true
		}
	}
	if !found {
		t.Fatalf("the reviewer's wait is logged with why and how long: %v", waits)
	}
	recent := a.RecentWaits(5)
	if len(recent) == 0 || recent[0].Agent != "reviewer" || recent[0].Took <= 0 || recent[0].At.IsZero() {
		t.Fatalf("the latest waits: %+v", recent)
	}

	cs.card.Store(`"loaded":true,"context_length":1048576,"parallel":{"chats":2,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`)
	c.Models(context.Background())
	a.logPlans(c)
	plans = logEvents(t, log.Path, "plan")
	last := plans[len(plans)-1]
	if last["change"] != provider.NoteChanged || last["chats"] != float64(2) || last["window"] != float64(524288) || last["mode"] != "shared" || last["pool_size"] != float64(700000) {
		t.Fatalf("the change is logged: %v", last)
	}
	if line := a.PlanLine(); line != "2 at once · shared pool · budget 684k · 0 chats busy" {
		t.Fatalf("plan line = %q", line)
	}
}
