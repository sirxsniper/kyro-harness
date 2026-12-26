package fakemodel

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// player plays one turn as one answer.
type player struct {
	s   *Server
	w   http.ResponseWriter
	r   *http.Request
	api string
	p   parsed
	t   Turn
	m   Model
	sc  Script
	n   int // the request's number

	e       emitter
	started bool // the answer's head went out (a stream, status 200)
	calls   int  // tool calls sent
	pieces  int  // pieces sent (the completion's tokens, estimated)
	next    time.Time
}

// emitter writes one API's answer.
type emitter interface {
	head()
	reasoning(s string)
	text(s string)
	toolStart(index int, id, name string)
	toolArgs(index int, s string)
	ping()
	fail(e *Error)
	finish(reason string, u Usage)
	// whole is the answer of a request that did not ask for a stream.
	whole(reasoning, text string, calls []call, reason string, u Usage)
}

type call struct{ id, name, args string }

// play plays the turn; it returns the status sent and how it ended.
func (pl *player) play() (int, string) {
	if !pl.p.stream {
		return pl.playWhole()
	}
	if pl.api == "anthropic" {
		pl.e = &antEmitter{pl: pl}
	} else {
		pl.e = &oaiEmitter{pl: pl}
	}
	ctx := pl.r.Context()
	for _, st := range pl.t.Reply {
		if ctx.Err() != nil {
			return 200, "gone"
		}
		switch {
		case st.Error != nil:
			if !pl.started {
				pl.headers()
				writeError(pl.w, pl.api, st.Error)
				return statusOf(st.Error), "error"
			}
			pl.e.fail(st.Error)
			pl.flush()
			return 200, "error"
		case st.Drop:
			pl.begin()
			pl.flush()
			return 200, "dropped"
		case st.Hang:
			pl.begin()
			pl.flush()
			select {
			case <-ctx.Done():
			case <-pl.s.done:
			}
			return 200, "hung"
		case st.WaitMS > 0:
			if st.Ping {
				pl.begin()
			}
			if !pl.wait(time.Duration(st.WaitMS)*time.Millisecond, st.Ping) {
				return 200, "gone"
			}
		case st.Reasoning != "" || st.LongReasoning > 0:
			if pl.m.NoReasoning {
				continue
			}
			pl.begin()
			text := pl.fill(st.Reasoning)
			if st.LongReasoning > 0 {
				text = words(st.LongReasoning, "thinking")
			}
			if !pl.stream(st, text, func(s string) { pl.e.reasoning(s) }) {
				return 200, "gone"
			}
		case st.Text != "" || st.Long > 0:
			pl.begin()
			if st.Long > 0 {
				if !pl.streamWords(st, st.Long) {
					return 200, "gone"
				}
				continue
			}
			if !pl.stream(st, pl.fill(st.Text), func(s string) { pl.e.text(s) }) {
				return 200, "gone"
			}
		case st.Tool != "":
			if pl.m.NoTools {
				continue // a model without tool calling never calls one
			}
			pl.begin()
			idx := pl.calls
			pl.calls++
			id := st.ID
			if id == "" {
				id = "call_" + strconv.Itoa(pl.n) + "_" + strconv.Itoa(idx)
				if pl.api == "anthropic" {
					id = "toolu_" + strconv.Itoa(pl.n) + "_" + strconv.Itoa(idx)
				}
			}
			pl.e.toolStart(idx, id, st.Tool)
			pl.pieces++
			args := pl.args(st.Args)
			if !pl.stream(Step{Chunk: max(st.Chunk, pl.chunk(st)*2), TPS: st.TPS}, args, func(s string) { pl.e.toolArgs(idx, s) }) {
				return 200, "gone"
			}
		}
	}
	pl.begin()
	reason := pl.t.Finish
	if reason == "" {
		reason = "stop"
		if pl.calls > 0 {
			reason = "tool_calls"
		}
	}
	pl.e.finish(reason, pl.usage())
	pl.flush()
	if ctx.Err() != nil {
		return 200, "gone"
	}
	return 200, "done"
}

