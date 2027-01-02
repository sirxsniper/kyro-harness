package agent

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Tell gives the main agent a message the user wrote while it works. The
// model reads it at its next step, and a wait for a subagent or a job ends
// early so it can answer.
func (a *Agent) Tell(text string) {
	text, _ = a.KeepSecrets(ToldText(text))
	if text == "" {
		return
	}
	a.inboxMu.Lock()
	a.inbox = append(a.inbox, text)
	ch := a.inboxCh
	a.inboxCh = nil
	a.inboxMu.Unlock()
	if ch != nil {
		close(ch)
	}
}

// ToldText is what the inbox keeps of a message told while Kyro works: the
// message without the blank lines before it or the spaces and line ends
// after it, so a pasted line keeps its indent, tab and all. A message of
// only spaces and line ends is "".
func ToldText(text string) string {
	i := strings.IndexFunc(text, func(r rune) bool { return !unicode.IsSpace(r) })
	if i < 0 {
		return ""
	}
	start := strings.LastIndexAny(text[:i], "\r\n") + 1
	return strings.TrimRightFunc(text[start:], unicode.IsSpace)
}

// TakeInbox returns what the user wrote that the model has not read yet,
// joined, and empties it: the screen sends it as the next message when the
// turn ends before the model read it.
func (a *Agent) TakeInbox() string {
	// Taken back or sent on as the next message: the model has not read it,
	// so it is not yet what the user said in this turn.
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	out := a.inbox
	a.inbox = nil
	return strings.Join(out, "\n\n")
}

func (a *Agent) takeInbox() []string {
	a.inboxMu.Lock()
	out := a.inbox
	a.inbox = nil
	a.words = append(a.words, out...)
	a.inboxMu.Unlock()
	if len(out) > 0 && a.sub == "" { // the user's own messages, read now
		a.asked.Store(false)
		a.state.UserWrote()
		a.checklistUserWrote(strings.Join(out, "\n"))
	}
	return out
}

// hasUnread reports whether the user wrote something the model has not read.
func (a *Agent) hasUnread() bool {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return len(a.inbox) > 0
}

// userWords is what the user wrote in this turn, message by message: the
// message that started it and what they wrote while it ran, as far as the
// model has read it.
func (a *Agent) userWords() []string {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return append([]string(nil), a.words...)
}

// BackgroundEnded reports background work the main agent started that has
// ended on its own (not stopped by the user) without the model having been
// told: reason to wake it.
func (a *Agent) BackgroundEnded() bool { return a.bg.HasEndedOnItsOwn() }

// Continue is a turn of Kyro's own after background work the main agent
// started has ended while no turn ran: the model reads how it ended and
// carries on with the task it was part of. Under an active goal, Kyro
// carries the goal on after it; the turn does not count as one of the
// goal's automatic turns.
func (a *Agent) Continue(ctx context.Context) error {
	a.lastEnd = nil
	ran, err := a.continueTurn(ctx)
	if !ran {
		return nil
	}
	return a.goalLoop(ctx, err, false)
}

// continueTurn is Continue's turn; ran is false when nothing ended to tell.
func (a *Agent) continueTurn(ctx context.Context) (ran bool, err error) {
	// What ended is taken here, to word the prompt after it, and held for
	// the turn: its notes still come first in that turn, as before.
	a.inboxMu.Lock()
	a.held = append(a.held, a.bg.TakeEnded()...)
	ended := append([]tools.BackgroundItem(nil), a.held...)
	a.inboxMu.Unlock()
	if len(ended) == 0 {
		return false, nil
	}
	return true, a.runTurn(ctx, Input{Text: "(background work ended)", Prompt: a.wakePrompt(ended)})
}

// takeHeld returns the ended work Continue took for its turn, and empties it.
func (a *Agent) takeHeld() []tools.BackgroundItem {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	out := a.held
	a.held = nil
	return out
}

