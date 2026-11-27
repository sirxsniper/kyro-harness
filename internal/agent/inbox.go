package agent

import (
	"context"
	"fmt"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Tell gives the main agent a message the user wrote while it works. The
// model reads it at its next step, and a wait for a subagent or a job ends
// early so it can answer.
func (a *Agent) Tell(text string) {
	text, _ = a.KeepSecrets(strings.TrimSpace(text))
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
	defer a.inboxMu.Unlock()
	out := a.inbox
	a.inbox = nil
	a.words = append(a.words, out...)
	return out
}

// hasUnread reports whether the user wrote something the model has not read.
func (a *Agent) hasUnread() bool {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return len(a.inbox) > 0
}

// userWords is what the user wrote in this turn: the message that started
// it and what they wrote while it ran, as far as the model has read it.
func (a *Agent) userWords() string {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return strings.Join(a.words, "\n")
}

// BackgroundEnded reports background work the main agent started that has
// ended on its own (not stopped by the user) without the model having been
// told: reason to wake it.
func (a *Agent) BackgroundEnded() bool { return a.bg.HasEndedOnItsOwn() }

// Continue is a turn of Kyro's own after background work the main agent
// started has ended while no turn ran: the model reads how it ended and
// carries on with the task it was part of.
func (a *Agent) Continue(ctx context.Context) error {
	if !a.bg.HasEnded() {
		return nil
	}
	prompt := "[Kyro] Background work you started has ended; how it ended is above. Carry on with the task it was part of. When the whole task is done, finish and tell the user exactly what was done."
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" {
		prompt = fmt.Sprintf("[Kyro] An agent of the workflow has ended; its report is above. The workflow is in the %s step: check the work as that step says (run the verify tool yourself after a builder), tell the user in a line or two where it stands, and move the workflow on. When it is done, tell the user exactly what was done.", strings.ReplaceAll(wf.Phase, "_", " "))
	}
	return a.RunInput(ctx, Input{Text: "(background work ended)", Prompt: prompt})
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
func (a *Agent) startTracked(role, task string) (tools.BackgroundItem, error) {
	return a.startAgent(role, task, true)
}

func (a *Agent) startAgent(role, task string, inline bool) (tools.BackgroundItem, error) {
	if a.weekClosed() {
		return tools.BackgroundItem{}, errWeekClosed
	}
	if _, err := a.subagentSlots(role); err != nil {
		return tools.BackgroundItem{}, err
	}
	phase := ""
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" {
		phase = wf.Phase
	}
	run := a.newRun(role, task, !inline)
	it := a.bg.StartAgentWith(tools.AgentStart{Role: role, Task: task, Phase: phase, Inline: inline}, func(ctx context.Context, p tools.Progress) (rep string, err error) {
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
		slots, err := a.subagentSlots(role)
		if err != nil {
			return "", err
		}
		select {
		case slots <- struct{}{}:
		default:
			const wait = "waiting for a free subagent slot"
			p.Waiting(wait)
			a.runActivity(run, wait)
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			p.Waiting("")
			a.runActivity(run, "")
		}
		defer func() { <-slots }()
		c := a.child(role, &trackedUI{bgUI: bgUI{parent: a.ui, role: role, p: p, run: run, owner: a}})
		a.runChild(run, c)
		return c.report(ctx, task)
	})
	a.crewMu.Lock()
	run.BgID = it.ID
	a.crewMu.Unlock()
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
	switch e.Kind {
	case EvToolStart:
		s.p.Doing(strings.TrimSpace(e.Tool + " " + e.Summary))
	case EvToolEnd:
		s.p.Done()
	}
	switch e.Kind {
	case EvText, EvReasoning, EvReplyDone, EvTurnEnd:
		return // only the report is shown, as the agent tool's result
	}
	e.Sub = s.role
	s.parent.Event(e)
}

// InboxLen is how many messages the user wrote that Kyro has not read yet.
func (a *Agent) InboxLen() int {
	a.inboxMu.Lock()
	defer a.inboxMu.Unlock()
	return len(a.inbox)
}
