package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// opened is the session kyro -c goes on with.
type opened struct {
	log     *session.Log // nil when there is none to go on with
	resumed []provider.Message
	// copyOf is the session another Kyro window has open, which keeps any
	// workflow it holds, when log goes on from it in a copy ("" otherwise).
	copyOf string
	notice string // for the screen, when this is not simply the last session
}

const (
	copyNotice     = "The last session is open in another Kyro window, so this one goes on in a copy of it."
	backNotice     = "The last session is a copy made while this one was open in another Kyro window. This one holds the workflow, so Kyro goes on here; /resume opens the copy."
	backGoalNotice = "The last session is a copy made while this one was open in another Kyro window. This one holds the goal, so Kyro goes on here; /resume opens the copy."
)

// openLast opens the last session in sessDir for kyro -c, with its
// conversation. When another Kyro has it open, this one goes on in a copy,
// so the two conversations do not mix in one file. The workflow and the
// goal stay with the other Kyro, where its agents may be at work: the copy
// does not take them, and copyOf names the session that has them. Once
// that Kyro has closed, kyro -c goes back from the copy to the session with
// the workflow or the goal. When
// an earlier kyro -c already went back there and another Kyro has that
// session open now, this one goes on in a fresh copy of its latest
// conversation, not in the older copy. The log is nil when there is no
// session to go on with.
func openLast(sessDir string) (opened, error) {
	list := session.List(sessDir)
	if len(list) == 0 {
		return opened{}, nil
	}
	last := list[0].Path
	held := "" // the session with the workflow or the goal, still open in another window
	if from, work, back := copiedFrom(last); from != "" {
		log, err := session.Append(from)
		if err == nil {
			msgs, _ := session.Load(from)
			// A later kyro -c comes back here too, until the copy is written to.
			log.Event("return", map[string]any{"from": filepath.Base(last)})
			o := opened{log: log, resumed: msgs}
			switch work {
			case "workflow":
				o.notice = backNotice
			case "goal":
				o.notice = backGoalNotice
			}
			return o, nil
		}
		if errors.Is(err, session.ErrInUse) {
			if back {
				// The user went on in that session, which another Kyro
				// has open now: the copy holds an older conversation.
				msgs, _ := session.Load(from)
				if log, err = newCopy(sessDir, from, msgs); err != nil {
					return opened{}, err
				}
				return opened{log: log, resumed: msgs, copyOf: from, notice: copyNotice}, nil
			}
			if work != "" {
				held = from
			}
		}
	}
	resumed, _ := session.Load(last)
	log, err := session.Append(last)
	switch {
	case err == nil:
		return opened{log: log, resumed: resumed, copyOf: held}, nil
	case !errors.Is(err, session.ErrInUse):
		return opened{resumed: resumed}, nil // a session that cannot be opened: a new one is started
	}
	if log, err = newCopy(sessDir, last, resumed); err != nil {
		return opened{}, err
	}
	o := opened{log: log, resumed: resumed, copyOf: last, notice: copyNotice}
	if held != "" {
		o.copyOf = held
	}
	return o, nil
}

// newCopy starts a session in sessDir that goes on from the conversation of
// the session at of, and names that session in its fork record.
func newCopy(sessDir, of string, msgs []provider.Message) (*session.Log, error) {
	log, err := session.New(sessDir)
	if err != nil {
		return nil, err
	}
	// Pictures are in a conversation read back only when its session kept
	// them: the copy keeps them as well, so it reads back as the
	// conversation sent from it, and the signed reasoning after a picture
	// is not refused when it is resumed.
	if session.HasPictures(msgs...) {
		log.KeepImages(true)
	}
	log.Reset(msgs)
	// The marks of the calls it holds (danger flags, unasked), so the copy
	// reopens with the same chips.
	agent.CopyCallMarks(log, of, msgs)
	// So are the system prompt and the MCP tools it was sent with, for the
	// same reason: the copy lists the tools the original listed.
	if sys, ok := session.SentSystem(of); ok {
		log.System(sys)
	}
	if names, ok := session.SentMCPTools(of); ok {
		log.MCPTools(names)
	}
	if level, ok := session.SavedEffort(of); ok {
		log.Effort(level) // the copy goes on at the level the session used
	}
	for _, e := range session.Events(of, "reasoning_field") {
		log.Event("reasoning_field", e.Data) // and sends the reasoning back from its first request
	}
	log.Event("fork", map[string]any{"messages": len(msgs), "of": filepath.Base(of)})
	return log, nil
}

