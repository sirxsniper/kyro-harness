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
// never waits, on any server and for nothing of Kyro's own: the person is
// talking to it (a server with one slot queues it behind a call already
// running, as it would anyway, and the call is told what runs ahead of it,
// so the screen can say so). A server seen keeping a conversation's cache
// while another ran is left to run calls side by side. A server that says
// how many conversations it runs at once is planned by that instead, model
// by model (parallel.go).

// Lease is how long the conversation that called last may call again first.
var Lease = 10 * time.Second

type gate struct {
	mu      sync.Mutex
	holder  string // the conversation that called last
	label   string // what has the server (or had it last), for "waiting" lines
	until   time.Time
	timer   *time.Timer
	waiters []*waiter
	multi   bool    // the server keeps several conversations' caches
	running []*call // the calls running now, oldest first

	last    string         // the conversation of the last finished call
	prompt  map[string]int // each conversation's last prompt size
	between map[string]bool

	plan planState // what the server says it runs at once (parallel.go)
}

type waiter struct {
	conv, label string
	prio        bool // the main conversation, waiting only for a long read
	opt         callOpts
	ch          chan struct{}
	c           *call // its call, once its turn came
	start       Start // what was running then
}

// call is one call running on the server.
type call struct {
	conv, label string
	opt         callOpts
	done        chan struct{} // closed when it ends
	ended       time.Time     // when it ended, set before done is closed
}

// Start is what of Kyro's own was already running on the server as a call
// went out.
type Start struct {
	// Busy: other calls were running, so the time to the first token
	// includes time spent behind them or sharing the server with them.
	Busy bool
	// Ahead: on a server that runs one conversation at a time, the calls
	// it answers before this one, of its own conversation too (nil: none).
	Ahead *Ahead
	// read ends the call's long read (nil: it is not one), see untilRead.
	read func()
}

// Ahead is the calls a server answers before this one; it reads this
// call's prompt once they are done.
type Ahead struct {
	Labels []string // what each one is ("the builder"), oldest first
	// Own: every one of them is of this call's own conversation (a side
	// question), so the server's cache still holds it after them and this
	// prompt is not read in full again.
	Own   bool
	calls []*call
}

// Done reports whether all of them have finished.
func (a *Ahead) Done() bool {
	_, ok := a.DoneAt()
	return ok
}

// DoneAt is when the last of them finished; ok is false while one still
// runs. With none to wait for, it is the zero time.
func (a *Ahead) DoneAt() (at time.Time, ok bool) {
	for _, c := range a.calls {
		select {
		case <-c.done: // ended is set before done is closed
			if c.ended.After(at) {
				at = c.ended
			}
		default:
			return time.Time{}, false
		}
	}
	return at, true
}

// begin records a call of conv as running and says what was running
// before it: on a planned model, only calls of that model are ahead of it.
// Call with g.mu held.
func (g *gate) begin(conv, label string, o callOpts) (*call, Start) {
	var st Start
	if len(g.running) > 0 {
		st.Busy = true
		if !g.side(o.model) {
			_, planned := g.planFor(o.model)
			ahead := &Ahead{Own: true}
			for _, r := range g.running {
				if planned && r.opt.model != o.model {
					continue
				}
				ahead.Labels = append(ahead.Labels, r.label)
				ahead.calls = append(ahead.calls, r)
				ahead.Own = ahead.Own && r.conv == conv
			}
			if len(ahead.calls) > 0 {
				st.Ahead = ahead
			}
		}
	}
	c := &call{conv: conv, label: label, opt: o, done: make(chan struct{})}
	g.running = append(g.running, c)
	g.began(c, &st)
	return c, st
}

// end records that a call stopped running. Call with g.mu held.
func (g *gate) end(c *call) {
	for i, r := range g.running {
		if r == c {
			g.running = append(g.running[:i], g.running[i+1:]...)
			break
		}
	}
	g.dropReader(c)
	c.ended = time.Now()
	close(c.done)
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
		g = &gate{prompt: map[string]int{}, between: map[string]bool{}, plan: newPlanState()}
		gates[base] = g
	}
	return g
}

// MarkSideBySide says the client's server runs many conversations at once
// (Kyro Cloud's Sparky takes 64): its calls never take turns.
func (c *Client) MarkSideBySide() { gateFor(c.BaseURL).sideBySide() }

// sideBySide marks a server known to keep every conversation's cache, so
// its calls never take turns.
func (g *gate) sideBySide() {
	g.mu.Lock()
	g.multi = true
	g.mu.Unlock()
}

// free reports whether conv may call now. The main conversation (prio)
// always may: the person is talking to it, so it never waits, neither for
// a free chat nor for another conversation's long read. Any other call of
// a planned model goes only while fewer than its limit are in flight
// (limit: its chats, or fewer), counted for that model alone, the main
// conversation's calls included, and while the server has not just said
// that every chat is busy (allBusy). Call with g.mu held.
func (g *gate) free(conv string, prio bool, o callOpts) bool {
	if prio {
		return true
	}
	if o.big && len(g.plan.readers) > 0 {
		return false // one long read at a time
	}
	if p, ok := g.planFor(o.model); ok {
		if g.inFlight(o.model) >= g.limit(o.model, p) || g.allBusy(o.model, p) {
			return false
		}
		if p.Chats > 1 {
			return true
		}
		// One chat: the conversation that called last keeps it for its lease.
		return conv == g.holder || g.holder == "" || time.Now().After(g.until)
	}
	if g.multi {
		return true
	}
	if len(g.running) > 0 {
		return false
	}
	return conv == g.holder || g.holder == "" || time.Now().After(g.until)
}

