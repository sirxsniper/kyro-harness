package provider

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// cardConsole is a fake console whose model list can change while it runs
// and whose chat route holds each request until it is let go. It counts
// the list reads and keeps the most chat requests it answered at once.
type cardConsole struct {
	list  atomic.Value // the /models answer: its text, or a func() string that makes it from the console's state
	reads atomic.Int32
	chat  http.HandlerFunc
}

// newCardConsole is a fake console whose list is list: a string, or a
// func() string called for each read, so the cards' live figures follow
// the console's state as the real console's do.
func newCardConsole(t *testing.T, list any, chat http.HandlerFunc) (*cardConsole, *Client) {
	t.Helper()
	cc := &cardConsole{chat: chat}
	cc.list.Store(list)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			cc.reads.Add(1)
			w.Header().Set("Content-Type", "application/json")
			switch l := cc.list.Load().(type) {
			case func() string:
				fmt.Fprint(w, l())
			default:
				fmt.Fprint(w, l)
			}
		case "/v1/chat/completions":
			if cc.chat == nil {
				okReply(w)
				return
			}
			cc.chat(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "")
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	return cc, c
}

// sendModel starts a call of conv on model and reports when it has ended.
func sendModel(c *Client, model, conv string, prio bool) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.Stream(context.Background(), Request{Model: model, Messages: []Message{{Role: "user", Content: "go"}},
			Conv: conv, ConvLabel: "the " + conv, Session: conv, Priority: prio}, func(Delta) {})
		done <- err
	}()
	return done
}

// An own window for each of four chats of 1M: four calls run at once, a
// fifth waits in Kyro and goes when one ends; the pool figures an answer
// carries plan nothing, so helpers start whatever they say.
func TestOwnWindowModel(t *testing.T) {
	f := newInFlight()
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":1048576,"pool":{"shared":false}}`, ""), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-kyro-pool-used", "4000000") // a pool far fuller than any window: not read for planning
		f.handler(w, r)
	})
	t.Cleanup(f.finish)
	p, _, ok := c.Plan("m")
	if !ok || p.Chats != 4 || p.ContextPerChat != 1048576 || p.PoolShared || p.Assumed || !p.FromCard() {
		t.Fatalf("plan: %+v %v", p, ok)
	}
	if line := PlanLine(p, noLive); line != "4 chats at once · own 1.0M each" {
		t.Fatalf("plan line = %q", line)
	}
	var calls []chan error
	for _, conv := range []string{"main", "reviewer", "critic", "explorer"} {
		calls = append(calls, send(c, conv, conv == "main", 0, nil))
		f.waitFor(t, conv)
	}
	calls = append(calls, send(c, "builder", false, 0, nil))
	f.noneFor(t, 150*time.Millisecond)
	f.release <- struct{}{}
	f.waitFor(t, "builder")
	f.finish()
	for _, d := range calls {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
	if f.most != 4 {
		t.Fatalf("at most 4 at once, saw %d", f.most)
	}
	var leaves []func()
	for i := 0; i < 3; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		leave, err := c.HelperSeat(ctx, Helper{Model: "m", WithMain: true, Need: 900000})
		cancel()
		if err != nil {
			t.Fatalf("helper %d: a window of its own needs no room in a pool: %v", i+1, err)
		}
		leaves = append(leaves, leave)
	}
	for _, l := range leaves {
		l()
	}
}

