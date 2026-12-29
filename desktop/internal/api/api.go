// Package api is the contract between Kyro Desktop's frontend (Svelte, in
// the window) and its backend (the UI process): every method the frontend
// calls and every event it receives, with their payloads. The frontend's
// copy is frontend/src/lib/contract/*.ts, kept the same by hand and checked
// by TestContractMatchesTypeScript; docs/desktop/CONTRACT.md says what each
// one does, by feature area.
//
// The backend is one bound Wails service (ui.Desktop): its methods are the
// Backend interface below, called from the frontend as
// "github.com/sirxsniper/kyro-harness/desktop/internal/ui.Desktop.<Method>".
// A session's own changes (its transcript, state and prompts) come as
// FrameEvent events carrying the session core's frames whole: the console
// protocol's events, which the frontend's session store applies.
package api

import (
	"context"
	"encoding/json"
)

// Backend is every method the frontend calls. ui.Desktop implements it;
// the frontend's mock (frontend/src/lib/backend/mock) implements the same
// interface in TypeScript with scripted data.
type Backend interface {
	// ---- app and window (app.go) ----

	// Boot is the frontend's first call: who and where, the prefs, the
	// projects and the sessions already open (a reloaded page).
	Boot() (BootInfo, error)
	// SetPrefs changes the window's own settings and returns them all.
	SetPrefs(p PrefsPatch) (Prefs, error)
	// Window acts on the window it is called from: minimise, maximise,
	// restore, toggle (maximise or restore), close (as the close button:
	// the last window closing is Quit, or asks first while sessions work:
	// prefs.closeWhileWorking), hide (keep the sessions working in the
	// background, a tray icon to show the window again), fullscreen, new
	// (another window of the app, Ctrl Shift N), work:<session> (another
	// window showing that session's work view: "Open in its own window"),
	// devtools (development builds only). ctx is the calling window's
	// (Wails gives it).
	Window(ctx context.Context, action string) (WindowInfo, error)
	// Quit closes the app: every session ends as /exit ends it. Unless
	// force, it does nothing while a session works or waits for an answer,
	// and returns those sessions for the window to ask about.
	Quit(force bool) (QuitResult, error)
	// OpenExternal opens a web address (http, https, mailto) in the
	// default browser.
	OpenExternal(url string) error
	// OpenPath opens a file or folder with its default app ("default"), in
	// the user's editor at a line ("editor"), or shows it in the file
	// manager ("reveal").
	OpenPath(req OpenPathRequest) error
	// PickFolder asks for a folder (empty when cancelled).
	PickFolder(ctx context.Context, req PickRequest) (string, error)
	// PickFiles asks for files to open (empty when cancelled).
	PickFiles(ctx context.Context, req PickRequest) ([]string, error)
	// PickSave asks where to save a file (empty when cancelled).
	PickSave(ctx context.Context, req PickRequest) (string, error)
	// SaveBlob asks where to save a copy of a file of the session (a
	// picture or a song Kyro made) and copies it there: the file comes only
	// from the blob cache, by its SHA-256. "" when cancelled.
	SaveBlob(ctx context.Context, req SaveBlobRequest) (string, error)
	// ClipboardWrite puts text on the clipboard.
	ClipboardWrite(text string) error
	// EditText opens text in the user's editor (Notepad on Windows,
	// $VISUAL or $EDITOR on Linux) and returns it as saved when the editor
	// closes: "Write in your editor" (Ctrl G), as the terminal's.
	EditText(text string) (string, error)
	// Update says whether a newer Kyro Desktop is out (check: ask now).
	Update(check bool) (UpdateInfo, error)
	// InstallUpdate downloads and installs the newer version and restarts
	// the app (sessions end as /exit ends them first).
	InstallUpdate() error
	// InstallVersion installs another release than the newest, as
	// InstallUpdate does: version ("0.1.2"), or "" for the one before this
	// ("Go back to the previous version").
	InstallVersion(version string) error

	// ---- first run and import (firstrun.go) ----

	// ImportOffer says what Kyro Code's own folder (~/.kyro) holds that
	// Kyro Desktop can copy (servers, keys, sign-ins, instructions, skills,
	// commands, agents, MCP servers). It reads only; Available is false
	// when there is no Kyro Code folder or the user declined before.
	ImportOffer() (ImportOffer, error)
	// Import copies what was chosen into Kyro Desktop's own folder. It
	// never changes anything in ~/.kyro.
	Import(choice ImportChoice) (ImportResult, error)
	// DeclineImport records that the offer was declined: it is not made
	// again (the Settings page still offers it).
	DeclineImport() error

	// ---- projects and saved conversations (projects.go) ----

	// Projects are the folders the sidebar lists, newest first, each with
	// its latest conversations and whether a session of it runs.
	Projects() ([]Project, error)
	// AddProject adds a folder to the list (it opens nothing).
	AddProject(folder string) (Project, error)
	// ForgetProject takes a folder off the list; its files and
	// conversations stay.
	ForgetProject(folder string) error
	// PinProject keeps a folder at the top.
	PinProject(folder string, pinned bool) error
	// Conversations are a folder's saved conversations, newest first, as
	// /resume lists them.
	Conversations(folder string) ([]Conversation, error)
	// RenameConversation names a saved conversation, as /name does.
	RenameConversation(path, title string) error
	// DeleteConversation deletes a saved conversation, as /resume's delete
	// does. A conversation open in a session is refused.
	DeleteConversation(path string) error
	// SearchConversations finds words in a folder's conversations, as
	// /resume's search does.
	SearchConversations(folder, query string) ([]Conversation, error)
	// ConversationTurns are a saved conversation's exchanges, the oldest
	// first (at most the last 400): the sessions view's timeline.
	ConversationTurns(path string) ([]ConversationTurn, error)

	// ---- live sessions (sessions.go) ----

	// OpenSession starts a session: a session core for a folder and a
	// conversation (new, the newest, or a saved one). A conversation open
	// in a session already gives that session.
	OpenSession(req OpenSessionRequest) (SessionInfo, error)
	// Sessions are the sessions running now.
	Sessions() ([]SessionInfo, error)
	// CloseSession ends a session as /exit ends it. Unless force, a
	// session that works or waits for an answer is refused (Working set).
	CloseSession(id string, force bool) (CloseResult, error)
	// Command sends a session a command of the console protocol
	// (send_message, run_command, set_control, answer, stop, take_back,
	// answer_now) or one of the desktop's own (desktop.*). It returns once
	// the core has it; the result comes as the session's command_ack event
	// with the command's id. Files are the local files its attachments and
	// pastes name, by blob.
	Command(id string, cmd Command, files map[string]string) error
	// Complete asks a session for completions (files for the @ list,
	// earlier messages) and waits for them (at most 3 s).
	Complete(id string, what, query string) ([]Completion, error)
	// Focus tells a session whether the user looks at it (the window has
	// the focus and shows it): alerts wait while they do.
	Focus(id string, focused bool) error
	// Attach prepares local files for a message: a picture or a text is
	// attached (its blob made so the window can show it), any other file
	// is mentioned by its path, as @path in the terminal.
	Attach(paths []string) ([]AttachFile, error)
	// AttachData saves data the window has (a pasted picture, a long
	// paste) as a file to attach.
	AttachData(name string, mime string, base64 string) (AttachFile, error)
	// CaptureScreen lets the user choose part of the screen with the
	// system's own snipping (Windows: ms-screenclip) and attaches it as a
	// picture; an empty AttachFile when none was chosen in time (2 min).
	CaptureScreen() (AttachFile, error)
	// ClipboardPicture attaches the picture on the clipboard now ("Paste
	// from the clipboard" in the attach menu, without the page's leave to
	// read it); an empty AttachFile when there is none.
	ClipboardPicture() (AttachFile, error)

	// ---- the engine's setup outside a session (setup.go) ----

	// Plugin adds, updates, removes, turns on or off a plugin, as kyro
	// plugin does; a question it asks comes back as Ask.
	Plugin(req PluginRequest) (SetupResult, error)
	// MCPServer adds or removes an MCP server, or tries them (doctor), as
	// kyro mcp does.
	MCPServer(req MCPRequest) (SetupResult, error)
	// Doctor checks this setup, as kyro doctor does ("Check this setup").
	Doctor(folder string) (DoctorReport, error)
	// ReservedPorts are the ports Kyro's commands keep off.
	ReservedPorts() ([]string, error)
	// SetReservedPorts saves them (each a port or a range "8090-8092").
	SetReservedPorts(ports []string) ([]string, error)
	// OpenEngineFile opens one of the engine's files (your instructions,
	// the project's, the settings, the memory folder…) in the user's
	// editor, made first when missing, and returns its path.
	OpenEngineFile(req EngineFileRequest) (string, error)
	// Skill adds, updates, removes, turns on or off skills from a link or
	// another app, as kyro skill does; a question it asks comes back as
	// Ask (with its ID, sent back as Asked or PicksFor with the answer).
	// The window always names the folder (Folder: the project, else the
	// app's own home: a folder with no project's skills).
	Skill(req SkillRequest) (SetupResult, error)
	// SkillList is every skill for a folder, with where each is from and
	// whether it is on, the imports, other apps' skills found on this
	// computer and the other tools' folders used in place. No session is
	// needed.
	SkillList(req SkillListRequest) (SkillList, error)
	// Memory lists, searches and changes memory notes and machines, and
	// its switches (memory, automatic saving, sharing with Kyro Code). No
	// session is needed.
	Memory(req MemoryRequest) (MemoryResult, error)

	// ---- themes of the user's own and the plugins' (themes.go) ----

	// Themes lists them: the user's own (the home's themes folder), then
	// the plugins' (each plugin's themes folder), by name.
	Themes() ([]UserTheme, error)
	// ImportTheme reads a theme file (Kyro Desktop's or Kyro Code's) and
	// keeps a copy among the user's own.
	ImportTheme(path string) (UserTheme, error)
	// SaveTheme writes a theme of the user's own: a new one, or one whose
	// colour roles were edited (a plugin's is saved as a copy of the user's).
	SaveTheme(t UserTheme) (UserTheme, error)
}

