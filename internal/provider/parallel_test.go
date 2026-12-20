package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// planCard is a console's card for model "m" with its parallel fields.
func planCard(parallel, live string) string {
	card := `{"id":"m","object":"model","loaded":true,"context_length":1048576`
	if parallel != "" {
		card += `,"parallel":` + parallel
	}
	if live != "" {
		card += `,"parallel_live":` + live
	}
	return `{"object":"list","data":[` + card + `}]}`
}

// plainCard is a list of one model "m" from a server that is no Kyro
// console: its card says nothing of chats, controls or what is loaded.
func plainCard() string {
	return `{"object":"list","data":[{"id":"m","object":"model","context_length":1048576}]}`
}

// planServer is a console whose list is list and whose chat route is chat;
// the client returned has read the list.
func planServer(t *testing.T, list string, chat http.HandlerFunc) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, list)
		case "/v1/chat/completions":
			chat(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := New(srv.URL+"/v1", "")
	freshGate(t, c.BaseURL)
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	return srv, c
}

// freshGate gives a test's server a gate of its own, from now until the test
// ends: the gates are kept by address, and an address a test before had (the
// system gives ports out again) would hand this one its plan, its seats and
// a model list it was still reading (a budget of 800000 where the card says
// 700000).
func freshGate(t *testing.T, base string) {
	t.Helper()
	drop := func() {
		gatesMu.Lock()
		delete(gates, base)
		gatesMu.Unlock()
	}
	drop()
	t.Cleanup(drop)
}

// okReply answers a chat request with one word and the end marker.
func okReply(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
}

// inFlight counts the chat requests the server is answering, by session.
type inFlight struct {
	mu      sync.Mutex
	now     map[string]bool
	most    int
	arrived chan string
	release chan struct{}
	once    sync.Once
}

// finish lets every request still held go, once.
func (f *inFlight) finish() { f.once.Do(func() { close(f.release) }) }

func newInFlight() *inFlight {
	return &inFlight{now: map[string]bool{}, arrived: make(chan string, 16), release: make(chan struct{})}
}

// handler holds each request until release lets one go.
func (f *inFlight) handler(w http.ResponseWriter, r *http.Request) {
	s := r.Header.Get("x-session-affinity")
	f.mu.Lock()
	f.now[s] = true
	f.most = max(f.most, len(f.now))
	f.mu.Unlock()
	f.arrived <- s
	<-f.release
	f.mu.Lock()
	delete(f.now, s)
	f.mu.Unlock()
	okReply(w)
}

func (f *inFlight) waitFor(t *testing.T, want string) {
	t.Helper()
	select {
	case s := <-f.arrived:
		if s != want {
			t.Fatalf("%s reached the server, want %s", s, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("%s never reached the server", want)
	}
}

func (f *inFlight) noneFor(t *testing.T, d time.Duration) {
	t.Helper()
	select {
	case s := <-f.arrived:
		t.Fatalf("%s reached the server while it should wait", s)
	case <-time.After(d):
	}
}

// send starts a call of conv on c and reports when it has ended.
func send(c *Client, conv string, prio bool, fresh int, hold func(string)) chan error {
	done := make(chan error, 1)
	go func() {
		_, err := c.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "go"}},
			Conv: conv, ConvLabel: "the " + conv, Session: conv, Priority: prio, Fresh: fresh, OnHold: hold}, func(Delta) {})
		done <- err
	}()
	return done
}

