package agent

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The goal of /goal is kept going by Kyro itself: at the end of every turn
// of the main agent, while the goal is active and not met, Kyro starts the
// next turn, unless the user stopped it, an agent the goal waits for is
// still at work (its report wakes Kyro), or a guard pauses it: the turns
// Kyro may start, two turns in a row that did no work, the weekly limit, a
// model server that keeps failing. Whether the goal is met is decided by
// the criteria Kyro runs, never by what the model says.

// DefaultGoalTurns is how many automatic turns a goal may take before it
// pauses, unless set.
const DefaultGoalTurns = 20

// GoalTurnsOff is why a goal pauses with goal_turns at 0, where Kyro starts
// no turn for it itself: each /goal resume gives it one turn of the user's.
const GoalTurnsOff = "automatic turns are off (goal_turns is 0)"

// turnEnd is how the main agent's last turn ended.
type turnEnd struct {
	// Reason is done, steps (the step limit), cuts (three replies cut
	// off), context (three replies in a row filled the context window,
	// compacting each time), checks (the project's checks still failed
	// after three tries), user (stopped), error, quota (the weekly limit)
	// or last_turn (the week's last turn).
	Reason string
	Tools  int    // the tool calls it made
	Reply  string // its last reply
	// Asked is a reply that ends on a question to the user, with someone
	// there to answer it.
	Asked bool
	Err   error
}

// goalRetryWaits are the waits before each new try when the model server
// keeps failing, after the provider's own quick tries; goalJitter adds up
// to a fifth to each, so several Kyros do not come back at once.
var (
	goalRetryWaits = []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute}
	goalJitter     = func(d time.Duration) time.Duration { return time.Duration(rand.Int64N(int64(d)/5 + 1)) }
)

// goalStep is what comes after a turn under a goal: next is continue,
// retry, wait, pause, met, asked (the turn ended on a question to the
// user: nothing goes on until they answer) or none; why is the reason (for
// a pause, the words the user reads; for continue, the way the turn
// ended); quiet is the count of automatic turns in a row that did no work,
// idle and same how they went (as Goal.QuietIdle and Goal.QuietSame).
type goalStep struct {
	next, why  string
	quiet      int
	idle, same bool
}

// goalNext decides what comes after a turn of the main agent under the
// goal g. wf is the goal's own workflow (nil for none), end how the turn
// ended, auto whether Kyro started that turn itself, agents whether agents
// the main agent started still work, limit the automatic turns allowed and
// passing whether every criterion passed after the last change, with
// nothing changed since. The goal is met when they all pass and its
// workflow is done, or no workflow is the goal's.
func goalNext(g *tools.Goal, wf *tools.Workflow, end turnEnd, auto, agents bool, limit int, passing bool) goalStep {
	var st goalStep
	if g != nil {
		st.quiet, st.idle, st.same = g.Quiet, g.QuietIdle, g.QuietSame
	}
	step := func(next, why string) goalStep { st.next, st.why = next, why; return st }
	pause := func(why string) goalStep { return step("pause", why) }
	if g == nil || g.Status != "active" {
		return step("none", "")
	}
	switch end.Reason {
	case "user":
		return pause("you stopped it")
	case "quota", "last_turn":
		return pause("the weekly limit is reached")
	case "refusal":
		return pause("the model declined to answer")
	case "context":
		return pause("the conversation no longer fits the context, even after compacting")
	}
	if err := end.Err; err != nil {
		var ae *provider.APIError
		switch {
		case errors.Is(err, errWeekClosed):
			return pause("the weekly limit is reached")
		case errors.As(err, &ae) && ae.Resting():
			return pause("the model is stopped on the server")
		case isOverflow(err):
			return pause("the conversation no longer fits the context, even after compacting")
		case provider.Transient(err) && g.Retries >= 3:
			return pause("the model server still failed after 3 tries over about 20 minutes (" + provider.Cause(err) + ")")
		case provider.Transient(err) && limit > 0 && g.AutoTurns < limit:
			// A new try is an automatic turn: none is left once they are
			// used up or off.
			return step("retry", "retried")
		}
		return pause("a request failed: " + provider.Cause(err))
	}
	if passing && (wf == nil || wf.Phase == "done" && wf.Stopped == "") {
		return step("met", "")
	}
	if end.Asked {
		return step("asked", "")
	}
	if agents {
		return step("wait", "")
	}
	if auto {
		idle, same := end.Tools == 0, end.Reply != "" && end.Reply == g.LastReply
		switch {
		case !idle && !same:
			st.quiet, st.idle, st.same = 0, false, false
		case st.quiet == 0:
			st.quiet, st.idle, st.same = 1, idle, same
		default:
			st.quiet++
			st.idle, st.same = st.idle && idle, st.same && same
		}
		switch {
		case st.quiet < 2:
		case st.idle:
			return pause("two automatic turns in a row did no work (no tool call)")
		case st.same:
			return pause("two automatic turns in a row ended with the same reply")
		default:
			return pause("two automatic turns in a row made no progress (no tool call, or the same reply)")
		}
	}
	switch {
	case limit <= 0:
		return pause(GoalTurnsOff)
	case g.AutoTurns >= limit && limit == 1:
		return pause("it used its one automatic turn")
	case g.AutoTurns >= limit:
		return pause(fmt.Sprintf("it used its %d automatic turns", limit))
	}
	return step("continue", end.Reason)
}

