package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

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
// A command may carry an id of the program's own; what answers it (started,
// done, compacted, new_session, messages, state, error) carries it back.
// A prompt is answered at once with "started" (or "error"). prompt and
// compact may carry headers for the model server, sent on every model
// request made for them (provider.SetTurnHeaders). docs/headless.md has it all.
// An "ask" event has the question, its header, its choices with details
// (what each means), recommended (the index of the recommended choice, -1
// for none), other and other_detail (the last choice, answered in the
// user's own words; empty when there are no choices), and show when there is a document to read first: a
// plan, the checks or a goal's criteria.

// jsonUI writes the agent's events as JSON lines; in RPC mode it asks the
// program for permissions and answers, otherwise it refuses them.
type jsonUI struct {
	mu  sync.Mutex
	w   io.Writer
	rpc bool
	// unattended: nobody answers (kyro --rpc --unattended): a permission or
	// a question is refused as -p refuses it, with no event.
	unattended bool
	seq        int
	waiting    map[string]chan string
	text       strings.Builder
	last       string
	limit      string           // the weekly limit notice, when the week ended or refused
	refusal    string           // why the model declined to answer, in one line
	media      []map[string]any // the files the calls made (Kyro Cloud's), for the result
	calls      int              // the main agent's tool calls in this turn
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
	u.calls = 0
}