func TestTheCardsPlanIsRead(t *testing.T) {
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`, `{"chats_busy":2,"pool_used":380000}`), nil)
	ms, _ := c.Models(context.Background())
	m := ms[0]
	if m.Parallel == nil || *m.Parallel != (Parallel{Chats: 4, ContextPerChat: 524288, PoolShared: true, PoolTokens: 700000, ModeSaid: true}) {
		t.Fatalf("plan = %+v", m.Parallel)
	}
	if m.Context != 524288 {
		t.Fatalf("each chat's own window is the model's context, got %d", m.Context)
	}
	if m.Live == nil || m.Live.ChatsBusy != 2 || m.Live.PoolUsed != 380000 {
		t.Fatalf("live = %+v", m.Live)
	}
	p, l, ok := c.Plan("m")
	if !ok || p.Chats != 4 || l.PoolUsed != 380000 || l.ChatsBusy != 2 {
		t.Fatalf("the client keeps the plan: %+v %+v %v", p, l, ok)
	}
	if got := PlanLine(p, l); got != "4 at once · shared pool · budget 684k, 371k used · 2 chats busy" {
		t.Fatalf("plan line = %q", got)
	}
}

// A server that is no Kyro console and says nothing of its chats has no
// plan: the gate learns, as it always has.
func TestACardWithoutThePlanChangesNothing(t *testing.T) {
	_, c := planServer(t, plainCard(), nil)
	ms, _ := c.Models(context.Background())
	if ms[0].Parallel != nil || ms[0].Live != nil || ms[0].Context != 1048576 {
		t.Fatalf("no plan: %+v", ms[0])
	}
	if _, _, ok := c.Plan("m"); ok {
		t.Fatal("no plan is kept")
	}
	if got := PlanLine(Parallel{}, noLive); got != "" {
		t.Fatalf("no line without chats: %q", got)
	}
}

func TestPlanLines(t *testing.T) {
	for _, c := range []struct {
		p    Parallel
		l    Live
		want string
	}{
		{Parallel{Chats: 4, ContextPerChat: 524288}, noLive, "4 chats at once · own 512k each"},
		{Parallel{Chats: 4, ContextPerChat: 1048576, ModeSaid: true, Guaranteed: true, PoolTokens: 4194304}, noLive, "4 chats at once · own 1.0M each, guaranteed"},
		{Parallel{Chats: 1, ContextPerChat: 1048576}, noLive, "1 chat at a time · own 1.0M"},
		{Parallel{Chats: 1, ContextPerChat: 1048576, ModeSaid: true, Guaranteed: true}, noLive, "1 chat at a time · own 1.0M, guaranteed"},
		{Parallel{Chats: 2, PoolShared: true, ModeSaid: true, PoolTokens: 1048576}, Live{ChatsBusy: -1, PoolUsed: 389120, PoolTokens: -1}, "2 at once · shared pool · budget 1.0M, 380k used"},
		{Parallel{Chats: 2, PoolShared: true, ModeSaid: true, ContextPerChat: 524288}, noLive, "2 at once · shared pool · budget 512k (one chat's window)"},
		{Parallel{Chats: 2, PoolShared: true, ModeSaid: true, ContextPerChat: 524288}, Live{ChatsBusy: 1, PoolUsed: 300000, PoolTokens: 1048576}, "2 at once · shared pool · budget 1.0M, 293k used · 1 chat busy"},
		{Parallel{Chats: 2, PoolShared: true, ContextPerChat: 524288}, noLive, "2 at once · pool not said, planned as shared · budget 512k (one chat's window)"},
		{Parallel{Chats: 2, PoolShared: true, ModeSaid: true}, noLive, "2 at once · shared pool"},
		{Parallel{Chats: 1, ContextPerChat: 524288, PoolShared: true, Assumed: true}, noLive, "1 chat at a time (assumed) · shared pool"},
		{Parallel{Chats: 3}, noLive, "3 chats at once"},
	} {
		if got := PlanLine(c.p, c.l); got != c.want {
			t.Errorf("PlanLine(%+v) = %q, want %q", c.p, got, c.want)
		}
	}
}

func TestAnswersCarryTheLiveFigures(t *testing.T) {
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`, ""), func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-kyro-pool-used", "123456")
		w.Header().Set("x-kyro-chats-busy", "3")
		w.Header().Set("x-kyro-pool-tokens", "800000")
		okReply(w)
	})
	if err := <-send(c, "main", true, 0, nil); err != nil {
		t.Fatal(err)
	}
	_, l, _ := c.Plan("m")
	if l.PoolUsed != 123456 || l.ChatsBusy != 3 || l.PoolTokens != 800000 || l.At.IsZero() {
		t.Fatalf("live = %+v", l)
	}
}

