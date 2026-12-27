package fakemodel

import (
	"encoding/json"
	"strconv"
	"time"
)

// oaiEmitter writes an OpenAI-compatible stream: chat.completion.chunk
// events, reasoning in reasoning_content (or in <think> tags), tool calls
// in pieces by index, the finish reason, a usage chunk and [DONE].
type oaiEmitter struct {
	pl        *player
	roleSent  bool
	thinkOpen bool
}

func (e *oaiEmitter) id() string { return "chatcmpl-fake" + strconv.Itoa(e.pl.n) }

func (e *oaiEmitter) data(v any) {
	b, _ := json.Marshal(v)
	e.pl.w.Write([]byte("data: "))
	e.pl.w.Write(b)
	e.pl.w.Write([]byte("\n\n"))
}

func (e *oaiEmitter) chunk(delta map[string]any, finish *string) {
	if !e.roleSent {
		delta["role"] = "assistant"
		e.roleSent = true
	}
	e.data(map[string]any{
		"id": e.id(), "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": e.pl.p.model,
		"choices": []map[string]any{{"index": 0, "delta": delta, "finish_reason": finish}},
	})
}

func (e *oaiEmitter) head() {}

func (e *oaiEmitter) closeThink() string {
	if e.thinkOpen {
		e.thinkOpen = false
		return "\n</think>\n\n"
	}
	return ""
}

func (e *oaiEmitter) reasoning(s string) {
	if e.pl.m.ThinkTags {
		if !e.thinkOpen {
			e.thinkOpen = true
			s = "<think>\n" + s
		}
		e.chunk(map[string]any{"content": s}, nil)
		return
	}
	e.chunk(map[string]any{"reasoning_content": s}, nil)
}

func (e *oaiEmitter) text(s string) {
	e.chunk(map[string]any{"content": e.closeThink() + s}, nil)
}

func (e *oaiEmitter) toolStart(index int, id, name string) {
	if c := e.closeThink(); c != "" {
		e.chunk(map[string]any{"content": c}, nil)
	}
	e.chunk(map[string]any{"tool_calls": []map[string]any{{
		"index": index, "id": id, "type": "function", "function": map[string]any{"name": name, "arguments": ""},
	}}}, nil)
}

func (e *oaiEmitter) toolArgs(index int, s string) {
	e.chunk(map[string]any{"tool_calls": []map[string]any{{"index": index, "function": map[string]any{"arguments": s}}}}, nil)
}

func (e *oaiEmitter) ping() { e.pl.w.Write([]byte(": ping\n\n")) }

func (e *oaiEmitter) fail(er *Error) {
	typ := er.Type
	if typ == "" {
		typ = errorType(statusOf(er))
	}
	body := map[string]any{"message": er.Message, "type": typ}
	if er.Code != "" {
		body["code"] = er.Code
	}
	e.data(map[string]any{"error": body})
}

func (e *oaiEmitter) finish(reason string, u Usage) {
	if c := e.closeThink(); c != "" {
		e.chunk(map[string]any{"content": c}, nil)
	}
	e.chunk(map[string]any{}, &reason)
	usage := map[string]any{"prompt_tokens": u.Prompt, "completion_tokens": u.Completion, "total_tokens": u.Prompt + u.Completion}
	if u.Cached > 0 {
		usage["prompt_tokens_details"] = map[string]any{"cached_tokens": u.Cached}
	}
	e.data(map[string]any{"id": e.id(), "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": e.pl.p.model, "choices": []any{}, "usage": usage})
	e.pl.w.Write([]byte("data: [DONE]\n\n"))
}

func (e *oaiEmitter) whole(reasoning, text string, calls []call, reason string, u Usage) {
	msg := map[string]any{"role": "assistant", "content": text}
	if reasoning != "" {
		if e.pl.m.ThinkTags {
			msg["content"] = "<think>\n" + reasoning + "\n</think>\n\n" + text
		} else {
			msg["reasoning_content"] = reasoning
		}
	}
	if len(calls) > 0 {
		var tc []map[string]any
		for _, c := range calls {
			tc = append(tc, map[string]any{"id": c.id, "type": "function", "function": map[string]any{"name": c.name, "arguments": c.args}})
		}
		msg["tool_calls"] = tc
	}
	e.pl.w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(e.pl.w).Encode(map[string]any{
		"id": e.id(), "object": "chat.completion", "created": time.Now().Unix(), "model": e.pl.p.model,
		"choices": []map[string]any{{"index": 0, "message": msg, "finish_reason": reason}},
		"usage":   map[string]any{"prompt_tokens": u.Prompt, "completion_tokens": u.Completion, "total_tokens": u.Prompt + u.Completion},
	})
}

