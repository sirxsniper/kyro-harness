package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/cloud"
	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// headlessUI prints the reply and tool lines to the terminal.
type headlessUI struct {
	mu    sync.Mutex // subagents and background work send events from their own goroutines
	text  strings.Builder
	last  string
	quiet bool
	tools []toolRecord
	limit string // the weekly limit notice, when the week ended or refused
	// refusal says why the model declined to answer (one line); the text
	// that reply streamed is not kept.
	refusal string
	media   []map[string]any // the files the run's calls made (Kyro Cloud's)
}

type toolRecord struct {
	Tool    string `json:"tool"`
	Summary string `json:"summary"`
	Result  string `json:"result"`
	Error   bool   `json:"error,omitempty"`
}

func (h *headlessUI) Event(e agent.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch e.Kind {
	case agent.EvText:
		if e.Sub == "" {
			h.text.WriteString(e.Text)
		}
	case agent.EvReplyDone:
		if e.Sub == "" {
			if e.Refusal != "" {
				// Not a reply: neither it nor an earlier step's words
				// are the answer.
				h.refusal, h.last = e.Refusal, ""
			} else if t := strings.TrimSpace(h.text.String()); t != "" {
				h.last = t
			}
			h.text.Reset()
		}
	case agent.EvToolEnd:
		// The result is what the display adds to the summary, so a file
		// the summary names is named once.
		result := agent.AfterPath(e.Tool, e.Summary, e.Display)
		h.tools = append(h.tools, toolRecord{Tool: e.Tool, Summary: e.Summary, Result: result, Error: e.IsError})
		if e.Sub == "" {
			// A file a call made is said on stderr in every output, and
			// listed in the JSON's media.
			for _, m := range e.Media {
				fmt.Fprintln(os.Stderr, savedLine(m))
				h.media = append(h.media, mediaJSON(m))
			}
		}
		if h.quiet {
			return
		}
		mark := "▸"
		if e.IsError {
			mark = "✗"
		}
		fmt.Fprintln(os.Stderr, toolLine(mark, e.Tool, e.Summary, result))
	case agent.EvNotice, agent.EvCompacted:
		if e.Level == "limit" {
			h.limit = e.Text
		}
		if !h.quiet {
			fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
		}
	case agent.EvBackground:
		if !h.quiet && e.Text != "" {
			fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
		}
	case agent.EvGoal:
		// A long goal says each turn it takes, so it never looks stuck.
		if !h.quiet {
			fmt.Fprintf(os.Stderr, "  · %s\n", e.Text)
		}
	}
}

// toolLine is a tool's progress line: its mark, its name, its summary and
// what its result adds to it.
func toolLine(mark, tool, summary, result string) string {
	line := "  " + mark + " " + tool
	if summary != "" {
		line += " " + summary
	}
	if result != "" {
		line += " · " + result
	}
	return line
}

func (h *headlessUI) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	return agent.PermissionAnswer{Allow: false, Reason: "headless mode cannot approve; use --mode auto or full"}
}

func (h *headlessUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	return "", fmt.Errorf("no one to ask in headless mode")
}