// At most chats conversations run at once: the next call waits in Kyro,
// not in the engine, and goes when one ends.
func TestAtMostChatsCallsRunAtOnce(t *testing.T) {
	f := newInFlight()
	_, c := planServer(t, planCard(`{"chats":2,"context_per_chat":524288,"pool":{"shared":false}}`, ""), f.handler)
	t.Cleanup(f.finish) // a failure never leaves the server waiting
	var held atomic.Value
	held.Store("")
	a := send(c, "reviewer", false, 0, nil)
	f.waitFor(t, "reviewer")
	b := send(c, "critic", false, 0, nil)
	f.waitFor(t, "critic")
	x := send(c, "explorer", false, 0, func(why string) {
		if why != "" {
			held.Store(why)
		}
	})
	f.noneFor(t, 150*time.Millisecond)
	if h, _ := held.Load().(string); !strings.Contains(h, "all 2 are in use") {
		t.Fatalf("the waiting call is told why: %q", h)
	}
	f.release <- struct{}{} // one ends
	f.waitFor(t, "explorer")
	f.finish()
	for _, d := range []chan error{a, b, x} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
	if f.most != 2 {
		t.Fatalf("at most 2 at once, saw %d", f.most)
	}
}

// The main conversation is one of the chats: with it and one helper
// running on a two-chat model, another helper waits. The main
// conversation itself never waits for a helper.
func TestTheMainConversationCountsAmongTheChats(t *testing.T) {
	f := newInFlight()
	_, c := planServer(t, planCard(`{"chats":2,"context_per_chat":524288}`, ""), f.handler)
	t.Cleanup(f.finish) // a failure never leaves the server waiting
	m := send(c, "main", true, 0, nil)
	f.waitFor(t, "main")
	a := send(c, "reviewer", false, 0, nil)
	f.waitFor(t, "reviewer")
	b := send(c, "critic", false, 0, nil)
	f.noneFor(t, 150*time.Millisecond)
	m2 := send(c, "main2", true, 0, nil)
	f.waitFor(t, "main2") // the person is talking to it: it goes
	f.finish()
	f.waitFor(t, "critic")
	for _, d := range []chan error{m, a, b, m2} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
}

// One chat: conversations take turns, even when the gate saw a cache kept
// while another ran, which would otherwise let calls run side by side.
func TestOneChatModelTakesTurns(t *testing.T) {
	old := Lease
	Lease = 50 * time.Millisecond
	t.Cleanup(func() { Lease = old })
	f := newInFlight()
	_, c := planServer(t, planCard(`{"chats":1,"context_per_chat":1048576}`, ""), f.handler)
	t.Cleanup(f.finish) // a failure never leaves the server waiting
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	g.multi = true
	g.mu.Unlock()
	if c.SideBySide() {
		t.Fatal("a one-chat model never runs calls side by side")
	}
	a := send(c, "reviewer", false, 0, nil)
	f.waitFor(t, "reviewer")
	b := send(c, "critic", false, 0, nil)
	f.noneFor(t, 150*time.Millisecond)
	f.release <- struct{}{}
	f.waitFor(t, "critic")
	f.finish()
	<-a
	<-b
	if f.most != 1 {
		t.Fatalf("one at a time, saw %d", f.most)
	}
}

// Four chats with a window each run side by side from the first call: the
// plan says so, nothing needs learning.
func TestSeveralChatsRunSideBySideAtOnce(t *testing.T) {
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":262144,"pool":{"shared":false}}`, ""), nil)
	if !c.SideBySide() {
		t.Fatal("four chats run side by side")
	}
	if c.Displaced("main") {
		t.Fatal("no conversation displaces another on a server with a window for each")
	}
}

