// Package provider talks to model servers. The main path is any
// OpenAI-compatible server (dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio,
// OpenAI itself), the same way for every model: a reply's tool_calls are its
// calls, as returned. Only a reply with none has calls written as text read
// from it (qwen.go), and never one from a Kyro console. Anthropic is reached
// through its own Messages API (anthropic.go).
package provider

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/product"
)

// Message is one chat message in OpenAI wire format.
type Message struct {
	Role             string     `json:"role"`
	Content          any        `json:"content"`
	ReasoningContent string     `json:"reasoning_content,omitempty"`
	ToolCalls        []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string     `json:"tool_call_id,omitempty"`
	Name             string     `json:"name,omitempty"`
	// Blocks is an assistant reply from a server that signs its reasoning
	// (Anthropic), piece by piece in the order it came, so it goes back
	// exactly as it was given. Kyro's own fields above stay the reply's text
	// and calls; Blocks adds the signed reasoning and where it sat.
	Blocks []Block `json:"blocks,omitempty"`
}

// Block is one piece of a reply whose reasoning is signed.
type Block struct {
	Type      string `json:"type"`                // BlockThinking, BlockRedacted, BlockText or BlockToolUse
	Text      string `json:"text,omitempty"`      // the reasoning or the text, as it came (it may be empty)
	Signature string `json:"signature,omitempty"` // a thinking block's signature
	Data      string `json:"data,omitempty"`      // a redacted thinking block's sealed reasoning
	ID        string `json:"id,omitempty"`        // a tool call: its id in ToolCalls
}

// Block types.
const (
	BlockThinking = "thinking"
	BlockRedacted = "redacted_thinking"
	BlockText     = "text"
	BlockToolUse  = "tool_use"
)

// HasThinking reports whether blocks hold signed reasoning.
func HasThinking(blocks []Block) bool {
	for _, b := range blocks {
		if b.Type == BlockThinking || b.Type == BlockRedacted {
			return true
		}
	}
	return false
}

// DropThinking returns msgs with the signed reasoning taken out of every
// reply. The text and the calls stay. msgs itself is not changed.
func DropThinking(msgs []Message) []Message {
	var out []Message
	for i := range msgs {
		if !HasThinking(msgs[i].Blocks) {
			continue
		}
		if out == nil {
			out = append([]Message(nil), msgs...)
		}
		out[i].Blocks = nil
	}
	if out == nil {
		return msgs
	}
	return out
}

// NoteOpen and NoteClose wrap the notes Kyro adds at the end of a message for
// the model (guidance, what the user wrote during a turn, hook context): they
// are not part of what the user typed or what a tool returned. A note starts
// a paragraph of its own ("\n\n" + NoteOpen).
const (
	NoteOpen  = "<system-reminder>"
	NoteClose = "</system-reminder>"
)

// NoteStart is where the notes Kyro added at the end of s begin (-1 when
// there are none).
func NoteStart(s string) int { return strings.Index(s, "\n\n"+NoteOpen) }

// SignsReasoning reports whether the server signs its reasoning
// (Anthropic): a conversation must then go back exactly as it was sent,
// pictures and notes included, or the reasoning in it is refused.
func (c *Client) SignsReasoning() bool { return c != nil && c.Kind == KindAnthropic }

// TextCalls reports whether the server may write a tool call as text in its
// reply (the XML tool-call format, read after a reply with no tool_calls).
// Anthropic's calls always come as tool_use blocks, so a tag in its words is
// only words. A Kyro console's calls written as text are never read either
// (ConsolePreset): they are shown as words.
func (c *Client) TextCalls() bool { return c == nil || c.Kind != KindAnthropic }

// Part is one item of a multi-part message (text or image).
type Part struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *ImageURL `json:"image_url,omitempty"`
}

// ImageURL holds an image as a data: URL or an http(s) URL.
type ImageURL struct {
	URL string `json:"url"`
}

// ToolCall is a call the model asked for.
type ToolCall struct {
	ID       string   `json:"id"`
	Type     string   `json:"type"`
	Function FuncCall `json:"function"`
}

// FuncCall is the function part of a tool call; Arguments is JSON text.
type FuncCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDef describes one tool to the model.
type ToolDef struct {
	Type     string  `json:"type"`
	Function FuncDef `json:"function"`
}