// playWhole answers a request that did not ask for a stream: the whole
// reply at once (waits still wait; a drop or hang before it is the same).
func (pl *player) playWhole() (int, string) {
	if pl.api == "anthropic" {
		pl.e = &antEmitter{pl: pl}
	} else {
		pl.e = &oaiEmitter{pl: pl}
	}
	ctx := pl.r.Context()
	var reasoning, text strings.Builder
	var calls []call
	for _, st := range pl.t.Reply {
		switch {
		case st.Error != nil:
			pl.headers()
			writeError(pl.w, pl.api, st.Error)
			return statusOf(st.Error), "error"
		case st.Drop:
			return 0, "dropped"
		case st.Hang:
			select {
			case <-ctx.Done():
			case <-pl.s.done:
			}
			return 0, "hung"
		case st.WaitMS > 0:
			if !pl.wait(time.Duration(st.WaitMS)*time.Millisecond, false) {
				return 0, "gone"
			}
		case st.Reasoning != "" || st.LongReasoning > 0:
			if pl.m.NoReasoning {
				continue
			}
			if st.LongReasoning > 0 {
				reasoning.WriteString(words(st.LongReasoning, "thinking"))
			} else {
				reasoning.WriteString(pl.fill(st.Reasoning))
			}
		case st.Long > 0:
			text.WriteString(words(st.Long, "word"))
			pl.pieces += st.Long
		case st.Text != "":
			t := pl.fill(st.Text)
			text.WriteString(t)
			pl.pieces += (utf8.RuneCountInString(t) + 3) / 4
		case st.Tool != "":
			if pl.m.NoTools {
				continue
			}
			id := st.ID
			if id == "" {
				id = "call_" + strconv.Itoa(pl.n) + "_" + strconv.Itoa(len(calls))
			}
			calls = append(calls, call{id, st.Tool, pl.args(st.Args)})
		}
	}
	reason := pl.t.Finish
	if reason == "" {
		reason = "stop"
		if len(calls) > 0 {
			reason = "tool_calls"
		}
	}
	pl.headers()
	pl.e.whole(reasoning.String(), text.String(), calls, reason, pl.usage())
	return 200, "done"
}

func statusOf(e *Error) int {
	if e.Status == 0 {
		return 500
	}
	return e.Status
}

// headers sets the turn's own headers.
func (pl *player) headers() {
	for k, v := range pl.t.Headers {
		pl.w.Header().Set(k, v)
	}
}

// begin sends the stream's head once.
func (pl *player) begin() {
	if pl.started {
		return
	}
	pl.started = true
	pl.headers()
	h := pl.w.Header()
	h.Set("Content-Type", "text/event-stream")
	h.Set("Cache-Control", "no-cache")
	h.Set("X-Accel-Buffering", "no")
	pl.w.WriteHeader(200)
	pl.e.head()
	pl.flush()
}

func (pl *player) flush() {
	if f, ok := pl.w.(http.Flusher); ok {
		f.Flush()
	}
}

// wait pauses for d, with keep-alives every second when ping; false when
// the client left (or the server closes).
func (pl *player) wait(d time.Duration, ping bool) bool {
	end := time.NewTimer(d)
	defer end.Stop()
	var tick <-chan time.Time
	if ping {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		tick = t.C
	}
	for {
		select {
		case <-end.C:
			pl.next = time.Time{}
			return true
		case <-tick:
			pl.e.ping()
			pl.flush()
		case <-pl.r.Context().Done():
			return false
		case <-pl.s.done:
			return false
		}
	}
}

func (pl *player) tps(st Step) int {
	switch {
	case st.TPS > 0:
		return st.TPS
	case pl.t.TPS > 0:
		return pl.t.TPS
	}
	return pl.sc.TPS
}

func (pl *player) chunk(st Step) int {
	switch {
	case st.Chunk > 0:
		return st.Chunk
	case pl.t.Chunk > 0:
		return pl.t.Chunk
	case pl.sc.Chunk > 0:
		return pl.sc.Chunk
	}
	return 6
}