// One long read at a time: a helper's call with a long fresh prompt waits
// while another conversation's long prompt is read; a call with a short
// fresh part goes meanwhile, and so does the main conversation's long
// read, which never waits. The read ends at the first token.
func TestOneLongReadAtATime(t *testing.T) {
	first := make(chan struct{})
	arrived := make(chan string, 8)
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":524288}`, ""), func(w http.ResponseWriter, r *http.Request) {
		s := r.Header.Get("x-session-affinity")
		arrived <- s
		w.Header().Set("Content-Type", "text/event-stream")
		if s == "reviewer" {
			fmt.Fprint(w, ": kyro-ping\n\n")
			w.(http.Flusher).Flush()
			<-first // reading its long prompt
		}
		okReply(w)
	})
	expect := func(want string) {
		t.Helper()
		select {
		case s := <-arrived:
			if s != want {
				t.Fatalf("%s reached the server, want %s", s, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s never reached the server", want)
		}
	}
	var once sync.Once
	readDone := func() { once.Do(func() { close(first) }) }
	t.Cleanup(readDone) // a failure never leaves the server waiting
	a := send(c, "reviewer", false, 50000, nil)
	expect("reviewer")
	var held atomic.Value
	held.Store("")
	b := send(c, "builder", false, 40000, func(why string) {
		if why != "" {
			held.Store(why)
		}
	})
	x := send(c, "critic", false, 2000, nil)
	expect("critic") // a short fresh part goes at once
	select {
	case s := <-arrived:
		t.Fatalf("%s went while the reviewer reads its long prompt", s)
	case <-time.After(150 * time.Millisecond):
	}
	if h, _ := held.Load().(string); !strings.Contains(h, "the reviewer reads a long prompt") {
		t.Fatalf("the waiting call is told why: %q", h)
	}
	m := send(c, "main", true, 40000, nil)
	expect("main") // the person is talking to it: it never waits
	readDone()
	expect("builder")
	for _, d := range []chan error{a, b, x, m} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
}

// A server that says nothing of its chats keeps today's behaviour: a long
// fresh prompt never waits for another.
func TestLongReadsWaitOnlyOnAPlannedServer(t *testing.T) {
	_, c := planServer(t, plainCard(), func(w http.ResponseWriter, r *http.Request) { okReply(w) })
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	g.multi = true
	g.mu.Unlock()
	rel, st, err := g.enterWith(context.Background(), "reviewer", "the reviewer", false, c.callOpts(Request{Model: "m", Fresh: 90000}), nil)
	if err != nil || st.read != nil {
		t.Fatalf("no long read without a plan: %+v %v", st, err)
	}
	if err := <-send(c, "critic", false, 90000, nil); err != nil {
		t.Fatal(err)
	}
	rel(1, 0)
}

// Helpers wait for a free chat before they start: the main conversation
// takes one of them when it runs on the same model, and only then does the
// wait say it is included; one-chat models run helpers one after another,
// and a server that says nothing lets them all start.
func TestHelpersWaitForAFreeChat(t *testing.T) {
	seat := func(c *Client, with bool) (chan func(), *atomic.Value) {
		ch := make(chan func(), 1)
		why := &atomic.Value{}
		why.Store("")
		go func() {
			leave, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: with, OnWait: func(s string) {
				if s != "" {
					why.Store(s)
				}
			}})
			if err == nil {
				ch <- leave
			}
		}()
		return ch, why
	}
	got := func(ch chan func(), d time.Duration) func() {
		select {
		case l := <-ch:
			return l
		case <-time.After(d):
			return nil
		}
	}
	for _, c := range []struct {
		card  string
		with  bool
		seats int
		says  string
	}{
		{`{"chats":4,"context_per_chat":262144}`, true, 3, "waiting for a free chat: the server runs 4 at once, the main conversation included"},
		{`{"chats":4,"context_per_chat":262144}`, false, 4, "waiting for a free chat: the server runs 4 at once"},
		{`{"chats":2,"context_per_chat":524288}`, true, 1, "waiting for a free chat: the server runs 2 at once, the main conversation included"},
		{`{"chats":2,"context_per_chat":524288}`, false, 2, "waiting for a free chat: the server runs 2 at once"},
		{`{"chats":1,"context_per_chat":1048576}`, true, 1, "waiting for its turn: the server runs one chat at a time"},
	} {
		_, cl := planServer(t, planCard(c.card, ""), nil)
		var leaves []func()
		for i := 0; i < c.seats; i++ {
			ch, _ := seat(cl, c.with)
			l := got(ch, time.Second)
			if l == nil {
				t.Fatalf("%s: helper %d should start", c.card, i+1)
			}
			leaves = append(leaves, l)
		}
		ch, why := seat(cl, c.with)
		if got(ch, 100*time.Millisecond) != nil {
			t.Fatalf("%s: helper %d should wait", c.card, c.seats+1)
		}
		if s, _ := why.Load().(string); s != c.says {
			t.Fatalf("%s, main on it %v: the waiting helper is told %q, want %q", c.card, c.with, s, c.says)
		}
		leaves[0]()
		leaves[0]() // ending twice frees one seat only
		l := got(ch, time.Second)
		if l == nil {
			t.Fatalf("%s: the waiting helper starts when one ends", c.card)
		}
		g := gateFor(cl.BaseURL)
		g.mu.Lock()
		n := g.plan.helpers["m"]
		g.mu.Unlock()
		if n != c.seats {
			t.Fatalf("%s: %d helpers counted, want %d", c.card, n, c.seats)
		}
	}
	_, free := planServer(t, plainCard(), nil)
	for i := 0; i < 8; i++ {
		ch, _ := seat(free, true)
		if got(ch, time.Second) == nil {
			t.Fatal("a server that says nothing lets every helper start")
		}
	}
}