func runHeadless(cfg agent.Config, prompt string, resumed []provider.Message, asJSON bool, agents []agent.CustomAgent) error {
	ui := &headlessUI{quiet: asJSON}
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	if resumed != nil {
		a.LoadMessages(resumed)
		a.Resume()
	}
	ctx, stop := stopContext()
	defer stop()
	if cfg.Ext != nil {
		for _, n := range cfg.Ext.Plugins.TakeNotices() {
			fmt.Fprintf(os.Stderr, "  ! %s\n", n)
		}
		cfg.Ext.MCP.WaitAll(ctx)
		for _, n := range cfg.Ext.MCP.TakeNotices() {
			fmt.Fprintf(os.Stderr, "  ! %s\n", n)
		}
	}
	t := runTask(ctx, a, cfg.Commands, prompt)
	end := func() error { return runEnd(a, ui.limit, ui.refusal, t.goal) }
	ans := takeAnswer(ctx, a, cfg.Answer, &t, func() string { return ui.last }, end)
	err := t.ended(ctx)
	stopped := a.StopJobs()
	if t.reply != "" {
		ui.last = t.reply
	} else if s := a.Answer(); s != "" && ui.refusal == "" {
		ui.last = s // the report, when a note of Kyro's drew a shorter reply after it
	} else if t.command && ui.last == "" && ui.refusal == "" {
		msgs := a.Messages()
		if n := len(msgs); n > 0 {
			if s, ok := msgs[n-1].Content.(string); ok {
				ui.last = s
			}
		}
	}
	if asJSON {
		st := a.Stats()
		nonNil := func(l []string) []string {
			if l == nil {
				return []string{}
			}
			return l
		}
		if ui.tools == nil {
			ui.tools = []toolRecord{}
		}
		reply := ui.last
		if ui.refusal == "" {
			reply = lastReply(a, reply)
		}
		out := map[string]any{
			"reply": reply, "tools": ui.tools, "verified": !a.State().Unverified(), "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
			"evidence": nonNil(a.State().Evidence), "changed_files": nonNil(a.State().ChangedFiles()),
			"model": st.Model, "context_used": st.CtxUsed, "cache_percent": st.CachePct,
		}
		if err != nil {
			out["error"] = err.Error()
		}
		if ui.limit != "" {
			out["weekly_limit"] = ui.limit
		}
		if ui.refusal != "" {
			out["refusal"] = ui.refusal
		}
		if g := goalJSON(a.State().GoalSnapshot()); g != nil {
			out["goal"] = g
		}
		if len(stopped) > 0 {
			out["stopped"] = stoppedJSON(stopped)
		}
		if pics := picturesJSON(a.State()); len(pics) > 0 {
			out["pictures"] = pics
		}
		if len(ui.media) > 0 {
			out["media"] = ui.media
		}
		ans.into(out)
		b, _ := json.MarshalIndent(out, "", "  ")
		fmt.Println(string(b))
		if err != nil {
			return &exitCode{code: 1, err: err, reported: true}
		}
		return ans.end(end())
	}
	if ans.json != nil && len(ans.wrong) == 0 {
		fmt.Println(string(ans.json)) // the JSON alone, without a code fence
	} else if ui.last != "" {
		fmt.Println(ui.last)
	}
	if len(stopped) > 0 {
		fmt.Fprintln(os.Stderr, "  · Stopped what the run left running: "+tools.StoppedLine(stopped))
	}
	if err != nil {
		return err
	}
	if pics := a.State().Pictures(time.Time{}); len(pics) > 0 {
		// The pictures as they were taken, which the reply's claims of
		// pictures go by.
		fmt.Fprintln(os.Stderr, "  · Pictures:")
		for _, p := range pics {
			fmt.Fprintln(os.Stderr, "      "+pictureLine(a.State(), p))
		}
	}
	ended := ans.end(end())
	switch {
	case ended != nil && ended.(*exitCode).code == 8:
		fmt.Fprintln(os.Stderr, "  ! The answer does not fit the schema: "+strings.Join(ans.wrong, "; "))
	case ended != nil && ended.(*exitCode).code == 4:
		fmt.Fprintln(os.Stderr, "  ! Goal not met: "+goalWhy(a.State().GoalSnapshot()))
	case ended != nil && ended.(*exitCode).code == 2 && a.State().ChecksFailed():
		fmt.Fprintln(os.Stderr, "  ! Checks failing: the project's checks did not pass after the last change")
	case ended != nil && ended.(*exitCode).code == 2:
		fmt.Fprintln(os.Stderr, "  ! Not verified: nothing proved the work after the last change, and the reply does not say so")
	case ended == nil && a.State().Unverified() && a.State().Trivial():
		fmt.Fprintln(os.Stderr, "  · Not checked: a small change (docs, comments or a line or two)")
	case ended == nil && a.State().Unverified():
		fmt.Fprintln(os.Stderr, "  · Not verified: the reply says why")
	}
	return ended
}

// savedLine is a file a call made, as a run without the screen says it on
// stderr: "  · saved <path> · 1024×1024 · 2.1 MB", a song's length in
// place of the sides.
func savedLine(m tools.Media) string {
	line := "  · saved " + m.Path
	switch {
	case m.Kind == "audio":
		line += " · " + cloud.Length(m.Seconds)
	case m.Width > 0:
		line += fmt.Sprintf(" · %d×%d", m.Width, m.Height)
	}
	if m.Bytes > 0 {
		line += " · " + cloud.Size(m.Bytes)
	}
	return line
}

