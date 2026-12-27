package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ErrStreamCut is a stream that ended with neither its end marker nor a
// finish reason: the answer was not finished, so it is never a reply.
var ErrStreamCut = errors.New("the stream ended before the answer finished")

// IdleError is a stream that sent nothing at all, not even a keep-alive
// line, for the idle time.
type IdleError struct{ After time.Duration }

func (e *IdleError) Error() string {
	return "no data from the model server for " + durationWords(e.After)
}

// FirstLineIdle is how long a stream may stay silent before its first line
// (a keep-alive or the first token): a server that sends no keep-alives
// says nothing while it reads a long prompt.
var FirstLineIdle = 10 * time.Minute

// errResumeGone is the server's answer that a dropped stream cannot be
// picked up again (404 not_found or 409 resume_gap): the request is sent
// again from the start.
var errResumeGone = errors.New("the dropped reply cannot be resumed")

// streamState is one reply as it builds up, kept across reconnects so a
// resumed stream continues the same reply.
type streamState struct {
	res                *Result
	content, reasoning strings.Builder
	calls              map[int]*partialCall
	start, first, last time.Time
	sid                string    // X-Kyro-Stream-Id: where a dropped stream can be picked up
	lastID             string    // the id of the last event applied
	pendingID          string    // the id of the event being read
	evData             bool      // the event being read has had data applied
	evSkip             bool      // it is a replay of an event applied already
	replay             bool      // the events come from a stream picked up again
	done               bool      // the end marker came
	finished           bool      // a finish reason came
	shown              bool      // something was passed to onDelta
	notes              noteSplit // the console's notes in the reasoning, as it streams
	// think moves reasoning a server streams inside the content, as a
	// leading <think> block, to the reasoning; thought is that reasoning.
	think   thinkSplit
	thought strings.Builder
	// refusal is what the server sent in its refusal field: the model
	// declined, in its words.
	refusal strings.Builder

	// poolHit is told when the console's note says the request waits for
	// room in a shared pool (may be nil).
	poolHit func(why string)
}

type partialCall struct {
	id, name string
	args     strings.Builder
}

func newStreamState() *streamState {
	return &streamState{res: &Result{}, calls: map[int]*partialCall{}, start: time.Now()}
}

// reset drops what was built so the reply can start again; the week the
// server reported is kept.
func (st *streamState) reset() {
	week, last := st.res.Week, st.res.LastTurn
	retries := st.res.Retries
	*st = streamState{res: &Result{Week: week, LastTurn: last, Retries: retries}, calls: map[int]*partialCall{}, start: time.Now(), poolHit: st.poolHit}
}

// Stream sends a request and streams the reply into onDelta. It returns the
// whole reply once the stream ends. A drop is tried again (StreamRetryWaits):
// a stream the server keeps (a helper's, see resume.go) is picked up where
// it stopped; otherwise the request is sent again, and when part of the
// reply was already shown, r.OnRetry is told it restarts. Only a whole reply
// is ever returned.
func (c *Client) Stream(ctx context.Context, r Request, onDelta func(Delta)) (*Result, error) {
	if err := c.checkLoaded(ctx, r.Model); err != nil {
		return nil, err
	}
	g := gateFor(c.BaseURL)
	release, start, err := g.enterWith(ctx, r.Conv, r.ConvLabel, r.Priority, c.callOpts(r), r.OnQueue)
	if err != nil {
		return nil, err
	}
	g.mu.Lock()
	g.keepFresh(c) // the plan is read again while calls run
	model := r.Model
	if model == "" {
		model = g.plan.model
	}
	g.mu.Unlock()
	r.poolHit = g.poolHit(model)
	if r.OnQueue != nil {
		r.OnQueue("")
	}
	if r.OnHold != nil {
		r.OnHold("")
	}
	if r.OnStart != nil {
		r.OnStart(start)
	}
	onDelta = start.untilRead(onDelta)
	var res *Result
	if c.Kind == KindAnthropic {
		res, err = c.antStream(ctx, r, onDelta)
	} else {
		res, err = c.stream(ctx, r, onDelta)
	}
	if res != nil {
		res.Behind = start.Busy
		release(res.Usage.PromptTokens, res.Usage.CachedTokens)
		if res.Model != "" && r.Model != "" && res.Model != r.Model {
			c.readAgain() // another model answered: the plan may be another's
		}
	} else {
		release(0, 0)
	}
	return res, err
}

