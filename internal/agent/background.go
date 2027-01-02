package agent

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// BackgroundItem is one shell job or agent running beside the conversation.
type BackgroundItem = tools.BackgroundItem

// Background lists this session's background shell jobs and agents, oldest
// first, running and ended.
func (a *Agent) Background() []BackgroundItem { return a.bg.List() }

// StopBackground stops a background job or agent for the user.
func (a *Agent) StopBackground(id int) (BackgroundItem, error) {
	return a.bg.Stop(id, "the user")
}

// StopAllBackground stops every running job and agent for the user and
// returns the ones it stopped.
func (a *Agent) StopAllBackground() []BackgroundItem {
	var out []BackgroundItem
	for _, it := range a.bg.List() {
		if it.Running {
			if got, err := a.bg.Stop(it.ID, "the user"); err == nil {
				out = append(out, got)
			}
		}
	}
	return out
}

// StopJobs stops the shell jobs still running, what commands left running
// among them, and returns them as they ended: a headless run's end.
func (a *Agent) StopJobs() []BackgroundItem { return a.bg.StopShells("Kyro") }

// TakeLeftJobs takes the shell jobs an earlier Kyro Code in this project
// left running into this conversation's background work
// (tools.TakeLeftJobs), and returns them.
func (a *Agent) TakeLeftJobs() []BackgroundItem { return tools.TakeLeftJobs(a.bg) }

// StopAllBackgroundWait stops every running job and agent, as
// StopAllBackground does, and waits up to timeout in all for them to end,
// so a server one of them ran has let go of its port when it returns.
func (a *Agent) StopAllBackgroundWait(timeout time.Duration) []BackgroundItem {
	out := a.StopAllBackground()
	deadline := time.Now().Add(timeout)
	for i, it := range out {
		left := time.Until(deadline)
		if left <= 0 {
			break
		}
		if got, _, err := a.bg.Wait(context.Background(), it.ID, left); err == nil {
			out[i] = got
		}
	}
	return out
}

// backgroundEvent tells the screen that an item started, changed or ended.
func (a *Agent) backgroundEvent(it tools.BackgroundItem, line string) {
	level := ""
	if line != "" {
		level = "info"
		if !it.Running {
			level = "ok"
			if it.State != "finished" && it.State != "exited 0" {
				level = "warn"
			}
		}
	}
	a.ui.Event(Event{Kind: EvBackground, Background: &it, Text: line, Level: level})
}

// spawnBackground starts a subagent beside the conversation and returns at
// once. It has its own context, so Esc on the turn does not stop it, and it
// waits for a free subagent slot like any other.
func (a *Agent) spawnBackground(role, task, title string) (tools.BackgroundItem, error) {
	return a.startAgent(role, task, title, false)
}

// endedNote takes the background work that ended since the last note and
// turns it into a note for the model ("" when nothing ended).
func (a *Agent) endedNote() string {
	var notes []string
	for _, it := range append(a.takeHeld(), a.bg.TakeEnded()...) {
		notes = append(notes, tools.EndNote(it))
	}
	return strings.Join(notes, "\n\n")
}

// finishNote is said once when the model tries to end its turn: what ended
// meanwhile, and the background agents it started that still run.
func (a *Agent) finishNote() string {
	ended := a.endedNote()
	running := a.bg.RunningAgents()
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" && !a.cfg.Headless {
		running = nil // a workflow's agents were handed their steps: their reports wake it
	}
	if len(running) == 0 {
		return ended
	}
	var names []string
	for _, it := range running {
		names = append(names, fmt.Sprintf("agent %d (%s)", it.ID, it.Label))
	}
	still := "[Kyro] Still running in the background: " + strings.Join(names, ", ") + ". "
	switch {
	case a.cfg.Headless && a.state.GoalActive():
		still += "The goal keeps this run open: finish your turn, and Kyro gives you each report as it comes."
	case a.cfg.Headless && a.cfg.StaysOpen:
		still += "They go on after your reply while this session runs, and each report comes with the next message: use jobs wait if you need one in this reply."
	case a.cfg.Headless:
		still += "This run ends with your reply and stops them, so use jobs wait if you need their reports."
	default:
		still += "Use jobs wait to get a report now, or finish and you will be told when each ends."
	}
	if ended != "" {
		return ended + "\n\n" + still
	}
	return still
}

// bgUI turns a background subagent's events into its activity: nothing of
// its work reaches the conversation on screen, only warnings and questions.
type bgUI struct {
	parent UI
	role   string
	p      tools.Progress
	run    *runRec
	owner  *Agent

	mu   sync.Mutex
	told map[string]string // each call running, by tool and summary: its summary as the model is told it
}

func (s *bgUI) Event(e Event) {
	if s.owner != nil {
		s.owner.runEvent(s.run, e)
	}
	s.follow(e)
	e.Sub = s.role
	if s.run != nil {
		e.Run = s.run.ID
	}
	switch e.Kind {
	case EvNotice:
		if e.Level == "warn" || e.Level == "error" {
			s.parent.Event(e)
			return
		}
	case EvText, EvReasoning, EvReplyDone, EvTurnEnd:
		return
	}
	if Mirrored() {
		// Remote control shows a background agent's steps in its work
		// view: they reach the screen marked for the mirror only.
		e.Hidden = true
		s.parent.Event(e)
	}
}

// toldStep is a tool call as a background agent's activity tells the
// model of it: with its path as the model was told it.
func (e Event) toldStep() string {
	sum := e.ModelSummary
	if sum == "" {
		sum = e.Summary
	}
	return strings.TrimSpace(e.Tool + " " + sum)
}

// shownStep is the same call as the screen shows it.
func (e Event) shownStep() string { return strings.TrimSpace(e.Tool + " " + e.Summary) }

func (s *bgUI) Permission(ctx context.Context, r PermissionRequest) PermissionAnswer {
	r.Sub = s.role
	return s.parent.Permission(ctx, r)
}

func (s *bgUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return s.parent.Ask(ctx, q)
}