// wakePrompt is what the model is told when it wakes for work that ended.
// After a builder of the build or fix step, Kyro itself tells whether the
// step is verified, so a verify the builder already passed is not run again.
func (a *Agent) wakePrompt(ended []tools.BackgroundItem) string {
	_, wf := a.state.Snapshot()
	if wf == nil || wf.Phase == "done" {
		return "[Kyro] Background work you started has ended; how it ended is above. Carry on with the task it was part of. When the whole task is done, finish and tell the user in a few lines what was done."
	}
	step := strings.ReplaceAll(wf.Phase, "_", " ")
	if b, ok := lastBuilder(ended); ok && (wf.Phase == "build" || wf.Phase == "fix") {
		// A corrected check the builder wrote comes first: switching to it
		// decides what the verdict after it means.
		head := fmt.Sprintf("[Kyro] The builder of the %s step has ended; its report is above.", step) + correctedCheckNote(a.env.Root, wf, b, a.env.Ask != nil)
		proof := a.builderVerified(b.Started)
		if proof == verifiedYes {
			return head + " " + a.verdictText(proof) + " Tell the user in a line or two where it stands. When the workflow is done, tell the user in a few lines what was done."
		}
		return head + " " + a.verdictText(proof) + " Tell the user in a line or two where it stands, and move the workflow on. When it is done, tell the user in a few lines what was done."
	}
	msg := fmt.Sprintf("[Kyro] An agent of the workflow has ended; its report is above. The workflow is in the %s step: check the work as that step says, tell the user in a line or two where it stands, and move the workflow on. When it is done, tell the user in a few lines what was done.", step)
	if wf.Phase == "review" {
		msg += " Kyro reads the reviewer's confirmed list as you advance: with no phase, the fix comes next when anything is on it, the final checks when nothing is."
	}
	return msg
}

// correctedCheckNote tells the main agent of the check scripts the builder
// wrote while it ran that no check runs: a corrected check it could not
// switch to itself, which the main agent deals with before anything else.
// Where no one can be asked (asked false), a corrected check can only join
// the one it corrects. "" when it wrote none.
func correctedCheckNote(root string, wf *tools.Workflow, b tools.BackgroundItem, asked bool) string {
	end := b.Ended
	if end.IsZero() {
		end = time.Now()
	}
	// A file's time can lag the clock a little, so a script written as the
	// builder began still counts.
	files := tools.UnusedCheckFiles(root, wf, b.Started.Add(-time.Second), end)
	if len(files) == 0 {
		return ""
	}
	change := "change the checks to it with workflow action checks (the user approves)"
	if !asked {
		change = "add it beside the check it corrects with workflow action checks (no one can be asked here, so checks are only added)"
	}
	return fmt.Sprintf(" The builder wrote a corrected check (%s). First read its reason in the report. If the reason holds, %s, then run the verify tool yourself, and if it fails, start the builder again with what failed. If it does not hold, go on as follows.", strings.Join(files, ", "), change)
}

// lastBuilder is the builder that ended last among ended, if one did.
func lastBuilder(ended []tools.BackgroundItem) (tools.BackgroundItem, bool) {
	for i := len(ended) - 1; i >= 0; i-- {
		if it := ended[i]; it.Kind == tools.KindAgent && it.Role == "builder" {
			return it, true
		}
	}
	return tools.BackgroundItem{}, false
}

// What Kyro knows of a builder's verify.
type builderProof int

const (
	verifiedNo        builderProof = iota // a change after its last pass, no pass, or other files now
	verifiedYes                           // passed after its last change, on the files as they are now
	verifiedUnknown                       // passed after the last change Kyro saw, but the files cannot be compared
	verifiedNeedsShot                     // its checks passed as for verifiedYes, but a changed screen has no screenshot yet
)

// builderVerified tells whether a verify passed after the builder that
// started at start began, after the last change it knows of, and on the
// files exactly as they are now. Without snapshots the files cannot be
// compared, so a pass is only as far as Kyro can tell. Checks that passed
// with only the screenshot of a changed screen to come are told apart
// from a change after the pass: a screenshot finishes them.
func (a *Agent) builderVerified(start time.Time) builderProof {
	shot := a.state.ShotDue()
	if a.state.Unverified() && !shot || !a.state.PassedSince(start) {
		return verifiedNo
	}
	if a.env.Tree == nil {
		return verifiedUnknown
	}
	tree, passed := a.env.Tree(), a.state.VerifiedTree()
	switch {
	case tree == "" || passed == "":
		return verifiedUnknown // git could not say, now or at the verify
	case tree != passed:
		return verifiedNo
	case shot:
		return verifiedNeedsShot
	}
	return verifiedYes
}

// verdictText is what Kyro says of a builder's step as it knows it.
func (a *Agent) verdictText(proof builderProof) string {
	switch proof {
	case verifiedYes:
		return "Its verify passed after its last change and the files are as they were then (Kyro checked): the step is verified, so advance without running verify again."
	case verifiedNeedsShot:
		return "Its checks passed after its last change, on the files as they still are (Kyro checked), but a changed file draws a screen that was not pictured since: take " + shotWhat(a.state) + ", which completes the verify; do not run verify again."
	case verifiedUnknown:
		return "Kyro cannot compare the files here: run the verify tool yourself; if it fails, start the builder again with what failed."
	}
	return "It changed files after its last passing verify, or none passed: run the verify tool yourself; if it fails, start the builder again with what failed."
}