// turnCalls is how many tool calls the main agent made since begin.
func (u *jsonUI) turnCalls() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.calls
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
	case agent.EvReasoning, agent.EvDraft, agent.EvToolArgs, agent.EvToolProgress, agent.EvToolOutput, agent.EvCompaction, agent.EvBackground:
		// What a program driving Kyro shows beside the reply (kyro --rpc);
		// the other outputs leave it out.
		if !u.rpc {
			return
		}
		if ev = rpcOnly(e); ev == nil {
			return
		}
		u.send(ev)
		return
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
		if u.rpc {
			ev["call_id"] = e.CallID
			args, cut := clipArgs(e.Args)
			ev["args"] = args
			if cut {
				ev["args_cut"] = true
			}
		}
	case agent.EvToolEnd:
		// the result goes on from the summary, so a file is named once
		ev = map[string]any{"type": "tool_end", "tool": e.Tool, "summary": e.Summary, "result": agent.AfterPath(e.Tool, e.Summary, e.Display), "error": e.IsError}
		toolMarks(ev, e)
		if e.Auto {
			ev["by_kyro"] = true
		}
		if u.rpc {
			toolEndFields(ev, e)
		}
		if e.Sub == "" {
			u.mu.Lock()
			u.calls++
			u.mu.Unlock()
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
		if u.rpc {
			changed := []map[string]any{}
			for _, c := range e.Changed {
				changed = append(changed, map[string]any{"path": c.Path, "added": c.Added, "removed": c.Removed, "binary": c.Binary})
			}
			ev["changed"] = changed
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

// rpcOnly is the event a program driving Kyro gets for one the other
// outputs leave out, nil for none: the model's reasoning, a draft Kyro
// asked to be written again, a call being written, a command's output, a
// compaction's phases and a shell job's start and end. A subagent's
// reasoning and draft are not the conversation's.
func rpcOnly(e agent.Event) map[string]any {
	switch e.Kind {
	case agent.EvReasoning:
		if e.Sub != "" || e.Text == "" {
			return nil
		}
		return map[string]any{"type": "reasoning", "text": e.Text}
	case agent.EvDraft:
		if e.Sub != "" {
			return nil
		}
		return map[string]any{"type": "draft"}
	case agent.EvToolArgs:
		return withAgent(map[string]any{"type": "tool_args", "call_id": e.CallID, "tool": e.Tool, "summary": e.Summary, "size": e.Size}, e)
	case agent.EvToolProgress:
		return withAgent(map[string]any{"type": "tool_progress", "call_id": e.CallID, "tool": e.Tool, "text": e.Text}, e)
	case agent.EvToolOutput:
		return withAgent(map[string]any{"type": "tool_output", "call_id": e.CallID, "tool": e.Tool, "text": e.Text}, e)
	case agent.EvCompaction:
		c := e.Compaction
		if c == nil {
			return nil
		}
		ev := map[string]any{"type": "compaction", "phase": c.Phase, "auto": c.Auto, "tokens_before": c.Before}
		if c.Phase == "end" {
			ev["tokens_after"] = c.After
		}
		if c.Err != "" {
			ev["error"] = c.Err
		}
		return withAgent(ev, e)
	case agent.EvBackground:
		it := e.Background
		if it == nil || it.Kind != tools.KindShell || e.Text == "" {
			return nil // an agent's news, or a job's that is no start or end
		}
		ev := map[string]any{"type": "job", "id": it.ID, "label": it.Label, "state": it.State, "running": it.Running, "text": e.Text}
		if it.Left {
			ev["left"] = true
		}
		if it.Owner != "" {
			ev["agent"] = it.Owner
		}
		return ev
	}
	return nil
}

// withAgent names the subagent an event is from.
func withAgent(ev map[string]any, e agent.Event) map[string]any {
	if e.Sub != "" {
		ev["agent"] = e.Sub
	}
	return ev
}

// Sizes a program is given at most of a call: each string of its
// arguments, its output (the end kept) and its diff (the start kept).
const (
	rpcArgMax    = 256 << 10
	rpcOutputMax = 1 << 20
	rpcDiffMax   = 1 << 20
)

// clipArgs is a copy of a call's arguments with each string cut to its
// first rpcArgMax bytes; cut says one was.
func clipArgs(args map[string]any) (map[string]any, bool) {
	if args == nil {
		return map[string]any{}, false
	}
	cut := false
	var clip func(v any) any
	clip = func(v any) any {
		switch x := v.(type) {
		case string:
			if len(x) > rpcArgMax {
				cut = true
				return cutStart(x, rpcArgMax)
			}
			return x
		case map[string]any:
			out := make(map[string]any, len(x))
			for k, e := range x {
				out[k] = clip(e)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = clip(e)
			}
			return out
		}
		return v
	}
	return clip(args).(map[string]any), cut
}

// cutStart is the first n bytes of s at most, cut on a character's start.
func cutStart(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// cutEnd is the last n bytes of s at most, cut on a character's start,
// and how many bytes were left out.
func cutEnd(s string, n int) (string, int) {
	if len(s) <= n {
		return s, 0
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:], i
}

// toolEndFields adds what a program shows of a call that ended: its id,
// output (the end kept; output_more bytes left out before it), diff
// (diff_more lines left out after it), display line, how long it ran, and
// for a command its exit code (null when it did not end by itself or never
// ran) and whether it ran.
func toolEndFields(ev map[string]any, e agent.Event) {
	ev["call_id"] = e.CallID
	out, more := cutEnd(e.Output, rpcOutputMax)
	ev["output"], ev["output_more"] = out, more
	diff, dmore := e.Diff, e.DiffMore
	if len(diff) > rpcDiffMax {
		kept := cutStart(diff, rpcDiffMax)
		if i := strings.LastIndexByte(kept, '\n'); i > 0 {
			kept = kept[:i] // whole lines only
		}
		dmore += strings.Count(diff[len(kept):], "\n")
		diff = kept
	}
	if diff != "" {
		ev["diff"] = diff
		ev["diff_more"] = dmore
	}
	ev["display"] = e.Display
	ev["duration_ms"] = e.Took.Milliseconds()
	if e.Tool == "run_shell_command" {
		ev["ran"] = e.Ran
		if e.Ran && e.Exit >= 0 {
			ev["exit_code"] = e.Exit
		} else {
			ev["exit_code"] = nil
		}
	}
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
	if u.unattended {
		return agent.PermissionAnswer{Allow: false, Reason: "no one can approve it while Kyro works unattended"}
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
	if !u.rpc || u.unattended {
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
// conversation to go on with (kyro --rpc -c), nil for a new one. With
// cfg.Headless (kyro --rpc --unattended) nobody is asked anything: the
// agent answers as -p does, and no ask or permission event is sent.
func runRPC(cfg agent.Config, agents []agent.CustomAgent, resumed []provider.Message, newSession func() (*session.Log, error), stdin io.Reader, stdout io.Writer) error {
	ui := newJSONUI(stdout, true)
	ui.unattended = cfg.Headless
	cfg.RawOutput = true // a command's output as it comes (tool_output)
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
	// when it ends. The turn's headers go on every model request made
	// meanwhile, and no longer once it ends.
	start := func(headers http.Header, work func(ctx context.Context) map[string]any) {
		ctx, cf := context.WithCancel(context.Background())
		mu.Lock()
		cancel, done = cf, make(chan struct{})
		d := done
		mu.Unlock()
		go func() {
			provider.SetTurnHeaders(headers)
			ev := func() map[string]any {
				defer provider.SetTurnHeaders(nil)
				return work(ctx)
			}()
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
	log := cfg.Log // the conversation's log: new changes it
	ready := map[string]any{"type": "ready", "model": a.Stats().Model, "messages": len(resumed)}
	if sj := sessionJSON(log); sj != nil {
		ready["session"] = sj
	}
	ui.send(ready)
	// Jobs an earlier Kyro Code in this project left running are this
	// one's to read and stop (tools.TakeLeftJobs).
	a.TakeLeftJobs()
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
			Headers               map[string]string
		}
		if err := json.Unmarshal(line, &c); err != nil {
			ui.send(map[string]any{"type": "error", "error": "not a JSON command: " + err.Error()})
			continue
		}
		fail := func(msg string) { ui.send(withID(map[string]any{"type": "error", "error": msg}, c.ID)) }
		switch c.Type {
		case "prompt":
			if running() {
				fail("a turn is running: steer it, or abort it first")
				continue
			}
			headers, err := provider.CheckTurnHeaders(c.Headers)
			if err != nil {
				fail("headers: " + err.Error())
				continue
			}
			ui.begin()
			text, id := c.Text, c.ID
			ui.send(withID(map[string]any{"type": "started"}, id))
			start(headers, func(ctx context.Context) map[string]any {
				inBefore, outBefore := a.TokensInOut()
				began := time.Now()
				err := a.Run(ctx, text)
				inAfter, outAfter := a.TokensInOut()
				ev := map[string]any{"type": "done", "reply": ui.reply()}
				if r := ui.refused(); r != "" {
					ev["refusal"] = r
				} else if s := a.Answer(); s != "" {
					ev["reply"] = s
				}
				if err != nil {
					ev["error"] = err.Error()
				}
				ev["stopped"] = ctx.Err() != nil // abort, or this process asked to stop
				ev["tokens_in"], ev["tokens_out"] = inAfter-inBefore, outAfter-outBefore
				ev["calls"], ev["ms"] = ui.turnCalls(), time.Since(began).Milliseconds()
				return withID(ev, id)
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
				fail("no question waits with id " + c.ID)
			}
		case "permission_answer":
			ans := "deny"
			if c.Allow {
				ans = "allow"
			}
			if !ui.answer(c.ID, ans) {
				fail("no permission waits with id " + c.ID)
			}
		case "compact":
			if running() {
				fail("a turn is running")
				continue
			}
			headers, err := provider.CheckTurnHeaders(c.Headers)
			if err != nil {
				fail("headers: " + err.Error())
				continue
			}
			focus, id := c.Focus, c.ID
			start(headers, func(ctx context.Context) map[string]any {
				began := time.Now()
				r, err := a.CompactReport(ctx, focus)
				ev := map[string]any{"type": "compacted", "nothing": r.Nothing, "tokens_before": r.Before, "tokens_after": r.After,
					"ms": time.Since(began).Milliseconds()}
				switch {
				case err != nil:
					ev["error"] = err.Error()
				case r.Refused != "":
					ev["error"] = r.Refused
				}
				if ctx.Err() != nil {
					ev["stopped"] = true
				}
				return withID(ev, id)
			})
		case "new":
			if running() {
				fail("a turn is running")
				continue
			}
			a.Reset()
			ev := map[string]any{"type": "new_session"}
			if l, err := newSession(); err == nil {
				a.SetLog(l)
				log = l
				if sj := sessionJSON(l); sj != nil {
					ev["session"] = sj
				}
			}
			ui.send(withID(ev, c.ID))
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
			ui.send(withID(map[string]any{"type": "messages", "messages": out}, c.ID))
		case "get_state":
			st := a.Stats()
			ev := map[string]any{"type": "state", "model": st.Model, "context_used": st.CtxUsed, "context_max": st.CtxMax,
				"running": running(), "mode": a.Mode().String(), "checks": checksWord(a.State().Unverified(), !a.HasChecks()),
				"effort": a.EffortShown()}
			if sj := sessionJSON(log); sj != nil {
				ev["session"] = sj
			}
			ui.send(withID(ev, c.ID))
		default:
			fail("unknown command " + c.Type)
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

// withID gives an event the id of the command it answers, when it had one.
func withID(ev map[string]any, id string) map[string]any {
	if id != "" {
		ev["id"] = id
	}
	return ev
}

// sessionJSON names the conversation's session file for a program: its id
// (the file's name, as kyro sessions shows it) and its path. nil for none
// (--no-save).
func sessionJSON(l *session.Log) map[string]any {
	if l == nil || l.Path == "" {
		return nil
	}
	return map[string]any{"id": session.FileID(l.Path), "path": absPath(l.Path)}
}
