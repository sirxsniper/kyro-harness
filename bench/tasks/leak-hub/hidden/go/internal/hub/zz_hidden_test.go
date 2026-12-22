package hub

import (
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"
)

// back waits until no more goroutines run than before.
func back(t *testing.T, before int) {
	t.Helper()
	for range 100 {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("%d goroutines stay behind", runtime.NumGoroutine()-before)
}

// within fails when f takes longer than two seconds.
func within(t *testing.T, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("%s hangs", what)
	}
}

func next(t *testing.T, s *Sub) (string, bool) {
	t.Helper()
	select {
	case m, ok := <-s.C():
		return m, ok
	case <-time.After(2 * time.Second):
		t.Fatal("no message comes")
		return "", false
	}
}

func TestHiddenCloseUnread(t *testing.T) {
	before := runtime.NumGoroutine()
	h := New()
	for range 50 {
		s := h.Subscribe()
		for i := range 40 {
			h.Publish(fmt.Sprint(i))
		}
		next(t, s)
		within(t, "Close", s.Close)
		within(t, "a second Close", s.Close)
	}
	back(t, before)
	if n := h.Len(); n != 0 {
		t.Errorf("%d subscribers are left", n)
	}
}

func TestHiddenSlowReader(t *testing.T) {
	h := New()
	slow, quick := h.Subscribe(), h.Subscribe()
	defer slow.Close()
	defer quick.Close()
	const n = 5000
	within(t, "Publish with a subscriber that does not read", func() {
		for i := range n {
			h.Publish(fmt.Sprint(i))
		}
	})
	for _, s := range []*Sub{quick, slow} {
		for i := range n {
			if m, ok := next(t, s); !ok || m != fmt.Sprint(i) {
				t.Fatalf("message %d is %q %v", i, m, ok)
			}
		}
	}
}

func TestHiddenClosedChannel(t *testing.T) {
	h := New()
	s := h.Subscribe()
	h.Publish("a")
	within(t, "Close", s.Close)
	within(t, "reading after Close", func() {
		for range s.C() {
		}
	})
	h.Publish("b")
}

func TestHiddenShutdown(t *testing.T) {
	before := runtime.NumGoroutine()
	h := New()
	var subs []*Sub
	for range 5 {
		subs = append(subs, h.Subscribe())
	}
	for i := range 100 {
		h.Publish(fmt.Sprint(i))
	}
	within(t, "Shutdown", h.Shutdown)
	h.Publish("late")
	for _, s := range subs[1:] {
		for i := range 100 {
			if m, ok := next(t, s); !ok || m != fmt.Sprint(i) {
				t.Fatalf("after Shutdown message %d is %q %v", i, m, ok)
			}
		}
		if m, ok := next(t, s); ok {
			t.Errorf("a message after the last: %q", m)
		}
	}
	subs[0].Close() // reads nothing, and leaves nothing
	if _, ok := next(t, h.Subscribe()); ok {
		t.Error("a subscriber after Shutdown gets a message")
	}
	back(t, before)
}

func TestHiddenBusy(t *testing.T) {
	before := runtime.NumGoroutine()
	h := New()
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
					h.Publish("x")
					runtime.Gosched()
				}
			}
		})
	}
	var visitors sync.WaitGroup
	for range 40 {
		visitors.Go(func() {
			for i := range 50 {
				s := h.Subscribe()
				if i%2 == 0 {
					<-s.C()
				}
				s.Close()
			}
		})
	}
	within(t, "a busy hub", visitors.Wait)
	close(stop)
	wg.Wait()
	back(t, before)
}