func (c *Client) stream(ctx context.Context, r Request, onDelta func(Delta)) (*Result, error) {
	msgs := r.Messages
	dropReasoning := !c.SendReasoning && !c.reasoningField.Load()
	if dropReasoning || hasBlocks(msgs) {
		// Signed reasoning from another kind of server never goes to this one.
		msgs = make([]Message, len(r.Messages))
		copy(msgs, r.Messages)
		for i := range msgs {
			if dropReasoning {
				msgs[i].ReasoningContent = ""
			}
			msgs[i].Blocks = nil
		}
	}
	body := wireReq{
		Model: r.Model, Messages: msgs, Tools: WireTools(r.Tools), Stream: true,
		StreamOptions: map[string]any{"include_usage": true},
		Effort:        r.Effort,
		Temperature:   r.Temperature, TopP: r.TopP, TopK: r.TopK, MinP: r.MinP,
	}
	if len(body.Tools) > 0 {
		// The model decides whether to call and how many calls to make:
		// Kyro never forces one, nor limits a reply to one.
		body.ToolChoice = "auto"
	}
	switch {
	case c.ConsolePreset():
		body.MaxCompletion = r.MaxTokens
		if body.MaxCompletion == 0 {
			body.MaxCompletion = RestOfContext
		}
	case r.MaxTokens > 0:
		body.MaxTokens = r.MaxTokens
	}
	buf, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	buf = withToggles(buf, r.Toggles)
	session := c.affinity(r)
	keep := c.resumable(r)
	st := newStreamState()
	st.poolHit = r.poolHit
	waits := StreamRetryWaits
	resume := false
	// A drop and a server that asks to wait are counted apart: each has its
	// own number of new tries and its own pauses. The tries go one after
	// another, holding the call's place at the gate, so an agent never has
	// two requests out at once.
	drops, asks := 0, 0
	for try := 0; ; try++ {
		if resume {
			err = c.resume(ctx, session, st, onDelta, &r)
			if errors.Is(err, errResumeGone) {
				if st.shown && r.OnRetry != nil {
					r.OnRetry(Retry{Try: try, Of: len(waits), Host: c.host(), Cause: "the dropped reply could not be picked up", Mode: "restart"})
				}
				st.reset()
				err = c.send(ctx, buf, session, keep, st, onDelta, &r)
			}
		} else {
			err = c.send(ctx, buf, session, keep, st, onDelta, &r)
		}
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			c.cancelKept(st.sid)
			return nil, ctx.Err()
		}
		if r.poolHit != nil && poolFullError(err) {
			r.poolHit("kv_pool_full")
		}
		if !Transient(err) {
			return nil, err
		}
		var n, of int
		var wait time.Duration
		asked := ServerAsks(err)
		if asked {
			if asks++; asks > BusyTries || ServerWait(err) > BusyWaitMax {
				return nil, err
			}
			n, of, wait = asks, BusyTries, busyWait(err, asks)
		} else {
			if drops++; drops > len(waits) {
				return nil, err
			}
			n, of, wait = drops, len(waits), callWait(err, drops)
		}
		mode := "resend"
		switch {
		case st.sid != "" && !resendOnly(err):
			mode, resume = "resume", true
		case st.shown:
			mode, resume = "restart", false
		default:
			resume = false
		}
		ri := Retry{Try: n, Of: of, Wait: wait, Host: c.host(), Cause: Cause(err), Mode: mode, Asked: asked}
		var ae *APIError
		if errors.As(err, &ae) {
			ri.Status, ri.EngineDown = ae.Status, ae.EngineDown()
		}
		if r.OnRetry != nil {
			r.OnRetry(ri)
		}
		if mode != "resume" {
			// Sent again from the start: nothing of the dropped try is kept,
			// whether it was shown or not.
			st.reset()
		}
		st.res.Retries++
		if mode == "resume" {
			st.res.Resumed = true
		}
		paused := time.Now()
		select {
		case <-time.After(wait):
			r.paused(ri, paused)
		case <-ctx.Done():
			r.paused(ri, paused)
			c.cancelKept(st.sid)
			return nil, ctx.Err()
		}
	}
	return c.finish(st, r), nil
}