// mediaJSON is a file a call made, as the JSON output lists it.
func mediaJSON(m tools.Media) map[string]any {
	j := map[string]any{"kind": m.Kind, "path": m.Path, "mime": m.MIME, "bytes": m.Bytes}
	if m.Width > 0 {
		j["width"], j["height"] = m.Width, m.Height
	}
	if m.Seconds > 0 {
		j["seconds"] = m.Seconds
	}
	if m.Title != "" {
		j["title"] = m.Title
	}
	if len(m.Also) > 0 {
		j["also"] = m.Also
	}
	return j
}

// stoppedJSON is what a run left running and Kyro stopped at its end, for
// a JSON result: each job's id, command and ports.
func stoppedJSON(items []agent.BackgroundItem) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, it := range items {
		j := map[string]any{"job": it.ID, "command": it.Label}
		if len(it.Ports) > 0 {
			j["ports"] = it.Ports
		}
		out = append(out, j)
	}
	return out
}

// picturesJSON is every picture the run took, as the result lists it: the
// page, its size, all of it or not, after what, and whether it counts.
func picturesJSON(st *tools.State) []map[string]any {
	var out []map[string]any
	last := st.LastChange()
	for _, p := range st.Pictures(time.Time{}) {
		m := map[string]any{"n": p.N, "of": p.Place, "width": p.W, "height": p.H, "full_page": p.Full, "reviewed": p.Reviewed,
			"after_last_change": !p.At.Before(last)}
		if p.Address != "" {
			m["url"] = p.Address
		}
		if p.State != "" {
			m["state"] = p.State
		}
		if p.Covered != "" {
			m["covered_by"] = p.Covered
		}
		if p.NoProof != "" {
			m["no_proof"] = p.NoProof
		}
		out = append(out, m)
	}
	return out
}

// pictureLine is a picture as the end of a run lists it, with whether it
// counts.
func pictureLine(st *tools.State, p tools.Pic) string {
	line := p.Line()
	switch {
	case p.NoProof != "":
		line += " (no proof: " + p.NoProof + ")"
	case !p.Reviewed:
		line += " (not reviewed)"
	}
	if p.At.Before(st.LastChange()) {
		line += " (before the last change)"
	}
	return line
}

// runEnd is how a finished one-task run ends, the same for text, json and
// stream-json: exit code 3 when the server refused it for the weekly limit,
// 5 when the model declined to answer (refusal, already said), 4 when the
// run worked on a goal (goal) that is not met at its end, 2 when the
// project's checks fail after the last change or the work is not verified
// and the reply does not say so (a trivial change aside), else nil. kyro
// exits with the code after everything is stopped.
func runEnd(a *agent.Agent, limit, refusal string, goal bool) error {
	if w := a.Week(); limit != "" && w != nil && w.State == "closed" {
		return &exitCode{code: 3, reported: true}
	}
	if refusal != "" {
		return &exitCode{code: 5, reported: true}
	}
	if g := a.State().GoalSnapshot(); goal && g != nil && g.Status != "met" {
		return &exitCode{code: 4, reported: true}
	}
	st := a.State()
	if st.Unverified() && (st.ChecksFailed() || !st.Trivial() && !agent.SaysNotVerified(lastReply(a, ""))) {
		return &exitCode{code: 2, reported: true}
	}
	return nil
}

// task is how a one-task run went: its error, a reply Kyro gave itself (a
// /goal command of its own), whether it ran a work command, and whether it
// worked on a goal.
type task struct {
	err     error
	reply   string
	command bool
	goal    bool
}

// ended is the run's error: its own, or that it was stopped (Ctrl+C, kyro
// stop) before it was done.
func (t task) ended(ctx context.Context) error {
	if t.err == nil && ctx.Err() != nil {
		return errors.New("stopped before it was done")
	}
	return t.err
}

