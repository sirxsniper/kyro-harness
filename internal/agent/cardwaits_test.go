package agent

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// visionModel is the server's model as it lists it, set as the vision
// model of a.
func visionModel(t *testing.T, a *Agent, c *provider.Client) {
	t.Helper()
	ms, err := c.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	info := ms[0]
	info.Vision = true
	a.SetHelpers(&Model{Provider: "kyro", Client: c, Info: info}, nil)
}

// A picture description asked of a vision model whose window comes from
// its card asks for the room the window leaves, as a turn does: a console's
// card gives the whole context as its largest reply. A vision model whose
// window comes from anywhere else is still asked for its largest reply.
func TestThePictureDescriptionAsksForTheRoomLeft(t *testing.T) {
	_, mc := newCardServer(t, `"context_length":262144,"max_output_tokens":32768`)
	a := cardAgent(t, mc, nil)
	im := tools.Image{MIME: "image/png", Data: []byte{0x89, 'P', 'N', 'G'}, Note: "screenshot"}
	sent := func(cs *cardServer) float64 {
		t.Helper()
		if _, err := a.describe(context.Background(), im); err != nil {
			t.Fatal(err)
		}
		reqs := cs.requests()
		if len(reqs) == 0 {
			t.Fatal("no request")
		}
		n, _ := reqs[len(reqs)-1]["max_tokens"].(float64)
		return n
	}

	vs, vc := newCardServer(t, `"loaded":true,"meta":{"n_ctx":131072},"context_length":131072,"max_output_tokens":131072`)
	visionModel(t, a, vc)
	if cardWindow(*a.vision()) != 131072 {
		t.Fatalf("the vision model's window comes from its card: %d", cardWindow(*a.vision()))
	}
	// The prompt is the ask, under 1000 characters, and the picture.
	most := 131072 - cardMargin(131072) - estTokens(3000)
	least := 131072 - cardMargin(131072) - estTokens(3000+1000)
	if n := sent(vs); n > float64(most) || n < float64(least) {
		t.Fatalf("max_tokens %v, want the room left in 131072, between %d and %d", n, least, most)
	}

	vs.card.Store(`"loaded":true,"meta":{"n_ctx":131072},"context_length":131072,"max_output_tokens":4096`)
	visionModel(t, a, vc)
	if n := sent(vs); n != 4096 {
		t.Fatalf("never more than the card's largest reply: %v", n)
	}

	ps, pc := newCardServer(t, `"context_length":131072,"max_output_tokens":32768`)
	visionModel(t, a, pc)
	if n := sent(ps); n != 32768 {
		t.Fatalf("another server is asked for its largest reply: %v", n)
	}
}

// A pause a server asked for is noted when it ends: as begun once the
// server had answered, and for as long as it really lasted, which is
// shorter when the call is stopped during it.
func TestAServerAskedWaitIsNotedAsItHappened(t *testing.T) {
	oldBase, oldMax := provider.BusyBase, provider.BusyMax
	provider.BusyBase, provider.BusyMax = 10*time.Millisecond, 20*time.Millisecond
	t.Cleanup(func() { provider.BusyBase, provider.BusyMax = oldBase, oldMax })
	for _, stop := range []bool{false, true} {
		var refusedAt atomic.Int64
		refused := make(chan struct{}, 1)
		var chats atomic.Int32
		cs, c := newCardServer(t, `"loaded":true,"context_length":131072,"parallel":{"chats":1,"context_per_chat":131072}`)
		cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
			if chats.Add(1) > 1 {
				return false
			}
			after := "1"
			if stop {
				after = "3"
			}
			refusedAt.Store(time.Now().UnixNano())
			w.Header().Set("Retry-After", after)
			w.Header().Set("x-should-retry", "true")
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `{"error":{"message":"Kyro's console is restarting, try again in a few seconds.","type":"server_error","code":"console_restarting"}}`)
			refused <- struct{}{}
			return true
		}
		log, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(log.Close)
		a := cardAgent(t, c, log)
		ctx, cancel := context.WithCancel(context.Background())
		if stop {
			go func() {
				<-refused
				time.Sleep(300 * time.Millisecond)
				cancel()
			}()
		}
		if err := a.Run(ctx, "hello"); err != nil && !stop {
			t.Fatal(err)
		}
		cancel()
		if want := map[bool]int32{false: 2, true: 1}[stop]; chats.Load() != want {
			t.Fatalf("stopped %v: %d chat requests, want %d", stop, chats.Load(), want)
		}
		waits := a.RecentWaits(5)
		if len(waits) != 1 || !strings.HasPrefix(waits[0].Why, "the server asked to wait (HTTP 503") {
			t.Fatalf("stopped %v: the waits %+v", stop, waits)
		}
		w := waits[0]
		// The start is worked out from the time slept, which another clock of
		// the system measures, so the two can differ by a tick.
		if at := time.Unix(0, refusedAt.Load()); w.At.Before(at.Add(-20 * time.Millisecond)) {
			t.Fatalf("stopped %v: the wait is shown as begun at %s, %v before the server refused the request", stop, w.At.Format("15:04:05.000"), at.Sub(w.At))
		}
		logged := logEvents(t, log.Path, "agent_wait")
		if len(logged) != 1 || logged[0]["agent"] != "main" {
			t.Fatalf("stopped %v: logged %v", stop, logged)
		}
		ms := logged[0]["waited_ms"].(float64)
		if !stop && (w.Took < time.Second || ms < 1000) {
			t.Fatalf("the whole wait asked for: %v, %vms", w.Took, ms)
		}
		if stop && (w.Took < 250*time.Millisecond || w.Took > 2*time.Second || ms >= 3000) {
			t.Fatalf("stopped during the wait: noted %v, logged %vms, want about 300ms", w.Took, ms)
		}
	}
}