// FuncDef is the function part of a tool definition.
type FuncDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// WireTools is defs as a request carries them: each tool's parameters an
// object schema ("type": "object") whose properties are a JSON object. A
// server refuses properties that are null (a Go nil map) or a list, and
// some refuse a schema without them, so those become {}. An object inside
// the parameters that declares no properties gets "additionalProperties":
// true, unless it says otherwise: an engine that reads such an object as
// one with no keys lets the model write only {} there. defs and their
// schemas are not changed.
func WireTools(defs []ToolDef) []ToolDef {
	var out []ToolDef
	for i, d := range defs {
		p, changed := wireParams(d.Function.Parameters)
		if open, opened := openObjects(p, true); opened {
			p, changed = open.(map[string]any), true
		}
		if !changed {
			continue
		}
		if out == nil {
			out = append([]ToolDef(nil), defs...)
		}
		out[i].Function.Parameters = p
	}
	if out == nil {
		return defs
	}
	return out
}

// wireParams is a tool's parameters as sent (see WireTools), and whether
// they had to change.
func wireParams(p map[string]any) (map[string]any, bool) {
	props, isMap := p["properties"].(map[string]any)
	if p != nil && p["type"] == "object" && isMap && props != nil {
		return p, false
	}
	out := make(map[string]any, len(p)+2)
	for k, v := range p {
		out[k] = v
	}
	out["type"] = "object"
	if !isMap || props == nil {
		out["properties"] = map[string]any{}
	}
	return out, true
}

// Keywords whose value is a schema (subSchema), a list of schemas
// (subSchemas) or schemas by name (namedSchemas). items may be either of
// the first two.
var (
	subSchema    = []string{"items", "additionalProperties", "additionalItems", "not", "contains", "propertyNames"}
	subSchemas   = []string{"items", "anyOf", "oneOf", "allOf", "prefixItems"}
	namedSchemas = []string{"properties", "patternProperties", "$defs", "definitions"}
)

// openObjects is schema v with "additionalProperties": true added to every
// object schema in it that declares no properties and does not say
// whether others may come, v itself left as it is when top is set; and
// whether anything was added. A schema that declares properties keeps
// them as they are. v is not changed: what changed is a copy.
func openObjects(v any, top bool) (any, bool) {
	s, ok := v.(map[string]any)
	if !ok {
		return v, false
	}
	var out map[string]any
	set := func(k string, val any) {
		if out == nil {
			out = maps.Clone(s)
		}
		out[k] = val
	}
	for _, k := range namedSchemas {
		named, ok := s[k].(map[string]any)
		if !ok {
			continue
		}
		var copied map[string]any
		for name, sub := range named {
			if open, changed := openObjects(sub, false); changed {
				if copied == nil {
					copied = maps.Clone(named)
				}
				copied[name] = open
			}
		}
		if copied != nil {
			set(k, copied)
		}
	}
	for _, k := range subSchema {
		if open, changed := openObjects(s[k], false); changed {
			set(k, open)
		}
	}
	for _, k := range subSchemas {
		list, ok := s[k].([]any)
		if !ok {
			continue
		}
		var copied []any
		for i, sub := range list {
			if open, changed := openObjects(sub, false); changed {
				if copied == nil {
					copied = slices.Clone(list)
				}
				copied[i] = open
			}
		}
		if copied != nil {
			set(k, copied)
		}
	}
	if _, says := s["additionalProperties"]; !top && !says && objectSchema(s) && !declaresProperties(s) {
		set("additionalProperties", true)
	}
	if out == nil {
		return v, false
	}
	return out, true
}

// objectSchema reports a schema of an object: its type says so, or it has
// no type and lists properties.
func objectSchema(s map[string]any) bool {
	switch t := s["type"].(type) {
	case string:
		return t == "object"
	case []any:
		return slices.Contains(t, any("object"))
	case []string:
		return slices.Contains(t, "object")
	case nil:
		_, listed := s["properties"]
		return listed
	}
	return false
}

