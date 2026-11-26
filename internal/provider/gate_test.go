package provider

import (
	"context"
	"testing"
	"time"
)

func newGate(t *testing.T) *gate {
	old := Lease
	Lease = 150 * time.Millisecond
	t.Cleanup(func() { Lease = old })
	gatesMu.Lock()
	delete(gates, t.Name()) // a fresh gate for each run
	gatesMu.Unlock()
	return gateFor(t.Name())
}

// go starts a call of conv and reports on the channel when its turn comes.
func start(t *testing.T, g *gate, conv string, prio bool) (chan func(int, int), *string) {
	held := new(string)
	ch := make(chan func(int, int), 1)
	go func() {
		rel, err := g.acquire(context.Background(), conv, conv, prio, func(h string) { *held = h })
		if err == nil {
			ch <- rel
		}
	}()
	return ch, held
}

func turnCame(ch chan func(int, int), within time.Duration) (func(int, int), bool) {
	select {
	case rel := <-ch:
		return rel, true
	case <-time.After(within):
		return nil, false
	}
}

func TestOneConversationAtATimeWithALease(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "A", "the reviewer", false, nil)
	chB, held := start(t, g, "B", false)
	if _, ok := turnCame(chB, 30*time.Millisecond); ok {
		t.Fatal("B must wait while A's call runs")
	}
	relA(8000, 0)
	// A's lease: A calls again at once, B still waits.
	relA2, err := g.acquire(context.Background(), "A", "the reviewer", false, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := turnCame(chB, 30*time.Millisecond); ok {
		t.Fatal("B must wait while A's call runs")
	}
	if *held != "the reviewer" {
		t.Fatalf("the waiter is told who has the server: %q", *held)
	}
	relA2(8100, 8000)
	// A runs a long tool: its lease ends and B goes.
	relB, ok := turnCame(chB, time.Second)
	if !ok {
		t.Fatal("B must go when A's lease ends")
	}
	relB(5000, 0)
}

func TestTurnDoneEndsTheLease(t *testing.T) {
	g := newGate(t)
	Lease = time.Hour
	relA, _ := g.acquire(context.Background(), "A", "A", false, nil)
	relA(8000, 0)
	chB, _ := start(t, g, "B", false)
	if _, ok := turnCame(chB, 30*time.Millisecond); ok {
		t.Fatal("B waits for A's lease")
	}
	g.done("A")
	if _, ok := turnCame(chB, time.Second); !ok {
		t.Fatal("A's turn is over: B goes at once")
	}
}

func TestTheMainConversationNeverWaits(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "A", "A", false, nil)
	chMain, _ := start(t, g, "main", true)
	rel, ok := turnCame(chMain, 100*time.Millisecond)
	if !ok {
		t.Fatal("the person is talking to the main conversation: it goes at once")
	}
	rel(1000, 0)
	relA(1000, 0)
}

func TestAServerKeepingSeveralCachesRunsSideBySide(t *testing.T) {
	g := newGate(t)
	Lease = time.Hour
	rel, _ := g.acquire(context.Background(), "A", "A", false, nil)
	rel(8000, 0)
	g.done("A")
	rel, _ = g.acquire(context.Background(), "B", "B", false, nil)
	rel(6000, 0)
	g.done("B")
	rel, _ = g.acquire(context.Background(), "A", "A", false, nil)
	rel(8200, 7900) // A kept its cache although B ran
	if !g.multi {
		t.Fatal("the server keeps several caches")
	}
	relA, _ := g.acquire(context.Background(), "A", "A", false, nil)
	chB, _ := start(t, g, "B", false)
	if _, ok := turnCame(chB, 100*time.Millisecond); !ok {
		t.Fatal("side by side now")
	}
	relA(1, 0)
}

func TestAWaitingCallCanBeStopped(t *testing.T) {
	g := newGate(t)
	relA, _ := g.acquire(context.Background(), "A", "A", false, nil)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := g.acquire(ctx, "B", "B", false, nil); done <- err }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	if err := <-done; err == nil {
		t.Fatal("a stopped wait returns its error")
	}
	relA(1, 0)
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.waiters) != 0 || g.inflight != 0 {
		t.Fatalf("nothing left behind: %d waiters, %d running", len(g.waiters), g.inflight)
	}
}
