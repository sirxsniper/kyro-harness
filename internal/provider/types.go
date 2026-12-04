// Package provider talks to model servers. The main path is any
// OpenAI-compatible server (dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio,
// OpenAI itself). Qwen3.8 tool calls are read in their native XML form when a
// server returns them as plain text. Anthropic is reached through its own
// Messages API (anthropic.go).
package provider

import (
	"fmt"
	"strings"
	"time"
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
// reply (Qwen's XML, read after the reply). Anthropic's calls always come as
// tool_use blocks, so a tag in its words is only words.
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

// Request is one completion request.
type Request struct {
	Model       string
	Messages    []Message
	Tools       []ToolDef
	MaxTokens   int
	Effort      string // "" leaves the server default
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
	// OnAlive is told when the server shows it is there before the first
	// token: "headers" when the answer's headers arrive, "ping" for each
	// keep-alive line (may be nil).
	OnAlive func(kind string)
	// Conv names the conversation the call belongs to, so calls to a server
	// that caches one conversation at a time take turns (see gate.go); ""
	// waits for nothing. ConvLabel says what it is ("main", "reviewer").
	Conv, ConvLabel string
	// Priority goes before other conversations' calls (the main one).
	Priority bool
	// OnQueue is told who has the server while this call waits its turn,
	// and "" when its turn comes (may be nil).
	OnQueue func(holder string)
	// OnStart is told, as the call goes out, what of Kyro's own was already
	// running on the server (may be nil).
	OnStart func(Start)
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
}

// Delta is a streamed piece of the reply.
type Delta struct {
	Content   string
	Reasoning string
	ToolName  string // set when a tool call starts streaming
	Args      string // a piece of a tool call's arguments as it streams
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
	TextToolCall bool          // tool calls were read from text, not from the API field
	ThoughtCalls int           // calls found at the end of the reasoning (see trailingCalls)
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
}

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
}

// Kinds of control.
const (
	ControlToggle = "toggle"
	ControlSelect = "select"
)

// DefaultOn is a toggle's default.
func (c Control) DefaultOn() bool { b, _ := c.Default.(bool); return b }

// Summary describes what the server reported, for setup and /model.
func (m ModelInfo) Summary() string {
	var p []string
	if m.NotLoaded() {
		p = append(p, "not loaded")
	}
	if m.Context > 0 {
		p = append(p, fmt.Sprintf("%dk context", m.Context/1000))
	} else {
		p = append(p, "context not reported (32k assumed)")
	}
	if m.MaxOutput > 0 {
		p = append(p, fmt.Sprintf("up to %dk output", m.MaxOutput/1000))
	}
	if m.Vision {
		p = append(p, "text and images")
	} else {
		p = append(p, "text only")
	}
	if len(m.EffortLevels) > 0 {
		p = append(p, "reasoning "+strings.Join(m.EffortLevels, ", "))
		if m.DefaultEffort != "" {
			p[len(p)-1] += " (default " + m.DefaultEffort + ")"
		}
	}
	if m.ToolsNative {
		p = append(p, "native tool calls")
	}
	return strings.Join(p, " · ")
}
