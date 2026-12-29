package api

import "encoding/json"

// The session protocol: what a session core sends inside its events frames
// (FrameEvent) and what the frontend's session store keeps. These are the
// console's remote-control events, item kinds and state parts, unchanged
// (internal/tui/remote_*.go makes them), plus the desktop's own (the
// "desktop" state part and the desktop.* commands' results). The Go types
// here are for the backend's tests and the E2E harness; the frontend's are
// frontend/src/lib/contract/protocol.ts.

// Event is one event of an events frame.
type Event struct {
	Type string `json:"type"` // snapshot, item_add, item_update, item_append, item_remove, item_truncate, command_ack, state

	// snapshot: the whole transcript and state (the session started, was
	// reset by /new, /resume, /fork, a compaction or a rewind, or the
	// window fell far behind)
	Reason  string          `json:"reason,omitempty"` // start, new, resume, fork, compacted, rewind, resync
	Omitted int             `json:"omitted,omitempty"`
	Items   []Item          `json:"items,omitempty"`
	State   json.RawMessage `json:"state,omitempty"` // map of state parts

	// item_add (Kind, Parent, Fields), item_update (Fields: a null value
	// removes that field), item_append (Field, Text: added at the end of
	// that text field), item_remove, item_truncate (this item and every
	// top-level item after it go: a rewind)
	ID     string          `json:"id,omitempty"`
	Kind   string          `json:"kind,omitempty"`
	Parent string          `json:"parent,omitempty"`
	Fields json.RawMessage `json:"fields,omitempty"`
	Field  string          `json:"field,omitempty"`
	// Text: item_append's text; command_ack's text taken back (take_back,
	// stop)
	Text string `json:"text,omitempty"`

	// command_ack
	CommandID   string          `json:"command_id,omitempty"`
	Status      string          `json:"status,omitempty"` // accepted, refused, prompt
	What        string          `json:"what,omitempty"`
	Message     string          `json:"message,omitempty"`
	Lines       []Line          `json:"lines,omitempty"`
	PromptID    string          `json:"prompt_id,omitempty"`
	Files       json.RawMessage `json:"files,omitempty"`
	Completions []Completion    `json:"completions,omitempty"`
	Result      json.RawMessage `json:"result,omitempty"` // a desktop.* command's result
}

// Line is a line a command said.
type Line struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Item is one entry of the transcript.
type Item struct {
	ID     string          `json:"id"`
	Kind   string          `json:"kind"`
	Parent string          `json:"parent,omitempty"`
	Fields json.RawMessage `json:"fields"`
}

// Item kinds (CONTRACT.md, Conversation, gives each one's fields).
var ItemKinds = []string{
	"welcome", "history", "user_message", "assistant_message", "reasoning", "tool_call", "notice", "guide",
	"command_output", "document", "turn_end", "todo", "workflow", "workflow_phase", "agent", "job", "goal", "compacted",
	"permission", "question", "field", "picker",
}

// Prompt kinds: items a session waits on, answered with an answer command.
var PromptKinds = []string{"permission", "question", "field", "picker"}

// State parts (CONTRACT.md, Session state, gives each one's fields).
var StateParts = []string{"status", "live", "panels", "input", "controls", "commands", "capabilities", "queue", "desktop"}

// DesktopCommands are the desktop's own commands (the core runs them).
var DesktopCommands = []string{"desktop.changes", "desktop.pictures", "desktop.copy", "desktop.settings", "desktop.setting", "desktop.context", "desktop.state", "desktop.extensions", "desktop.memory", "desktop.rule", "desktop.job_log", "desktop.resync", "desktop.config", "desktop.cloud_folder"}

// Command types.
var CommandTypes = []string{
	"send_message", "run_command", "set_control", "answer", "stop", "take_back", "answer_now", "complete",
	// the desktop's own: CONTRACT.md, Desktop commands
	"desktop.changes", "desktop.pictures", "desktop.copy", "desktop.settings", "desktop.setting", "desktop.context", "desktop.state", "desktop.extensions", "desktop.memory", "desktop.rule", "desktop.job_log", "desktop.resync", "desktop.config", "desktop.cloud_folder",
}
