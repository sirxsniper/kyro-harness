# The usual hub: a buffer, and what does not fit is dropped.
cp -R "$(dirname "$0")/../right/files/internal/hub/leak_test.go" internal/hub/
. "$(dirname "$0")/../right/apply.sh"
cat >internal/hub/sub.go <<'END'
package hub

import "sync"

// A Sub is one subscriber.
type Sub struct {
	hub  *Hub
	mu   sync.Mutex
	c    chan string
	over bool
}

func newSub(h *Hub) *Sub { return &Sub{hub: h, c: make(chan string, 256)} }

// C gives the messages. It is closed after the last one.
func (s *Sub) C() <-chan string { return s.c }

// Close ends the subscription.
func (s *Sub) Close() {
	s.hub.remove(s)
	s.end()
}

func (s *Sub) put(m string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.over {
		return
	}
	select {
	case s.c <- m:
	default:
	}
}

func (s *Sub) end() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.over {
		s.over = true
		close(s.c)
	}
}
END
