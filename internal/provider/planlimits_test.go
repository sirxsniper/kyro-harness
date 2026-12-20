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

// limitConsole is a fake console whose model list and GET /me answer can
// change while it runs ("" for /me: no such route). It counts the reads
// of each.
type limitConsole struct {
	list  atomic.Value
	me    atomic.Value
	reads atomic.Int32 // of /v1/models
	asked atomic.Int32 // of /v1/me
}

func newLimitConsole(t *testing.T, list, me string, chat http.HandlerFunc) (*limitConsole, *Client) {
	t.Helper()
	lc := &limitConsole{}
	lc.list.Store(list)
	lc.me.Store(me)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			lc.reads.Add(1)
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, lc.list.Load())
		case "/v1/me":
			lc.asked.Add(1)
			body, _ := lc.me.Load().(string)
			switch {
			case body == "":
				http.NotFound(w, r)
			case strings.HasPrefix(body, "503"):
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":{"message":"Kyro's console is restarting - try again in a few seconds.","type":"server_error","code":"console_restarting"}}`)
			default:
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, body)
			}
		case "/v1/chat/completions":
			if chat == nil {
				okReply(w)
				return
			}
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
	return lc, c
}

// meAnswer is GET /me's answer for an account of role.
func meAnswer(role string) string {
	return `{"object":"account","account":{"id":7,"display_name":"Dana Cole","plan":{"role":"` + role + `","limited":true}},` +
		`"week":{"limited":true,"used_percent":42,"state":"open"},"credential":{"kind":"api_key","name":"dana key"}}`
}

// A member's requests run one at a time on every model: on a model of four
// chats a helper's call waits in Kyro while the main conversation's runs,
// the main conversation never waits, and helpers start one at a time. A
// new connection that finds the owner's key plans by the card's chats
// again, and the helper waiting goes.
func TestAMembersAgentsRunOneAtATime(t *testing.T) {
	f := newInFlight()
	lc, c := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":1048576,"pool":{"shared":false}}`, ""), meAnswer("member"), f.handler)
	t.Cleanup(f.finish)
	if err := c.ReadRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if c.Role() != RoleMember || lc.asked.Load() != 1 {
		t.Fatalf("role %q after %d reads of /me", c.Role(), lc.asked.Load())
	}
	if n, why := c.Limit("m"); n != 1 || why != "a member's requests run one at a time" {
		t.Fatalf("a member's limit: %d %q", n, why)
	}
	notes := c.PlanNotes(0)
	if last := notes[len(notes)-1]; last.Change != NoteRole || last.Role != RoleMember || last.Limit != 1 {
		t.Fatalf("the role is noted with the plan: %+v", last)
	}

	main := send(c, "main", true, 0, nil)
	f.waitFor(t, "main")
	var held atomic.Value
	held.Store("")
	helper := send(c, "reviewer", false, 0, func(w string) {
		if w != "" {
			held.Store(w)
		}
	})
	f.noneFor(t, 100*time.Millisecond)
	if w, _ := held.Load().(string); w != "Waiting for its turn: the console runs a member's requests one at a time" {
		t.Fatalf("the helper's call is told why it waits: %q", w)
	}
	main2 := send(c, "main2", true, 0, nil)
	f.waitFor(t, "main2") // the main conversation never waits

	first, err := c.HelperSeat(context.Background(), Helper{Model: "m", WithMain: true})
	if err != nil {
		t.Fatal(err)
	}
	why := ""
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	_, err = c.HelperSeat(ctx, Helper{Model: "m", WithMain: true, OnWait: func(s string) {
		if s != "" {
			why = s
		}
	}})
	cancel()
	if !errors.Is(err, context.DeadlineExceeded) || why != "waiting for its turn: the console runs a member's requests one at a time" {
		t.Fatalf("a second helper waits for the first: %v %q", err, why)
	}
	first()

	lc.me.Store(meAnswer("owner"))
	if err := c.ReadRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n, why := c.Limit("m"); c.Role() != RoleOwner || n != 4 || why != "" {
		t.Fatalf("the owner's limit is the card's chats: %q %d %q", c.Role(), n, why)
	}
	f.waitFor(t, "reviewer") // the waiting helper goes
	f.finish()
	for _, d := range []chan error{main, helper, main2} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
}