// RestOfContext is a reply cap (Request.MaxTokens) that leaves the reply
// the rest of the context: a Kyro console reads max_completion_tokens -1 so,
// and lowers it itself near a weekly limit.
const RestOfContext = -1

// ConsolePreset reports a client of a server added as a Kyro console
// (KyroPreset).
func (c *Client) ConsolePreset() bool {
	return c != nil && c.Kind != KindAnthropic && c.Preset == KyroPreset
}

// DefaultEffort is the reasoning level of a user who picked none: no
// reasoning_effort is sent, and the server's default for the model applies.
const DefaultEffort = "default"

// wireFields are the fields of a chat request Kyro sets itself.
var wireFields = func() map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeFor[wireReq]()
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
		out[name] = true
	}
	return out
}()

// neverToggled are fields a server's toggle never sends: one that limits
// a reply to one call, or a grammar or format of its own beside the tools.
var neverToggled = map[string]bool{
	"parallel_tool_calls": true, "response_format": true, "grammar": true, "json_schema": true, "guided_json": true,
}

// withToggles adds the toggles to a request's JSON body, each a true or a
// false; a field Kyro sets itself, and one of neverToggled, is never sent
// from them.
func withToggles(buf []byte, toggles map[string]bool) []byte {
	if len(toggles) == 0 || len(buf) < 2 || buf[len(buf)-1] != '}' {
		return buf
	}
	fields := make([]string, 0, len(toggles))
	for f := range toggles {
		if f != "" && !wireFields[f] && !neverToggled[f] {
			fields = append(fields, f)
		}
	}
	sort.Strings(fields)
	out := append([]byte(nil), buf[:len(buf)-1]...)
	for _, f := range fields {
		name, _ := json.Marshal(f)
		out = append(append(append(out, ','), name...), ':')
		out = strconv.AppendBool(out, toggles[f])
	}
	return append(out, '}')
}

// affinityHeader carries a conversation's stable id (Request.Session) to an
// OpenAI-format server. Kyro sends this one alone: an engine reads the
// first of several such headers it finds.
const affinityHeader = "x-session-affinity"

// SideTokens is the most a side request asks for: a request for at most
// this many tokens (a title, a short summary) keeps no conversation on the
// server, so it names none.
const SideTokens = 512

// affinity is the id a request names its conversation by, "" for none:
// never to Anthropic, never for a side request. Only printable ASCII is
// kept, at most 500 characters, as much as a console passes on.
func (c *Client) affinity(r Request) string {
	if c.Kind == KindAnthropic || r.MaxTokens > 0 && r.MaxTokens <= SideTokens {
		return ""
	}
	id := strings.Map(func(r rune) rune {
		if r < 0x21 || r > 0x7e {
			return '-'
		}
		return r
	}, strings.TrimSpace(r.Session))
	if len(id) > 500 {
		id = id[:500]
	}
	return id
}

func hasBlocks(msgs []Message) bool {
	for _, m := range msgs {
		if len(m.Blocks) > 0 {
			return true
		}
	}
	return false
}

