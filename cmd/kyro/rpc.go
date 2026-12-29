package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/session"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Two ways for programs (scripts, editors) to drive Kyro, one JSON object a
// line on stdout:
//
//	kyro -p "task" --output stream-json   one task, its events as they happen
//	kyro --rpc                            commands on stdin, events on stdout
//
// RPC commands: {"type":"prompt","text":"..."}, {"type":"steer","text":"..."}
// (read at the next step), {"type":"abort"} (stops a turn or a compaction),
// {"type":"compact"} (runs like a turn; "compacted" when done), {"type":"new"},
// {"type":"get_messages"}, {"type":"get_state"}, and answers:
// {"type":"answer","id":"q1","text":"..."} to an "ask" event,
// {"type":"permission_answer","id":"p1","allow":true} to a "permission" one.
// An "ask" event has the question, its header, its choices with details
// (what each means), recommended (the index of the recommended choice, -1
// for none), other and other_detail (the last choice, answered in the
// user's own words; empty when there are no choices), and show when there is a document to read first: a
// plan, the checks or a goal's criteria.

// jsonUI writes the agent's events as JSON lines; in RPC mode it asks the
// program for permissions and answers, otherwise it refuses them.
type jsonUI struct {
	mu      sync.Mutex
	w       io.Writer
	rpc     bool
	seq     int
	waiting map[string]chan string
	text    strings.Builder
	last    string
	limit   string           // the weekly limit notice, when the week ended or refused
	refusal string           // why the model declined to answer, in one line
	media   []map[string]any // the files the calls made (Kyro Cloud's), for the result
}

func newJSONUI(w io.Writer, rpc bool) *jsonUI {
	return &jsonUI{w: w, rpc: rpc, waiting: map[string]chan string{}}
}

// begin forgets the reply of the turn before, finished or cut off, so a new
// prompt's reply holds only its own text.
func (u *jsonUI) begin() {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.text.Reset()
	u.last, u.refusal = "", ""
}

// reply is the last finished reply of the turn.
func (u *jsonUI) reply() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.last
}

// refused is why the model declined to answer in this turn ("" when it did
// not).
func (u *jsonUI) refused() string {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.refusal
}

func (u *jsonUI) send(v map[string]any) {
	b, _ := json.Marshal(v)
	u.mu.Lock()
	defer u.mu.Unlock()
	u.w.Write(append(b, '\n'))
}

func (u *jsonUI) Event(e agent.Event) {
	ev := map[string]any{}
	switch e.Kind {
	case agent.EvText:
		if e.Sub != "" {
			return
		}
		u.mu.Lock()
		u.text.WriteString(e.Text)
		u.mu.Unlock()
		ev = map[string]any{"type": "text", "text": e.Text}
	case agent.EvReplyDone:
		if e.Sub != "" {
			return
		}
		u.mu.Lock()
		if e.Refusal != "" {
			// What streamed is not a reply, nor is an earlier step's text
			// the answer.
			u.refusal, u.last = e.Refusal, ""
		} else if t := strings.TrimSpace(u.text.String()); t != "" {
			u.last = t
		}
		u.text.Reset()
		u.mu.Unlock()
		ev = map[string]any{"type": "reply_done"}
		if e.Refusal != "" {
			ev["refusal"] = e.Refusal
		}
	case agent.EvToolStart:
		ev = map[string]any{"type": "tool_start", "tool": e.Tool, "summary": e.Summary}
		toolMarks(ev, e)
	case agent.EvToolEnd:
		// the result goes on from the summary, so a file is named once
		ev = map[string]any{"type": "tool_end", "tool": e.Tool, "summary": e.Summary, "result": agent.AfterPath(e.Tool, e.Summary, e.Display), "error": e.IsError}
		toolMarks(ev, e)
		if e.Auto {
			ev["by_kyro"] = true
		}
		if len(e.Media) > 0 && e.Sub == "" {
			var ms []map[string]any
			for _, m := range e.Media {
				ms = append(ms, mediaJSON(m))
			}
			ev["media"] = ms
			u.mu.Lock()
			u.media = append(u.media, ms...)
			u.mu.Unlock()
		}
	case agent.EvNotice, agent.EvCompacted:
		if e.Level == "limit" && e.Sub == "" {
			u.mu.Lock()
			u.limit = e.Text
			u.mu.Unlock()
		}
		ev = map[string]any{"type": "notice", "level": e.Level, "text": e.Text}
	case agent.EvTurnEnd:
		ev = map[string]any{"type": "turn_end", "checks": checksWord(e.Unverified, e.NoChecks)}
		if e.Suggest != "" {
			ev["suggestion"] = e.Suggest
		}
	case agent.EvGoal:
		ev = map[string]any{"type": "goal", "event": e.Summary, "line": e.Text}
		if g := goalJSON(e.Goal); g != nil {
			ev["goal"] = g
		}
	default:
		return
	}
	if e.Sub != "" {
		ev["agent"] = e.Sub
	}
	u.send(ev)
}