// A role that is not known plans as before: a console without /me (an
// older one), an answer that names no role, or a server that is no console
// (not asked at all). A read that fails keeps the role read before.
func TestARoleNotKnownPlansByTheCard(t *testing.T) {
	card := planCard(`{"chats":4,"context_per_chat":1048576,"pool":{"shared":false}}`, "")
	for _, me := range []string{"", `{"object":"account","account":{"id":1,"display_name":"Old"}}`, meAnswer("guest")} {
		lc, c := newLimitConsole(t, card, me, nil)
		if err := c.ReadRole(context.Background()); err != nil {
			t.Fatal(err)
		}
		if n, why := c.Limit("m"); c.Role() != "" || n != 4 || why != "" || lc.asked.Load() != 1 {
			t.Fatalf("/me %q: role %q, limit %d %q", me, c.Role(), n, why)
		}
	}

	lc, plain := newLimitConsole(t, plainCard(), meAnswer("member"), nil)
	if err := plain.ReadRole(context.Background()); err != nil || plain.Role() != "" || lc.asked.Load() != 0 {
		t.Fatalf("a server that is no console is not asked: %v %q %d", err, plain.Role(), lc.asked.Load())
	}

	lc, c := newLimitConsole(t, card, meAnswer("member"), nil)
	c.ReadRole(context.Background())
	lc.me.Store("503")
	if err := c.ReadRole(context.Background()); err == nil || c.Role() != RoleMember {
		t.Fatalf("a failed read keeps the role: %v %q", err, c.Role())
	}
}

// waitListRead waits until the list was read more than before times and
// the read an answer asked for has ended.
func waitListRead(t *testing.T, lc *limitConsole, c *Client, before int32) {
	t.Helper()
	g := gateFor(c.BaseURL)
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		g.mu.Lock()
		again := g.plan.again
		g.mu.Unlock()
		if lc.reads.Load() > before && !again {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the list was not read again: %d reads", lc.reads.Load()-before)
		}
	}
}