// runTask runs the prompt of a one-task run: a work command, /goal's own
// commands (kyro -c -p "/goal resume" carries a paused goal on), or a
// message. A goal kept active from before carries on after a message, and
// so does one the run agreed; the words that only read or hold a goal
// (status, pause, clear) do not work on it, so they never end a run with
// code 4. No one is asked before a new goal replaces one still set: the run
// says it replaced it.
func runTask(ctx context.Context, a *agent.Agent, cmds map[string]*commands.Command, prompt string) task {
	before := a.State().GoalSnapshot()
	t := task{goal: before != nil && before.Status == "active"}
	worked := func() { t.goal = t.goal || goalBegan(before, a.State().GoalSnapshot()) }
	name, args, _ := strings.Cut(strings.TrimPrefix(prompt, "/"), " ")
	c := cmds[name]
	if !strings.HasPrefix(prompt, "/") || c == nil {
		t.err = a.Run(ctx, prompt)
		worked()
		return t
	}
	t.command = true
	if name != "goal" {
		t.err = a.RunCommand(ctx, c, args)
		worked()
		return t
	}
	word, own := agent.GoalWord(args)
	switch {
	case strings.TrimSpace(args) == "" && before != nil && !before.Over():
		word, own = "status", true
	case !own:
		if no := tools.GoalTooLongRefusal(args); no != "" {
			t.err = errors.New(no)
			return t
		}
		if _, wf := a.State().Snapshot(); tools.OtherWork(before, wf) {
			t.err = errors.New(tools.OtherWorkRefusal(wf, "set a goal"))
			return t
		}
		if before != nil && (before.Status == "active" || before.Status == "paused" || before.Status == "blocked") {
			a.Notice("Replaced the goal: "+tools.FullStop(before.Words()), "info")
		}
		t.goal = strings.TrimSpace(args) != ""
		t.err = a.RunCommand(ctx, c, args)
		worked()
		return t
	}
	t.goal = false
	switch word {
	case "resume":
		_, wf := a.State().Snapshot()
		if no := agent.GoalResumeRefusal(before, wf, false); no != "" {
			t.err = errors.New(no)
			return t
		}
		t.goal = true
		t.err = a.ResumeGoal(ctx)
	case "pause":
		if !a.PauseGoal("you paused it") {
			t.reply = "No goal is running."
			return t
		}
		t.reply = "Goal paused: you paused it. /goal resume carries it on; /goal clear ends it."
	case "clear":
		text, flow := a.ClearGoal()
		switch {
		case text == "":
			t.reply = "No goal is set."
		case flow:
			a.StopWorkflow("the user cleared the goal")
			t.reply = "Goal cleared: " + tools.FullStop(text) + " Its workflow stopped; the files stay as they are."
		default:
			t.reply = "Goal cleared: " + tools.FullStop(text)
		}
	default:
		t.reply = agent.GoalSummary(before)
	}
	return t
}

// goalBegan reports whether a run set a goal working: after it, a goal is
// agreed that was not before it (none was set, the one set was still being
// agreed, or it is another goal).
func goalBegan(before, after *tools.Goal) bool {
	return after != nil && after.Status != "agreeing" && (before == nil || before.Status == "agreeing" || !after.Set.Equal(before.Set))
}

// goalWhy is why a goal is not met, for the line a run ends with.
func goalWhy(g *tools.Goal) string {
	switch {
	case g == nil:
		return "no goal is set"
	case g.Status == "agreeing":
		return "its criteria were not agreed"
	case g.Why != "":
		return g.Why
	}
	return strings.ReplaceAll(g.Status, "_", " ")
}

// goalJSON is a goal as the JSON output gives it (nil for none).
func goalJSON(g *tools.Goal) map[string]any {
	if g == nil {
		return nil
	}
	crit := []map[string]any{}
	for _, c := range g.Criteria {
		result := "not_run"
		if c.Now != "" {
			result = c.Now
		}
		crit = append(crit, map[string]any{"check": c.Check, "proves": c.Proves, "result": result})
	}
	return map[string]any{"text": g.Text, "status": g.Status, "why": g.Why, "criteria": crit, "turns": g.Turns,
		"automatic_turns": g.AutoTotal, "tokens": g.TokensSpent, "seconds": int(g.Took().Seconds())}
}