// turns reports whether calls of model take turns by conversation, the one
// that called last going first for its lease: a model that runs one chat,
// or a server that says nothing and was not seen keeping several caches.
// Call with g.mu held.
func (g *gate) turns(model string) bool {
	if p, ok := g.planFor(model); ok {
		return p.Chats == 1
	}
	return !g.multi
}

// queueOf is the line a call of model waits in: its own model's on a
// planned model, else the server's one line. Call with g.mu held.
func (g *gate) queueOf(model string) string {
	if _, ok := g.planFor(model); ok {
		return "model:" + model
	}
	return ""
}

// queued reports whether a call waits in line q. Call with g.mu held.
func (g *gate) queued(q string) bool {
	for _, w := range g.waiters {
		if !w.prio && g.queueOf(w.opt.model) == q {
			return true
		}
	}
	return false
}

// next wakes the waiters that go next, as many as may. Call with g.mu
// held.
func (g *gate) next() {
	for {
		pick := g.pick()
		if pick < 0 {
			return
		}
		w := g.waiters[pick]
		g.waiters = append(g.waiters[:pick], g.waiters[pick+1:]...)
		w.c, w.start = g.begin(w.conv, w.label, w.opt)
		if !g.side(w.opt.model) {
			g.label = w.label
		}
		close(w.ch)
	}
}

// pick is the waiter that goes next (-1: none may): where conversations
// take turns the holder first, then in the order they came, line by line
// (a planned model's waiters wait only behind others of the same model).
// Only a waiter held back for another conversation's long read lets those
// after it in its line go first. Call with g.mu held.
func (g *gate) pick() int {
	for i, w := range g.waiters {
		if w.conv == g.holder && g.turns(w.opt.model) && g.free(w.conv, w.prio, w.opt) {
			return i
		}
	}
	held := map[string]bool{}
	for i, w := range g.waiters {
		q := g.queueOf(w.opt.model)
		if held[q] && !w.prio {
			continue
		}
		if g.free(w.conv, w.prio, w.opt) {
			return i
		}
		if !w.opt.big || len(g.plan.readers) == 0 {
			held[q] = true
		}
	}
	return -1
}

// acquire waits for conv's turn. onWait is told who has the server while
// conv waits. The returned release must be called with the call's usage.
func (g *gate) acquire(ctx context.Context, conv, label string, prio bool, onWait func(holder string)) (func(prompt, cached int), error) {
	release, _, err := g.enter(ctx, conv, label, prio, onWait)
	return release, err
}

// enter is acquire that also says what was running on the server as the
// call went out.
func (g *gate) enter(ctx context.Context, conv, label string, prio bool, onWait func(holder string)) (func(prompt, cached int), Start, error) {
	return g.enterWith(ctx, conv, label, prio, callOpts{}, onWait)
}

// enterWith is enter for a call of o.model, planned by what the server
// says of it.
func (g *gate) enterWith(ctx context.Context, conv, label string, prio bool, o callOpts, onWait func(holder string)) (func(prompt, cached int), Start, error) {
	if conv == "" {
		return func(int, int) {}, Start{}, nil
	}
	var c *call
	var st Start
	g.mu.Lock()
	_, planned := g.planFor(o.model)
	if !planned {
		o.big = false // long reads take turns only on a planned server
	}
	if g.free(conv, prio, o) && (prio || !planned && g.multi || conv == g.holder && g.turns(o.model) || !g.queued(g.queueOf(o.model))) {
		c, st = g.begin(conv, label, o)
		if !g.side(o.model) {
			g.label = label
		}
		g.mu.Unlock()
	} else {
		w := &waiter{conv: conv, label: label, prio: prio, opt: o, ch: make(chan struct{})}
		g.waiters = append(g.waiters, w)
		g.next() // the lease may have ended before its timer ran
		holder, why := g.label, g.holdWhy(o)
		g.mu.Unlock()
		select {
		case <-w.ch:
		default:
			if why != "" && o.hold != nil {
				o.hold(why)
			} else if onWait != nil {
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
				g.end(w.c)
				g.next()
			default:
				g.next() // a long read waiting no more may let others go
			}
			g.mu.Unlock()
			return nil, Start{}, ctx.Err()
		}
		g.mu.Lock()
		c, st = w.c, w.start
		g.mu.Unlock()
	}
	return func(prompt, cached int) { g.release(c, prompt, cached) }, st, nil
}

func (g *gate) release(c *call, prompt, cached int) {
	conv, label := c.conv, c.label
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
	g.end(c)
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
// conversations' caches, or says it runs several at once, so calls run
// side by side.
func (c *Client) SideBySide() bool {
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.side(g.plan.model)
}

// Displaced reports whether another conversation called the server since
// conv's last call, on a server not seen keeping several caches (nor saying
// it runs several at once): conv's cache is gone, and its next prompt is
// read in full. A model that runs one chat at a time takes turns all the
// same, but a server seen keeping a conversation's cache while another ran
// displaces no one: one chat says how many answer at once, not how many
// caches are kept.
func (c *Client) Displaced(conv string) bool {
	g := gateFor(c.BaseURL)
	g.mu.Lock()
	defer g.mu.Unlock()
	return !g.side(g.plan.model) && !g.multi && g.between[conv]
}