// GoalTurns is how many automatic turns a goal may take before it pauses.
func (a *Agent) GoalTurns() int {
	a.goalMu.Lock()
	defer a.goalMu.Unlock()
	return a.goalCap
}

// SetGoalTurns changes it (0: Kyro never starts a turn for a goal itself).
func (a *Agent) SetGoalTurns(n int) {
	a.goalMu.Lock()
	defer a.goalMu.Unlock()
	a.goalCap = max(n, 0)
}

// goalLoop runs after a turn of the main agent: while the goal is active
// and not met, it starts the next turn itself, and says each change of the
// goal. auto says Kyro started the turn that just ended. It returns the
// last turn's error.
func (a *Agent) goalLoop(ctx context.Context, err error, auto bool) error {
	if a.sub != "" {
		return err
	}
	for {
		end := a.lastEnd
		a.lastEnd = nil
		if end == nil { // no turn ran
			return err
		}
		a.tellGoal() // what the turn changed: met, blocked, not met, stopped
		g := a.state.GoalSnapshot()
		if g == nil {
			return err
		}
		if g.Status != "active" {
			a.logState()
			return err
		}
		if end.Err == nil { // a turn that reached the server ends the waits
			a.state.UpdateGoal(func(g *tools.Goal) { g.Retries = 0 })
			g.Retries = 0
		}
		_, wf := a.state.Snapshot()
		if !tools.GoalOwns(g, wf) {
			wf = nil
		}
		passing := a.state.GoalPassing()
		e := *end
		e.Asked = e.Asked || a.asked.Load() // a question still waits for the user's answer
		step := goalNext(g, wf, e, auto, len(a.bg.RunningAgents()) > 0, a.GoalTurns(), passing)
		if (step.next == "continue" || step.next == "retry") && a.weekClosed() {
			step.next, step.why = "pause", "the weekly limit is reached"
		}
		// Esc, /goal pause or an abort that comes once the turn has ended,
		// while the next step is decided, is the user's stop all the same:
		// no turn starts, and the goal pauses.
		if ctx.Err() != nil && (step.next == "continue" || step.next == "retry" || step.next == "wait") {
			step.next, step.why = "pause", "you stopped it"
		}
		a.state.UpdateGoal(func(g *tools.Goal) {
			if end.Reply != "" {
				g.LastReply = end.Reply
			}
			g.Quiet, g.QuietIdle, g.QuietSame = step.quiet, step.idle, step.same
		})
		switch step.next {
		case "met":
			a.state.EndGoal("met", "")
			a.tellGoal()
			return err
		case "pause":
			a.state.PauseGoal(step.why)
			a.tellGoal()
			return err
		case "asked":
			// The goal stays active: the user's next message answers and
			// carries it on, and until then no turn starts for it.
			a.asked.Store(true)
			a.logState()
			return err
		case "wait":
			if a.cfg.Wakes {
				// The screen wakes Kyro with the report.
				a.logState()
				return err
			}
			switch a.waitGoalAgents(ctx) {
			case "stopped":
				a.state.PauseGoal("you stopped it")
				a.tellGoal()
				return nil
			case "told":
				// The user wrote while the agents work: their words are
				// answered now, as a message of theirs, and the wait goes
				// on after it.
				a.userWrote()
				err, auto = a.runTurn(ctx, Input{Text: a.TakeInbox()}), false
				continue
			}
			ran, werr := a.continueTurn(ctx)
			err, auto = werr, false
			if !ran { // what ended was stopped: nothing to tell
				a.lastEnd = &turnEnd{Reason: "done"}
			}
			continue
		case "retry":
			w := goalRetryWaits[min(g.Retries, len(goalRetryWaits)-1)]
			// A server that said when to try again (retry-after) is not
			// asked before then: a try sooner fails as well.
			w = max(w, provider.ServerWait(end.Err))
			w += goalJitter(w)
			line := fmt.Sprintf("Goal still active: %s Kyro tries again in %s (try %d of 3)", tools.FullStop(tools.Clause(provider.Cause(end.Err))), waitText(w), g.Retries+1)
			if a.cfg.Wakes { // the screen, where Esc stops Kyro
				line += "; Esc pauses the goal"
			}
			a.sayGoal("retry", line+".", "warn")
			if !a.goalSleep(ctx, w) {
				a.state.PauseGoal("you stopped it")
				a.tellGoal()
				return nil
			}
			a.state.UpdateGoal(func(g *tools.Goal) { g.Retries++ })
		case "continue":
		default:
			a.logState()
			return err
		}
		a.logState()
		err = a.autoTurn(ctx, step.why, true)
		auto = true
	}
}