// declaresProperties reports a schema that names at least one property,
// or a pattern for them.
func declaresProperties(s map[string]any) bool {
	for _, k := range []string{"properties", "patternProperties"} {
		if m, ok := s[k].(map[string]any); ok && len(m) > 0 {
			return true
		}
	}
	return false
}

// Request is one completion request.
type Request struct {
	Model    string
	Messages []Message
	Tools    []ToolDef
	// MaxTokens caps the reply: 0 sends no cap, RestOfContext leaves the
	// reply the rest of the context. A Kyro console gets it as
	// max_completion_tokens (RestOfContext when 0), any other server as
	// max_tokens (none when not above 0).
	MaxTokens   int
	Effort      string // sent as it is; "" sends none, and the server's default for the model applies
	Temperature *float64
	TopP        *float64
	TopK        *int
	MinP        *float64
	// Toggles are fields of the request set to true or false, by field
	// name: the model's toggles (Control) the user changed. An
	// OpenAI-compatible server gets them beside reasoning_effort.
	Toggles map[string]bool
	// OnRetry is told before each new try after a drop (may be nil).
	OnRetry func(Retry)
	// OnPaused is told when the pause before that try ends, or is cut short
	// because the call was stopped, with how long it really lasted (may be
	// nil).
	OnPaused func(r Retry, slept time.Duration)
	// OnAlive is told when the server shows it is there before the first
	// token: "headers" when the answer's headers arrive, "ping" for each
	// keep-alive line (may be nil).
	OnAlive func(kind string)
	// Conv names the conversation the call belongs to, so calls to a server
	// that caches one conversation at a time take turns (see gate.go); ""
	// waits for nothing. ConvLabel says what it is ("main", "reviewer").
	Conv, ConvLabel string
	// Session is the conversation's stable id, sent to an OpenAI-format
	// server as x-session-affinity so its engine keeps the conversation's
	// cache together: the same for every call of one conversation, another
	// for each conversation. "" sends none, and so does a side request
	// (MaxTokens at most SideTokens).
	Session string
	// Priority goes before other conversations' calls (the main one).
	Priority bool
	// OnQueue is told who has the server while this call waits its turn,
	// and "" when its turn comes (may be nil).
	OnQueue func(holder string)
	// OnStart is told, as the call goes out, what of Kyro's own was already
	// running on the server (may be nil).
	OnStart func(Start)
	// Helper marks a helper agent's call (an explorer, a reviewer, a
	// workflow step): on a model whose card says it runs more than one chat
	// at once, its stream is one the server keeps (see resume.go).
	Helper bool
	// OnRequestID is told the id the server gave the request in the head of
	// its answer (X-Kyro-Request-Id), for answering now (may be nil).
	OnRequestID func(id string)
	// Fresh is about how many tokens of the prompt the server has not read
	// before in this conversation (0: few or not known). On a server that
	// says how many chats it runs, a long fresh prompt waits while another
	// conversation reads one (BigRead).
	Fresh int
	// OnHold is told why this call waits before it goes out by the
	// server's plan (a free chat, another conversation's long read), and ""
	// when it goes (may be nil).
	OnHold func(why string)
	// poolHit is told when the call meets a full shared pool (set by
	// Stream, see gate.poolHit).
	poolHit func(why string)
}

// Retry is a new try the client is about to make after a drop.
type Retry struct {
	Try, Of int           // this is try Try of Of retries
	Wait    time.Duration // the pause before it
	Host    string        // the server's host
	Cause   string        // why, in a few words ("stream cut before the end")
	Status  int           // the HTTP status when the server answered with one
	// Mode: "resend" when nothing of the reply was shown, "resume" when the
	// same reply continues where it dropped, "restart" when what was shown
	// is dropped and the reply starts again.
	Mode string
	// EngineDown: the server said its engine is down (a 503 with the code
	// engine_unavailable, see APIError.EngineDown).
	EngineDown bool
	// Asked: the server asked for the wait (a 503 or 529 with retry-after
	// or x-should-retry: true, see ServerAsks).
	Asked bool
}

