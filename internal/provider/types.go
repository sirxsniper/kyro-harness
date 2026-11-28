// Package provider talks to model servers. The main path is any
// OpenAI-compatible server (dgpp, llama.cpp, vLLM, SGLang, Ollama, LM Studio,
// OpenAI itself). Qwen3.8 tool calls are read in their native XML form when a
// server returns them as plain text.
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
}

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
	FinishReason string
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
}

// Summary describes what the server reported, for setup and /model.
func (m ModelInfo) Summary() string {
	var p []string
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