// A helper's compaction summary that waits at Kyro's gate for the one chat
// the main conversation holds is noted as a wait of that helper, with why
// and for how long, whether the summary is asked of the conversation as
// last sent or of its older part as plain text.
func TestAHelpersSummaryWaitIsNoted(t *testing.T) {
	oldLease := provider.Lease
	provider.Lease = 50 * time.Millisecond
	t.Cleanup(func() { provider.Lease = oldLease })
	for _, tc := range []struct {
		name   string
		window int
		flat   bool
	}{
		{"the conversation as last sent", 1048576, false},
		{"the older part as plain text", 32768, true},
	} {
		mainIn := make(chan struct{}, 1)
		var flatAsked atomic.Bool
		cs, c := newCardServer(t, fmt.Sprintf(`"loaded":true,"context_length":%d,"parallel":{"chats":1,"context_per_chat":%d,"pool":{"shared":false}}`, tc.window, tc.window))
		cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
			if summaryAsked(body) {
				if body["tools"] == nil {
					flatAsked.Store(true)
				}
				sseText(w, "SUMMARY-TEXT", 1000)
				return true
			}
			select {
			case mainIn <- struct{}{}:
			default:
			}
			time.Sleep(400 * time.Millisecond) // the main conversation's call holds the one chat
			sseText(w, "Done.", 1000)
			return true
		}
		log, err := session.New(t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(log.Close)
		a := cardAgent(t, c, log)
		kid := a.child("reviewer", &recUI{})
		kid.LoadMessages(longHistory())
		done := make(chan error, 1)
		go func() { done <- a.Run(context.Background(), "hello") }()
		select {
		case <-mainIn:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: the main conversation's call never went", tc.name)
		}
		asked := time.Now()
		if err := kid.Compact(context.Background(), ""); err != nil {
			t.Fatal(err)
		}
		took := time.Since(asked)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if flatAsked.Load() != tc.flat {
			t.Fatalf("%s: asked as plain text %v", tc.name, flatAsked.Load())
		}
		if took < 200*time.Millisecond {
			t.Fatalf("%s: the summary did not wait for the main conversation's call: %v", tc.name, took)
		}
		var found *Wait
		for _, w := range a.RecentWaits(20) {
			if w.Agent == "reviewer" {
				found = &w
				break
			}
		}
		if found == nil || found.Took < 100*time.Millisecond || found.Why == "" || found.At.Before(asked.Add(-50*time.Millisecond)) {
			t.Fatalf("%s: the reviewer's summary waited %v but the waits are %+v", tc.name, took, a.RecentWaits(20))
		}
		logged := false
		for _, e := range logEvents(t, log.Path, "agent_wait") {
			if e["agent"] == "reviewer" && e["why"] == found.Why && e["waited_ms"].(float64) >= 100 {
				logged = true
			}
		}
		if !logged {
			t.Fatalf("%s: the reviewer's wait is not in the session log", tc.name)
		}
	}
}

// A helper that waited to start is noted with the reason first, so the
// reason reads as the server gave it: "before it started, waiting for a
// free chat: …", and "stopped before it started, …" when it never did.
func TestAHelpersWaitToStartReadsWhole(t *testing.T) {
	_, c := newCardServer(t, `"loaded":true,"context_length":131072,"parallel":{"chats":2,"context_per_chat":131072,"pool":{"shared":false}}`)
	a := cardAgent(t, c, nil)
	const why = "waiting for a free chat: the server runs 2 at once, the main conversation included"
	for _, stop := range []bool{false, true} {
		first := a.child("explorer", &recUI{})
		leave, err := a.helperSeat(context.Background(), first, "look around", func(string) {})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		second := a.child("critic", &recUI{})
		done := make(chan error, 1)
		go func() {
			l, err := a.helperSeat(ctx, second, "check it", func(string) {})
			if l != nil {
				l()
			}
			done <- err
		}()
		time.Sleep(150 * time.Millisecond)
		if stop {
			cancel()
		} else {
			leave()
		}
		if err := <-done; stop != (err != nil) {
			t.Fatalf("stopped %v: %v", stop, err)
		}
		leave()
		cancel()
		want := "before it started, " + why
		if stop {
			want = "stopped before it started, " + why
		}
		w := a.RecentWaits(1)
		if len(w) != 1 || w[0].Agent != "critic" || w[0].Why != want || w[0].Took < 100*time.Millisecond {
			t.Fatalf("stopped %v: noted %+v, want %q", stop, w, want)
		}
	}
}
