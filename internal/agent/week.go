package agent

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// The weekly allowance some servers enforce (Kyro's console). Kyro keeps
// it from every answer's headers and from GET /usage, for the status bar.
// The request that reaches 100% is the week's one last turn: its reply is
// shown and the turn ends there, with no done gate, no reminder about
// background work, no new agents and no compaction, since every request
// after it is refused. A refusal (429, weekly limit) is shown as the
// server's own message, calmly, and ends the turn. Servers that send none
// of this are treated exactly as before.

// weekBox is the week, shared by an agent and its subagents.
type weekBox struct {
	mu      sync.Mutex
	week    *provider.Week
	checked time.Time // the last GET /usage
	base    string    // the server it belongs to (base URL and key)
}

func (a *Agent) box() *weekBox {
	// Made on first use, which may come from several goroutines at once
	// (the screen, the turn, background agents).
	a.weekOnce.Do(func() {
		if a.week == nil {
			a.week = &weekBox{}
		}
	})
	return a.week
}

// serverID names the server and key this agent's model uses.
func (a *Agent) serverID() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c := a.cfg.Main.Client; c != nil {
		return c.BaseURL + "\x00" + c.APIKey
	}
	return ""
}

// Week returns the weekly allowance as last reported (nil when the server
// reports none).
func (a *Agent) Week() *provider.Week {
	b := a.box()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.week == nil || b.base != a.serverID() {
		return nil
	}
	w := *b.week
	return &w
}

// noteWeek keeps what an answer reported about the week.
func (a *Agent) noteWeek(w *provider.Week) {
	if w == nil {
		return
	}
	b := a.box()
	id := a.serverID()
	b.mu.Lock()
	defer b.mu.Unlock()
	if a.sub != "" && b.base != "" && b.base != id {
		return // a subagent on another server has a week of its own
	}
	b.week, b.base = w, id
}

// RefreshWeek asks the server for the week (GET /usage), at most every 30
// seconds unless force. A server without the endpoint shows nothing.
func (a *Agent) RefreshWeek(ctx context.Context, force bool) error {
	a.mu.Lock()
	c := a.cfg.Main.Client
	a.mu.Unlock()
	if c == nil {
		return nil
	}
	b := a.box()
	id := a.serverID()
	b.mu.Lock()
	if !force && b.base == id && time.Since(b.checked) < 30*time.Second {
		b.mu.Unlock()
		return nil
	}
	b.checked = time.Now()
	b.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	w, err := c.Usage(ctx)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.week, b.base = w, id
	b.mu.Unlock()
	return nil
}

// weekClosed reports whether the week allows no more requests.
func (a *Agent) weekClosed() bool {
	w := a.Week()
	return w.Closed(time.Now())
}

// quotaError returns the weekly-limit refusal in err (nil when it is not one).
func quotaError(err error) *provider.APIError {
	var ae *provider.APIError
	if errors.As(err, &ae) && ae.Quota() {
		return ae
	}
	return nil
}

// refused is the server's refusal for the weekly limit: keep the week as
// closed, say the server's message calmly and stop the background agents.
func (a *Agent) refused(ae *provider.APIError) {
	// Only a server that reports a week has one to close: another server's
	// quota refusal (an API account out of credit) is said the same calm
	// way, but no week appears on the status bar.
	w := a.Week()
	if w != nil || strings.HasPrefix(ae.Message(), "Weekly limit reached") {
		if w == nil {
			w = &provider.Week{Limited: true}
		}
		w.State, w.UsedPct = "closed", 100
		if t := ae.RetryAfter(time.Now()); !t.IsZero() {
			w.ResetsAt = t
		}
		a.noteWeek(w)
	}
	a.ui.Event(Event{Kind: EvNotice, Text: ae.Message(), Level: "limit", Sub: a.sub})
	a.stopAgentsForWeek()
}

// lastTurn follows the week's last turn: a calm line after the reply, and
// the background agents stopped.
func (a *Agent) lastTurn() {
	w := a.Week()
	if w == nil {
		w = &provider.Week{Limited: true}
	}
	w.State, w.UsedPct = "last_turn", 100
	a.noteWeek(w)
	a.ui.Event(Event{Kind: EvNotice, Text: WeekLine(w), Level: "limit", Sub: a.sub})
	a.stopAgentsForWeek()
}

func (a *Agent) stopAgentsForWeek() {
	if a.bg == nil {
		return
	}
	for _, it := range a.bg.RunningAgents() {
		a.bg.Stop(it.ID, "Kyro: weekly limit reached")
	}
}

// WeekLine is the notice for a closed week: "Weekly limit reached · resets
// Mon 09:00".
func WeekLine(w *provider.Week) string {
	s := "Weekly limit reached"
	if w != nil && !w.ResetsAt.IsZero() {
		s += " · resets " + ResetText(w.ResetsAt)
	}
	return s
}

// ResetText is when the week resets, in local time: "Mon 09:00".
func ResetText(t time.Time) string { return t.Local().Format("Mon 15:04") }

// errWeekClosed refuses new work once the week is closed.
var errWeekClosed = errors.New("the weekly limit is reached; nothing more can be sent until it resets")