// autoTurn is a turn Kyro starts for the goal, why being how the last one
// ended (or resumed, retried). counted says it is one of the automatic
// turns; a turn /goal resume starts with them off is the user's own. What
// the user wrote while Kyro waited comes first.
func (a *Agent) autoTurn(ctx context.Context, why string, counted bool) error {
	n, active := 0, false
	a.state.UpdateGoal(func(g *tools.Goal) {
		// A goal paused or cleared meanwhile takes no turn.
		if active = g.Status == "active"; active && counted {
			g.AutoTurns++
			g.AutoTotal++
			n = g.AutoTurns
		}
	})
	g := a.state.GoalSnapshot()
	if !active || g == nil {
		return nil
	}
	line, label := fmt.Sprintf("Kyro carries on with the goal: %d of %d criteria pass", g.Passing(), len(g.Criteria)), "/goal resume"
	if counted {
		line += fmt.Sprintf(" · automatic turn %d of %d", n, a.GoalTurns())
		label = fmt.Sprintf("goal: automatic turn %d", n)
	} else {
		line += " · you resumed it"
	}
	a.ui.Event(Event{Kind: EvGoal, Summary: "auto", Level: "info", Goal: g, Turn: len(a.Turns()), Text: line})
	in := Input{Text: goalContinues, Prompt: a.contPrompt(g, why, n), Label: label}
	if msgs := a.takeInbox(); len(msgs) > 0 {
		in.Prompt, in.Told = inboxNote(msgs)+"\n\n"+in.Prompt, msgs
	}
	// Kyro's own words: nothing in them is the user's to keep secret.
	a.turnTools, a.turnShell, a.turnWrite, a.turnCmd = nil, nil, nil, ""
	return a.turn(ctx, in, false)
}

// contWhy says how the last turn ended, for the continuation prompt.
func (a *Agent) contWhy(why string) string {
	switch why {
	case "steps":
		return fmt.Sprintf("Your last turn used all its %d steps.", a.cfg.MaxSteps)
	case "cuts":
		return "Your last replies were cut off three times in a row."
	case "checks":
		return "The project's checks still failed after three tries in your last turn."
	case "resumed":
		return "The user resumed the goal."
	case "retried":
		return "The model server failed and Kyro tried again after waiting."
	}
	return "Your last turn ended before the goal was met."
}

// goalContinues is the text of a turn Kyro starts for the goal.
const goalContinues = "(the goal continues)"