// Delta is a streamed piece of the reply.
type Delta struct {
	Content   string
	Reasoning string
	ToolName  string // set when a tool call starts streaming
	// ToolID, with ToolName, is the call's id: the one its result goes
	// back with (ToolCall.ID), fixed when the call is first seen.
	ToolID    string
	ToolIndex int    // and its place among the reply's calls
	Args      string // a piece of a tool call's arguments as it streams
	// Note is a line of a note from Kyro's console in the reasoning (a model
	// switch or a wait for memory, see note.go), whole and without its
	// marks: status to show, not the model's thinking. NoteDone marks the
	// note's last line. The reply's Reasoning keeps the note as it came.
	Note     string
	NoteDone bool
	// NoteUnclosed: a note was open when the thinking ended, so it was the
	// model's own thinking after all. Its text is in Reasoning, and the
	// status its lines showed goes.
	NoteUnclosed bool
}

// Usage is the token accounting the server reported.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
	CachedTokens     int
}

// Result is a whole reply.
type Result struct {
	Content      string
	Reasoning    string
	ToolCalls    []ToolCall
	Usage        Usage
	FinishReason string        // stop, tool_calls, length (the reply's cap), context (the window filled), pause_turn, refusal
	TTFT         time.Duration // time to first token
	Behind       bool          // other calls were running on the server as it went out (see Start.Busy)
	GenTime      time.Duration // first token to last token
	Chunks       int           // streamed pieces, used when usage is missing
	TextToolCall bool          // tool calls were read from the reply's text: it had none in its tool_calls
	ThoughtCalls int           // calls found at the end of the reasoning, for a reply with no tool_calls (see trailingCalls)
	// Week is the weekly allowance the answer reported (nil when none);
	// LastTurn marks the week's last turn: the server allows nothing more
	// until it resets.
	Week     *Week
	LastTurn bool
	Retries  int  // new tries after drops
	Resumed  bool // the reply was picked up again after a drop
	// Blocks is the reply piece by piece, with its signed reasoning (see
	// Message.Blocks); nil from a server that does not sign it.
	Blocks []Block
	// Refusal says in one line why the server declined to answer (finish
	// reason "refusal"); the reply was dropped.
	Refusal string
	// DroppedThinking: the server no longer accepted the signed reasoning
	// of earlier replies (the conversation before them changed), so this
	// call was sent again without any of it.
	DroppedThinking bool
	// Model is the model the server says answered, from the stream's model
	// field ("" when it says none).
	Model string
}

// CallsFromText reports a reply whose calls were read from its text or
// its reasoning, as it had none in its tool_calls.
func (r *Result) CallsFromText() bool { return r.TextToolCall || r.ThoughtCalls > 0 }

// ModelInfo is what a server reports about a model.
type ModelInfo struct {
	ID                string
	Context           int
	Vision            bool
	ToolsNative       bool
	EffortLevels      []string // reasoning levels the server accepts, least first
	DefaultEffort     string   // the level the server uses when none is sent
	ReasoningSeparate bool
	OwnedBy           string
	MaxOutput         int // largest reply the server allows, if it says
	// Reasons: the row says the model thinks (supports_reasoning,
	// "reasoning": true, or capabilities.reasoning).
	Reasons bool
	// AdaptiveThinking: the model decides how much to think (Anthropic's
	// adaptive thinking). ThinkingOff is how its thinking is turned off
	// ("disabled", "between_tools"), "" when it cannot be.
	AdaptiveThinking bool
	ThinkingOff      string
	// Controls are the switches the server offers for the model, by name,
	// from its /models row ("controls"): Kyro's console offers filters and
	// ultracode.
	Controls map[string]Control
	// LoadReported: the server says whether the model is loaded (Loaded),
	// as Kyro's console does. Naming a model that is not loaded there
	// loads it in place of the one in use.
	LoadReported, Loaded bool
	// Name is the model's name as the server shows it ("" when it gives
	// none); Chats is how many chats it runs at once, as its card says
	// (parallel.chats; 0 when it does not say). See card.go.
	Name  string
	Chats int
	// Description is the server's short sentence on what the model is good
	// for (a Kyro console's "description"; OpenRouter has them too): one
	// line, at most DescriptionMax cells, "" when it gives none.
	Description string
	// Parallel is how many conversations the server runs at once and the
	// room each has (nil: it says nothing); Live is its load as the card
	// gave it (nil: not given). See parallel.go.
	Parallel *Parallel
	Live     *Live
	// Mode is the row's mode where it gives one: a server that makes
	// pictures or songs too (Kyro Cloud's) lists those models with
	// "image_generation", "image_edit" or "audio_generation".
	Mode string
	// noChat: the row's capabilities say completion_chat is false.
	noChat bool
}