// With a pool the chats share, a helper starts later when the pool is
// short of room while another runs, the largest helper is asked to
// compact, and it starts as soon as an answer says there is room. With a
// window for each chat the pool figures plan nothing.
func TestASharedPoolStartsAHelperLater(t *testing.T) {
	used := atomic.Int64{}
	used.Store(90000)
	// The answers carry the pool's size as the console's do: one without
	// it says the pool has no size, unlike the card, and has the list read
	// again, whose fixed 90000 could land before the helper took its seat
	// (it failed 2 runs in 4 of -count=3 on CT 130).
	chat := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-kyro-pool-used", fmt.Sprint(used.Load()))
		w.Header().Set("x-kyro-pool-tokens", "100000")
		okReply(w)
	}
	_, c := planServer(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":100000}}`, `{"pool_used":90000}`), chat)
	first, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: true, Need: 30000})
	if err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	t.Cleanup(func() { once.Do(first) }) // a seat left by a failure goes too
	var shorts atomic.Int32
	var why atomic.Value
	why.Store("")
	started := make(chan func(), 1)
	go func() {
		leave, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: true, Need: 30000,
			OnWait:  func(s string) { why.Store(s) },
			OnShort: func() { shorts.Add(1) }})
		if err == nil {
			started <- leave
		}
	}()
	select {
	case <-started:
		t.Fatal("the pool is short: the helper starts later")
	case <-time.After(150 * time.Millisecond):
	}
	if s, _ := why.Load().(string); !strings.Contains(s, "room in the shared pool") {
		t.Fatalf("the waiting helper is told why: %q", s)
	}
	if shorts.Load() != 1 {
		t.Fatalf("the largest helper is asked to compact once, got %d", shorts.Load())
	}
	used.Store(20000)
	if err := <-send(c, "main", true, 0, nil); err != nil { // its answer says there is room
		t.Fatal(err)
	}
	select {
	case leave := <-started:
		leave()
	case <-time.After(time.Second):
		t.Fatal("the helper starts once there is room")
	}
	once.Do(first)

	_, own := planServer(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":false,"tokens":100000}}`, `{"pool_used":99000}`), chat)
	l1, _ := own.HelperSeat(context.Background(), Helper{Model: "m", Need: 30000})
	done := make(chan struct{})
	go func() {
		l2, _ := own.HelperSeat(context.Background(), Helper{Model: "m", Need: 30000})
		l2()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("with a window for each chat the pool figures plan nothing")
	}
	l1()
}

// A long wait for room ends: the helper starts anyway, and the console
// holds its requests until there is room.
func TestAPoolWaitHasAnEnd(t *testing.T) {
	old := PoolWaitMax
	PoolWaitMax = 100 * time.Millisecond
	t.Cleanup(func() { PoolWaitMax = old })
	_, c := planServer(t, planCard(`{"chats":4,"pool":{"shared":true,"tokens":100000}}`, `{"pool_used":99000}`), nil)
	l1, _ := c.HelperSeat(context.Background(), Helper{Model: "m", Need: 30000})
	start := time.Now()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	oldPoll := SeatPoll
	SeatPoll = 20 * time.Millisecond
	t.Cleanup(func() { SeatPoll = oldPoll })
	l2, err := c.HelperSeat(ctx, Helper{Model: "m", Need: 30000})
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < PoolWaitMax {
		t.Fatal("it waits for room first")
	}
	l1()
	l2()
}

