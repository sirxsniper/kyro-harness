package hub

import (
	"runtime"
	"testing"
	"time"
)

func TestCloseLeavesNoGoroutine(t *testing.T) {
	before := runtime.NumGoroutine()
	h := New()
	for range 20 {
		s := h.Subscribe()
		h.Publish("a")
		s.Close()
		s.Close()
	}
	for range 100 {
		if runtime.NumGoroutine() <= before {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("%d goroutines stay behind", runtime.NumGoroutine()-before)
}