// copiedFrom follows the last session, when it is a copy kyro -c made of a
// session open in another window, back to the session it copied. It returns
// that session when kyro -c goes on there instead: when it holds a running
// workflow or a goal still set, which the copy left with it (work is then
// "workflow" or "goal"), or when an earlier kyro -c already went back to it
// from the last session, which nothing has written to since (back is then
// true). Only a copy with no workflow or goal of its own is followed,
// through at most a few copies of copies.
func copiedFrom(last string) (from, work string, back bool) {
	var changed time.Time
	if fi, err := os.Stat(last); err == nil {
		changed = fi.ModTime()
	}
	path, seen := last, map[string]bool{last: true}
	evs := session.LastEvents(last, "state", "fork")
	for range 8 {
		if ownWork(evs["state"]) {
			return "", "", false
		}
		of := forkOf(path, evs["fork"])
		if of == "" || seen[of] {
			return "", "", false
		}
		seen[of] = true
		path = of
		evs = session.LastEvents(path, "state", "fork", "return")
		work = heldWork(evs["state"])
		r, ok := evs["return"]
		back = ok && returnedFrom(r) == filepath.Base(last) && !changed.After(r.T)
		if work != "" || back {
			return path, work, back
		}
	}
	return "", "", false
}

// forkOf is the session a copy's fork record names, in the copy's folder
// ("" when it names none, as a /fork does not).
func forkOf(path string, e session.Event) string {
	var f struct {
		Of string `json:"of"`
	}
	if json.Unmarshal(e.Data, &f) != nil || filepath.Base(f.Of) != f.Of || !strings.HasSuffix(f.Of, ".jsonl") {
		return ""
	}
	return filepath.Join(filepath.Dir(path), f.Of)
}

// returnedFrom is the copy a return record names.
func returnedFrom(e session.Event) string {
	var r struct {
		From string `json:"from"`
	}
	json.Unmarshal(e.Data, &r)
	return r.From
}

// ownWork says whether a state record holds a workflow, running or done, or
// a goal: a copy with either is a conversation of its own. A task list alone
// does not count, since the model keeps one for any work.
func ownWork(e session.Event) bool {
	var rec tools.StateRecord
	return json.Unmarshal(e.Data, &rec) == nil && (rec.Workflow != nil || rec.GoalState != nil)
}

// heldWork says what a state record holds that a copy leaves with it:
// "workflow" for a workflow that is not done, "goal" for a goal still set
// (being agreed, active, paused or blocked) with no such workflow, else "".
// A workflow an older Kyro kept in its plan phase is not reopened, so it
// does not count.
func heldWork(e session.Event) string {
	var rec tools.StateRecord
	if json.Unmarshal(e.Data, &rec) != nil {
		return ""
	}
	if w := rec.Workflow; w != nil && w.Phase != "done" && w.Phase != "plan" {
		return "workflow"
	}
	switch g := rec.GoalState; {
	case g == nil:
	case g.Status == "agreeing", g.Status == "active", g.Status == "paused", g.Status == "blocked":
		return "goal"
	}
	return ""
}

// copyNoticeFor is the copy notice for a copy of the session at of: when a
// background session holds it, the notice names it, with its address and
// how to go on in it here.
func copyNoticeFor(of string) string {
	if of == "" {
		return copyNotice
	}
	e, ok := bg.HolderOf(of)
	if !ok || e.Kind != bg.KindRemote || e.ID == "" {
		return copyNotice
	}
	shared := ""
	if e.Remote != nil && e.Remote.URL != "" {
		shared = ", shared at " + e.Remote.URL
	}
	return fmt.Sprintf("The last session runs in the background (%s%s), so this one goes on in a copy. kyro stop %s first to go on in it here.", e.ID, shared, e.ID)
}

// openInFolder opens the last conversation in a folder that holds one
// program's sessions (--session-dir with -c), or none when it has none: a
// new one is started then. It never goes on in a copy: a conversation
// another Kyro Code has open is an error, as two processes must never
// write one conversation and a copy would part it in two.
func openInFolder(dir string) (*session.Log, []provider.Message, error) {
	list := session.List(dir)
	if len(list) == 0 {
		return nil, nil, nil
	}
	last := list[0].Path
	msgs, _ := session.Load(last)
	log, err := session.Append(last)
	if errors.Is(err, session.ErrInUse) {
		return nil, nil, fmt.Errorf("the conversation in %s is open in another Kyro Code: it must end first (--session-dir never goes on in a copy)", dir)
	}
	if err != nil {
		return nil, nil, err
	}
	return log, msgs, nil
}