// builderVerdict is Kyro's word on the step of a builder that started at
// start, for the result of one the main agent waited for.
func (a *Agent) builderVerdict(start time.Time) string {
	return a.verdictText(a.builderVerified(start))
}

// inboxSignal is closed as soon as the user has written something unread.
func (a *Agent) inboxSignal() <-chan struct{} {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	if len(a.inbox) > 0 {
		c := make(chan struct{})
		close(c)
		return c
	}
	if a.inboxCh == nil {
		a.inboxCh = make(chan struct{})
	}
	return a.inboxCh
}

// inboxNote turns what the user wrote during the turn into a note for the
// model, at the end of the latest tool result.
func inboxNote(msgs []string) string {
	var b strings.Builder
	b.WriteString("The user wrote while you were working:")
	for _, m := range msgs {
		b.WriteString("\n«" + m + "»")
	}
	b.WriteString("\nRead it now. A question: answer it first, in a short text reply in your next message, before you start anything long (a subagent you wait for, a long command); then carry on with the task. A change to the task: follow it. A request to stop: stop what they named (the workflow with workflow action stop, an agent or job with jobs stop and its number, everything with jobs stop_all), say what you stopped and where things stand, and end your turn.")
	return b.String()
}

// startTracked starts a subagent the main agent waits for. It is tracked
// like background work (an id in the work view, stoppable there or with
// jobs stop) and its steps show in the conversation while the main agent
// waits; if the main agent stops waiting, it goes on in the background.
func (a *Agent) startTracked(role, task, title string) (tools.BackgroundItem, error) {
	return a.startAgent(role, task, title, true)
}

func (a *Agent) startAgent(role, task, title string, inline bool) (tools.BackgroundItem, error) {
	if a.weekClosed() {
		return tools.BackgroundItem{}, errWeekClosed
	}
	if err := a.subagentSlots(role); err != nil {
		return tools.BackgroundItem{}, err
	}
	phase := ""
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" {
		phase = wf.Phase
	}
	run := a.newRun(role, task, !inline)
	// The run gets the agent's number before the start is told: the
	// screen finds the run by it (its item, its title "agent N"), and an
	// event it took first would make a second item for the same agent,
	// left running for good.
	registered := func(id int) {
		a.crewMu.Lock()
		run.BgID = id
		a.crewMu.Unlock()
	}
	it := a.bg.StartAgentWith(tools.AgentStart{Role: role, Task: task, Title: title, Phase: phase, Inline: inline, Registered: registered}, func(ctx context.Context, p tools.Progress) (rep string, err error) {
		// Every way out ends its record, so the work view never shows a
		// stopped agent as running or as failed.
		defer func() {
			recErr := err
			if ctx.Err() != nil { // stopped, whatever it managed to write
				recErr = ctx.Err()
				if err != nil {
					err = ctx.Err()
				}
			}
			a.endRun(run, rep, recErr)
		}()
		if err := a.subagentSlots(role); err != nil {
			return "", err
		}
		free, err := a.takeSlot(ctx, func(why string) {
			p.Waiting(why)
			a.runActivity(run, why)
		})
		if err != nil {
			return "", err
		}
		defer free()
		c := a.childOn(role, a.helperModel(ctx, role), &trackedUI{bgUI: bgUI{parent: a.ui, role: role, p: p, run: run, owner: a}})
		a.runChild(run, c)
		p.Live(func() (int64, []tools.Todo) {
			todos, _ := c.todos.Snapshot()
			return c.Tokens(), todos
		})
		leave, err := a.helperSeat(ctx, c, task, func(why string) {
			p.Waiting(why)
			a.runActivity(run, why)
		})
		if err != nil {
			return "", err
		}
		defer leave()
		p.Began()
		return c.report(ctx, task)
	})
	if inline {
		a.ui.Event(Event{Kind: EvNotice, Text: fmt.Sprintf("%s started with a clean context · agent %d", strings.Title(role), it.ID), Level: "info", Sub: role})
	}
	return it, nil
}

// trackedUI shows a tracked subagent's steps in the conversation while the
// main agent waits for it, and only its activity once it runs on in the
// background.
type trackedUI struct{ bgUI }

func (s *trackedUI) Event(e Event) {
	if !s.p.Inline() {
		s.bgUI.Event(e)
		return
	}
	if s.owner != nil {
		s.owner.runEvent(s.run, e)
	}
	s.follow(e)
	switch e.Kind {
	case EvText, EvReasoning, EvReplyDone, EvTurnEnd:
		return // only the report is shown, as the agent tool's result
	}
	e.Sub = s.role
	if s.run != nil {
		e.Run = s.run.ID
	}
	s.parent.Event(e)
}

// InboxLen is how many messages the user wrote that Kyro has not read yet.
func (a *Agent) InboxLen() int {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return len(a.inbox)
}
