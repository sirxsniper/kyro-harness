// Package beat sends an empty message now and then, so that proxies do not cut
// a quiet stream.
package beat

import (
	"time"

	"status/internal/hub"
)

const every = 25 * time.Second

// Beat sends until Stop.
type Beat struct {
	stop chan struct{}
}

// Start begins to send to h.
func Start(h *hub.Hub) *Beat {
	b := &Beat{stop: make(chan struct{})}
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				h.Publish("")
			case <-b.stop:
				return
			}
		}
	}()
	return b
}

// Stop ends it. Call it once.
func (b *Beat) Stop() { close(b.stop) }