// A llama.cpp server says its slots and each one's window in /props; when
// /props does not say how many slots, /slots does.
func TestLlamaCppSlotsGiveThePlan(t *testing.T) {
	for _, c := range []struct {
		props, slots string
		chats, nctx  int
	}{
		{`{"default_generation_settings":{"n_ctx":32768},"total_slots":4}`, "", 4, 32768},
		{`{"default_generation_settings":{"n_ctx":16384}}`, `[{"id":0,"n_ctx":16384},{"id":1,"n_ctx":16384}]`, 2, 16384},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/models":
				fmt.Fprint(w, `{"object":"list","data":[{"id":"q","object":"model","owned_by":"llamacpp","meta":{"n_ctx_train":262144}}]}`)
			case "/props":
				fmt.Fprint(w, c.props)
			case "/slots":
				if c.slots == "" {
					http.Error(w, "off", http.StatusNotImplemented)
					return
				}
				fmt.Fprint(w, c.slots)
			default:
				http.NotFound(w, r)
			}
		}))
		cl := New(srv.URL+"/v1", "")
		ms, err := cl.Models(context.Background())
		srv.Close()
		if err != nil {
			t.Fatal(err)
		}
		m := ms[0]
		if m.Context != c.nctx || m.Parallel == nil || m.Parallel.Chats != c.chats || m.Parallel.ContextPerChat != c.nctx || !m.Parallel.FromProps {
			t.Fatalf("%s: %+v %+v", c.props, m, m.Parallel)
		}
		if got := PlanLine(*m.Parallel, noLive); !strings.HasPrefix(got, fmt.Sprintf("%d chats at once · own", c.chats)) {
			t.Fatalf("plan line = %q", got)
		}
	}
}

// An answer a full shared pool cut mid-way is sent again: the engine kept
// the conversation. It is never picked up from the stream the console
// kept, which holds the same cut (or, after the last event read, only its
// end): the request is posted again and the whole answer comes back.
func TestAPoolCutIsSentAgain(t *testing.T) {
	old := StreamRetryWaits
	StreamRetryWaits = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Millisecond}
	t.Cleanup(func() { StreamRetryWaits = old })
	const part = "id: 1\ndata: {\"choices\":[{\"delta\":{\"content\":\"par\"}}]}\n\n"
	const cut = "data: {\"error\":{\"message\":\"The shared pool ran out while this answer was being written.\",\"type\":\"server_error\",\"param\":null,\"code\":\"kv_pool_full\"}}\n\ndata: [DONE]\n\n"
	for _, tc := range []struct {
		name  string
		first string // the first answer, cut by the pool
		kept  string // what the kept stream replays after the last event read
		mode  string // what the retry is told
	}{
		{"the kept stream replays the cut", part + "id: 2\n" + cut, "id: 2\n" + cut, "restart"},
		{"the kept stream holds only its end", part + "id: 2\n" + cut, "data: [DONE]\n\n", "restart"},
		{"cut before anything was shown", "id: 1\n" + cut, "id: 1\n" + cut, "resend"},
	} {
		var posts, resumes atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.URL.Path == "/v1/models":
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, planCard(`{"chats":4,"pool":{"shared":true,"tokens":700000}}`, ""))
			case r.URL.Path == "/v1/chat/completions" && r.Method == http.MethodPost:
				if posts.Add(1) == 1 {
					w.Header().Set("Content-Type", "text/event-stream")
					w.Header().Set("X-Kyro-Stream-Id", "ks_a")
					fmt.Fprint(w, tc.first)
					return
				}
				okReply(w)
			case r.URL.Path == "/v1/kyro/streams/ks_a" && r.Method == http.MethodGet:
				resumes.Add(1)
				w.Header().Set("Content-Type", "text/event-stream")
				w.Header().Set("X-Kyro-Stream-Id", "ks_a")
				fmt.Fprint(w, tc.kept)
			default:
				http.NotFound(w, r)
			}
		}))
		c := New(srv.URL+"/v1", "")
		if _, err := c.Models(context.Background()); err != nil {
			srv.Close()
			t.Fatal(err)
		}
		var modes []string
		res, err := c.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "go"}}, Conv: "main", Priority: true,
			OnRetry: func(ri Retry) { modes = append(modes, ri.Mode) }}, func(Delta) {})
		srv.Close()
		if err != nil {
			t.Fatalf("%s: %v (posts %d, resumes %d)", tc.name, err, posts.Load(), resumes.Load())
		}
		if posts.Load() != 2 || resumes.Load() != 0 {
			t.Fatalf("%s: posted %d times and picked up %d times, want the request posted again", tc.name, posts.Load(), resumes.Load())
		}
		if res.Content != "ok" || res.Retries != 1 || res.Resumed {
			t.Fatalf("%s: sent again and answered whole: %q after %d retries (resumed %v)", tc.name, res.Content, res.Retries, res.Resumed)
		}
		if len(modes) != 1 || modes[0] != tc.mode {
			t.Fatalf("%s: told %v, want %s", tc.name, modes, tc.mode)
		}
	}
	if err := streamError("", "server_error", "bad"); Transient(err) {
		t.Fatal("any other error inside a stream still ends the call")
	}
}

