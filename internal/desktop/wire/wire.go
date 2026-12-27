// Package wire is the protocol between Kyro Desktop's window (the UI
// process, desktop/) and a session core (cmd/kyro built with the desktop
// tag, one process per open session): one JSON object a line, commands
// on the core's stdin, frames on its stdout. The core's frames carry the
// console's remote-control events unchanged (snapshot, item_add,
// item_update, item_append, item_remove, item_truncate, command_ack,
// state), so the window draws exactly what a console page would, and a
// few of the desktop's own. See docs/desktop/CONTRACT.md.
package wire

import "encoding/json"

// Version is the protocol's version: the window refuses a core of another.
const Version = 1

// Frame types, core to window.
const (
	// Hello is the core's first frame: who it is, before the session starts.
	Hello = "hello"
	// Events are changes of the session (at most 30 frames a second; the
	// changes in between are folded, so a reply streamed in thousands of
	// pieces arrives in a few appends).
	Events = "events"
	// Alert is a call to the user: the window shows it as its own
	// notification.
	Alert = "alert"
	// Bye is the core's last frame: the session ended.
	Bye = "bye"
	// Open asks the window for a session in another folder: /worktree
	// made a worktree to work in (Folder).
	Open = "open"
	// Edit asks the window to open a file in the user's editor (Path, at
	// Line): /instructions' "Open in", which the terminal does by handing
	// itself to the editor.
	Edit = "edit"
)

// Command types, window to core.
const (
	// Cmd is a command of the console's protocol (send_message,
	// run_command, set_control, answer, stop, take_back, answer_now,
	// complete) or one of the desktop's own (desktop.*).
	Cmd = "cmd"
	// Focus says whether the user looks at the session.
	Focus = "focus"
	// Quit ends the session as /exit does.
	Quit = "quit"
)

// Out is a frame from the core.
type Out struct {
	T string `json:"t"`

	// hello
	Proto   int    `json:"proto,omitempty"`
	Version string `json:"version,omitempty"` // the engine's build
	PID     int    `json:"pid,omitempty"`
	Root    string `json:"root,omitempty"` // the session's folder
	Home    string `json:"home,omitempty"` // the app's home folder
	Blobs   string `json:"blobs,omitempty"`
	// Conversation is the session's log ("" before it has one).
	Conversation string `json:"conversation,omitempty"`

	// events: the console protocol's events, in order
	Events []json.RawMessage `json:"events,omitempty"`

	// alert
	Title string `json:"title,omitempty"`
	Body  string `json:"body,omitempty"`

	// bye
	Why  string `json:"why,omitempty"`
	Code int    `json:"code,omitempty"`

	// open: the folder, and the flags of the session to start there
	// (kyro-desktop-core's own: -w=<name> --resume <id> --mode …)
	Folder string   `json:"folder,omitempty"`
	Args   []string `json:"args,omitempty"`

	// edit: the file (absolute) and the line (0: none)
	Path string `json:"path,omitempty"`
	Line int    `json:"line,omitempty"`
}

// In is a command to the core.
type In struct {
	T string `json:"t"`

	// cmd: the command as the console protocol has it (remote.Command's
	// JSON), and the local paths of the files it names, by blob.
	Cmd   json.RawMessage   `json:"cmd,omitempty"`
	Files map[string]string `json:"files,omitempty"`

	// focus
	Focused bool `json:"focused,omitempty"`
}
