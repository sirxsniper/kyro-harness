package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// Step is one tool call a subagent made.
type Step struct {
	Tool, Summary, Display string
	IsError                bool
	Took                   time.Duration
	Flags                  []string // its danger flags (Event.Flags)
	Unasked                bool     // it ran in Bypass where Auto would have asked
}

// Run is one subagent's work this session, for the work view: what it was
// asked, every step it took, its tokens and its report.
type Run struct {
	ID         int
	Role, Task string
	Phase      string // the workflow phase it was started in ("" outside a workflow)
	Background bool
	BgID       int // its number in the background list, when background
	Started    time.Time
	Ended      time.Time // zero while it runs
	State      string    // running, finished, failed, stopped
	Tokens     int64
	Activity   string // the step it is on now ("" between steps)
	// Steps are every step it took; Runs leaves them out (RunSteps has
	// them) and gives StepCount and the Last one: the screen reads the runs
	// many times a second, and a long session holds thousands of steps.
	Steps     []Step
	StepCount int
	Last      Step
	Report    string
}

type runRec struct {
	Run
	child     *Agent
	stepStart time.Time
}

const maxSteps = 300

// newRun records a subagent starting.
func (a *Agent) newRun(role, task string, background bool) *runRec {
	r := &runRec{Run: Run{Role: role, Task: task, Background: background, Started: time.Now(), State: "running"}}
	if _, wf := a.state.Snapshot(); wf != nil && wf.Phase != "done" {
		r.Phase = wf.Phase
	}
	a.crewMu.Lock()
	a.crewNext++
	r.ID = a.crewNext
	a.crew = append(a.crew, r)
	a.crewMu.Unlock()
	return r
}

func (a *Agent) runChild(r *runRec, c *Agent) {
	a.crewMu.Lock()
	r.child = c
	a.crewMu.Unlock()
}

// runEvent follows a subagent's tool calls.
func (a *Agent) runEvent(r *runRec, e Event) {
	if r == nil {
		return
	}
	a.crewMu.Lock()
	defer a.crewMu.Unlock()
	switch e.Kind {
	case EvStats:
		// Its request to the model: "waiting" until the first token, so a
		// slow or stalled server never reads as its last step still running.
		switch {
		case e.Stats.Stage == "waiting":
			r.Activity = "waiting for the model"
		case r.Activity == "waiting for the model":
			r.Activity = ""
		}
	case EvToolArgs:
		r.Activity = strings.TrimSpace(label(e.Tool)+" "+e.Summary) + fmt.Sprintf(" · writing, %s so far", charCount(e.Size))
	case EvToolStart:
		r.Activity = strings.TrimSpace(label(e.Tool) + " " + e.Summary)
		r.stepStart = time.Now()
	case EvToolEnd:
		r.Activity = ""
		if len(r.Steps) < maxSteps {
			r.Steps = append(r.Steps, Step{Tool: e.Tool, Summary: e.Summary, Display: e.Display, IsError: e.IsError, Took: time.Since(r.stepStart), Flags: e.Flags, Unasked: e.Unasked})
		}
	}
}

// endRun records how a subagent ended.
func (a *Agent) endRun(r *runRec, report string, err error) {
	a.crewMu.Lock()
	defer a.crewMu.Unlock()
	r.Ended, r.Activity = time.Now(), ""
	switch {
	case err == nil:
		r.State, r.Report = "finished", report
	case errors.Is(err, context.Canceled):
		r.State, r.Report = "stopped", "stopped before it finished"
		if strings.TrimSpace(report) != "" {
			r.Report = report
		}
	default:
		r.State, r.Report = "failed", err.Error()
	}
	if r.child != nil {
		r.Tokens = r.child.Tokens()
		r.child = nil // its conversation (files read, command output) is not kept for the session
	}
	a.agentEndHooks(r.Role, r.Task, r.State, r.Report)
}

// tellAgent passes a message to a running subagent by its number in the
// background list; it reads it at its next step.
func (a *Agent) tellAgent(id int, text string) error {
	a.crewMu.Lock()
	var c *Agent
	for _, r := range a.crew {
		if r.BgID == id && r.child != nil && r.State == "running" {
			c = r.child
		}
	}
	a.crewMu.Unlock()
	if c == nil {
		return fmt.Errorf("agent %d is not running", id)
	}
	c.Tell(text)
	return nil
}

// runActivity sets what a subagent is doing when it is not a step of its
// own, such as waiting for a free slot.
func (a *Agent) runActivity(r *runRec, what string) {
	a.crewMu.Lock()
	r.Activity = what
	a.crewMu.Unlock()
}

// Runs lists the subagents of this session, oldest first.
func (a *Agent) Runs() []Run {
	a.crewMu.Lock()
	defer a.crewMu.Unlock()
	out := make([]Run, 0, len(a.crew))
	for _, r := range a.crew {
		c := r.Run
		c.Steps, c.StepCount = nil, len(r.Steps)
		if n := len(r.Steps); n > 0 {
			c.Last = r.Steps[n-1]
		}
		if r.child != nil && r.Ended.IsZero() {
			c.Tokens = r.child.Tokens()
		}
		out = append(out, c)
	}
	return out
}

// RunSteps is every step one run took (for the work view's detail).
func (a *Agent) RunSteps(id int) []Step {
	a.crewMu.Lock()
	defer a.crewMu.Unlock()
	for _, r := range a.crew {
		if r.ID == id {
			return append([]Step(nil), r.Steps...)
		}
	}
	return nil
}

// charCount is a size in characters, short: "840 characters", "14.2k characters".
func charCount(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d characters", n)
	}
	return fmt.Sprintf("%.1fk characters", float64(n)/1000)
}

// label names a tool the way the screen does, for activity lines.
func label(tool string) string {
	switch tool {
	case "read_file":
		return "Read"
	case "write_file":
		return "Write"
	case "edit":
		return "Edit"
	case "glob":
		return "Find"
	case "grep_search":
		return "Search"
	case "repo_map":
		return "Map"
	case "run_shell_command":
		return "Shell"
	case "web_search":
		return "Web"
	case "web_fetch":
		return "Fetch"
	case "lsp":
		return "Code"
	}
	return tool
}