// toolMarks adds a call's danger flags and whether it ran unasked in
// Bypass: flags is always a list ([] for none), unasked always there.
func toolMarks(ev map[string]any, e agent.Event) {
	flags := e.Flags
	if flags == nil {
		flags = []string{}
	}
	ev["flags"], ev["unasked"] = flags, e.Unasked
}

// checksWord says where the work stands: "checked", "failing" or "not_checked".
func checksWord(unverified, noChecks bool) string {
	switch {
	case !unverified:
		return "checked"
	case noChecks:
		return "not_checked"
	}
	return "failing"
}

// wait sends a request event and waits for the program's answer.
func (u *jsonUI) wait(ctx context.Context, kind string, ev map[string]any) (string, error) {
	u.mu.Lock()
	u.seq++
	id := fmt.Sprintf("%s%d", kind[:1], u.seq)
	ch := make(chan string, 1)
	u.waiting[id] = ch
	u.mu.Unlock()
	ev["type"], ev["id"] = kind, id
	u.send(ev)
	select {
	case a := <-ch:
		return a, nil
	case <-ctx.Done():
		u.mu.Lock()
		delete(u.waiting, id)
		u.mu.Unlock()
		return "", ctx.Err()
	}
}

// answer delivers the program's answer to a waiting request.
func (u *jsonUI) answer(id, text string) bool {
	u.mu.Lock()
	ch, ok := u.waiting[id]
	delete(u.waiting, id)
	u.mu.Unlock()
	if ok {
		ch <- text
	}
	return ok
}

func (u *jsonUI) Permission(ctx context.Context, r agent.PermissionRequest) agent.PermissionAnswer {
	if !u.rpc {
		return agent.PermissionAnswer{Allow: false, Reason: "headless mode cannot approve; use --mode auto or full"}
	}
	ev := map[string]any{"tool": r.Tool, "summary": r.Summary}
	if r.Verdict.Ask != "" {
		ev["ask"] = r.Verdict.Ask // what it would stop, or run as whom
	}
	a, err := u.wait(ctx, "permission", ev)
	if err != nil || a != "allow" {
		return agent.PermissionAnswer{Allow: false, Reason: "the user declined"}
	}
	return agent.PermissionAnswer{Allow: true}
}

func (u *jsonUI) Ask(ctx context.Context, q tools.Question) (string, error) {
	if !u.rpc {
		return "", fmt.Errorf("no one to ask in headless mode")
	}
	// Everything the screen shows of the question: the label above it, what
	// each choice means, the recommended one (its index in choices, -1 for
	// none) and the last choice, which takes the user's own words (none for
	// a question with no choices: it is answered in words only).
	other, otherDetail := q.Other, q.OtherDetail
	switch {
	case len(q.Options) == 0:
		other, otherDetail = "", ""
	case other == "":
		other, otherDetail = "Something else", "type your own answer"
	}
	details := make([]string, len(q.Options))
	copy(details, q.Details)
	rec := q.Recommended
	if rec < 0 || rec >= len(q.Options) {
		rec = -1
	}
	ev := map[string]any{"question": q.Text, "header": q.Header, "choices": q.Options, "details": details, "recommended": rec, "other": other, "other_detail": otherDetail}
	if q.Show != "" {
		ev["show"] = q.Show
	}
	return u.wait(ctx, "ask", ev)
}

