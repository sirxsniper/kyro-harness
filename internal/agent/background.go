package agent

import (
	"context"
	"fmt"
	"strings"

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
func (a *Agent) spawnBackground(role, task string) (tools.BackgroundItem, error) {
	if a.weekClosed() {
		return tools.BackgroundItem{}, errWeekClosed
	}
	if _, err := a.subagentSlots(role); err != nil {
		return tools.BackgroundItem{}, err
	}
	run := a.newRun(role, task, true)
	it := a.bg.StartAgent(role, task, func(ctx context.Context, p tools.Progress) (string, error) {
		slots, err := a.subagentSlots(role)
		if err != nil {
			return "", err
		}
		select {
		case slots <- struct{}{}:
		default:
			p.Waiting("waiting for a free subagent slot")
			select {
			case slots <- struct{}{}:
			case <-ctx.Done():
				return "", ctx.Err()
			}
			p.Waiting("")
		}
		defer func() { <-slots }()
		c := a.child(role, &bgUI{parent: a.ui, role: role, p: p, run: run, owner: a})
		a.runChild(run, c)
		rep, err := c.report(ctx, task)
		a.endRun(run, rep, err)
		return rep, err
	})
	a.crewMu.Lock()
	run.BgID = it.ID
	a.crewMu.Unlock()
	return it, nil
}

// endedNote takes the background work that ended since the last note and
// turns it into a note for the model ("" when nothing ended).
func (a *Agent) endedNote() string {
	var notes []string
	for _, it := range a.bg.TakeEnded() {
		notes = append(notes, tools.EndNote(it))
	}
	return strings.Join(notes, "\n\n")
}

// finishNote is said once when the model tries to end its turn: what ended
// meanwhile, and the background agents it started that still run.
func (a *Agent) finishNote() string {
	ended := a.endedNote()
	running := a.bg.RunningAgents()
	if len(running) == 0 {
		return ended
	}
	var names []string
	for _, it := range running {
		names = append(names, fmt.Sprintf("agent %d (%s)", it.ID, it.Label))
	}
	still := "[Kyro] Still running in the background: " + strings.Join(names, ", ") + ". "
	if a.cfg.Headless {
		still += "This run ends with your reply and stops them, so use jobs wait if you need their reports."
	} else {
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
}

func (s *bgUI) Event(e Event) {
	if s.owner != nil {
		s.owner.runEvent(s.run, e)
	}
	switch e.Kind {
	case EvToolStart:
		s.p.Doing(strings.TrimSpace(e.Tool + " " + e.Summary))
	case EvToolEnd:
		s.p.Done()
	case EvNotice:
		if e.Level == "warn" || e.Level == "error" {
			e.Sub = s.role
			s.parent.Event(e)
		}
	}
}

func (s *bgUI) Permission(ctx context.Context, r PermissionRequest) PermissionAnswer {
	r.Sub = s.role
	return s.parent.Permission(ctx, r)
}

func (s *bgUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return s.parent.Ask(ctx, q)
}