// A shared pool smaller than the chats' windows together (four chats of
// 512k from 700k): a helper about to start beside another waits while the
// pool is short of room for it, and starts once an answer says there is
// room; the calls themselves still run four at once.
func TestSharedPoolModel(t *testing.T) {
	// The fake console's state: its list and its answers say the same live
	// figures, as the real console's do, so a list Kyro reads in the
	// background never takes them back to older ones. Its answers carry
	// the pool's size too.
	used, busy := atomic.Int64{}, atomic.Int64{}
	used.Store(500000)
	busy.Store(1)
	list := func() string {
		return planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`,
			fmt.Sprintf(`{"chats_busy":%d,"pool_used":%d}`, busy.Load(), used.Load()))
	}
	_, c := newCardConsole(t, list, func(w http.ResponseWriter, r *http.Request) {
		busy.Store(2)
		w.Header().Set("x-kyro-pool-used", fmt.Sprint(used.Load()))
		w.Header().Set("x-kyro-chats-busy", fmt.Sprint(busy.Load()))
		w.Header().Set("x-kyro-pool-tokens", "700000")
		okReply(w)
	})
	p, l, _ := c.Plan("m")
	if !p.PoolShared || p.PoolTokens != 700000 || p.Chats*p.ContextPerChat <= p.PoolTokens {
		t.Fatalf("plan: %+v", p)
	}
	if line := PlanLine(p, l); line != "4 at once · shared pool · budget 684k, 488k used · 1 chat busy" {
		t.Fatalf("plan line = %q", line)
	}
	first, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: true, Need: 300000})
	if err != nil {
		t.Fatal(err)
	}
	var why atomic.Value
	why.Store("")
	started := make(chan func(), 1)
	go func() {
		leave, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: true, Need: 300000, OnWait: func(s string) {
			if s != "" {
				why.Store(s)
			}
		}})
		if err == nil {
			started <- leave
		}
	}()
	select {
	case <-started:
		t.Fatal("700k with 500k used has no room for 300k more: it starts later")
	case <-time.After(150 * time.Millisecond):
	}
	if s, _ := why.Load().(string); s != "waiting for room in the shared pool: 488k of 684k used" {
		t.Fatalf("the waiting helper is told why: %q", s)
	}
	used.Store(100000)
	if err := <-sendModel(c, "m", "main", true); err != nil { // its answer says there is room
		t.Fatal(err)
	}
	select {
	case leave := <-started:
		leave()
	case <-time.After(time.Second):
		t.Fatal("the helper starts once there is room")
	}
	first()
	if _, l, _ := c.Plan("m"); l.ChatsBusy != 2 || l.PoolUsed != 100000 {
		t.Fatalf("the live figures follow the answers: %+v", l)
	}
}

// A list read sent before an answer never takes the live figures back to
// what the list says: the answer came later, so its figures are newer. A
// list read sent after the answer is taken as usual.
func TestListReadSentBeforeAnswerKeepsItsFigures(t *testing.T) {
	hold := make(chan struct{})
	held := make(chan struct{}, 1)
	var holding atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if holding.Load() {
				held <- struct{}{}
				<-hold // the answer below comes while this read is on its way
			}
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("x-kyro-pool-used", "500000")
			w.Header().Set("x-kyro-chats-busy", "1")
			fmt.Fprint(w, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`, `{"chats_busy":1,"pool_used":500000}`))
		case "/v1/chat/completions":
			w.Header().Set("x-kyro-pool-used", "100000")
			w.Header().Set("x-kyro-chats-busy", "3")
			w.Header().Set("x-kyro-pool-tokens", "700000")
			okReply(w)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "")
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	holding.Store(true)
	read := make(chan error, 1)
	go func() {
		_, err := c.Models(context.Background())
		read <- err
	}()
	<-held
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if _, l, _ := c.Plan("m"); l.PoolUsed != 100000 || l.ChatsBusy != 3 {
		t.Fatalf("the answer's figures are taken: %+v", l)
	}
	close(hold)
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if _, l, _ := c.Plan("m"); l.PoolUsed != 100000 || l.ChatsBusy != 3 {
		t.Fatalf("a list read sent before the answer put back older figures: %+v", l)
	}
	holding.Store(false)
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, l, _ := c.Plan("m"); l.PoolUsed != 500000 || l.ChatsBusy != 1 {
		t.Fatalf("a list read sent after the answer is taken: %+v", l)
	}
}

// One chat: a helper's call waits while the main conversation's call runs
// and goes once it ends; the main conversation's next call goes at once,
// even while a helper's runs. Waiting helpers go in the order they came,
// and a call of another model on the same server is not counted against
// this one's chat.
func TestOneChatModel(t *testing.T) {
	old := Lease
	Lease = 30 * time.Millisecond
	t.Cleanup(func() { Lease = old })
	f := newInFlight()
	list := `{"object":"list","data":[` +
		`{"id":"m","object":"model","loaded":true,"context_length":1048576,"parallel":{"chats":1,"context_per_chat":1048576}},` +
		`{"id":"other","object":"model","loaded":true,"context_length":1048576,"parallel":{"chats":1,"context_per_chat":1048576}}]}`
	_, c := planServer(t, list, f.handler)
	t.Cleanup(f.finish)
	main := sendModel(c, "m", "main", true)
	f.waitFor(t, "main")
	var held atomic.Value
	held.Store("")
	helper := make(chan error, 1)
	go func() {
		_, err := c.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "go"}},
			Conv: "reviewer", ConvLabel: "the reviewer", Session: "reviewer",
			OnQueue: func(h string) {
				if h != "" {
					held.Store(h)
				}
			}}, func(Delta) {})
		helper <- err
	}()
	f.noneFor(t, 100*time.Millisecond)
	if h, _ := held.Load().(string); h != "the main" {
		t.Fatalf("the helper's call is told who has the chat: %q", h)
	}
	other := sendModel(c, "other", "explorer", false)
	f.waitFor(t, "explorer") // another model's chat is its own
	critic := sendModel(c, "m", "critic", false)
	f.noneFor(t, 100*time.Millisecond)
	main2 := sendModel(c, "m", "main2", true)
	f.waitFor(t, "main2") // the main conversation never waits
	f.finish()
	order := []string{}
	for i := 0; i < 2; i++ {
		select {
		case s := <-f.arrived:
			order = append(order, s)
		case <-time.After(2 * time.Second):
			t.Fatalf("the waiting helpers never went: %v", order)
		}
	}
	if order[0] != "reviewer" || order[1] != "critic" {
		t.Fatalf("helpers go in the order they came: %v", order)
	}
	for _, d := range []chan error{main, helper, other, critic, main2} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
}