// runStreamJSON runs one task and writes its events to out, then a result
// line. It ends with the same codes as the other outputs (see runEnd). A
// work command runs as it does with the other outputs.
func runStreamJSON(cfg agent.Config, prompt string, resumed []provider.Message, agents []agent.CustomAgent, out io.Writer) error {
	ui := newJSONUI(out, false)
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	if resumed != nil {
		a.LoadMessages(resumed)
		a.Resume()
	}
	ctx, stop := stopContext()
	defer stop()
	if cfg.Ext != nil {
		cfg.Ext.MCP.WaitAll(ctx)
		for _, n := range cfg.Ext.MCP.TakeNotices() { // a server that did not start
			a.Notice(n, "warn")
		}
	}
	t := runTask(ctx, a, cfg.Commands, prompt)
	limited := func() string {
		ui.mu.Lock()
		defer ui.mu.Unlock()
		return ui.limit
	}
	end := func() error { return runEnd(a, limited(), ui.refused(), t.goal) }
	ans := takeAnswer(ctx, a, cfg.Answer, &t, ui.reply, end)
	err := t.ended(ctx)
	stopped := a.StopJobs()
	reply := ui.reply()
	if s := a.Answer(); s != "" && ui.refused() == "" {
		reply = s
	}
	if t.reply != "" {
		reply = t.reply
	}
	res := map[string]any{"type": "result", "reply": reply, "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
		"changed_files": nonEmpty(a.State().ChangedFiles())}
	if err != nil {
		res["error"] = err.Error()
	}
	if refusal := ui.refused(); refusal != "" {
		res["refusal"] = refusal
	}
	if g := goalJSON(a.State().GoalSnapshot()); g != nil {
		res["goal"] = g
	}
	if limit := limited(); limit != "" {
		res["weekly_limit"] = limit
	}
	if len(stopped) > 0 {
		res["stopped"] = stoppedJSON(stopped)
	}
	if pics := picturesJSON(a.State()); len(pics) > 0 {
		res["pictures"] = pics
	}
	ui.mu.Lock()
	if len(ui.media) > 0 {
		res["media"] = ui.media
	}
	ui.mu.Unlock()
	ans.into(res)
	ui.send(res)
	if err != nil {
		return &exitCode{code: 1, err: err, reported: true}
	}
	return ans.end(end())
}

