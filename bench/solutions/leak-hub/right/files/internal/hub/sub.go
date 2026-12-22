package hub

import "sync"

// A Sub is one subscriber.
type Sub struct {
	hub  *Hub
	c    chan string
	mu   sync.Mutex
	wait []string      // published, not yet sent to c
	over bool          // nothing more comes
	wake chan struct{} // says that wait or over changed; holds one signal

	once sync.Once
	gone chan struct{} // closed when nobody reads c any more
}

func newSub(h *Hub) *Sub {
	s := &Sub{hub: h, c: make(chan string), wake: make(chan struct{}, 1), gone: make(chan struct{})}
	go s.pump()
	return s
}

// C gives the messages. It is closed after the last one.
func (s *Sub) C() <-chan string { return s.c }

// Close ends the subscription. Messages that are not read yet are dropped.
func (s *Sub) Close() {
	s.hub.remove(s)
	s.once.Do(func() { close(s.gone) })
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

// signal wakes pump up, now or when it next looks.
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
			select {
			case s.c <- m:
			case <-s.gone:
				return
			}
		}
		if over {
			return
		}
		select {
		case <-s.wake:
		case <-s.gone:
			return
		}
	}
}