// Events the backend sends the frontend (Wails events), by name.
const (
	// EvFrame carries one frame of a session core, whole (FrameEvent).
	EvFrame = "kd:frame"
	// EvSession is a session started, ready or ended (SessionEvent).
	EvSession = "kd:session"
	// EvAlert is a session calling the user (AlertEvent): the backend shows
	// it as a notification too, unless the window has the focus.
	EvAlert = "kd:alert"
	// EvProjects says the projects list changed (no payload): read it again.
	EvProjects = "kd:projects"
	// EvPrefs carries the prefs after a change from elsewhere (Prefs).
	EvPrefs = "kd:prefs"
	// EvWindow carries the window's state after a change (WindowInfo).
	EvWindow = "kd:window"
	// EvUpdate says a newer version is out or installing (UpdateInfo).
	EvUpdate = "kd:update"
	// EvOpen asks the window to show a session or folder (OpenEvent): a
	// second launch with a folder, a notification clicked.
	EvOpen = "kd:open"
)

// FrameEvent is one frame of a session core. Frame is the core's frame as
// it came (internal/desktop/wire.Out): hello, events (the console
// protocol's events), alert or bye.
type FrameEvent struct {
	Session string          `json:"session"`
	Frame   json.RawMessage `json:"frame"`
}

// SessionEvent is a change of a session's life.
type SessionEvent struct {
	Session string      `json:"session"`
	What    string      `json:"what"` // started, ready, changed (its conversation: /new, /resume, /fork), ended
	Info    SessionInfo `json:"info"`
}

// AlertEvent is a session calling the user.
type AlertEvent struct {
	Session string `json:"session"`
	Title   string `json:"title"`
	Body    string `json:"body"`
}

// OpenEvent asks the window to show something.
type OpenEvent struct {
	Session string `json:"session,omitempty"`
	Folder  string `json:"folder,omitempty"`
	// From is the session that asked for the folder to be opened (its
	// /worktree made a worktree to work in): open a session there.
	From string `json:"from,omitempty"`
}