// send posts the request and reads its stream into st. session names the
// conversation ("" for none); keep asks for a stream the server keeps.
func (c *Client) send(ctx context.Context, buf []byte, session string, keep bool, st *streamState, onDelta func(Delta), r *Request) error {
	rctx, cancel := context.WithCancelCause(ctx)
	req, err := c.newReq(rctx, http.MethodPost, "/chat/completions", bytes.NewReader(buf))
	if err != nil {
		cancel(nil)
		return err
	}
	if session != "" {
		req.Header.Set(affinityHeader, session)
	}
	req.Header.Set("Accept", "text/event-stream")
	if keep {
		req.Header.Set(resumeHeader, "1")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		cancel(nil)
		return &ConnError{URL: c.BaseURL, Err: err}
	}
	if c.noteLive(resp.Header, true) {
		c.readAgain() // the pool's size is not the card's: the owner changed the preset, or the engine started again
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		cancel(nil)
		return &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	}
	if r.OnAlive != nil {
		r.OnAlive("headers")
	}
	headID(resp.Header, r)
	st.res.Week = WeekFromHeaders(resp.Header, time.Now())
	st.res.LastTurn = resp.Header.Get("x-kyro-last-turn") == "1"
	if sid := strings.TrimSpace(resp.Header.Get(streamIDHeader)); sid != "" && keep {
		st.sid = sid
	}
	return c.consume(rctx, cancel, resp, st, onDelta, r.OnAlive)
}

// headID tells r the id the answer's head gave the request, when it gave
// one.
func headID(h http.Header, r *Request) {
	if id := strings.TrimSpace(h.Get(requestIDHeader)); id != "" && r.OnRequestID != nil {
		r.OnRequestID(id)
	}
}

// resume picks a dropped stream up from the last event it applied; an
// event it replays that was applied already is skipped.
func (c *Client) resume(ctx context.Context, session string, st *streamState, onDelta func(Delta), r *Request) error {
	rctx, cancel := context.WithCancelCause(ctx)
	req, err := c.newReq(rctx, http.MethodGet, "/kyro/streams/"+url.PathEscape(st.sid), nil)
	if err != nil {
		cancel(nil)
		return err
	}
	if session != "" {
		req.Header.Set(affinityHeader, session)
	}
	req.Header.Set("Accept", "text/event-stream")
	last := st.lastID
	if last == "" {
		last = "0"
	}
	req.Header.Set("Last-Event-ID", last)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		cancel(nil)
		return &ConnError{URL: c.BaseURL, Err: err}
	}
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusConflict {
		resp.Body.Close()
		cancel(nil)
		return errResumeGone
	}
	if resp.StatusCode/100 != 2 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		resp.Body.Close()
		cancel(nil)
		return &APIError{Status: resp.StatusCode, Body: string(b), Header: resp.Header, Host: c.host()}
	}
	if r.OnAlive != nil {
		r.OnAlive("headers")
	}
	headID(resp.Header, r)
	st.replay, st.pendingID, st.evData, st.evSkip = true, "", false, false
	return c.consume(rctx, cancel, resp, st, onDelta, r.OnAlive)
}

// consume reads a stream to its end. After the end marker the rest of the
// body is read in the background (2 s, 64 KiB at most) before the request
// closes, so the server sees a finished answer, not a connection the app
// closed.
func (c *Client) consume(ctx context.Context, cancel context.CancelCauseFunc, resp *http.Response, st *streamState, onDelta func(Delta), alive func(string)) error {
	err := c.read(ctx, cancel, resp.Body, st, onDelta, alive)
	if err == nil && st.done {
		go func(body io.ReadCloser) {
			t := time.AfterFunc(2*time.Second, func() { body.Close() })
			io.Copy(io.Discard, io.LimitReader(body, 64<<10))
			t.Stop()
			body.Close()
			cancel(nil)
		}(resp.Body)
		return nil
	}
	resp.Body.Close()
	cancel(nil)
	return err
}

