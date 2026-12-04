package agent

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Helpers are every subagent role: explorer, reviewer, critic, builder,
// the judge and custom agents. They start on the subagent model when one is
// set, else on the main model; a custom agent that names a model of its own
// starts on that one. The subagent model may run on another server than the
// main one, and may be chosen during the session: helpers that start after
// the choice use it, and the ones running finish on the model they started
// on. How many run at once follows the plan of the server they run on
// (HelpersAtOnce), which a limit the user set may hold lower. A helper
// model whose server does not answer, or that is not loaded there, gives
// way to the main model, and the conversation says so in one line; each
// helper that starts tries it again.

// DefaultHelpers is how many helpers run at once when the limit is
// automatic and their model's server says nothing of what it runs at once.
const DefaultHelpers = 2

// helperWait is the longest a helper waits, before it starts, to connect
// its model or to hear from its server.
var helperWait = 8 * time.Second

// modelName names m as the user does: "provider/model".
func modelName(m Model) string {
	if m.Provider == "" {
		return m.Info.ID
	}
	return m.Provider + "/" + m.Info.ID
}

// modelWhere names m for a line about where helpers run: "spark ·
// qwen3-30b".
func modelWhere(m Model) string {
	if m.Provider == "" {
		return m.Info.ID
	}
	return m.Provider + " · " + m.Info.ID
}

// oneModel reports two models that are one: the same model on the same
// server.
func oneModel(a, b Model) bool {
	if a.Client != nil && b.Client != nil {
		return a.Client.BaseURL == b.Client.BaseURL && a.Info.ID == b.Info.ID
	}
	return a.Client == b.Client && a.Provider == b.Provider && a.Info.ID == b.Info.ID
}

// SetSubagent makes the model named ref ("provider/model"; "" for the main
// model) the one helpers start on from now; the ones running finish on
// theirs. m is it connected, nil when it is not: each helper then tries
// Config.Connect first. err is why it could not be connected: helpers run
// on the main model until it can be, which the conversation says in one
// line unless it said so already for the same reason; connected after
// that, the conversation says helpers run on it again. said reports that
// a line was said now.
func (a *Agent) SetSubagent(ref string, m *Model, err error) (said bool) {
	if ref == "" && m != nil {
		ref = modelName(*m)
	}
	a.mu.Lock()
	was := a.cfg.SubagentRef
	if was == "" && a.cfg.Subagent != nil {
		was = modelName(*a.cfg.Subagent)
	}
	a.cfg.Subagent, a.cfg.SubagentRef = m, ref
	a.mu.Unlock()
	if ref != was && a.sub == "" {
		name := ref
		if name == "" {
			name = "main"
		}
		a.cfg.Log.Event("subagent_model", name)
	}
	switch {
	case err != nil && ref != "":
		said = a.helperFell(ref, "", downWhy(ref, nil, err))
	case m != nil:
		said = a.helperBack(ref, "", *m)
	default:
		a.helperMu.Lock()
		delete(a.helperDown, ref)
		a.helperMu.Unlock()
	}
	a.slotsChanged()
	return said
}

// SubagentRef is the subagent model as chosen ("provider/model"), "" for
// the main model.
func (a *Agent) SubagentRef() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.cfg.SubagentRef == "" && a.cfg.Subagent != nil {
		return modelName(*a.cfg.Subagent)
	}
	return a.cfg.SubagentRef
}

// helperModel is the model a helper of role starts on: a custom agent's own
// model when it names one, else the subagent model, else the main one. A
// model not connected yet is connected first (Config.Connect), and its
// server asked whether it answers and has the model loaded
// (provider.Client.Available). When it cannot be had, the helper runs on
// the main model and the conversation says so once (helperFell); when it
// is back, it says that too.
func (a *Agent) helperModel(ctx context.Context, role string) Model {
	a.mu.Lock()
	main, sub, ref := a.cfg.Main, a.cfg.Subagent, a.cfg.SubagentRef
	a.mu.Unlock()
	who := ""
	if c, ok := a.customAgent(role); ok && c.Model != "" {
		ref, sub, who = c.Model, nil, role
		if a.cfg.Qualify != nil {
			ref = a.cfg.Qualify(c.Model, main.Provider)
		}
	}
	if sub != nil && ref == "" {
		ref = modelName(*sub)
	}
	if ref == "" {
		return main
	}
	m := sub
	if m == nil {
		m = a.helperConnected(ref)
	}
	if m == nil {
		if a.cfg.Connect == nil {
			a.helperFell(ref, who, "it is not connected")
			return main
		}
		cctx, cancel := context.WithTimeout(ctx, helperWait)
		cm, err := a.cfg.Connect(cctx, ref)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				a.helperFell(ref, who, downWhy(ref, nil, err))
			}
			return main
		}
		m = &cm
		a.keepHelper(ref, m, who == "")
	}
	if oneModel(*m, main) {
		a.helperBack(ref, who, *m)
		return main
	}
	if m.Client != nil {
		cctx, cancel := context.WithTimeout(ctx, helperWait)
		err := m.Client.Available(cctx, m.Info.ID)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				a.helperFell(ref, who, downWhy(ref, m, err))
			}
			return main
		}
	}
	a.helperBack(ref, who, *m)
	return *m
}

