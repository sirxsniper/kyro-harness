package api

// The engine's setup outside a session, from the window: what kyro plugin,
// kyro mcp and kyro doctor do (Settings › Extensions; Updates and about ›
// Check this setup), the reserved ports, the engine's own files. The
// engine's own code answers (the core's program, --desktop-tool); what a
// session has loaded is its desktop.extensions command.

// PluginRequest is one kyro plugin command.
type PluginRequest struct {
	// Action: add, update, remove, enable or disable.
	Action string `json:"action"`
	// Source is where add takes it from: a git address or a folder.
	Source string `json:"source,omitempty"`
	// Name is the plugin (update: "" for every one).
	Name string `json:"name,omitempty"`
	// Folder is the project the request is made from (its trust, and the
	// list Project means).
	Folder string `json:"folder,omitempty"`
	// Project: the project's .kyro/plugins, not yours.
	Project bool `json:"project,omitempty"`
	// Yes: the user answered the question a first call returned (Ask) with
	// yes, or agreed before (a remove the window confirmed itself).
	Yes bool `json:"yes,omitempty"`
}

// MCPRequest is one kyro mcp command.
type MCPRequest struct {
	// Action: add, remove or doctor (start them and list their tools).
	Action string `json:"action"`
	// Name is the server (doctor: "" for every one that is on).
	Name    string `json:"name,omitempty"`
	Folder  string `json:"folder,omitempty"`
	Project bool   `json:"project,omitempty"`
	// add: a program to run (Command, Args, Env), or an address to reach
	// (URL, Headers, ClientID for one that gives no id to sign in with).
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	URL      string            `json:"url,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	ClientID string            `json:"clientId,omitempty"`
	// Yes and Answer answer the question a first call returned: Answer is
	// the index of the option chosen (a key written out: kept as
	// ${NAME}, the first option, or in the file).
	Yes    bool `json:"yes,omitempty"`
	Answer int  `json:"answer,omitempty"`
}

// SetupResult is what a plugin or MCP command did. A refused one (no such
// plugin, a bad address) rejects with the reason instead.
type SetupResult struct {
	// Done: it was done. Not done: Ask waits for the user's answer.
	Done bool `json:"done"`
	// Lines are what it said, as the terminal prints it: level ok, warn,
	// error, info, dim, title, or text for a block it printed (a plugin's
	// description, a server's settings: show them in a monospace block).
	Lines []SetupLine `json:"lines"`
	// Ask is the terminal's question: show Lines and Detail, then send the
	// same request with yes (and, for several options, answer: the index
	// of the one chosen). The last option is always "no".
	Ask *SetupAsk `json:"ask,omitempty"`
	// Servers are the MCP servers tried (doctor).
	Servers []MCPCheck `json:"servers,omitempty"`
	// Reload: the change is saved; an open session loads it with /reload
	// (run_command reload, refused while Kyro works), else at its next
	// start.
	Reload bool `json:"reload,omitempty"`
}

// SetupLine is one line a command said.
type SetupLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// SetupAsk is the question the terminal would ask.
type SetupAsk struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Options []string `json:"options"`
}

// MCPCheck is one MCP server tried, as kyro mcp doctor shows it.
type MCPCheck struct {
	Name      string   `json:"name"`
	From      string   `json:"from"` // yours, project, plugin <name>
	Transport string   `json:"transport"`
	Target    string   `json:"target"` // its command line or address, keys masked
	State     string   `json:"state"`  // connected, off, failed
	TookMs    int64    `json:"tookMs,omitempty"`
	Tools     []string `json:"tools"`
	Why       string   `json:"why,omitempty"`   // why it failed
	Log       string   `json:"log,omitempty"`   // the last lines it wrote
	Unset     []string `json:"unset,omitempty"` // variables its settings name that are not set
}

// DoctorReport is "Check this setup": kyro doctor's findings, without the
// terminal's (colours, glyphs, the PATH).
type DoctorReport struct {
	Lines []DoctorLine `json:"lines"`
}

// DoctorLine is one finding.
type DoctorLine struct {
	// Group: the app's name (the engine, its home, the shell), Servers,
	// This folder, Tools.
	Group  string `json:"group"`
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Level  string `json:"level"` // ok, warn, info
}

// EngineFileRequest names one of the engine's files.
type EngineFileRequest struct {
	// Which: instructions (yours, for every project: KYRO.md in the home),
	// project_instructions (the project's KYRO.md, or the CLAUDE.md or
	// AGENTS.md Kyro reads there), settings (settings.json),
	// project_settings (the project's .kyro/settings.json), memory (the
	// project's memory notes' folder), home (the app's folder).
	Which  string `json:"which"`
	Folder string `json:"folder,omitempty"` // the project, for the project's
}

// Setup values.
var (
	PluginActions = []string{"add", "update", "remove", "enable", "disable"}
	MCPActions    = []string{"add", "remove", "doctor"}
	EngineFiles   = []string{"instructions", "project_instructions", "settings", "project_settings", "memory", "home"}
)