// Chat reports a model that answers chat requests: not a row of pictures or
// songs, nor one whose capabilities say it does not chat.
func (m ModelInfo) Chat() bool {
	switch m.Mode {
	case "image_generation", "image_edit", "audio_generation":
		return false
	}
	return !m.noChat
}

// Shown is the model's name to show: its own, else its id.
func (m ModelInfo) Shown() string {
	if m.Name != "" {
		return m.Name
	}
	return m.ID
}

// NotLoaded reports a model its server says is not loaded.
func (m ModelInfo) NotLoaded() bool { return m.LoadReported && !m.Loaded }

// Control is one switch a server offers for a model.
type Control struct {
	Type        string   // ControlToggle or ControlSelect
	Field       string   // the field of the chat request it sets
	Default     any      // what applies when the field is not sent: a bool for a toggle, a string for a select
	Available   bool     // the model takes it now; it is shown only then
	Description string   // the server's own words for it
	Options     []string // a select's values
	// NeedsThinking: the switch works only with thinking on (Ultracode on
	// Kyro's console), so it is not sent while the effort turns it off.
	NeedsThinking bool
}

// Kinds of control.
const (
	ControlToggle = "toggle"
	ControlSelect = "select"
)

// ThinkingOff reports an effort that turns thinking off: none, off,
// disabled, false, no_think or minimal (Kyro's console runs minimal as off).
// "" leaves it to the server, which counts as on.
func ThinkingOff(effort string) bool {
	switch strings.ToLower(strings.TrimSpace(effort)) {
	case "none", "off", "disabled", "false", "no_think", "minimal":
		return true
	}
	return false
}

// ReasoningBack reports whether an OpenAI-format server is sent each reply's
// reasoning back with it, as reasoning_content (Client.SendReasoning): the
// model's row says it thinks, keeps its reasoning apart or lists reasoning
// levels. Set from the first call, so a reopened session (kyro -c) keeps
// its earlier thinking; a server that streams reasoning_content gets it
// back too, whatever its row says. The model's name decides nothing.
func ReasoningBack(m ModelInfo) bool {
	return m.ReasoningSeparate || m.Reasons || len(m.EffortLevels) > 0
}

// DefaultOn is a toggle's default.
func (c Control) DefaultOn() bool { b, _ := c.Default.(bool); return b }

// Summary is the model in a few words, for setup, the lines that say
// which model is in use and /model: its context size and whether it calls
// tools natively, "1M context · tools".
func (m ModelInfo) Summary() string { return strings.Join(m.Figures(), " · ") }

// Figures are Summary's parts: the context size ("context not said (32K
// assumed)" when the server gives none) and "tools" for native tool calls.
func (m ModelInfo) Figures() []string {
	p := []string{"context not said (32K assumed)"}
	if m.Context > 0 {
		p[0] = ContextSize(m.Context) + " context"
	}
	if m.ToolsNative {
		p = append(p, "tools")
	}
	return p
}

// ContextSize writes a context size as people say it: 1M, 256K, 128K,
// 1.5M. A size that is a round number of thousands is read as written
// (200,000 is 200K, 128,000 is 128K), one that is a whole number of 1,024
// as the binary size it is (262,144 is 256K, 1,048,576 is 1M); any other
// is rounded to thousands, or to a tenth of a million from 999,500 up. 0
// gives "". Kyro Desktop writes thousands with a small k (128k), as its
// window writes every token figure.
func ContextSize(n int) string {
	k := "K"
	if !product.Get().Terminal {
		k = "k"
	}
	switch {
	case n <= 0:
		return ""
	case n%(1<<20) == 0:
		return fmt.Sprintf("%dM", n>>20)
	case n%1000 != 0 && n%1024 == 0:
		return fmt.Sprintf("%d%s", n>>10, k)
	case n >= 999_500:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1e6), ".0") + "M"
	}
	return fmt.Sprintf("%d%s", (n+500)/1000, k)
}