// On a one-chat model the main conversation still goes beside a helper's
// call, as it always has, and with a long prompt of its own it goes at
// once too: it never waits, not even for a helper's long read. A helper's
// call then waits while the main conversation's runs.
func TestTheMainConversationNeverWaitsForAHelper(t *testing.T) {
	old := Lease
	Lease = 50 * time.Millisecond // the conversation that called last keeps the one chat for its lease
	t.Cleanup(func() { Lease = old })
	builderRead, mainRead := make(chan struct{}), make(chan struct{})
	arrived := make(chan string, 8)
	_, c := planServer(t, planCard(`{"chats":1,"context_per_chat":1048576}`, ""), func(w http.ResponseWriter, r *http.Request) {
		s := r.Header.Get("x-session-affinity")
		arrived <- s
		w.Header().Set("Content-Type", "text/event-stream")
		gate := map[string]chan struct{}{"builder": builderRead, "main": mainRead}[s]
		if gate != nil {
			fmt.Fprint(w, ": kyro-ping\n\n")
			w.(http.Flusher).Flush()
			<-gate
		}
		okReply(w)
	})
	var once1, once2 sync.Once
	doneBuilder := func() { once1.Do(func() { close(builderRead) }) }
	doneMain := func() { once2.Do(func() { close(mainRead) }) }
	t.Cleanup(func() { doneBuilder(); doneMain() }) // a failure never leaves the server waiting
	expect := func(want string) {
		t.Helper()
		select {
		case s := <-arrived:
			if s != want {
				t.Fatalf("%s reached the server, want %s", s, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s never reached the server", want)
		}
	}
	b := send(c, "builder", false, 60000, nil)
	expect("builder")
	m := send(c, "main", true, 60000, nil)
	expect("main") // beside the builder's call and its long read
	doneBuilder()
	if err := <-b; err != nil {
		t.Fatal(err)
	}
	x := send(c, "explorer", false, 60000, nil)
	select {
	case s := <-arrived:
		t.Fatalf("%s went while the main conversation's call runs on the one chat", s)
	case <-time.After(150 * time.Millisecond):
	}
	doneMain()
	expect("explorer")
	for _, d := range []chan error{m, x} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
}

// An engine that prints its pool's size gives it as x-kyro-pool-positions,
// with x-kyro-pool-free beside it: the size and what is used are read from
// them when x-kyro-pool-tokens and x-kyro-pool-used are not sent. Live
// figures without a size say the size is not known; no figures at all say
// nothing.
func TestPoolPositionsAndFree(t *testing.T) {
	h := http.Header{}
	h.Set("x-kyro-pool-positions", "1048576")
	h.Set("x-kyro-pool-free", "648576")
	l, ok, unsized := liveFromHeaders(h)
	if !ok || unsized || l.PoolTokens != 1048576 || l.PoolUsed != 400000 {
		t.Fatalf("positions and free: %+v %v %v", l, ok, unsized)
	}
	h.Set("x-kyro-pool-used", "412870")
	h.Set("x-kyro-pool-tokens", "700000")
	if l, _, unsized := liveFromHeaders(h); unsized || l.PoolTokens != 700000 || l.PoolUsed != 412870 {
		t.Fatalf("the direct figures win: %+v", l)
	}
	only := http.Header{}
	only.Set("x-kyro-pool-used", "412870")
	if l, ok, unsized := liveFromHeaders(only); !ok || !unsized || l.PoolUsed != 412870 || l.PoolTokens != -1 {
		t.Fatalf("Qwen4 sends only what is used, so the size is not known: %+v %v", l, unsized)
	}
	busy := http.Header{}
	busy.Set("x-kyro-chats-busy", "1")
	if _, ok, unsized := liveFromHeaders(busy); !ok || !unsized {
		t.Fatalf("the chats busy without a size: %v %v", ok, unsized)
	}
	if _, ok, unsized := liveFromHeaders(http.Header{}); ok || unsized {
		t.Fatalf("no figures say nothing: %v %v", ok, unsized)
	}
}