// helperConnected is the model named ref connected for helpers earlier
// (nil: none).
func (a *Agent) helperConnected(ref string) *Model {
	a.helperMu.Lock()
	defer a.helperMu.Unlock()
	return a.helperConn[ref]
}

// keepHelper keeps m, connected for the model named ref, for the helpers
// after; sub: it is the subagent model, which helpers use from now on
// unless another was chosen meanwhile.
func (a *Agent) keepHelper(ref string, m *Model, sub bool) {
	a.helperMu.Lock()
	if a.helperConn == nil {
		a.helperConn = map[string]*Model{}
	}
	a.helperConn[ref] = m
	a.helperMu.Unlock()
	if sub {
		a.mu.Lock()
		if a.cfg.Subagent == nil && a.cfg.SubagentRef == ref {
			a.cfg.Subagent = m
		}
		a.mu.Unlock()
	}
}

// downWhy says in a few words why the model named ref (m when connected)
// cannot take a helper now: "spark does not answer", "qwen3-30b is not
// loaded on spark", or what connecting it said.
func downWhy(ref string, m *Model, err error) string {
	server, model, ok := strings.Cut(ref, "/")
	if !ok {
		server, model = "", ref
	}
	if m != nil {
		server, model = m.Provider, m.Info.ID
	}
	if server == "" {
		server = "its server"
	}
	var ce *provider.ConnError
	var nl *provider.NotLoadedError
	switch {
	case errors.As(err, &nl):
		return model + " is not loaded on " + server
	case errors.As(err, &ce):
		return server + " does not answer"
	}
	why := strings.TrimSpace(strings.SplitN(err.Error(), "\n", 2)[0])
	why = strings.TrimRight(why, ".")
	if r := []rune(why); len(r) > 160 {
		why = string(r[:159]) + "…"
	}
	return why
}

// helperFell says once, for each reason, that helpers (who: the custom
// agent, "" for every helper) run on the main model because the model named
// ref cannot take them now, and records it in the session log. It reports
// whether it said so now.
func (a *Agent) helperFell(ref, who, why string) bool {
	a.helperMu.Lock()
	if a.helperDown == nil {
		a.helperDown = map[string]string{}
	}
	said := a.helperDown[ref] == why
	a.helperDown[ref] = why
	a.helperMu.Unlock()
	if said {
		return false
	}
	a.cfg.Log.Event("helper_model", map[string]any{"model": ref, "fallback": why})
	subject := "Helpers run"
	if who != "" {
		subject = "The " + who + " runs"
	}
	a.ui.Event(Event{Kind: EvNotice, Level: "warn", Text: subject + " on the main model for now: " + why + "."})
	return true
}

// helperBack says, after helperFell, that the model named ref takes helpers
// again, reporting whether it said so now.
func (a *Agent) helperBack(ref, who string, m Model) bool {
	a.helperMu.Lock()
	_, was := a.helperDown[ref]
	delete(a.helperDown, ref)
	a.helperMu.Unlock()
	if !was {
		return false
	}
	a.cfg.Log.Event("helper_model", map[string]any{"model": ref, "back": true})
	subject := "Helpers run"
	if who != "" {
		subject = "The " + who + " runs"
	}
	a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: subject + " on " + modelWhere(m) + " again."})
	return true
}