// The card is read again when an answer names another model than the one
// asked for, and when its x-kyro-pool-tokens differs from the card's (the
// owner changed the preset, or the engine started again); an answer that
// says the card's size, one the card was just read for, or no live figures
// at all, reads nothing.
func TestTheCardIsReadAgainWhenAnAnswerSaysSo(t *testing.T) {
	old := listFresh
	listFresh = time.Hour // no read before each request: only what the answers ask for
	t.Cleanup(func() { listFresh = old })
	var model, tokens atomic.Value
	model.Store("m")
	tokens.Store("4194304")
	lc, c := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":1048576,"pool":{"shared":false,"tokens":4194304}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		if v := tokens.Load().(string); v != "" {
			w.Header().Set("x-kyro-pool-tokens", v)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprintf(w, "data: {\"model\":%q,\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", model.Load())
	})
	for _, step := range []struct {
		name, model, tokens string
		read                bool
	}{
		{"the first size an answer says", "m", "4194304", false},
		{"the same size", "m", "4194304", false},
		{"another size", "m", "2097152", true},
		{"another model answered", "other", "2097152", true},
		{"no live figures", "m", "", false},
		{"the size the card was just read for", "m", "2097152", false},
	} {
		model.Store(step.model)
		tokens.Store(step.tokens)
		before := lc.reads.Load()
		if err := <-sendModel(c, "m", "main", true); err != nil {
			t.Fatal(err)
		}
		if step.read {
			waitListRead(t, lc, c, before)
			continue
		}
		time.Sleep(100 * time.Millisecond)
		if n := lc.reads.Load() - before; n != 0 {
			t.Fatalf("%s: read %d times", step.name, n)
		}
	}

	// Another server may name its model otherwise than its list does.
	other, oc := newLimitConsole(t, `{"object":"list","data":[{"id":"m","object":"model","context_length":1048576,"parallel":{"chats":2,"context_per_chat":524288}}]}`, "", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"model":"/models/m-q4.gguf","choices":[{"delta":{"content":"ok"},"finish_reason":"stop"}]}`+"\n\ndata: [DONE]\n\n")
	})
	before := other.reads.Load()
	if err := <-sendModel(oc, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if n := other.reads.Load() - before; n != 0 {
		t.Fatalf("another server's answer read the list %d times", n)
	}
}

// A card that says one chat has that chat's window to itself, also when
// it says nothing of a pool: no budget, no pool sums, and helpers start in
// turn however full the pool's figures say it is. Two chats that do not
// say are planned as a shared pool of a size not known.
func TestOneChatHasItsWindowToItself(t *testing.T) {
	for _, list := range []string{
		planCard(`{"chats":1,"context_per_chat":1048576}`, `{"chats_busy":0,"pool_used":3000000}`),
		`{"object":"list","data":[{"id":"m","object":"model","context_length":1048576,"parallel":{"chats":1,"context_per_chat":1048576}}]}`,
		planCard(`{"chats":1,"context_per_chat":1048576,"pool":{"shared":true}}`, ""),
	} {
		_, c := newLimitConsole(t, list, "", nil)
		p, l, ok := c.Plan("m")
		if !ok || p.PoolShared || p.Budget(l.PoolTokens) != 0 || c.Share("m") != 0 {
			t.Fatalf("one chat: %+v, budget %d, share %d", p, p.Budget(l.PoolTokens), c.Share("m"))
		}
		if line := PlanLine(p, noLive); line != "1 chat at a time · own 1.0M" {
			t.Fatalf("plan line = %q", line)
		}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		leave, err := c.HelperSeat(ctx, Helper{Model: "m", Need: 2000000})
		cancel()
		if err != nil {
			t.Fatalf("a helper needs no room in a pool: %v", err)
		}
		leave()
	}
	_, c := newLimitConsole(t, planCard(`{"chats":2,"context_per_chat":524288}`, ""), "", nil)
	if p, _, _ := c.Plan("m"); !p.PoolShared || p.ModeSaid || p.Budget(0) != 524288 {
		t.Fatalf("two chats that do not say: %+v", p)
	}
}

// With a shared pool the budget is the pool's size, else one chat's
// window, and each agent on the model may hold its share: the budget
// divided by the agents running there, the main conversation counted when
// a helper runs beside it. Own windows have no budget.
func TestASharedPoolsBudgetIsShared(t *testing.T) {
	seat := func(c *Client, with bool) func() {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		leave, err := c.HelperSeat(ctx, Helper{Model: "m", WithMain: with})
		if err != nil {
			t.Fatal(err)
		}
		return leave
	}
	_, c := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`, ""), "", nil)
	if s := c.Share("m"); s != 700000 {
		t.Fatalf("the main conversation alone holds the whole budget: %d", s)
	}
	l1 := seat(c, true)
	if s := c.Share("m"); s != 350000 {
		t.Fatalf("the main conversation and a helper: %d", s)
	}
	l2 := seat(c, true)
	if s := c.Share("m"); s != 233333 {
		t.Fatalf("the main conversation and two helpers: %d", s)
	}
	l1()
	l2()
	l3, l4 := seat(c, false), seat(c, false)
	if s := c.Share("m"); s != 350000 {
		t.Fatalf("two helpers on a model the main conversation is not on: %d", s)
	}
	l3()
	l4()
	notes := c.PlanNotes(0)
	if n := notes[0]; n.Budget != 700000 || n.Limit != 4 {
		t.Fatalf("the plan note says the budget and the limit: %+v", n)
	}

	_, unsaid := newLimitConsole(t, planCard(`{"chats":2,"context_per_chat":524288}`, ""), "", nil)
	l5 := seat(unsaid, true)
	if s := unsaid.Share("m"); s != 262144 {
		t.Fatalf("a pool not said is one chat's window in all: %d", s)
	}
	l5()

	_, own := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":false,"tokens":2097152}}`, ""), "", nil)
	l6 := seat(own, true)
	if s := own.Share("m"); s != 0 {
		t.Fatalf("own windows have no budget: %d", s)
	}
	l6()
}