// contPrompt is what the model is told at an automatic turn n of the goal
// (0: a turn that is not counted).
func (a *Agent) contPrompt(g *tools.Goal, why string, n int) string {
	var b strings.Builder
	if n > 0 {
		fmt.Fprintf(&b, "[Kyro] The goal is not met yet, so Kyro carries it on: automatic turn %d of %d. %s\n", n, a.GoalTurns(), a.contWhy(why))
	} else {
		fmt.Fprintf(&b, "[Kyro] The goal is not met yet, so Kyro carries it on. %s\n", a.contWhy(why))
	}
	b.WriteString("Goal: " + g.Text + "\n")
	b.WriteString("Criteria, as verify last ran them:\n")
	b.WriteString(criteriaLines(g))
	if v := a.state.Checklist(); v != nil && v.Active && !v.Done {
		// The goal is met only when its locked checklist is done too.
		var next []string
		for _, it := range v.Next(5) {
			next = append(next, it.ID)
		}
		line := "Locked checklist: " + v.Line()
		if len(next) > 0 {
			line += " (open: " + strings.Join(next, ", ") + ")"
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(a.goalPlace(g) + "\n")
	b.WriteString("Carry on from where you stopped: do the next step now with your tools, and do not redo work that is done. Ask the user only with ask_user, and only what they alone can decide. If something outside your reach blocks the goal, call workflow with action blocked, the reason and what you tried. Kyro ends the goal when the final checks pass after the last change; saying it is done does not end it.")
	return b.String()
}

// criteriaLines lists the goal's criteria as they stand, one a line.
func criteriaLines(g *tools.Goal) string {
	var b strings.Builder
	for _, c := range g.Criteria {
		switch c.Now {
		case "pass":
			fmt.Fprintf(&b, "- PASS `%s`: %s\n", c.Check, c.Proves)
		case "fail":
			fmt.Fprintf(&b, "- FAIL `%s`: %s\n", c.Check, c.Proves)
		default:
			fmt.Fprintf(&b, "- NOT RUN `%s`: %s (not run since the last change)\n", c.Check, c.Proves)
		}
	}
	return b.String()
}

// goalPlace says where the goal's work stands: its workflow's phase, built
// without one, or not started yet.
func (a *Agent) goalPlace(g *tools.Goal) string {
	if _, wf := a.state.Snapshot(); tools.GoalOwns(g, wf) && wf.Phase != "done" {
		return fmt.Sprintf("The workflow is in its %s phase.", strings.ReplaceAll(wf.Phase, "_", " "))
	}
	if g.BuildNow {
		return "No workflow runs: build it as the user chose, and run verify after each change."
	}
	return "No workflow is running yet: plan the work and start it, as /goal step 4 says."
}

// goalSleep waits d before a new try, the working line counting down. It
// ends early when the user writes (true) or stops Kyro (false); a stop
// counts first, though the user wrote too.
func (a *Agent) goalSleep(ctx context.Context, d time.Duration) bool {
	end := time.Now().Add(d)
	signal := a.inboxSignal()
	for {
		if ctx.Err() != nil {
			return false
		}
		left := time.Until(end)
		if left <= 0 {
			return true
		}
		st := a.stats()
		st.Working, st.Stage = true, "goal: next try in "+clockText(left)
		a.ui.Event(Event{Kind: EvStats, Stats: st})
		select {
		case <-ctx.Done():
			return false
		case <-signal:
			return ctx.Err() == nil
		case <-time.After(min(left, time.Second)):
		}
	}
}

// clockText is a wait as a clock shows it: 4:05.
func clockText(d time.Duration) string {
	s := int((d + time.Second - 1) / time.Second)
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// waitGoalAgents waits, where no screen wakes Kyro, until an agent the main
// agent started ends or none is left ("ended"), the user writes ("told")
// or Kyro is stopped ("stopped").
func (a *Agent) waitGoalAgents(ctx context.Context) string {
	signal := a.inboxSignal()
	for len(a.bg.RunningAgents()) > 0 && !a.bg.HasEndedOnItsOwn() {
		select {
		case <-ctx.Done():
			return "stopped"
		case <-signal:
			if a.hasUnread() {
				return "told"
			}
			signal = a.inboxSignal()
		case <-time.After(300 * time.Millisecond):
		}
	}
	if ctx.Err() != nil {
		return "stopped"
	}
	return "ended"
}

// tellGoal says a change of the goal's status once: on the screen, in the
// session log and in the state it keeps.
func (a *Agent) tellGoal() {
	a.goalMu.Lock()
	g := a.state.GoalSnapshot()
	if g == nil || g.Seq == a.goalSaid {
		a.goalMu.Unlock()
		return
	}
	a.goalSaid = g.Seq
	a.goalMu.Unlock()
	a.goalLogged(g)
	if kind, line, level := goalLine(g); line != "" {
		a.ui.Event(Event{Kind: EvGoal, Summary: kind, Text: line, Level: level, Goal: g})
	}
}

// goalLogged writes the goal's change to the session log.
func (a *Agent) goalLogged(g *tools.Goal) {
	a.cfg.Log.Event("goal", map[string]any{"status": g.Status, "why": g.Why, "auto_turns": g.AutoTurns, "criteria_pass": g.Passing(), "criteria_total": len(g.Criteria)})
	a.logState()
}

// Notice shows a notice of Kyro's own: on the screen, or on stderr without
// it.
func (a *Agent) Notice(text, level string) {
	a.ui.Event(Event{Kind: EvNotice, Text: text, Level: level})
}

// sayGoal shows a line about the goal as it carries on.
func (a *Agent) sayGoal(kind, line, level string) {
	a.ui.Event(Event{Kind: EvGoal, Summary: kind, Text: line, Level: level, Goal: a.state.GoalSnapshot()})
}

// goalLine is the line for a goal's status: what happened, the line, its
// level ("" when there is nothing to say).
func goalLine(g *tools.Goal) (kind, line, level string) {
	switch g.Status {
	case "paused":
		level = "warn"
		if strings.HasPrefix(g.Why, "you ") { // the user's own doing
			level = "info"
		}
		if g.Why == GoalTurnsOff {
			return "paused", "Goal paused: " + GoalTurnsOff + ". Each /goal resume gives it one turn; /goal clear ends it.", level
		}
		return "paused", "Goal paused: " + tools.FullStop(tools.Clause(g.Why)) + " /goal resume carries it on; /goal clear ends it.", level
	case "blocked":
		return "blocked", "Goal blocked: " + tools.FullStop(tools.Clause(g.Why)) + " /goal resume tries again once that is fixed; /goal clear ends it.", "warn"
	case "not_met":
		return "not_met", "Goal not met: " + tools.FullStop(tools.Clause(g.Why)) + " /goal sets it again to start over.", "warn"
	case "stopped":
		return "stopped", "Goal stopped with its workflow: " + tools.FullStop(tools.Clause(g.Why)), "info"
	case "met":
		return "met", GoalMetLine(g), "ok"
	}
	return "", "", ""
}

// GoalMetLine heads the card of a goal that is met: "Goal met · 42m 10s ·
// 6 turns, 4 automatic · 1.2M tokens", counting every turn Kyro started for
// it since it was set. Its figures read as /goal status writes them.
func GoalMetLine(g *tools.Goal) string {
	turns := fmt.Sprintf("%d turns", g.Turns)
	if g.Turns == 1 {
		turns = "1 turn"
	}
	return fmt.Sprintf("Goal met · %s · %s, %d automatic · %s tokens", tools.Took(g.Took()), turns, g.AutoTotal, tools.Tokens(int(g.TokensSpent)))
}

// goalWords are the words that follow /goal as a command of its own, by
// what they mean.
var goalWords = map[string]string{"status": "status", "pause": "pause", "resume": "resume",
	"clear": "clear", "stop": "clear", "off": "clear", "reset": "clear", "none": "clear", "cancel": "clear"}

// GoalWord reads what follows /goal: one of its own words (status, pause,
// resume, clear and its other names) means that command; anything else is
// a goal, so "/goal stop the crash" sets one.
func GoalWord(args string) (string, bool) {
	w, ok := goalWords[strings.ToLower(strings.TrimSpace(args))]
	return w, ok
}

// userWrote counts a message from the user under the goal: Kyro's
// automatic turns are counted afresh from it, and a question Kyro put in
// its reply has its answer. What they chose in a plan's box stops holding.
func (a *Agent) userWrote() {
	a.state.UpdateGoal(func(g *tools.Goal) { g.AutoTurns, g.Quiet = 0, 0 })
	a.asked.Store(false)
	a.state.UserWrote()
}

// setGoal sets the goal of /goal from the user's words. A goal still set
// is replaced, and its workflow stopped; the files stay as they are.
func (a *Agent) setGoal(text string) {
	old := a.state.GoalSnapshot()
	if _, wf := a.state.Snapshot(); old != nil && !old.Over() && tools.GoalOwns(old, wf) && wf.Phase != "done" {
		tools.EndWorkflow(a.env, "the user set a new goal")
	}
	a.goalMu.Lock()
	a.state.StartGoal(text)
	g := a.state.GoalSnapshot()
	a.goalSaid = g.Seq
	a.goalMu.Unlock()
	a.goalLogged(g)
}

// PauseGoal holds the active goal for the user, why being what they did:
// Kyro starts no more turns for it until it is resumed. It reports whether
// the goal was active.
func (a *Agent) PauseGoal(why string) bool {
	a.goalMu.Lock()
	ok := a.state.PauseGoal(why)
	g := a.state.GoalSnapshot()
	if ok {
		// The screen says it. A pause refused leaves a change the turn made
		// (met, blocked, not met) for the loop to say.
		a.goalSaid = g.Seq
	}
	a.goalMu.Unlock()
	if ok {
		a.goalLogged(g)
	}
	return ok
}

// ResumeGoal carries a paused, blocked or idle active goal on at once, its
// automatic turns counted afresh. With them off (goal_turns 0) the turn it
// starts is the user's, not an automatic one.
func (a *Agent) ResumeGoal(ctx context.Context) error {
	a.goalMu.Lock()
	a.state.ResumeGoal()
	g := a.state.GoalSnapshot()
	if g != nil {
		a.goalSaid = g.Seq
	}
	a.goalMu.Unlock()
	if g == nil || g.Status != "active" {
		return nil
	}
	a.goalLogged(g)
	a.lastEnd = nil
	a.userWrote()
	counted := a.GoalTurns() > 0
	return a.goalLoop(ctx, a.autoTurn(ctx, "resumed", counted), counted)
}

// ClearGoal forgets the goal for the user. It returns the goal's words, as
// a sentence takes them ("" when none was set), and whether its workflow
// runs, which the caller stops with StopWorkflow (that can take a few
// seconds).
func (a *Agent) ClearGoal() (text string, flow bool) {
	g := a.state.GoalSnapshot()
	if g == nil {
		return "", false
	}
	a.goalMu.Lock()
	a.state.ClearGoal()
	a.goalSaid = 0
	a.goalMu.Unlock()
	a.cfg.Log.Event("goal", map[string]any{"status": "cleared", "auto_turns": g.AutoTurns, "criteria_pass": g.Passing(), "criteria_total": len(g.Criteria)})
	a.logState()
	_, wf := a.state.Snapshot()
	return g.Words(), tools.GoalOwns(g, wf) && wf.Phase != "done"
}

// StopWorkflow stops the running workflow for the user, with why: its
// agents and jobs stop, the files stay as they are.
func (a *Agent) StopWorkflow(why string) {
	tools.EndWorkflow(a.env, why)
	a.logState()
}

// GoalResumeRefusal is why /goal resume cannot carry the goal g on ("" when
// it can); wf is the workflow that runs (nil for none), and running says a
// turn runs now. Beside a workflow of other work the goal is not resumed:
// its checks would be all that verify runs.
func GoalResumeRefusal(g *tools.Goal, wf *tools.Workflow, running bool) string {
	switch {
	case g == nil:
		return "No goal is set. /goal <what must be true when done> sets one."
	case g.Status == "met":
		return "The goal is met already: " + tools.FullStop(g.Words())
	case g.Status == "not_met" || g.Status == "stopped":
		return "That goal has ended (" + tools.Clause(g.Why) + "). /goal sets it again to start over."
	case g.Status == "agreeing":
		return "The goal's criteria are not agreed yet: your next message carries on agreeing them, or /goal clear ends it."
	case g.Status == "active" && running:
		return "The goal is running already."
	case tools.OtherWork(g, wf):
		return tools.OtherWorkRefusal(wf, "resume the goal")
	}
	return ""
}

// goalNow is the goal as it is now, for a compaction's summary ("" when
// none is set, or it is over).
func (a *Agent) goalNow() string {
	g := a.state.GoalSnapshot()
	if a.sub != "" || g == nil || g.Over() {
		return ""
	}
	return fmt.Sprintf("\n\n[The goal now]\nGoal: %s\nStatus: %s\nCriteria: %d of %d pass\n%s", g.Text, strings.ReplaceAll(g.Status, "_", " "), g.Passing(), len(g.Criteria), strings.TrimRight(criteriaLines(g), "\n"))
}

// GoalSummary is the goal in plain lines, for /goal status where there is
// no screen.
func GoalSummary(g *tools.Goal) string {
	if g == nil {
		return "No goal is set. /goal <what must be true when done> sets one."
	}
	status := strings.ReplaceAll(g.Status, "_", " ")
	if g.Why != "" {
		status += ": " + g.Why
	}
	return fmt.Sprintf("Goal: %s\nStatus: %s\nCriteria: %d of %d pass\n%s", g.Text, status, g.Passing(), len(g.Criteria), strings.TrimRight(criteriaLines(g), "\n"))
}
