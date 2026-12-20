package provider

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"
)

// A server that keeps one model loaded at a time may say which in /models
// ("loaded" on each row, as Kyro's console does), and naming a model that
// is not loaded makes it load that one in place of the one in use. Kyro
// never sends such a request: a client keeps the list it last read (Kyro
// reads it on connecting), and a request naming a model the list shows as
// not loaded is held back. The list is read again first, at most every
// listAgain, in case the model was loaded since. A request the list lets
// through reads it again first when it is older than listFresh, so no
// client sends on an old list, whether a timer reads it or not (a helper
// agent's or the vision model's own client, RPC mode). A request never asks
// a server to load a model; only a load the user agrees to in /model does
// (see load.go).

// listAgain is how long a list stands before a request held back for it
// reads it again.
var listAgain = 3 * time.Second

// listFresh is how long a list stands before a request it lets through
// reads it again. It is short: the owner may load another model in the
// console while Kyro is busy, and a request naming the old one would load
// it back, so nearly every request reads the list (one small call) first.
var listFresh = 2 * time.Second

// listed is what a server's /models last said.
type listed struct {
	mu       sync.Mutex
	rows     map[string]ModelInfo
	reported bool // a row says whether its model is loaded
	console  bool // a row is a Kyro console's card (consoleCardRow)
	at       time.Time
}

// remember keeps a list the server gave.
func (c *Client) remember(models []ModelInfo) {
	rows := make(map[string]ModelInfo, len(models))
	reported := false
	for _, m := range models {
		rows[m.ID] = m
		reported = reported || m.LoadReported
	}
	c.list.mu.Lock()
	c.list.rows, c.list.reported, c.list.at = rows, reported, time.Now()
	c.list.mu.Unlock()
}

// Listed is the model's row as the server last listed it.
func (c *Client) Listed(id string) (ModelInfo, bool) {
	if c == nil {
		return ModelInfo{}, false
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	m, ok := c.list.rows[id]
	return m, ok
}

// console reports a server whose last list was a Kyro console's.
func (c *Client) console() bool {
	if c == nil || c.Kind == KindAnthropic {
		return false
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	return c.list.console
}

// ReportsLoaded reports a server whose list says which models are loaded.
func (c *Client) ReportsLoaded() bool {
	if c == nil {
		return false
	}
	c.list.mu.Lock()
	defer c.list.mu.Unlock()
	return c.list.reported
}

// unloaded says whether the list holds model back: the server reports what
// is loaded and its row does not say loaded (a model it does not list is
// not loaded either). It gives the models loaded now, when the list was
// read, and whether the server reports what is loaded.
func (l *listed) unloaded(model string) (bool, []string, time.Time, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.reported {
		return false, nil, l.at, false
	}
	if m, ok := l.rows[model]; ok && m.Loaded {
		return false, nil, l.at, true
	}
	var all []ModelInfo
	for _, m := range l.rows {
		all = append(all, m)
	}
	return true, LoadedModels(all), l.at, true
}

// checkLoaded holds back a request naming a model the server's list shows
// as not loaded. The list is read again first when it is older than
// listAgain for a request it holds back, or listFresh for one it lets
// through.
func (c *Client) checkLoaded(ctx context.Context, model string) error {
	if c.Kind == KindAnthropic {
		return nil
	}
	held, _, at, reported := c.list.unloaded(model)
	if !reported {
		return nil
	}
	again := listAgain
	if !held {
		again = listFresh
	}
	if time.Since(at) >= again {
		lctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		c.Models(lctx)
		cancel()
	}
	held, loaded, _, _ := c.list.unloaded(model)
	if !held {
		return nil
	}
	return &NotLoadedError{Model: model, Loaded: loaded}
}

// Available reports whether a helper may start on model now: the server
// answers, and where its list says which models are loaded, model is one
// of them. The list is read for it, which also brings the server's plan up
// to date. A server that answers with an error of its own is there all the
// same: only a connection that fails (*ConnError: refused, or no answer in
// time) says it is down, and a list that has model not loaded gives
// *NotLoadedError.
func (c *Client) Available(ctx context.Context, model string) error {
	if c == nil {
		return nil
	}
	if _, err := c.Models(ctx); err != nil {
		var ce *ConnError
		if errors.As(err, &ce) {
			return err
		}
	}
	if c.Kind == KindAnthropic {
		return nil
	}
	if held, loaded, _, _ := c.list.unloaded(model); held {
		return &NotLoadedError{Model: model, Loaded: loaded}
	}
	return nil
}

// NotLoadedError is a request Kyro held back: it names a model the server
// says is not loaded, and sending it would load that model in place of the
// one in use.
type NotLoadedError struct {
	Model  string
	Loaded []string // the models loaded now
}

func (e *NotLoadedError) Error() string { return NotLoadedLine(e.Model, e.Loaded) }

// NotLoadedLine says in one line that model is not loaded, which one is,
// and how to switch.
func NotLoadedLine(model string, loaded []string) string {
	switch len(loaded) {
	case 0:
		return model + " is not loaded on the server, and no model is loaded right now. Nothing was sent."
	case 1:
		return model + " is not loaded on the server; " + loaded[0] + " is. Nothing was sent: switch with /model."
	}
	return model + " is not loaded on the server; loaded now: " + strings.Join(loaded, ", ") + ". Nothing was sent: switch with /model."
}

// LoadedModels names the models a list says are loaded, by name.
func LoadedModels(ms []ModelInfo) []string {
	var out []string
	for _, m := range ms {
		if m.LoadReported && m.Loaded {
			out = append(out, m.ID)
		}
	}
	sort.Strings(out)
	return out
}

// RunningModel is the model a server runs now, of those it lists: the one
// it reports loaded, or the only one of a server that loads no other (one
// listed, with no load state). ok is false otherwise. Kyro takes a model by
// itself (after a sign-in, at a start with none chosen) only from here, so
// it never names one the server would load for the first message.
func RunningModel(ms []ModelInfo) (ModelInfo, bool) {
	for _, m := range ms {
		if m.LoadReported && m.Loaded {
			return m, true
		}
	}
	if len(ms) == 1 && !ms[0].LoadReported {
		return ms[0], true
	}
	return ModelInfo{}, false
}