// A Kyro console's card without "parallel" (it carries "controls" or
// "loaded") plans one chat whose window is meta.n_ctx, else
// context_length, from a shared pool of a size not known, and a figure its
// "parallel" leaves out is filled the same way; Kyro's engine's own card
// says its chats in "kyro": {"slots": N}. A card of any other server
// is not planned, and a llama.cpp row is read from /props as before.
func TestAConsoleCardWithoutTheParallelFields(t *testing.T) {
	for _, c := range []struct {
		name, row string
		window    int
	}{
		{"controls and meta.n_ctx", `{"id":"m","object":"model","meta":{"n_ctx":524288},"context_length":1048576,"max_output_tokens":1048576,"controls":{"reasoning":{"type":"select","field":"reasoning_effort","available":true,"options":["none","high"]}}}`, 524288},
		{"loaded and context_length", `{"id":"m","object":"model","loaded":true,"context_length":262144}`, 262144},
		{"loaded and no context", `{"id":"m","object":"model","loaded":false}`, 0},
	} {
		_, cl := newCardConsole(t, `{"object":"list","data":[`+c.row+`]}`, nil)
		ms, _ := cl.Models(context.Background())
		p := ms[0].Parallel
		want := Parallel{Chats: 1, ContextPerChat: c.window, PoolShared: true, Assumed: true}
		if p == nil || *p != want {
			t.Fatalf("%s: plan %+v, want %+v", c.name, p, want)
		}
		if c.window > 0 && (ms[0].Context != c.window || !p.FromCard()) {
			t.Fatalf("%s: the window is the model's context: %d", c.name, ms[0].Context)
		}
		if line := PlanLine(*p, noLive); line != "1 chat at a time (assumed) · shared pool" {
			t.Fatalf("%s: plan line = %q", c.name, line)
		}
		if cl.SideBySide() {
			t.Fatalf("%s: one chat runs calls one at a time", c.name)
		}
		l1, err := cl.HelperSeat(context.Background(), Helper{Model: "m"})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		if _, err := cl.HelperSeat(ctx, Helper{Model: "m"}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: a second helper waits for the one chat: %v", c.name, err)
		}
		cancel()
		l1()
	}

	for _, c := range []struct {
		name, parallel string
		want           Parallel
	}{
		{"chats left out", `{"context_per_chat":262144,"pool":{"shared":false}}`, Parallel{Chats: 1, ContextPerChat: 262144, Assumed: true, ModeSaid: true}},
		{"the window left out", `{"chats":4,"pool":{"shared":true,"tokens":700000}}`, Parallel{Chats: 4, ContextPerChat: 524288, PoolShared: true, PoolTokens: 700000, ModeSaid: true}},
		{"the pool left out", `{"chats":2,"context_per_chat":524288}`, Parallel{Chats: 2, ContextPerChat: 524288, PoolShared: true}},
	} {
		_, cl := newCardConsole(t, `{"object":"list","data":[{"id":"m","object":"model","loaded":true,"meta":{"n_ctx":524288},"context_length":1048576,"parallel":`+c.parallel+`}]}`, nil)
		ms, _ := cl.Models(context.Background())
		if p := ms[0].Parallel; p == nil || *p != c.want {
			t.Fatalf("%s: plan %+v, want %+v", c.name, p, c.want)
		}
	}

	// Kyro's engine itself (no console in front) says its chats on its own
	// card, "kyro": {"slots": N}: that many run at once, nothing assumed.
	for _, c := range []struct {
		slots int
		want  Parallel
		line  string
	}{
		{4, Parallel{Chats: 4, ContextPerChat: 1048576, PoolShared: true}, "4 at once · pool not said, planned as shared · budget 1.0M (one chat's window)"},
		{1, Parallel{Chats: 1, ContextPerChat: 1048576}, "1 chat at a time · own 1.0M"},
	} {
		row := fmt.Sprintf(`{"id":"Velo","object":"model","owned_by":"kyro","status":{"value":"loaded"},"meta":{"n_ctx":1048576,"architecture":"qwen4exp"},"controls":{"ultracode":{"type":"toggle","field":"ultracode","default":false,"available":false}},"kyro":{"gpus":2,"kv":"int8","slots":%d},"context_length":1048576}`, c.slots)
		_, cl := newCardConsole(t, `{"object":"list","data":[`+row+`]}`, nil)
		ms, _ := cl.Models(context.Background())
		p := ms[0].Parallel
		if p == nil || *p != c.want {
			t.Fatalf("slots %d: plan %+v, want %+v", c.slots, p, c.want)
		}
		if line := PlanLine(*p, noLive); line != c.line {
			t.Fatalf("slots %d: plan line = %q", c.slots, line)
		}
		if cl.SideBySide() != (c.slots > 1) {
			t.Fatalf("slots %d: side by side = %v", c.slots, cl.SideBySide())
		}
		if c.slots > 1 {
			// a second helper gets its seat at once: the engine runs its chats side by side
			l1, err := cl.HelperSeat(context.Background(), Helper{Model: "Velo"})
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			l2, err := cl.HelperSeat(ctx, Helper{Model: "Velo"})
			cancel()
			if err != nil {
				t.Fatalf("slots %d: a second helper waited: %v", c.slots, err)
			}
			l2()
			l1()
		}
	}

	_, plain := newCardConsole(t, `{"object":"list","data":[{"id":"m","object":"model","context_length":131072,"max_output_tokens":8192}]}`, nil)
	if ms, _ := plain.Models(context.Background()); ms[0].Parallel != nil {
		t.Fatalf("another server's card is not planned: %+v", ms[0].Parallel)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"q","object":"model","owned_by":"llamacpp","loaded":true,"meta":{"n_ctx_train":262144}}]}`)
		case "/props":
			fmt.Fprint(w, `{"default_generation_settings":{"n_ctx":32768},"total_slots":3}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ms, err := New(srv.URL+"/v1", "").Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if p := ms[0].Parallel; p == nil || !p.FromProps || p.Chats != 3 || p.Assumed || p.FromCard() {
		t.Fatalf("a llama.cpp row is read from /props: %+v", p)
	}
}