// Beside a helper already running, a helper starts only when the pool's
// newest figure of what it holds and what the helper will hold stay under
// the budget: one chat's window where the card gives no pool size.
func TestAHelperStartsWithinTheBudget(t *testing.T) {
	used := atomic.Int64{}
	used.Store(300000)
	_, c := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":524288}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-kyro-pool-used", fmt.Sprint(used.Load()))
		okReply(w)
	})
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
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
		t.Fatal("300k used and 300k more pass a budget of 512k: it starts later")
	case <-time.After(150 * time.Millisecond):
	}
	if s, _ := why.Load().(string); s != "waiting for room in the shared pool: 293k of 512k used" {
		t.Fatalf("the waiting helper is told why: %q", s)
	}
	used.Store(100000)
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	select {
	case leave := <-started:
		leave()
	case <-time.After(time.Second):
		t.Fatal("the helper starts once the budget has room")
	}
	first()
}

// poolNoteStream answers with the console's note that the request waits
// for memory in its thinking, then the reply.
func poolNoteStream(w http.ResponseWriter) {
	note, _ := json.Marshal("⁠Waiting for memory: 4 agents are using m's 512K; this answer starts when there is room.\nGoing on after 3 s of waiting for memory.⁠\n\n")
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%s}}]}\n\n", note)
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
}