// antEmitter writes an Anthropic Messages stream: message_start, content
// blocks (thinking with its signature, text, tool_use with its input in
// pieces), message_delta with the stop reason and usage, message_stop.
type antEmitter struct {
	pl    *player
	index int    // the open block's index
	open  string // the open block's type ("" none)
	out   int
}

func (e *antEmitter) event(name string, v any) {
	b, _ := json.Marshal(v)
	e.pl.w.Write([]byte("event: " + name + "\ndata: "))
	e.pl.w.Write(b)
	e.pl.w.Write([]byte("\n\n"))
}

func (e *antEmitter) head() {
	e.index = -1
	e.event("message_start", map[string]any{"type": "message_start", "message": map[string]any{
		"id": "msg_fake" + strconv.Itoa(e.pl.n), "type": "message", "role": "assistant", "model": e.pl.p.model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": max(1, len(e.pl.p.body)/4), "output_tokens": 1},
	}})
}

func (e *antEmitter) stop() {
	if e.open == "" {
		return
	}
	if e.open == "thinking" {
		e.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": e.index,
			"delta": map[string]any{"type": "signature_delta", "signature": "fake-signature-" + strconv.Itoa(e.pl.n)}})
	}
	e.event("content_block_stop", map[string]any{"type": "content_block_stop", "index": e.index})
	e.open = ""
}

func (e *antEmitter) start(kind string, block map[string]any) {
	e.stop()
	e.index++
	e.open = kind
	block["type"] = kind
	e.event("content_block_start", map[string]any{"type": "content_block_start", "index": e.index, "content_block": block})
}

func (e *antEmitter) delta(d map[string]any) {
	e.event("content_block_delta", map[string]any{"type": "content_block_delta", "index": e.index, "delta": d})
}

func (e *antEmitter) reasoning(s string) {
	if e.open != "thinking" {
		e.start("thinking", map[string]any{"thinking": "", "signature": ""})
	}
	e.delta(map[string]any{"type": "thinking_delta", "thinking": s})
}

func (e *antEmitter) text(s string) {
	if e.open != "text" {
		e.start("text", map[string]any{"text": ""})
	}
	e.delta(map[string]any{"type": "text_delta", "text": s})
}

func (e *antEmitter) toolStart(index int, id, name string) {
	e.start("tool_use", map[string]any{"id": id, "name": name, "input": map[string]any{}})
}

func (e *antEmitter) toolArgs(index int, s string) {
	e.delta(map[string]any{"type": "input_json_delta", "partial_json": s})
}

func (e *antEmitter) ping() { e.event("ping", map[string]any{"type": "ping"}) }

func (e *antEmitter) fail(er *Error) {
	typ := er.Type
	if typ == "" {
		typ = errorType(statusOf(er))
	}
	e.event("error", map[string]any{"type": "error", "error": map[string]any{"type": typ, "message": er.Message}})
}

// antStop is the stop reason for a finish reason.
func antStop(reason string) string {
	switch reason {
	case "stop", "":
		return "end_turn"
	case "tool_calls":
		return "tool_use"
	case "length":
		return "max_tokens"
	}
	return reason
}

func (e *antEmitter) finish(reason string, u Usage) {
	e.stop()
	e.event("message_delta", map[string]any{"type": "message_delta",
		"delta": map[string]any{"stop_reason": antStop(reason), "stop_sequence": nil},
		"usage": map[string]any{"output_tokens": u.Completion}})
	e.event("message_stop", map[string]any{"type": "message_stop"})
}

func (e *antEmitter) whole(reasoning, text string, calls []call, reason string, u Usage) {
	var content []map[string]any
	if reasoning != "" {
		content = append(content, map[string]any{"type": "thinking", "thinking": reasoning, "signature": "fake-signature-" + strconv.Itoa(e.pl.n)})
	}
	if text != "" {
		content = append(content, map[string]any{"type": "text", "text": text})
	}
	for _, c := range calls {
		var in any = map[string]any{}
		json.Unmarshal([]byte(c.args), &in)
		content = append(content, map[string]any{"type": "tool_use", "id": c.id, "name": c.name, "input": in})
	}
	e.pl.w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(e.pl.w).Encode(map[string]any{
		"id": "msg_fake" + strconv.Itoa(e.pl.n), "type": "message", "role": "assistant", "model": e.pl.p.model,
		"content": content, "stop_reason": antStop(reason), "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": u.Prompt, "output_tokens": u.Completion},
	})
}