// A 503 that asks for a wait (retry-after, or x-should-retry: true) is
// tried again after at least what it asked and Kyro's own pause, 5 s
// doubling to 60 s (shortened here), one try after another, and given up
// after five new tries. A 529 is the same; x-should-retry: false is never
// tried again, and nor is a wait longer than a call makes.
func TestAServerThatAsksToWait(t *testing.T) {
	oldBase, oldMax := BusyBase, BusyMax
	BusyBase, BusyMax = 40*time.Millisecond, 200*time.Millisecond
	t.Cleanup(func() { BusyBase, BusyMax = oldBase, oldMax })
	var mu sync.Mutex
	var at []time.Time
	var open, most atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		most.Store(max(most.Load(), open.Add(1)))
		defer open.Add(-1)
		mu.Lock()
		at = append(at, time.Now())
		first := len(at) == 1
		mu.Unlock()
		if first {
			w.Header().Set("Retry-After", "1")
		}
		w.Header().Set("x-should-retry", "true")
		w.WriteHeader(503)
		fmt.Fprint(w, `{"error":{"message":"Switching to Nova takes about 60 s; it is not ready after 90 s (Loading Nova 40%). Try again in 5 s.","type":"server_error","param":null,"code":"model_switching"}}`)
	}))
	defer srv.Close()
	var tries []Retry
	_, err := New(srv.URL+"/v1", "").Stream(context.Background(), Request{Model: "m", OnRetry: func(r Retry) { tries = append(tries, r) }}, nil)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Status != 503 {
		t.Fatalf("given up with the last answer: %v", err)
	}
	if len(at) != 1+BusyTries || len(tries) != BusyTries {
		t.Fatalf("sent %d times with %d new tries, want 1 and %d new tries", len(at), len(tries), BusyTries)
	}
	want := []time.Duration{time.Second, 80 * time.Millisecond, 160 * time.Millisecond, 200 * time.Millisecond, 200 * time.Millisecond}
	for i, r := range tries {
		if r.Try != i+1 || r.Of != BusyTries || !r.Asked || r.Status != 503 || r.Wait != want[i] {
			t.Fatalf("try %d: %+v, want a wait of %v", i+1, r, want[i])
		}
		if gap := at[i+1].Sub(at[i]); gap < want[i] {
			t.Fatalf("try %d went after %v, before its wait of %v", i+1, gap, want[i])
		}
	}
	if most.Load() != 1 {
		t.Fatalf("one request at a time, saw %d at once", most.Load())
	}

	for _, tc := range []struct {
		name   string
		status int
		header map[string]string
		posts  int
	}{
		{"529 with x-should-retry: true", 529, map[string]string{"x-should-retry": "true"}, 1 + BusyTries},
		{"x-should-retry: false", 503, map[string]string{"x-should-retry": "false", "retry-after": "300", "x-kyro-state": "resting"}, 1},
		{"a wait longer than a call makes", 503, map[string]string{"x-should-retry": "true", "retry-after": "3600"}, 1},
	} {
		var posts atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			posts.Add(1)
			for k, v := range tc.header {
				w.Header().Set(k, v)
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, `{"error":{"message":"The engine is busy.","type":"server_error"}}`)
		}))
		_, err := New(srv.URL+"/v1", "").Stream(context.Background(), Request{Model: "m"}, nil)
		srv.Close()
		if err == nil || int(posts.Load()) != tc.posts {
			t.Fatalf("%s: sent %d times (%v), want %d", tc.name, posts.Load(), err, tc.posts)
		}
	}
	if ServerAsks(&APIError{Status: 503}) || ServerAsks(&APIError{Status: 502, Header: http.Header{"X-Should-Retry": {"true"}}}) {
		t.Fatal("a 503 that asks nothing, or another status, keeps the usual new tries")
	}
}

