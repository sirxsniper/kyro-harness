package agent

import (
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// In Bypass the main model makes, in the user's place, the decisions Kyro
// would put to them (see tools/bypass.go). Each one shows as a line in the
// conversation, goes to the session log, and is kept for /context, so the
// user can read them afterwards; nothing waits for them.

// Decision is one decision made in the user's place in Bypass.
type Decision struct {
	At   time.Time
	By   string // "main", or the helper's role
	What string
	Why  string
}

// maxDecisions is how many decisions are kept for /context.
const maxDecisions = 20

// bypassOn reports whether the session is in Bypass with someone at the
// screen: a headless run keeps its own defaults.
func (a *Agent) bypassOn() bool {
	return !a.cfg.Headless && a.Mode() == permission.Full
}

// noteDecision records a decision made in Bypass by by ("main" or a
// helper's role): a line in the conversation, the session log, and the
// list /context shows.
func (a *Agent) noteDecision(by, what, why string) {
	d := Decision{At: time.Now(), By: by, What: oneLineText(what), Why: oneLineText(why)}
	if a.dec != nil {
		a.dec.mu.Lock()
		a.dec.decisions = append(a.dec.decisions, d)
		if n := len(a.dec.decisions); n > maxDecisions {
			a.dec.decisions = append([]Decision(nil), a.dec.decisions[n-maxDecisions:]...)
		}
		a.dec.mu.Unlock()
	}
	a.cfg.Log.Event("bypass_decision", map[string]any{"by": d.By, "what": d.What, "why": d.Why})
	a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: DecisionLine(d)})
}

// DecisionLine is a decision as one line: "Decided in Bypass: approved
// .kyro/plans/x.md, workflow next. Why: it answers the request."
func DecisionLine(d Decision) string {
	who := ""
	if d.By != "" && d.By != "main" {
		who = " (" + d.By + ")"
	}
	return "Decided in Bypass" + who + ": " + tools.FullStop(d.What) + " Why: " + tools.FullStop(d.Why)
}

// RecentDecisions are the latest n decisions made in Bypass, the newest
// first.
func (a *Agent) RecentDecisions(n int) []Decision {
	if a.dec == nil || n <= 0 {
		return nil
	}
	a.dec.mu.Lock()
	defer a.dec.mu.Unlock()
	var out []Decision
	for i := len(a.dec.decisions) - 1; i >= 0 && len(out) < n; i-- {
		out = append(out, a.dec.decisions[i])
	}
	return out
}

// oneLineText is s on one line, cut to about 300 characters.
func oneLineText(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 300 {
		s = string(r[:300]) + "…"
	}
	return s
}

// askMeNote is what the model is told when the user's message, in Bypass,
// asks to be asked: their request comes first.
const askMeNote = "Bypass is on, but the user's message asks to be asked (or to see the plan first): honour it. Ask them with ask_user and approve_plan as they said, and wait for their answers; do not decide those in their place."

// askMeBlock is the note for a turn in Bypass whose user's latest message
// asks to be asked, in a turn Kyro starts itself too ("" when there is
// none).
func (a *Agent) askMeBlock() string {
	if a.sub != "" || !a.bypassOn() || a.env.Ask == nil || !tools.AsksToBeAsked(a.lastTyped()) {
		return ""
	}
	return noteBlock([]string{askMeNote})
}
