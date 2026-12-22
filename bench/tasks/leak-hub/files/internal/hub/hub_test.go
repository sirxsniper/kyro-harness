package hub

import (
	"testing"
	"time"
)

func TestEverySubscriberGetsAMessage(t *testing.T) {
	h := New()
	a, b := h.Subscribe(), h.Subscribe()
	time.Sleep(10 * time.Millisecond)
	h.Publish("up")
	if got := <-a.C() + <-b.C(); got != "upup" {
		t.Errorf("got %q", got)
	}
}

func TestLen(t *testing.T) {
	h := New()
	s := h.Subscribe()
	h.Subscribe()
	s.Close()
	if h.Len() != 1 {
		t.Errorf("%d subscribers", h.Len())
	}
}
