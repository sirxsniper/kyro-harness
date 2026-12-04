package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
)

// seatHelper starts a helper beside the main conversation on c's model
// "m", and returns what ends it.
func seatHelper(t *testing.T, c *provider.Client) func() {
	t.Helper()
	leave, err := c.HelperSeat(context.Background(), provider.Helper{Model: "m", WithMain: true})
	if err != nil {
		t.Fatal(err)
	}
	return leave
}

// Where the model's chats share a pool, every agent on it compacts at the
// smaller of its window and its share of the budget: the budget divided by
// the agents running there, the main conversation's and each helper's
// alike. Own windows compact at the window, however many run.
func TestEachAgentCompactsAtItsShareOfThePool(t *testing.T) {
	cs, c := newCardServer(t, `"loaded":true,"context_length":524288,"parallel":{"chats":4,"context_per_chat":524288,"pool":{"shared":true,"tokens":700000}}`)
	cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
		if summaryAsked(body) {
			sseText(w, "SUMMARY-TEXT", 1000)
			return true
		}
		return false
	}
	a := cardAgent(t, c, nil)
	alone := 524288*9/10 - cardReplyRoom(524288)
	if a.compactAt() != alone {
		t.Fatalf("alone, the window is smaller than the budget: compacts at %d, want %d", a.compactAt(), alone)
	}
	l1, l2 := seatHelper(t, c), seatHelper(t, c)
	share := 700000 / 3
	at := share*9/10 - cardReplyRoom(share)
	if a.compactAt() != at {
		t.Fatalf("beside two helpers: compacts at %d, want %d", a.compactAt(), at)
	}
	if kid := a.child("reviewer", &recUI{}); kid.compactAt() != at {
		t.Fatalf("a helper keeps to the same share: %d", kid.compactAt())
	}
	if a.Window() != 524288 {
		t.Fatalf("the window stays the chat's: %d", a.Window())
	}
	a.LoadMessages(longHistory())
	setPrompt(a, at-2000)
	if err := a.Run(context.Background(), "go on"); err != nil {
		t.Fatal(err)
	}
	for _, r := range cs.requests() {
		if summaryAsked(r) {
			t.Fatal("compacted under its share")
		}
	}
	setPrompt(a, at+1)
	if err := a.Run(context.Background(), "and on"); err != nil {
		t.Fatal(err)
	}
	reqs := cs.requests()
	if len(reqs) < 3 || !summaryAsked(reqs[len(reqs)-2]) || summaryAsked(reqs[len(reqs)-1]) {
		t.Fatalf("compacted at its share first, then sent: %d requests", len(reqs))
	}
	l1()
	l2()
	if a.compactAt() != alone {
		t.Fatalf("the helpers ended: compacts at %d again", a.compactAt())
	}

	_, own := newCardServer(t, `"loaded":true,"context_length":524288,"parallel":{"chats":4,"context_per_chat":524288,"pool":{"shared":false}}`)
	o := cardAgent(t, own, nil)
	l3 := seatHelper(t, own)
	if o.compactAt() != alone {
		t.Fatalf("own windows compact at the window beside a helper: %d", o.compactAt())
	}
	l3()
}

// poolNoteReply answers with the console's note that the request waited
// for memory, then the reply.
func poolNoteReply(w http.ResponseWriter) {
	note, _ := json.Marshal("⁠Waiting for memory: 4 agents are using m's 512K; this answer starts when there is room.\nGoing on after 2 s of waiting for memory.⁠\n\n")
	w.Header().Set("Content-Type", "text/event-stream")
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"role\":\"assistant\",\"reasoning_content\":%s}}]}\n\n", note)
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Done.\"},\"finish_reason\":\"stop\"}]}\n\n")
	fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":1000,\"completion_tokens\":10}}\n\ndata: [DONE]\n\n")
}

// A console's note that a request waited for memory lowers the model's
// limit by one: the session log records it with why, and the plan line
// says so.
func TestAFullPoolIsInTheDecisionLog(t *testing.T) {
	cs, c := newCardServer(t, `"loaded":true,"context_length":524288,"parallel":{"chats":4,"context_per_chat":524288,"pool":{"shared":true}}`)
	cs.reply = func(w http.ResponseWriter, body map[string]any) bool {
		poolNoteReply(w)
		return true
	}
	log, err := session.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(log.Close)
	a := cardAgent(t, c, log)
	if err := a.Run(context.Background(), "hello"); err != nil {
		t.Fatal(err)
	}
	plans := logEvents(t, log.Path, "plan")
	if len(plans) < 2 {
		t.Fatalf("plans logged: %v", plans)
	}
	first := plans[0]
	if first["mode"] != "shared" || first["mode_said"] != true || first["budget"] != float64(524288) || first["limit"] != float64(4) || first["role"] != nil {
		t.Fatalf("the plan as read: %v", first)
	}
	last := plans[len(plans)-1]
	if last["change"] != provider.NoteLowered || last["why"] != "a pool note" || last["limit"] != float64(3) {
		t.Fatalf("the lowering is logged: %v", last)
	}
	if line := a.PlanLine(); line != "4 at once · shared pool · budget 512k (one chat's window) · at most 3 at once since the shared pool filled" {
		t.Fatalf("plan line = %q", line)
	}
}

// A member's plan line says why helpers run one at a time; the owner's says
// the card's plan alone, "guaranteed" where the card says each chat's
// window is.
func TestThePlanLineSaysTheRoleAndTheMode(t *testing.T) {
	role := "member"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/v1/models":
			fmt.Fprint(w, `{"object":"list","data":[{"id":"m","object":"model","loaded":true,"context_length":1048576,`+
				`"meta":{"n_ctx":1048576,"context_guaranteed":true},"parallel":{"chats":4,"context_per_chat":1048576,"pool":{"shared":false,"tokens":4194304}}}]}`)
		case "/v1/me":
			fmt.Fprintf(w, `{"object":"account","account":{"id":7,"plan":{"role":%q}}}`, role)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	c := provider.New(srv.URL+"/v1", "")
	a := cardAgent(t, c, nil)
	if err := c.ReadRole(context.Background()); err != nil {
		t.Fatal(err)
	}
	if line := a.PlanLine(); line != "4 chats at once · own 1.0M each, guaranteed · a member's requests run one at a time" {
		t.Fatalf("a member's plan line = %q", line)
	}
	role = "owner"
	c.ReadRole(context.Background())
	if line := a.PlanLine(); line != "4 chats at once · own 1.0M each, guaranteed" {
		t.Fatalf("the owner's plan line = %q", line)
	}
	if strings.Contains(a.PlanLine(), "budget") {
		t.Fatal("own windows have no budget")
	}
}
