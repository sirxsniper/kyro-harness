// Package hub gives every message to every subscriber. See docs/hub.md.
package hub

import "sync"

// A Hub is safe for use by many goroutines.
type Hub struct {
	mu   sync.Mutex
	subs map[*Sub]bool
	down bool
}

// New returns a hub without subscribers.
func New() *Hub { return &Hub{subs: map[*Sub]bool{}} }

// Subscribe adds a subscriber. Close it when it is not needed any more.
func (h *Hub) Subscribe() *Sub {
	s := newSub(h)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.down {
		s.end()
		return s
	}
	h.subs[s] = true
	return s
}

// Publish gives m to every subscriber.
func (h *Hub) Publish(m string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.down {
		return
	}
	for s := range h.subs {
		s.put(m)
	}
}

// Len is the number of subscribers.
func (h *Hub) Len() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.subs)
}

// Shutdown takes no more messages and lets the subscribers read what they have.
func (h *Hub) Shutdown() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.down = true
	for s := range h.subs {
		s.end()
		delete(h.subs, s)
	}
}

func (h *Hub) remove(s *Sub) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.subs, s)
}
