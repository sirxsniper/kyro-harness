package api

import "encoding/json"

// OpenSessionRequest starts a session.
type OpenSessionRequest struct {
	Folder string `json:"folder"`
	// Conversation: "new" (the default), "continue" (the newest here, as
	// kyro -c), or a saved conversation's path or id (as kyro --resume).
	Conversation string `json:"conversation,omitempty"`
	// Mode: ask, auto or bypass for this session ("": the saved default).
	Mode string `json:"mode,omitempty"`
	// Model: "<server>/<model id>" for this session ("": the saved one).
	Model string `json:"model,omitempty"`
	// Effort: a reasoning level for this session ("": the saved one).
	Effort string `json:"effort,omitempty"`
	// Worktree: start in a git worktree of its own: "" none, "auto" a new
	// one with a made-up name, or its name (as kyro -w <name>).
	Worktree string `json:"worktree,omitempty"`
	// Host: work on another machine over ssh (user@host[:/path]), as
	// kyro --host.
	Host string `json:"host,omitempty"`
	// Sandbox: run commands in the sandbox (as kyro --sandbox).
	Sandbox bool `json:"sandbox,omitempty"`
	// Message is a first message, sent once the session is ready (after
	// the trust question, when the folder is new).
	Message string `json:"message,omitempty"`
}

// SessionInfo is a running session.
type SessionInfo struct {
	ID     string `json:"id"`     // the window's id for it: s1, s2…
	Folder string `json:"folder"` // its folder (a worktree's own folder for -w)
	PID    int    `json:"pid"`    // its core's process id
	// Conversation is its log file ("" until the core said hello).
	Conversation string `json:"conversation"`
	// State: starting, ready, ended (the session's own state, idle, working
	// or waiting, is in its status state part).
	State   string `json:"state"`
	Started int64  `json:"started"` // Unix ms
	// Ended: why it ended and its exit code (State ended).
	Why  string `json:"why,omitempty"`
	Code int    `json:"code,omitempty"`
	// Log is the core's log file (its stderr), for a bug report.
	Log string `json:"log,omitempty"`
}

// CloseResult is a close refused while the session works.
type CloseResult struct {
	Closed  bool `json:"closed"`
	Working bool `json:"working"` // it works or waits for an answer (when not closed)
}

// Command is a command of the console protocol, or one of the desktop's
// own (desktop.*), as the core takes it (remote.Command's fields).
type Command struct {
	Type string `json:"type"`
	// ID names the command: its result (command_ack) carries it. The
	// frontend makes them: "d", its window's mark and a number.
	ID string `json:"id"`

	// send_message
	Text        string    `json:"text,omitempty"`
	Attachments []FileRef `json:"attachments,omitempty"`
	Pastes      []FileRef `json:"pastes,omitempty"`
	AfterTurn   bool      `json:"after_turn,omitempty"`
	// run_command (Name without its /, Args after it), set_control (Name,
	// Value), desktop.* (Name, Args, Value as each says)
	Name  string          `json:"name,omitempty"`
	Args  string          `json:"args,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
	// answer
	RequestID string   `json:"request_id,omitempty"`
	OptionID  string   `json:"option_id,omitempty"`
	OptionIDs []string `json:"option_ids,omitempty"`
	Action    string   `json:"action,omitempty"`
	Dismiss   bool     `json:"dismiss,omitempty"`
	// stop: a background agent or job alone ("job3", "run2", "bg4")
	Target string `json:"target,omitempty"`
	// complete
	What  string `json:"what,omitempty"`
	Query string `json:"query,omitempty"`
}

// FileRef is a file a message carries: Blob is its SHA-256 (from Attach or
// AttachData); Command's files map gives its local path.
type FileRef struct {
	Blob        string `json:"blob"`
	Name        string `json:"name"`
	Size        int64  `json:"size"`
	ContentType string `json:"content_type"`
	Kind        string `json:"kind"` // picture, text, file
}

// Completion is one hit of Complete.
type Completion struct {
	Value  string `json:"value"`
	Label  string `json:"label,omitempty"`
	Detail string `json:"detail,omitempty"`
}

// AttachFile is a local file made ready for a message.
type AttachFile struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Size int64  `json:"size"`
	MIME string `json:"mime"`
	// Kind: picture or text (attached: Ref goes in the message's
	// attachments, or its pastes for a long paste), or file (mentioned:
	// Mention goes into the message's text).
	Kind    string  `json:"kind"`
	Ref     FileRef `json:"ref"`
	Mention string  `json:"mention,omitempty"` // "@path" as the terminal takes it
	// Preview is the picture's address in the window (/kd/blob/<sha>).
	Preview string `json:"preview,omitempty"`
}
