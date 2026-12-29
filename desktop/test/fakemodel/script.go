package fakemodel

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
)

// Script is what the fake server plays: the models it lists and, for each
// request, the turn that answers it. A script is JSON (see scripts/*.json
// and docs/desktop/TESTING.md); a test may also build one in Go.
type Script struct {
	// Models are listed by /v1/models. None: one model, "fake-model", with
	// tools, reasoning and a 128K window.
	Models []Model `json:"models,omitempty"`
	// Turns answer requests: the first turn (in order) whose Match holds
	// and that has answers left takes the request.
	Turns []Turn `json:"turns,omitempty"`
	// Default answers a request no turn takes. nil: "OK." as a plain reply.
	Default *Turn `json:"default,omitempty"`
	// TPS paces every turn that does not set its own: pieces a second
	// (0: as fast as the connection takes them).
	TPS int `json:"tps,omitempty"`
	// Chunk is the characters per streamed piece of text (0: 6).
	Chunk int `json:"chunk,omitempty"`
}

// Model is one model the server lists, with what it can do. The engine
// reads these fields as a real server's /v1/models row (provider.parseModel).
type Model struct {
	ID string `json:"id"`
	// Context is the window in tokens (context_length; 0: not said).
	Context int `json:"context,omitempty"`
	// MaxOutput is the longest reply (max_output_tokens; 0: not said).
	MaxOutput int `json:"max_output,omitempty"`
	// NoTools: the model does not call tools natively (its row says no
	// "tools" capability, and the server never streams a tool call for it).
	NoTools bool `json:"no_tools,omitempty"`
	// RejectTools: a request that offers tools is refused with 400, as some
	// servers do for models without tool calling.
	RejectTools bool `json:"reject_tools,omitempty"`
	// Vision: the model takes pictures. A request with a picture to a model
	// without vision is refused with 400 unless AcceptImages.
	Vision       bool `json:"vision,omitempty"`
	AcceptImages bool `json:"accept_images,omitempty"`
	// Reasoning: the model reasons; its reasoning streams in
	// reasoning_content (OpenAI) or thinking blocks (Anthropic).
	Reasoning bool `json:"reasoning,omitempty"`
	// ThinkTags: the reasoning streams inside the reply's text, between
	// <think> and </think>, as some local servers send it.
	ThinkTags bool `json:"think_tags,omitempty"`
	// NoReasoning: reasoning steps of a turn are left out for this model
	// (a model that never reasons).
	NoReasoning bool `json:"no_reasoning,omitempty"`
	// Efforts are the reasoning levels the row lists (least first).
	Efforts []string `json:"efforts,omitempty"`
	// Loaded, when set, is reported as the row's "loaded".
	Loaded *bool `json:"loaded,omitempty"`
	// OwnedBy is the row's owned_by ("fake").
	OwnedBy string `json:"owned_by,omitempty"`
}

// Match says which requests a turn answers. Every field set must hold.
type Match struct {
	// User is a regular expression on the newest user message's text, for
	// a request whose last message is the user's: the user's words, without
	// the notes Kyro adds after them (today's date on a conversation's first
	// message, what memory knows); Any sees those.
	User string `json:"user,omitempty"`
	// ToolResult is a regular expression on the newest tool result's text,
	// for a request whose last message is a tool result.
	ToolResult string `json:"tool_result,omitempty"`
	// Tool: the newest tool result is from this tool (its name).
	Tool string `json:"tool,omitempty"`
	// After: the request's last message is from "user" or "tool".
	After string `json:"after,omitempty"`
	// System is a regular expression on the system prompt.
	System string `json:"system,omitempty"`
	// NotSystem: the system prompt does not match this.
	NotSystem string `json:"not_system,omitempty"`
	// Any is a regular expression on the whole request body.
	Any string `json:"any,omitempty"`
	// Model is a regular expression on the model asked for.
	Model string `json:"model,omitempty"`
	// Tools: the request offers tools (true) or none (false).
	Tools *bool `json:"tools,omitempty"`
	// Images: the newest user message carries a picture (true) or not.
	Images *bool `json:"images,omitempty"`
	// API: "openai" or "anthropic".
	API string `json:"api,omitempty"`
}

// Turn is one answer.
type Turn struct {
	// Name is shown in the request log ("" for the default).
	Name  string `json:"name,omitempty"`
	Match Match  `json:"match"`
	// Times is how many requests it answers (0: any number).
	Times int `json:"times,omitempty"`
	// Reply is what is streamed, in order.
	Reply []Step `json:"reply,omitempty"`
	// Finish is the finish reason (default: tool_calls when the reply calls
	// a tool, else stop). "length" and "refusal" are other answers the
	// engine knows.
	Finish string `json:"finish,omitempty"`
	// Usage is reported at the end (0 figures: estimated from the request
	// and the reply).
	Usage *Usage `json:"usage,omitempty"`
	// Headers are added to the answer (x-kyro-week-used-percent, …).
	Headers map[string]string `json:"headers,omitempty"`
	// TPS and Chunk pace this turn (0: the script's).
	TPS   int `json:"tps,omitempty"`
	Chunk int `json:"chunk,omitempty"`
}

