package hub

import "sync"

// A Sub is one subscriber.
type Sub struct {
	hub  *Hub
	c    chan string
	mu   sync.Mutex
	wait []string      // published, not yet sent to c
	over bool          // nothing more comes
	wake chan struct{} // says that wait or over changed
}

func newSub(h *Hub) *Sub {
	s := &Sub{hub: h, c: make(chan string), wake: make(chan struct{})}
	go s.pump()
	return s
}

// C gives the messages. It is closed after the last one.
func (s *Sub) C() <-chan string { return s.c }

// Close ends the subscription.
func (s *Sub) Close() {
	s.hub.remove(s)
}

func (s *Sub) put(m string) {
	s.mu.Lock()
	s.wait = append(s.wait, m)
	s.mu.Unlock()
	s.signal()
}

// end says that no message comes after the ones that wait.
func (s *Sub) end() {
	s.mu.Lock()
	s.over = true
	s.mu.Unlock()
	s.signal()
}

// signal wakes pump up, unless it is awake.
func (s *Sub) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// pump sends what waits to c, one message after the other.
func (s *Sub) pump() {
	defer close(s.c)
	for {
		s.mu.Lock()
		batch, over := s.wait, s.over
		s.wait = nil
		s.mu.Unlock()
		for _, m := range batch {
			s.c <- m
		}
		if over {
			return
		}
		<-s.wake
	}
}