// read applies the stream's events to st until the end marker (nil), a
// cut, a break, the idle watchdog, or an error from the model server.
func (c *Client) read(ctx context.Context, cancel context.CancelCauseFunc, body io.Reader, st *streamState, onDelta func(Delta), alive func(string)) error {
	idle := c.IdleTimeout
	if idle <= 0 {
		idle = DefaultIdle
	}
	// Long reasoning is fine as long as something arrives, keep-alive lines
	// included. Before the first line a server without keep-alives may be
	// reading a long prompt, so the wait is longer then.
	wait := max(idle, FirstLineIdle)
	waited := wait
	timer := time.AfterFunc(wait, func() { cancel(&IdleError{After: wait}) })
	defer func() { timer.Stop() }() // the timer in use when it returns
	sc := bufio.NewScanner(body)
	sc.Buffer(make([]byte, 0, 64<<10), 16<<20)
	for sc.Scan() {
		if waited != idle {
			timer.Stop()
			waited = idle
			timer = time.AfterFunc(idle, func() { cancel(&IdleError{After: idle}) })
		}
		timer.Reset(idle)
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, ":"): // a keep-alive such as ": kyro-ping"
			if alive != nil && !st.shown {
				alive("ping")
			}
			continue
		case strings.HasPrefix(line, "id:"):
			id := strings.TrimSpace(strings.TrimPrefix(line, "id:"))
			st.pendingID = id
			if st.evData {
				st.lastID = id // the id came after the event's data, applied already
			} else {
				st.evSkip = st.replay && seenEvent(id, st.lastID)
			}
			continue
		case line == "":
			// The event ends: its id is the last one applied (or kept, for
			// an event of no data), unless it was a replay.
			if st.pendingID != "" && !st.evSkip {
				st.lastID = st.pendingID
			}
			st.pendingID, st.evData, st.evSkip = "", false, false
			continue
		case !strings.HasPrefix(line, "data:"):
			continue
		}
		if st.evSkip {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			st.done = true
			if th, ok := st.notes.unclosed(); ok && onDelta != nil {
				onDelta(Delta{Reasoning: th, NoteUnclosed: true})
			}
			return nil
		}
		if data == "" {
			continue
		}
		var ch wireChunk
		if err := json.Unmarshal([]byte(data), &ch); err != nil {
			continue
		}
		if ch.Error != nil && ch.Error.Message != "" {
			code, _ := ch.Error.Code.(string)
			return streamError(code, ch.Error.Type, ch.Error.Message)
		}
		c.apply(st, &ch, onDelta)
		st.evData = true
		if st.pendingID != "" {
			st.lastID = st.pendingID
		}
	}
	if err := sc.Err(); err != nil {
		if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
			return cause // the idle watchdog
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &BrokenError{Err: err}
	}
	if cause := context.Cause(ctx); cause != nil {
		return cause
	}
	if !st.finished {
		return ErrStreamCut
	}
	return nil
}