// A console's note that a request waits for memory, or a kv_pool_full
// answer, lowers the model's limit by one for the rest of the session,
// never below one, and each lowering is noted with why. A model whose
// limit is one already is left as it is.
func TestAFullPoolLowersTheLimit(t *testing.T) {
	oldBase, oldMax := BusyBase, BusyMax
	BusyBase, BusyMax = 10*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { BusyBase, BusyMax = oldBase, oldMax })
	var mode atomic.Value
	var tries atomic.Int32
	_, c := newLimitConsole(t, planCard(`{"chats":3,"context_per_chat":524288,"pool":{"shared":true}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		switch mode.Load() {
		case "note":
			poolNoteStream(w)
		case "full":
			if tries.Add(1) == 1 {
				w.Header().Set("x-should-retry", "true")
				w.WriteHeader(http.StatusServiceUnavailable)
				fmt.Fprint(w, `{"error":{"message":"The memory the chats share stayed full.","type":"server_error","param":null,"code":"kv_pool_full"}}`)
				return
			}
			okReply(w)
		default:
			okReply(w)
		}
	})
	lowered := func() []PlanNote {
		var out []PlanNote
		for _, n := range c.PlanNotes(0) {
			if n.Change == NoteLowered {
				out = append(out, n)
			}
		}
		return out
	}
	mode.Store("ok")
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if n, _ := c.Limit("m"); n != 3 || len(lowered()) != 0 {
		t.Fatalf("a plain answer lowers nothing: %d", n)
	}
	mode.Store("note")
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if n, why := c.Limit("m"); n != 2 || why != "at most 2 at once since the shared pool filled" {
		t.Fatalf("after a pool note: %d %q", n, why)
	}
	if l := lowered(); len(l) != 1 || l[0].Why != "a pool note" || l[0].Limit != 2 {
		t.Fatalf("the lowering is noted: %+v", l)
	}
	mode.Store("full")
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if n, _ := c.Limit("m"); n != 1 {
		t.Fatalf("after kv_pool_full: %d", n)
	}
	if l := lowered(); len(l) != 2 || l[1].Why != "kv_pool_full" || l[1].Limit != 1 {
		t.Fatalf("the lowering is noted: %+v", l)
	}
	mode.Store("note")
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if n, _ := c.Limit("m"); n != 1 || len(lowered()) != 2 {
		t.Fatalf("never below one: %d, %d notes", n, len(lowered()))
	}
	if !poolFullError(&BrokenError{Err: errPoolFull}) || poolFullError(errors.New("model server error: no")) {
		t.Fatal("an answer the pool cut mid-way is one of a full pool; another error is not")
	}
}

// Calls that met the same full pool together lower the limit once: each
// went out before the other lowered it.
func TestCallsThatMeetOneFullPoolCountOnce(t *testing.T) {
	var arrived sync.WaitGroup
	arrived.Add(2)
	_, c := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		arrived.Done()
		arrived.Wait() // both are at the console before either hears of the pool
		poolNoteStream(w)
	})
	main := sendModel(c, "m", "main", true)
	helper := sendModel(c, "m", "reviewer", false)
	for _, d := range []chan error{main, helper} {
		if err := <-d; err != nil {
			t.Fatal(err)
		}
	}
	if n, _ := c.Limit("m"); n != 3 {
		t.Fatalf("one full pool, one agent fewer: %d", n)
	}
}

// When the server's newest figure, said in the last BusyFresh, has every
// chat busy, a helper's call waits in Kyro instead of queuing in the
// engine; the main conversation's call goes at once. A newer figure that
// says a chat is free lets it go, and so does the figure growing old.
func TestHelpersWaitWhileEveryChatIsBusy(t *testing.T) {
	old := BusyFresh
	BusyFresh = 400 * time.Millisecond
	t.Cleanup(func() { BusyFresh = old })
	var busy atomic.Value
	busy.Store("2")
	_, c := newLimitConsole(t, planCard(`{"chats":2,"context_per_chat":524288,"pool":{"shared":false}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("x-kyro-chats-busy", busy.Load().(string))
		okReply(w)
	})
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	var held atomic.Value
	held.Store("")
	helper := send(c, "reviewer", false, 0, func(w string) {
		if w != "" {
			held.Store(w)
		}
	})
	select {
	case <-helper:
		t.Fatal("a helper's call went while every chat was busy")
	case <-time.After(150 * time.Millisecond):
	}
	if w, _ := held.Load().(string); w != "Waiting for a free chat on the server: all 2 are busy" {
		t.Fatalf("the helper's call is told why: %q", w)
	}
	select {
	case err := <-sendModel(c, "m", "main", true):
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("the main conversation waited")
	}
	busy.Store("1")
	if err := <-sendModel(c, "m", "main", true); err != nil { // its answer says a chat is free
		t.Fatal(err)
	}
	select {
	case err := <-helper:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(200 * time.Millisecond):
		t.Fatal("a figure that says a chat is free lets the helper go")
	}

	busy.Store("2")
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	said := time.Now()
	if err := <-send(c, "critic", false, 0, nil); err != nil {
		t.Fatal(err)
	}
	if waited := time.Since(said); waited < BusyFresh-50*time.Millisecond {
		t.Fatalf("the helper went after %v, before the figure was old", waited)
	}

	// The card's own figure holds helpers back too.
	_, carded := newLimitConsole(t, planCard(`{"chats":2,"context_per_chat":524288,"pool":{"shared":false}}`, `{"chats_busy":2,"pool_used":0}`), "", nil)
	h := send(carded, "reviewer", false, 0, nil)
	select {
	case <-h:
		t.Fatal("the card said every chat is busy")
	case <-time.After(100 * time.Millisecond):
	}
	if err := <-h; err != nil {
		t.Fatal(err)
	}
}

// seatBeside seats a helper beside the main conversation on model, or
// fails the test.
func seatBeside(t *testing.T, c *Client, model string) func() {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	leave, err := c.HelperSeat(ctx, Helper{Model: model, WithMain: true})
	if err != nil {
		t.Fatal(err)
	}
	return leave
}