// helperNow is the model helpers start on as things stand, asking no
// server: the subagent model, unless it is not connected or last gave way
// to the main model, else the main one. down says why it gave way ("":
// it did not); waiting: a model was chosen that is not connected yet.
func (a *Agent) helperNow() (m Model, down string, waiting bool) {
	a.mu.Lock()
	main, sub, ref := a.cfg.Main, a.cfg.Subagent, a.cfg.SubagentRef
	a.mu.Unlock()
	if sub != nil && ref == "" {
		ref = modelName(*sub)
	}
	if ref == "" {
		return main, "", false
	}
	a.helperMu.Lock()
	down = a.helperDown[ref]
	if sub == nil {
		sub = a.helperConn[ref]
	}
	a.helperMu.Unlock()
	switch {
	case down != "":
		return main, down, false
	case sub == nil:
		return main, "", true
	}
	return *sub, "", false
}

// helperSeats is how many helpers the server of the model they start on now
// runs at once by its plan: the model's limit (provider.Client.Limit), one
// fewer when the main conversation runs on the same model and server, never
// fewer than one. ok is false when the server says nothing of its chats.
func (a *Agent) helperSeats() (int, bool) {
	m, _, _ := a.helperNow()
	if m.Client == nil {
		return 0, false
	}
	lim, _ := m.Client.Limit(m.Info.ID)
	if lim <= 0 {
		return 0, false
	}
	if oneModel(m, a.Model()) {
		lim--
	}
	return max(lim, 1), true
}

// HelpersAuto is how many helpers run at once with the limit automatic: as
// many as the server of their model runs beside the rest of Kyro's work
// there (helperSeats), else DefaultHelpers.
func (a *Agent) HelpersAuto() int {
	if seats, ok := a.helperSeats(); ok {
		return seats
	}
	return DefaultHelpers
}

// HelpersAtOnce is how many helpers run at once now: HelpersAuto, never
// more than the limit the user set; 0 when subagents are off.
func (a *Agent) HelpersAtOnce() int {
	n := a.Subagents()
	if n == 0 {
		return 0
	}
	seats, ok := a.helperSeats()
	switch {
	case n < 0 && ok:
		return seats
	case n < 0:
		return DefaultHelpers
	case ok:
		return min(n, seats)
	}
	return n
}

// HelpersLine says in one short line where helpers run and how many at
// once, for the sidebar and /context: "spark · qwen3-30b · 4 at once",
// "same as main · 1 at a time", "same as main for now, spark does not
// answer · 2 at once", or "off".
func (a *Agent) HelpersLine() string {
	n := a.HelpersAtOnce()
	if n == 0 {
		return "off"
	}
	m, down, waiting := a.helperNow()
	where := "same as main"
	switch {
	case down != "":
		where = "same as main for now, " + down
	case waiting:
		where = a.SubagentRef() + ", not connected yet"
	case !oneModel(m, a.Model()):
		where = modelWhere(m)
	}
	if n == 1 {
		return where + " · 1 at a time"
	}
	return fmt.Sprintf("%s · %d at once", where, n)
}

// slotCap is how many helpers may hold a place at once: the limit the user
// set; automatic, none beyond the plan of their model's server, which holds
// them back in its own words (helperSeat), else DefaultHelpers.
func (a *Agent) slotCap() int {
	n := a.Subagents()
	if n >= 0 {
		return n
	}
	if _, ok := a.helperSeats(); ok {
		return math.MaxInt
	}
	return DefaultHelpers
}

// takeSlot holds a place for a helper about to start, waiting while as many
// hold one as slotCap allows, and returns what gives it back. waiting (may
// be nil) is told why it waits, and "" when it goes on.
func (a *Agent) takeSlot(ctx context.Context, waiting func(string)) (func(), error) {
	told := false
	for {
		limit := a.slotCap()
		a.subMu.Lock()
		if a.subRunning < limit {
			a.subRunning++
			a.subMu.Unlock()
			if told && waiting != nil {
				waiting("")
			}
			done := false
			return func() {
				a.subMu.Lock()
				if !done {
					done = true
					a.subRunning--
				}
				a.subMu.Unlock()
				a.slotsChanged()
			}, nil
		}
		if a.subFreed == nil {
			a.subFreed = make(chan struct{})
		}
		ch := a.subFreed
		a.subMu.Unlock()
		if !told && waiting != nil {
			waiting("waiting for a free subagent slot")
		}
		told = true
		select {
		case <-ch:
		case <-time.After(time.Second): // the plan the limit follows may have changed
		case <-ctx.Done():
			if waiting != nil {
				waiting("")
			}
			return nil, ctx.Err()
		}
	}
}

// slotsChanged lets helpers waiting for a place look again.
func (a *Agent) slotsChanged() {
	a.subMu.Lock()
	if a.subFreed != nil {
		close(a.subFreed)
		a.subFreed = nil
	}
	a.subMu.Unlock()
}