// apply adds one chunk to the reply.
func (c *Client) apply(st *streamState, ch *wireChunk, onDelta func(Delta)) {
	res := st.res
	if ch.Usage != nil {
		res.Usage.PromptTokens = ch.Usage.PromptTokens
		res.Usage.CompletionTokens = ch.Usage.CompletionTokens
		if ch.Usage.PromptTokensDetails != nil {
			res.Usage.CachedTokens = ch.Usage.PromptTokensDetails.CachedTokens
		} else if ch.Usage.CachedTokens > 0 {
			res.Usage.CachedTokens = ch.Usage.CachedTokens
		}
	}
	// noteOnly: the chunk's reasoning all went to a console note; answered:
	// it holds some of the model's own reply.
	noteOnly, answered := false, false
	for _, choice := range ch.Choices {
		d := choice.Delta
		var out Delta
		raw := "" // the reasoning as it came; out.Reasoning is its thinking, without notes
		if d.ReasoningContent != nil && *d.ReasoningContent != "" {
			raw = *d.ReasoningContent
			c.reasoningField.Store(true)
		} else if d.Reasoning != nil && *d.Reasoning != "" {
			raw = *d.Reasoning
		}
		var notes []Delta
		if raw != "" {
			out.Reasoning, notes = st.notes.split(raw)
		}
		for _, n := range notes {
			if st.poolHit != nil && strings.HasPrefix(n.Note, poolNoteStart) {
				st.poolHit("a pool note") // the console holds it until the shared pool has room
			}
		}
		if d.Content != nil && *d.Content != "" {
			out.Content = *d.Content
		}
		finish := choice.FinishReason != nil && *choice.FinishReason != ""
		if st.think.state != thinkOff {
			// Reasoning in its own field: the content is the answer.
			if raw != "" || st.reasoning.Len() > 0 {
				_, held := st.think.off()
				out.Content = held + out.Content
			}
			if out.Content != "" {
				th, rest := st.think.feed(out.Content)
				out.Reasoning += th
				out.Content = rest
			}
			if len(d.ToolCalls) > 0 || finish {
				th, rest := st.think.off()
				out.Reasoning += th
				out.Content += rest
			}
		}
		if d.Refusal != nil && *d.Refusal != "" {
			// The model declined: what it says is not the reply.
			st.refusal.WriteString(*d.Refusal)
			answered = true
		}
		if out.Content != "" || len(d.ToolCalls) > 0 || finish {
			// The thinking is over: a note still open was the model's own
			// thinking, begun with the mark, and is shown as thinking.
			if th, ok := st.notes.unclosed(); ok {
				out.Reasoning += th
				out.NoteUnclosed = true
			}
		}
		for _, tc := range d.ToolCalls {
			p := st.calls[tc.Index]
			if p == nil {
				// The call's id is fixed the first time it is seen: the
				// server's, or one made up here when that piece has none, so
				// the screen's events and the call's result name the same
				// call.
				p = &partialCall{id: tc.ID}
				if p.id == "" {
					p.id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e6, tc.Index)
				}
				st.calls[tc.Index] = p
			}
			if tc.Function.Name != "" {
				if p.name == "" {
					out.ToolName, out.ToolID, out.ToolIndex = tc.Function.Name, p.id, tc.Index
				}
				p.name += tc.Function.Name
			}
			p.args.WriteString(tc.Function.Arguments)
			out.Args += tc.Function.Arguments
		}
		if out.Content != "" || out.Reasoning != "" || out.ToolName != "" || len(d.ToolCalls) > 0 {
			now := time.Now()
			if st.first.IsZero() {
				st.first = now
				res.TTFT = now.Sub(st.start)
			}
			st.last = now
			res.Chunks++
		}
		st.content.WriteString(out.Content)
		st.reasoning.WriteString(raw) // byte for byte, notes included: it goes back as it came
		if raw == "" {
			st.thought.WriteString(out.Reasoning)
		}
		if onDelta != nil {
			// A note is status, not the reply: a drop after it alone sends
			// the request again as if nothing was shown.
			for _, n := range notes {
				onDelta(n)
			}
		}
		if onDelta != nil && (out.Content != "" || out.Reasoning != "" || out.ToolName != "" || out.Args != "") {
			st.shown = true
			onDelta(out)
		} else if onDelta != nil && out.NoteUnclosed {
			onDelta(out) // an empty note: its status goes
		}
		if finish {
			res.FinishReason = *choice.FinishReason
			st.finished = true
		}
		if out.Content != "" || out.Reasoning != "" || len(d.ToolCalls) > 0 || finish {
			answered = true
		} else if raw != "" {
			noteOnly = true
		}
	}
	// The model that answered is named by its own chunks, not by a note the
	// console wrote before them.
	if ch.Model != "" && (answered || !noteOnly) {
		res.Model = ch.Model
	}
}