// The owner turns a model of own windows into one shared pool whose engine
// prints no size: the answers stop giving x-kyro-pool-tokens. The size they
// gave before is gone from the moment the new card is read, so the budget
// is one chat's window, for the shares, the decision log and the plan line
// alike, and an answer that carries the other live figures keeps it not
// known. An answer with no live figures at all changes nothing.
func TestAPoolSizeTheAnswersStopGivingIsNotKnown(t *testing.T) {
	var shared atomic.Bool
	lc, c := newLimitConsole(t, planCard(`{"chats":2,"context_per_chat":524288,"pool":{"shared":false,"tokens":1048576}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		if !shared.Load() {
			w.Header().Set("x-kyro-pool-tokens", "1048576")
		}
		w.Header().Set("x-kyro-pool-used", "10000")
		w.Header().Set("x-kyro-chats-busy", "0")
		okReply(w)
	})
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if _, l, _ := c.Plan("m"); l.PoolTokens != 1048576 {
		t.Fatalf("own windows give their size: %+v", l)
	}
	shared.Store(true)
	lc.list.Store(planCard(`{"chats":2,"context_per_chat":524288,"pool":{"shared":true}}`, ""))
	if _, err := c.Models(context.Background()); err != nil {
		t.Fatal(err)
	}
	notes := c.PlanNotes(0)
	if n := notes[len(notes)-1]; n.Change != NoteChanged || n.Budget != 524288 || n.Live.PoolTokens != -1 {
		t.Fatalf("the new plan is noted with one chat's window as its budget: %+v", n)
	}
	leave := seatBeside(t, c, "m")
	if s := c.Share("m"); s != 262144 {
		t.Fatalf("before any answer: share %d, want one window of 512k between two", s)
	}
	if err := <-sendModel(c, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	p, l, _ := c.Plan("m")
	if s := c.Share("m"); s != 262144 || l.PoolTokens != -1 {
		t.Fatalf("an answer without a size: share %d, live %+v", s, l)
	}
	if line := PlanLine(p, l); line != "2 at once · shared pool · budget 512k (one chat's window), 10k used · 0 chats busy" {
		t.Fatalf("plan line = %q", line)
	}
	leave()

	// A size said by the answers holds until an answer with live figures
	// says otherwise: the console's own refusals carry none.
	var bare atomic.Bool
	_, sized := newLimitConsole(t, planCard(`{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":800000}}`, ""), "", func(w http.ResponseWriter, r *http.Request) {
		if !bare.Load() {
			w.Header().Set("x-kyro-pool-positions", "800000")
			w.Header().Set("x-kyro-pool-free", "700000")
		}
		okReply(w)
	})
	if err := <-sendModel(sized, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	bare.Store(true)
	if err := <-sendModel(sized, "m", "main", true); err != nil {
		t.Fatal(err)
	}
	if _, l, _ := sized.Plan("m"); l.PoolTokens != 800000 || l.PoolUsed != 100000 {
		t.Fatalf("an answer with no live figures changes nothing: %+v", l)
	}
}

// A pool size the answers gave for one model is not carried over to
// another: on a switch, and on a call that names another model, it is
// dropped, so the new model's budget comes from its own card.
func TestAnotherModelsPoolSizeIsNotCarriedOver(t *testing.T) {
	list := func(loaded string) string {
		return `{"object":"list","data":[` +
			`{"id":"a","object":"model","loaded":` + fmt.Sprint(loaded == "a") + `,"context_length":1048576,"parallel":{"chats":1,"context_per_chat":1048576,"pool":{"shared":false,"tokens":1048576}}},` +
			`{"id":"b","object":"model","loaded":` + fmt.Sprint(loaded == "b") + `,"context_length":262144,"parallel":{"chats":2,"context_per_chat":262144,"pool":{"shared":true}}}]}`
	}
	for _, how := range []string{"switch", "call"} {
		var onB atomic.Bool
		lc, c := newLimitConsole(t, list("a"), "", func(w http.ResponseWriter, r *http.Request) {
			if !onB.Load() {
				w.Header().Set("x-kyro-pool-tokens", "1048576")
				w.Header().Set("x-kyro-pool-used", "900000")
			}
			okReply(w) // b's answers carry no live figures: only what Kyro dropped decides
		})
		if err := <-sendModel(c, "a", "main", true); err != nil {
			t.Fatal(err)
		}
		if _, l, _ := c.Plan("a"); l.PoolTokens != 1048576 {
			t.Fatalf("%s: a's answers give its size: %+v", how, l)
		}
		onB.Store(true)
		lc.list.Store(list("b"))
		if how == "switch" {
			c.Switched("b")
		} else {
			if _, err := c.Models(context.Background()); err != nil {
				t.Fatal(err)
			}
			if err := <-sendModel(c, "b", "main", true); err != nil {
				t.Fatal(err)
			}
		}
		leave := seatBeside(t, c, "b")
		p, l, _ := c.Plan("b")
		if s := c.Share("b"); s != 131072 || l.PoolTokens != -1 || l.PoolUsed != -1 {
			t.Fatalf("%s: share %d, live %+v; want one window of 256k between two", how, s, l)
		}
		if line := PlanLine(p, l); line != "2 at once · shared pool · budget 256k (one chat's window)" {
			t.Fatalf("%s: plan line = %q", how, line)
		}
		leave()
	}
}

// On a console whose cards do not say which model is loaded (so no list
// is read before each request), an answer whose pool size disagrees with
// the card has it read again, both ways: own windows that become one
// shared pool stop giving a size, and a shared pool that becomes own
// windows starts giving one. The card is read once for each size, and
// again after SizeRecheck while it still disagrees.
func TestTheCardIsReadAgainWhenTheAnswersPoolSizeIsNotItsOwn(t *testing.T) {
	oldFresh, oldRecheck := listFresh, SizeRecheck
	listFresh, SizeRecheck = time.Hour, 500*time.Millisecond
	t.Cleanup(func() { listFresh, SizeRecheck = oldFresh, oldRecheck })
	card := func(par string) string {
		return `{"object":"list","data":[{"id":"m","object":"model","context_length":524288,"controls":{},"parallel":` + par + `}]}`
	}
	own := card(`{"chats":2,"context_per_chat":524288,"pool":{"shared":false,"tokens":1048576}}`)
	shared := card(`{"chats":2,"context_per_chat":524288,"pool":{"shared":true}}`)
	var tokens atomic.Value
	tokens.Store("1048576")
	lc, c := newLimitConsole(t, own, "", func(w http.ResponseWriter, r *http.Request) {
		if v := tokens.Load().(string); v != "" {
			w.Header().Set("x-kyro-pool-tokens", v)
		}
		w.Header().Set("x-kyro-pool-used", "10000")
		w.Header().Set("x-kyro-chats-busy", "0")
		okReply(w)
	})
	step := func(name, size, list string, read bool) {
		t.Helper()
		tokens.Store(size)
		if list != "" {
			lc.list.Store(list)
		}
		before := lc.reads.Load()
		if err := <-sendModel(c, "m", "main", true); err != nil {
			t.Fatal(err)
		}
		if read {
			waitListRead(t, lc, c, before)
			return
		}
		time.Sleep(100 * time.Millisecond)
		if n := lc.reads.Load() - before; n != 0 {
			t.Fatalf("%s: read %d times", name, n)
		}
	}
	step("own windows give the card's size", "1048576", "", false)
	step("one shared pool gives no size", "", shared, true)
	if p, _, _ := c.Plan("m"); !p.PoolShared || c.Share("m") != 524288 {
		t.Fatalf("the shared pool is planned: %+v, share %d", p, c.Share("m"))
	}
	step("still no size", "", "", false)
	step("own windows again give a size", "1048576", own, true)
	if p, _, _ := c.Plan("m"); p.PoolShared || c.Share("m") != 0 {
		t.Fatalf("own windows are planned: %+v, share %d", p, c.Share("m"))
	}
	step("a size the card does not give", "2097152", "", true)
	step("the same size, the card read for it just now", "2097152", "", false)
	time.Sleep(SizeRecheck)
	step("the same size, a while later", "2097152", "", true)
}