// The model list is read again at least every PlanRefresh while agents run
// on a planned server, so a plan changed in the console is followed and
// noted; once nothing runs, it is not read for that. A switch to another
// model reads it again and is noted too.
func TestThePlanIsReadAgainWhileAgentsRun(t *testing.T) {
	old := PlanRefresh
	PlanRefresh = 60 * time.Millisecond
	t.Cleanup(func() { PlanRefresh = old })
	two := `{"object":"list","data":[` +
		`{"id":"m","object":"model","loaded":true,"context_length":524288,"parallel":{"chats":%d,"context_per_chat":524288,"pool":{"shared":true}}},` +
		`{"id":"k","object":"model","loaded":false,"context_length":1048576}]}`
	cc, c := newCardConsole(t, fmt.Sprintf(two, 2), nil)
	notes := c.PlanNotes(0)
	if len(notes) != 2 || notes[0].Model != "m" || notes[0].Change != NoteFirst || notes[1].Model != "k" || !notes[1].Plan.Assumed {
		t.Fatalf("each model's plan is noted when first read: %+v", notes)
	}
	seen := notes[len(notes)-1].Seq
	c.Models(context.Background())
	if n := c.PlanNotes(seen); len(n) != 0 {
		t.Fatalf("a plan read again soon after, the same, is not noted again: %+v", n)
	}
	leave, err := c.HelperSeat(context.Background(), Helper{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	before := cc.reads.Load()
	cc.list.Store(fmt.Sprintf(two, 3))
	deadline := time.Now().Add(2 * time.Second)
	for cc.reads.Load() < before+2 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if cc.reads.Load() < before+2 {
		t.Fatalf("read %d times while a helper ran, want at least 2", cc.reads.Load()-before)
	}
	if p, _, _ := c.Plan("m"); p.Chats != 3 {
		t.Fatalf("the changed plan is followed: %+v", p)
	}
	changed := false
	for _, n := range c.PlanNotes(seen) {
		changed = changed || n.Model == "m" && n.Change == NoteChanged && n.Plan.Chats == 3
	}
	if !changed {
		t.Fatalf("the change is noted: %+v", c.PlanNotes(seen))
	}
	leave()
	time.Sleep(2 * PlanRefresh) // the loop sees nothing runs and ends
	idle := cc.reads.Load()
	time.Sleep(4 * PlanRefresh)
	if cc.reads.Load() != idle {
		t.Fatalf("read %d times with nothing running", cc.reads.Load()-idle)
	}
	seen = c.PlanNotes(0)[len(c.PlanNotes(0))-1].Seq
	c.Switched("k")
	for cc.reads.Load() == idle && time.Now().Before(deadline.Add(2*time.Second)) {
		time.Sleep(10 * time.Millisecond)
	}
	if cc.reads.Load() == idle {
		t.Fatal("a switch reads the list again")
	}
	n := c.PlanNotes(seen)
	if len(n) == 0 || n[0].Model != "k" || n[0].Change != NoteSwitch || n[0].Plan.ContextPerChat != 1048576 {
		t.Fatalf("the switch is noted with the model's plan: %+v", n)
	}
}

// Helpers waiting to start on a model start in the order they asked, as
// chats come free.
func TestHelpersStartInTheOrderTheyAsked(t *testing.T) {
	_, c := planServer(t, planCard(`{"chats":1,"context_per_chat":1048576}`, ""), nil)
	first, err := c.HelperSeat(context.Background(), Helper{Model: "m"})
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var order []string
	leaves := make(chan func(), 3)
	for _, name := range []string{"reviewer", "critic", "explorer"} {
		asked := make(chan struct{})
		go func() {
			var once sync.Once
			leave, err := c.HelperSeat(context.Background(), Helper{Model: "m", OnWait: func(s string) {
				if s != "" {
					once.Do(func() { close(asked) })
				}
			}})
			if err != nil {
				return
			}
			mu.Lock()
			order = append(order, name)
			mu.Unlock()
			leaves <- leave
		}()
		select {
		case <-asked:
		case <-time.After(time.Second):
			t.Fatalf("%s never waited", name)
		}
	}
	first()
	for i := 0; i < 3; i++ {
		select {
		case leave := <-leaves:
			time.Sleep(20 * time.Millisecond) // any helper out of turn would start now
			leave()
		case <-time.After(2 * time.Second):
			t.Fatalf("only %v started", order)
		}
	}
	if strings.Join(order, " ") != "reviewer critic explorer" {
		t.Fatalf("started in the order %v", order)
	}
}

// A plan note carries the live figures for the model in use, and none for
// a model that is not.
func TestPlanNotesCarryTheLiveFigures(t *testing.T) {
	list := `{"object":"list","data":[` +
		`{"id":"m","object":"model","loaded":true,"parallel":{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}},"parallel_live":{"chats_busy":3,"pool_used":420000}},` +
		`{"id":"k","object":"model","loaded":false,"parallel":{"chats":1,"context_per_chat":1048576,"pool":{"shared":false}}}]}`
	_, c := newCardConsole(t, list, nil)
	byModel := map[string]PlanNote{}
	for _, n := range c.PlanNotes(0) {
		byModel[n.Model] = n
	}
	if n := byModel["m"]; n.Live.ChatsBusy != 3 || n.Live.PoolUsed != 420000 || n.Plan.PoolTokens != 700000 {
		t.Fatalf("the model in use: %+v", n)
	}
	if n := byModel["k"]; n.Live.ChatsBusy != -1 || n.Live.PoolUsed != -1 || n.Plan.PoolShared {
		t.Fatalf("a model not in use: %+v", n)
	}
	raw, _ := json.Marshal(byModel["m"].Plan)
	if !strings.Contains(string(raw), `"Chats":4`) {
		t.Fatalf("note: %s", raw)
	}
}

// One chat takes turns, but says nothing of how many caches the server
// keeps: once it was seen keeping a conversation's cache while another
// ran, no conversation counts as displaced, and its earlier thinking is
// sent back as it came.
func TestOneChatDisplacesNoOneOnceCachesAreKept(t *testing.T) {
	_, c := planServer(t, planCard(`{"chats":1,"context_per_chat":1048576}`, ""), nil)
	g := gateFor(c.BaseURL)
	rel, _ := g.acquire(context.Background(), "main", "main", true, nil)
	rel(4000, 0)
	g.done("main")
	rel, _ = g.acquire(context.Background(), "builder", "builder", false, nil)
	rel(6000, 2500)
	g.done("builder")
	if !c.Displaced("main") {
		t.Fatal("another conversation ran on the one chat: main's cache may be gone")
	}
	g.sideBySide() // seen keeping several caches
	if c.Displaced("main") || c.SideBySide() {
		t.Fatalf("displaced %v, side by side %v: the chat still takes turns, the caches are kept", c.Displaced("main"), c.SideBySide())
	}
}