// finish turns what was streamed into the reply.
func (c *Client) finish(st *streamState, r Request) *Result {
	res := st.res
	if !st.first.IsZero() {
		res.GenTime = st.last.Sub(st.first)
	}
	if th, rest := st.think.off(); th+rest != "" { // the stream ended in the middle of a tag
		st.thought.WriteString(th)
		st.content.WriteString(rest)
	}
	res.Content = st.content.String()
	res.Reasoning = st.reasoning.String()
	if res.Reasoning == "" && st.think.used {
		res.Reasoning = strings.TrimSpace(st.thought.String())
	}
	if refusal := strings.TrimSpace(st.refusal.String()); refusal != "" || res.FinishReason == "refusal" {
		// The model declined (a refusal field, or the finish reason): what
		// it wrote is not a reply, and none of it is kept, as for an
		// Anthropic refusal.
		if refusal == "" {
			refusal = res.Content
		}
		res.FinishReason, res.Refusal = "refusal", openAIRefusal(refusal)
		res.Content = ""
		st.calls = nil
	}
	if res.Reasoning == "" {
		if th, rest := SplitThink(res.Content); th != "" {
			res.Reasoning, res.Content = th, rest
		}
	} else if tail, rest, ok := leakedThink(res.Content); ok {
		// The server split the reasoning off but missed its end: the last of
		// it and the closing tag came in the reply. They belong to the
		// reasoning, not the answer the history keeps.
		res.Reasoning = strings.TrimSpace(res.Reasoning + "\n" + tail)
		res.Content = rest
	}
	// The reply's tool_calls are its calls, every index in order, as they
	// came: an id is made up only where the server sent none, and empty
	// arguments read as {}.
	idx := make([]int, 0, len(st.calls))
	for i := range st.calls {
		idx = append(idx, i)
	}
	sort.Ints(idx)
	for n, i := range idx {
		p := st.calls[i]
		id := p.id
		if id == "" {
			id = fmt.Sprintf("call_%d_%d", time.Now().UnixNano()%1e6, n)
		}
		args := p.args.String()
		if strings.TrimSpace(args) == "" {
			args = "{}"
		}
		res.ToolCalls = append(res.ToolCalls, ToolCall{ID: id, Type: "function", Function: FuncCall{Name: p.name, Arguments: args}})
	}
	if len(res.ToolCalls) > 0 {
		return res // nothing is read from the text or the reasoning of a reply with calls
	}
	if c.ConsolePreset() {
		// A Kyro console's engine returns every call it read as a call: a
		// call written in the words or the thinking is only words there,
		// shown as it came and never run.
		return res
	}
	// A reply with no tool_calls may have its calls written as text, the
	// same for every model: in its words, or ending its reasoning, which
	// the model meant before anything it wrote after.
	var thought []ToolCall
	if len(r.Tools) > 0 {
		if tc, rest := trailingCalls(res.Reasoning, SchemaTypes(r.Tools)); len(tc) > 0 {
			thought, res.Reasoning = tc, rest
		}
	}
	if tc, rest := ParseTextToolCalls(res.Content, SchemaTypes(r.Tools)); len(tc) > 0 {
		res.ToolCalls, res.Content, res.TextToolCall = tc, rest, true
	}
	if len(thought) > 0 {
		seen := map[string]bool{}
		for _, c := range thought {
			seen[c.Function.Name+"\x00"+canonJSON(c.Function.Arguments)] = true
		}
		all := thought
		for _, c := range res.ToolCalls { // the same call written both ways runs once
			if !seen[c.Function.Name+"\x00"+canonJSON(c.Function.Arguments)] {
				all = append(all, c)
			}
		}
		res.ToolCalls, res.ThoughtCalls = all, len(thought)
	}
	return res
}

// host is the server's host name, for notices.
func (c *Client) host() string {
	if u, err := url.Parse(c.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return c.BaseURL
}

// durationWords is a duration as people say it: 45 s, 3 min, 1 min 30 s.
func durationWords(d time.Duration) string {
	s := int(d.Round(time.Second) / time.Second)
	switch {
	case s < 60:
		return fmt.Sprintf("%d s", s)
	case s%60 == 0:
		return fmt.Sprintf("%d min", s/60)
	}
	return fmt.Sprintf("%d min %d s", s/60, s%60)
}

// cancelKept tells a server that keeps dropped streams (for them to be
// picked up) that this one was ended on purpose: Esc, a stopped agent or
// workflow, a reply that looped. Without it the server goes on writing a
// reply no one will read, and a server with one slot is busy with it until
// it ends. It asks DELETE /kyro/streams/{id}; a server that cannot answers
// 404 or 405 and nothing changes. It never holds up the caller.
func (c *Client) cancelKept(sid string) {
	if sid == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := c.newReq(ctx, http.MethodDelete, "/kyro/streams/"+url.PathEscape(sid), nil)
		if err != nil {
			return
		}
		if resp, err := c.HTTP.Do(req); err == nil {
			resp.Body.Close()
		}
	}()
}

// paused tells r.OnPaused that the pause before try ri, begun at from, has
// ended.
func (r *Request) paused(ri Retry, from time.Time) {
	if r.OnPaused != nil {
		r.OnPaused(ri, time.Since(from))
	}
}