func nonEmpty(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

// runRPC serves commands from stdin until it closes; resumed is the
// conversation to go on with (kyro --rpc -c), nil for a new one.
func runRPC(cfg agent.Config, agents []agent.CustomAgent, resumed []provider.Message, newSession func() (*session.Log, error), stdin io.Reader, stdout io.Writer) error {
	ui := newJSONUI(stdout, true)
	a := agent.New(cfg, ui)
	a.SetAgents(agents)
	if resumed != nil {
		a.LoadMessages(resumed)
		a.Resume()
	}
	var (
		mu     sync.Mutex
		cancel context.CancelFunc
		done   chan struct{}
	)
	running := func() bool {
		mu.Lock()
		defer mu.Unlock()
		return cancel != nil
	}
	// start runs work (a turn, a compaction) beside the command loop, so
	// abort, get_state and answers are read meanwhile; its event is sent
	// when it ends.
	start := func(work func(ctx context.Context) map[string]any) {
		ctx, cf := context.WithCancel(context.Background())
		mu.Lock()
		cancel, done = cf, make(chan struct{})
		d := done
		mu.Unlock()
		go func() {
			ev := work(ctx)
			mu.Lock()
			cancel = nil
			mu.Unlock()
			cf()
			ui.send(ev)
			close(d)
		}()
	}
	if cfg.Ext != nil {
		cfg.Ext.MCP.WaitAll(context.Background())
	}
	ui.send(map[string]any{"type": "ready", "model": a.Stats().Model, "messages": len(resumed)})
	in := bufio.NewScanner(stdin)
	in.Buffer(make([]byte, 1<<20), 16<<20)
	// The commands are read beside the loop, so a stop request (kyro
	// --kill: SIGTERM, or the stop event on Windows) ends it while it waits.
	stopped, stopListen := stopContext()
	defer stopListen()
	lines := make(chan []byte)
	quit := make(chan struct{})
	defer close(quit)
	go func() {
		defer close(lines)
		for in.Scan() {
			select {
			case lines <- append([]byte(nil), in.Bytes()...):
			case <-quit:
				return
			}
		}
	}()
	for {
		var line []byte
		var ok bool
		select {
		case line, ok = <-lines:
		case <-stopped.Done():
		}
		if !ok {
			break
		}
		var c struct {
			Type, Text, ID, Focus string
			Allow                 bool
		}
		if err := json.Unmarshal(line, &c); err != nil {
			ui.send(map[string]any{"type": "error", "error": "not a JSON command: " + err.Error()})
			continue
		}
		switch c.Type {
		case "prompt":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running: steer it, or abort it first"})
				continue
			}
			ui.begin()
			text := c.Text
			start(func(ctx context.Context) map[string]any {
				err := a.Run(ctx, text)
				ev := map[string]any{"type": "done", "reply": ui.reply()}
				if r := ui.refused(); r != "" {
					ev["refusal"] = r
				} else if s := a.Answer(); s != "" {
					ev["reply"] = s
				}
				if err != nil {
					ev["error"] = err.Error()
				}
				return ev
			})
		case "steer":
			a.Tell(c.Text)
		case "abort":
			mu.Lock()
			if cancel != nil {
				cancel()
			}
			mu.Unlock()
		case "answer":
			if !ui.answer(c.ID, c.Text) {
				ui.send(map[string]any{"type": "error", "error": "no question waits with id " + c.ID})
			}
		case "permission_answer":
			ans := "deny"
			if c.Allow {
				ans = "allow"
			}
			if !ui.answer(c.ID, ans) {
				ui.send(map[string]any{"type": "error", "error": "no permission waits with id " + c.ID})
			}
		case "compact":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running"})
				continue
			}
			focus := c.Focus
			start(func(ctx context.Context) map[string]any {
				ev := map[string]any{"type": "compacted"}
				if err := a.Compact(ctx, focus); err != nil {
					ev["error"] = err.Error()
				}
				return ev
			})
		case "new":
			if running() {
				ui.send(map[string]any{"type": "error", "error": "a turn is running"})
				continue
			}
			a.Reset()
			if l, err := newSession(); err == nil {
				a.SetLog(l)
			}
			ui.send(map[string]any{"type": "new_session"})
		case "get_messages":
			var out []map[string]string
			for _, m := range a.Messages() {
				t := strings.TrimSpace(session.StripNotes(session.FlatText(m.Content)))
				if m.Role == "assistant" {
					t = agent.ShownReply(t)
				}
				if (m.Role == "user" || m.Role == "assistant") && t != "" {
					out = append(out, map[string]string{"role": m.Role, "text": t})
				}
			}
			ui.send(map[string]any{"type": "messages", "messages": out})
		case "get_state":
			st := a.Stats()
			ui.send(map[string]any{"type": "state", "model": st.Model, "context_used": st.CtxUsed, "context_max": st.CtxMax,
				"running": running(), "mode": a.Mode().String(), "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
				"effort": a.EffortShown()})
		default:
			ui.send(map[string]any{"type": "error", "error": "unknown command " + c.Type})
		}
	}
	mu.Lock()
	if cancel != nil {
		cancel()
	}
	d := done
	mu.Unlock()
	if d != nil {
		<-d
	}
	if stopped.Err() != nil {
		return nil // asked to stop: the turn was stopped and the session saved
	}
	return in.Err()
}
