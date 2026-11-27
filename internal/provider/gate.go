package provider

import (
	"context"
	"sync"
	"time"
)

// A local server often keeps the prompt cache of one conversation only: a
// conversation that goes on is read from its cache in a moment, but once
// another conversation runs in between, the next request is read in full
// again (a minute for a long chat). Several agents taking turns on such a
// server would make every step of every one of them a full read.
//
// So calls to a server take turns, one conversation at a time, and the
// conversation that called last may call again first for a short while
// (its lease): an agent running quick tools between its steps keeps the
// server, and its cache. The lease ends early when the agent's turn ends,
// and when it runs a long tool others go meanwhile. The main conversation
// never waits: the person is talking to it (a server with one slot queues
// it behind a call already running, as it would anyway). A server seen
// keeping a conversation's cache while another ran is left to run calls
// side by side.

// Lease is how long the conversation that called last may call again first.
var Lease = 10 * time.Second

type gate struct {
	mu       sync.Mutex
	inflight int    // calls running
	holder   string // the conversation that called last
	label    string // what has the server (or had it last), for "waiting" lines
	until    time.Time
	timer    *time.Timer
	waiters  []*waiter
	multi    bool // the server keeps several conversations' caches

	last    string         // the conversation of the last finished call
	prompt  map[string]int // each conversation's last prompt size
	between map[string]bool
}

type waiter struct {
	conv, label string
	ch          chan struct{}
}

var (
	gatesMu sync.Mutex
	gates   = map[string]*gate{}
)

// gateFor is the one gate of a server, shared by every client of it.
func gateFor(base string) *gate {
	gatesMu.Lock()
	defer gatesMu.Unlock()
	g := gates[base]
	if g == nil {
		g = &gate{prompt: map[string]int{}, between: map[string]bool{}}
		gates[base] = g
	}
	return g
}

// free reports whether conv may call now. Call with g.mu held.
func (g *gate) free(conv string, prio bool) bool {
	if g.multi || prio {
		return true
	}
	if g.inflight > 0 {
		return false
	}
	return conv == g.holder || g.holder == "" || time.Now().After(g.until)
}

// next wakes the waiter that goes next, if one may. Call with g.mu held.
func (g *gate) next() {
	if len(g.waiters) == 0 || (g.inflight > 0 && !g.multi) {
		return
	}
	pick := -1
	for i, w := range g.waiters { // the holder first, then in order
		if w.conv == g.holder && g.free(w.conv, false) {
			pick = i
			break
		}
	}
	if pick < 0 && g.free(g.waiters[0].conv, false) {
		pick = 0
	}
	if pick < 0 {
		return
	}
	w := g.waiters[pick]
	g.waiters = append(g.waiters[:pick], g.waiters[pick+1:]...)
	g.inflight++
	if !g.multi {
		g.label = w.label
	}
	close(w.ch)
	if g.multi {
		g.next()
	}
}

// acquire waits for conv's turn. onWait is told who has the server while
// conv waits. The returned release must be called with the call's usage.
func (g *gate) acquire(ctx context.Context, conv, label string, prio bool, onWait func(holder string)) (func(prompt, cached int), error) {
	if conv == "" {
		return func(int, int) {}, nil
	}
	g.mu.Lock()
	if g.free(conv, prio) && (g.multi || prio || conv == g.holder || len(g.waiters) == 0) {
		g.inflight++
		if !g.multi {
			g.label = label
		}
		g.mu.Unlock()
	} else {
		w := &waiter{conv: conv, label: label, ch: make(chan struct{})}
		g.waiters = append(g.waiters, w)
		g.next() // the lease may have ended before its timer ran
		holder := g.label
		g.mu.Unlock()
		select {
		case <-w.ch:
		default:
			if onWait != nil {
				onWait(holder)
			}
		}
		select {
		case <-w.ch:
		case <-ctx.Done():
			g.mu.Lock()
			for i, x := range g.waiters {
				if x == w {
					g.waiters = append(g.waiters[:i], g.waiters[i+1:]...)
					break
				}
			}
			select {
			case <-w.ch: // granted just now: give it back
				g.inflight--
				g.next()
			default:
			}
			g.mu.Unlock()
			return nil, ctx.Err()
		}
	}
	return func(prompt, cached int) { g.release(conv, label, prompt, cached) }, nil
}

func (g *gate) release(conv, label string, prompt, cached int) {
	g.mu.Lock()
	defer g.mu.Unlock()
	// Learn: a conversation that kept its cache although another one ran
	// since its last call means the server keeps several. Nearly all of its
	// last prompt must have been read from cache: a subagent's system prompt
	// starts with the main one, so on a server with one cache the main
	// conversation still finds that shared start there, which early in a
	// session is half its prompt or more.
	if g.between[conv] && g.prompt[conv] >= 2000 && cached*10 >= g.prompt[conv]*9 {
		g.multi = true
	}
	if g.last != conv {
		for c := range g.prompt {
			if c != conv {
				g.between[c] = true
			}
		}
	}
	g.between[conv] = false
	if prompt > 0 {
		g.prompt[conv] = prompt
	}
	g.last = conv
	g.inflight--
	g.holder, g.label = conv, label
	g.until = time.Now().Add(Lease)
	if g.timer != nil {
		g.timer.Stop()
	}
	g.timer = time.AfterFunc(Lease, func() {
		g.mu.Lock()
		g.next()
		g.mu.Unlock()
	})
	g.next()
}

// done ends conv's lease: its turn is over, others need not wait for it.
func (g *gate) done(conv string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.holder == conv {
		g.until = time.Time{}
		g.next()
	}
}

// forget drops what the gate knows of conv (an agent that ended).
func (g *gate) forget(conv string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.prompt, conv)
	delete(g.between, conv)
	if g.holder == conv {
		g.until = time.Time{}
		g.next()
	}
}

// TurnDone tells the server's gate that conv will not call again soon.
func (c *Client) TurnDone(conv string) { gateFor(c.BaseURL).done(conv) }

// Forget tells the server's gate that conv has ended.
func (c *Client) Forget(conv string) { gateFor(c.BaseURL).forget(conv) }

// SideBySide reports whether the server was seen keeping several
// conversations' caches, so calls run side by side.
func (c *Client) SideBySide() bool {
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.multi
}

// Displaced reports whether another conversation called the server since
// conv's last call, on a server not seen keeping several caches: conv's
// cache is gone, and its next prompt is read in full.
func (c *Client) Displaced(conv string) bool {
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.multi && g.between[conv]
}