// Step is one part of a reply. Exactly one of its parts is used, checked in
// this order: Error, Drop, Hang, WaitMS, Reasoning, LongReasoning, Text,
// Long, Tool.
type Step struct {
	// Error, before anything was streamed, is the HTTP answer (its status
	// and body); after, an error event in the stream.
	Error *Error `json:"error,omitempty"`
	// Drop cuts the connection here (a reply cut mid-stream).
	Drop bool `json:"drop,omitempty"`
	// Hang sends nothing more until the client gives up.
	Hang bool `json:"hang,omitempty"`
	// WaitMS pauses (a slow first token, a pause mid-reply); with Ping a
	// keep-alive comment goes every second meanwhile.
	WaitMS int  `json:"wait_ms,omitempty"`
	Ping   bool `json:"ping,omitempty"`
	// Reasoning is streamed as the model's thinking.
	Reasoning string `json:"reasoning,omitempty"`
	// LongReasoning is that many tokens of generated thinking.
	LongReasoning int `json:"long_reasoning,omitempty"`
	// Text is streamed as the reply. {{user}} (the user's words, as User
	// matches them), {{tool_result}}, {{tool}}, {{model}} and {{n}} (the
	// request's number) are filled in.
	Text string `json:"text,omitempty"`
	// Long is that many tokens of generated reply ("w1 w2 …", one token a
	// word), for long outputs and the streaming measurement.
	Long int `json:"long,omitempty"`
	// Tool is a tool call: the tool's name, its arguments (a JSON object,
	// streamed in pieces; strings in it are filled in as Text is) and its id
	// (default call_<request>_<n>).
	Tool string          `json:"tool,omitempty"`
	Args json.RawMessage `json:"args,omitempty"`
	ID   string          `json:"id,omitempty"`
	// TPS and Chunk pace this step (0: the turn's).
	TPS   int `json:"tps,omitempty"`
	Chunk int `json:"chunk,omitempty"`
}

// Error is an error answer.
type Error struct {
	Status  int    `json:"status,omitempty"` // 400, 413, 429, 500, 503… (default 500)
	Message string `json:"message,omitempty"`
	Type    string `json:"type,omitempty"`
	Code    string `json:"code,omitempty"`
	// RetryAfter is sent as Retry-After (seconds).
	RetryAfter int `json:"retry_after,omitempty"`
	// Headers are added to the error's answer (x-should-retry, …).
	Headers map[string]string `json:"headers,omitempty"`
}

// Usage is the token figures a turn reports.
type Usage struct {
	Prompt     int `json:"prompt,omitempty"`
	Completion int `json:"completion,omitempty"`
	Cached     int `json:"cached,omitempty"`
}

// DefaultModels is the model list of a script that names none.
var DefaultModels = []Model{{ID: "fake-model", Context: 131072, MaxOutput: 32768, Reasoning: true, Efforts: []string{"low", "medium", "high"}}}

// LoadScript reads a script file.
func LoadScript(path string) (*Script, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return ParseScript(b)
}

// ParseScript reads a script and checks its patterns.
func ParseScript(b []byte) (*Script, error) {
	var s Script
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return nil, fmt.Errorf("the script: %w", err)
	}
	if err := s.Check(); err != nil {
		return nil, err
	}
	return &s, nil
}

// Check reports the first pattern that does not compile.
func (s *Script) Check() error {
	turns := append([]Turn(nil), s.Turns...)
	if s.Default != nil {
		turns = append(turns, *s.Default)
	}
	for i, t := range turns {
		m := t.Match
		for _, p := range []string{m.User, m.ToolResult, m.System, m.NotSystem, m.Any, m.Model} {
			if p == "" {
				continue
			}
			if _, err := regexp.Compile(p); err != nil {
				return fmt.Errorf("turn %d (%s): %w", i, t.Name, err)
			}
		}
		for j, st := range t.Reply {
			if len(st.Args) > 0 && !json.Valid(st.Args) {
				return fmt.Errorf("turn %d (%s), step %d: the arguments are not JSON", i, t.Name, j)
			}
		}
	}
	return nil
}

// models is the script's model list, or the default one.
func (s *Script) models() []Model {
	if len(s.Models) == 0 {
		return DefaultModels
	}
	return s.Models
}

// model finds a listed model by id; an unknown id gets the first one's
// abilities under its own name.
func (s *Script) model(id string) Model {
	ms := s.models()
	for _, m := range ms {
		if m.ID == id {
			return m
		}
	}
	m := ms[0]
	if id != "" {
		m.ID = id
	}
	return m
}

func yes(b bool) *bool { return &b }

// Yes and No are for Match.Tools and Match.Images in Go scripts.
var (
	Yes = yes(true)
	No  = yes(false)
)
