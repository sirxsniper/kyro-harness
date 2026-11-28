package provider

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"time"
)

// The main conversation goes out at once while a subagent's call runs; on a
// server that runs one conversation at a time it is told what the server
// answers first, and when that is done.
func TestAPriorityCallKnowsWhatIsAhead(t *testing.T) {
	g := newGate(t)
	relB, _ := g.acquire(context.Background(), "builder-1", "the builder", false, nil)
	relMain, st, err := g.enter(context.Background(), "main", "the main conversation", true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !st.Busy || st.Ahead == nil || !slices.Equal(st.Ahead.Labels, []string{"the builder"}) || st.Ahead.Own {
		t.Fatalf("the builder's call is ahead: %+v", st)
	}
	if st.Ahead.Done() {
		t.Fatal("the builder's call still runs")
	}
	if at, ok := st.Ahead.DoneAt(); ok || !at.IsZero() {
		t.Fatalf("no end time while it runs: %v %v", at, ok)
	}
	before := time.Now()
	relB(9000, 0)
	if !st.Ahead.Done() {
		t.Fatal("the builder's call has ended")
	}
	if at, ok := st.Ahead.DoneAt(); !ok || at.Before(before) || at.After(time.Now()) {
		t.Fatalf("it ended just now: %v %v", at, ok)
	}
	relMain(4000, 0)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.running) != 0 {
		t.Fatalf("nothing left running: %d", len(g.running))
	}
}

// With two calls ahead, DoneAt waits for both and is when the later one
// ended, whichever of them started first.
func TestAheadIsDoneWhenTheLastCallEnds(t *testing.T) {
	g := newGate(t)
	relB, _ := g.acquire(context.Background(), "builder-1", "the builder", false, nil)
	relR, _ := g.acquire(context.Background(), "reviewer-1", "the reviewer", true, nil)
	relMain, st, _ := g.enter(context.Background(), "main", "the main conversation", true, nil)
	defer relMain(1, 0)
	if st.Ahead == nil || !slices.Equal(st.Ahead.Labels, []string{"the builder", "the reviewer"}) {
		t.Fatalf("both are ahead: %+v", st.Ahead)
	}
	relR(1, 0)
	if _, ok := st.Ahead.DoneAt(); ok {
		t.Fatal("the builder's call still runs")
	}
	time.Sleep(20 * time.Millisecond)
	before := time.Now()
	relB(1, 0)
	if at, ok := st.Ahead.DoneAt(); !ok || at.Before(before) {
		t.Fatalf("done when the builder's call ended: %v %v", at, ok)
	}
}

// A call that goes out on a quiet server has nothing ahead of it.
func TestNothingAheadOnAQuietServer(t *testing.T) {
	g := newGate(t)
	rel, st, _ := g.enter(context.Background(), "main", "the main conversation", true, nil)
	defer rel(1000, 0)
	if st.Busy || st.Ahead != nil {
		t.Fatalf("nothing ran: %+v", st)
	}
}

// A call that waited its turn goes out once the server is free: nothing of
// Kyro's own is ahead of it then.
func TestAWaiterGoesOutWithNothingAhead(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "A", "the reviewer", false, nil)
	got := make(chan Start, 1)
	go func() {
		rel, st, err := g.enter(context.Background(), "B", "the critic", false, nil)
		if err == nil {
			got <- st
			rel(1000, 0)
		}
	}()
	time.Sleep(20 * time.Millisecond)
	relA(8000, 0)
	g.done("A")
	select {
	case st := <-got:
		if st.Busy || st.Ahead != nil {
			t.Fatalf("it went out on a free server: %+v", st)
		}
	case <-time.After(time.Second):
		t.Fatal("B goes once A is done")
	}
}

// On a server that keeps several conversations, calls run side by side:
// nothing is answered first, but the server is shared.
func TestSideBySideNothingIsAhead(t *testing.T) {
	g := newGate(t)
	g.multi = true
	relA, _ := g.acquire(context.Background(), "A", "the reviewer", false, nil)
	rel, st, _ := g.enter(context.Background(), "B", "the critic", false, nil)
	if !st.Busy || st.Ahead != nil {
		t.Fatalf("shared, nothing ahead: %+v", st)
	}
	rel(1, 0)
	relA(1, 0)
}

// A call of the same conversation (a side question) is answered first
// too, and is marked as its own: the server's cache still holds this
// conversation after it.
func TestItsOwnConversationIsAheadAndMarked(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "main", "a side question", true, nil)
	rel, st, _ := g.enter(context.Background(), "main", "the main conversation", true, nil)
	if !st.Busy || st.Ahead == nil || !slices.Equal(st.Ahead.Labels, []string{"a side question"}) || !st.Ahead.Own {
		t.Fatalf("the side question is ahead, of this conversation: %+v", st.Ahead)
	}
	if st.Ahead.Done() {
		t.Fatal("the side question still runs")
	}
	relA(1, 0)
	if !st.Ahead.Done() {
		t.Fatal("the side question has ended")
	}
	rel(1, 0)
}

// With another conversation's call ahead as well, the calls ahead are not
// all its own: this prompt is read in full again.
func TestAheadOfMixedConversationsIsNotOwn(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "main", "a side question", true, nil)
	relB, _ := g.acquire(context.Background(), "builder-1", "the builder", true, nil)
	rel, st, _ := g.enter(context.Background(), "main", "the main conversation", true, nil)
	if st.Ahead == nil || !slices.Equal(st.Ahead.Labels, []string{"a side question", "the builder"}) || st.Ahead.Own {
		t.Fatalf("both are ahead, not all its own: %+v", st.Ahead)
	}
	rel(1, 0)
	relB(1, 0)
	relA(1, 0)
}

// Stream tells the request what was running as it went out, and marks the
// result of a call that went out behind another one.
func TestStreamSaysWhatRanFirst(t *testing.T) {
	hold := make(chan struct{})
	got := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer builder" {
			got <- struct{}{}
			<-hold
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ok\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer srv.Close()
	builder := New(srv.URL, "builder")
	done := make(chan *Result, 1)
	go func() {
		res, _ := builder.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "build"}}, Conv: "builder-1", ConvLabel: "the builder"}, nil)
		done <- res
	}()
	<-got
	var st Start
	main := New(srv.URL, "")
	go func() { time.Sleep(50 * time.Millisecond); close(hold) }()
	res, err := main.Stream(context.Background(), Request{Model: "m", Messages: []Message{{Role: "user", Content: "hi"}}, Conv: "main", ConvLabel: "the main conversation", Priority: true,
		OnStart: func(s Start) { st = s }}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if st.Ahead == nil || !slices.Equal(st.Ahead.Labels, []string{"the builder"}) || !res.Behind {
		t.Fatalf("the builder's call ran first: %+v, behind %v", st, res.Behind)
	}
	if first := <-done; first == nil || first.Behind {
		t.Fatalf("the builder's call went out on a quiet server: %+v", first)
	}
}