// pace waits for the next piece's time at tps pieces a second, keeping the
// average rate (a late piece is not followed by a long pause).
func (pl *player) pace(tps int) bool {
	if tps <= 0 {
		return pl.r.Context().Err() == nil
	}
	gap := time.Second / time.Duration(tps)
	now := time.Now()
	if pl.next.IsZero() || pl.next.Before(now.Add(-50*time.Millisecond)) {
		pl.next = now
	}
	pl.next = pl.next.Add(gap)
	if d := time.Until(pl.next); d > time.Millisecond {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-t.C:
		case <-pl.r.Context().Done():
			return false
		case <-pl.s.done:
			return false
		}
	}
	return pl.r.Context().Err() == nil
}

// stream sends text in pieces of the step's size, paced.
func (pl *player) stream(st Step, text string, send func(string)) bool {
	size, tps := pl.chunk(st), pl.tps(st)
	for len(text) > 0 {
		piece := cut(text, size)
		text = text[len(piece):]
		if !pl.pace(tps) {
			return false
		}
		send(piece)
		pl.pieces++
		if tps > 0 || len(text) == 0 {
			pl.flush()
		}
	}
	return true
}

// streamWords sends n generated tokens, one a piece, paced.
func (pl *player) streamWords(st Step, n int) bool {
	tps := pl.tps(st)
	for i := 0; i < n; i++ {
		if !pl.pace(tps) {
			return false
		}
		w := vocabulary[i%len(vocabulary)]
		if i > 0 {
			w = " " + w
		}
		if i > 0 && i%40 == 0 {
			w = "\n\n" + strings.TrimSpace(w)
		}
		pl.e.text(w)
		pl.pieces++
		if tps > 0 || i%64 == 63 || i == n-1 {
			pl.flush() // a paced token goes out as a real server sends it
		}
	}
	return true
}

// cut is the first size runes of s.
func cut(s string, size int) string {
	i := 0
	for n := 0; n < size && i < len(s); n++ {
		_, w := utf8.DecodeRuneInString(s[i:])
		i += w
	}
	return s[:i]
}

// fill puts the request's words in a text: {{user}}, {{tool_result}},
// {{tool}}, {{model}}, {{n}}.
func (pl *player) fill(s string) string {
	if !strings.Contains(s, "{{") {
		return s
	}
	short := func(v string) string {
		v = strings.TrimSpace(v)
		if utf8.RuneCountInString(v) > 200 {
			v = cut(v, 200) + "…"
		}
		return v
	}
	return strings.NewReplacer(
		"{{user}}", short(pl.p.user),
		"{{tool_result}}", short(pl.p.toolResult),
		"{{tool}}", pl.p.toolName,
		"{{model}}", pl.p.model,
		"{{n}}", strconv.Itoa(pl.n),
	).Replace(s)
}

// args are a call's arguments as JSON text, strings filled in.
func (pl *player) args(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return string(raw)
	}
	v = pl.fillAll(v)
	b, err := json.Marshal(v)
	if err != nil {
		return string(raw)
	}
	return string(b)
}

func (pl *player) fillAll(v any) any {
	switch x := v.(type) {
	case string:
		return pl.fill(x)
	case []any:
		for i := range x {
			x[i] = pl.fillAll(x[i])
		}
	case map[string]any:
		for k := range x {
			x[k] = pl.fillAll(x[k])
		}
	}
	return v
}

// usage is the turn's figures, estimated where the script gives none.
func (pl *player) usage() Usage {
	u := Usage{}
	if pl.t.Usage != nil {
		u = *pl.t.Usage
	}
	if u.Prompt == 0 {
		u.Prompt = max(1, len(pl.p.body)/4)
	}
	if u.Completion == 0 {
		u.Completion = max(1, pl.pieces)
	}
	return u
}

// vocabulary is the generated text's words.
var vocabulary = strings.Fields(`the quick brown fox jumps over the lazy dog while Kyro writes a long and
careful answer about streaming tokens through a desktop window that should stay light and fast even when
the model talks for a very long time about code tests builds and the small things that make an app feel
polished`)

// words is n generated tokens as one text.
func words(n int, first string) string {
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteByte(' ')
		}
		if i == 0 && first != "" {
			b.WriteString(first)
			continue
		}
		b.WriteString(vocabulary[i%len(vocabulary)])
	}
	return b.String()
}
