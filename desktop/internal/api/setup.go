package api

import "encoding/json"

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
	// Multi: a pick list (a collection's skills): tick Items (On: ticked at
	// first), then send the same request again with yes, picks (the
	// indexes ticked) and picksFor (this ID); Options are the dialog's two
	// buttons (Install, No).
	Multi bool           `json:"multi,omitempty"`
	Items []SetupAskItem `json:"items,omitempty"`
	// ID (skill's questions) names what this question shows and what its
	// yes would do: an answer counts only when it is sent back with it
	// (SkillRequest.Asked, or PicksFor for a pick list), so a question
	// whose source changed since is asked again (CONTRACT.md 4b).
	ID string `json:"id,omitempty"`
}

// SetupAskItem is one row of a pick list.
type SetupAskItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	On     bool   `json:"on"`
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
	// memory folder: Kyro Code's when shared), home (the app's folder).
	Which  string `json:"which"`
	Folder string `json:"folder,omitempty"` // the project, for the project's
}

// ---- skills (kyro skill) ----

// SkillRequest is one kyro skill command (SkillList is its list).
type SkillRequest struct {
	// Action: add, update, remove, rollback, on, off, programs_on,
	// programs_off, link or unlink (SkillActions).
	Action string `json:"action"`
	// Source: add's link, folder or harness:name ("claude:pdf"); link's
	// and unlink's folder or app (claude, pi, dsh, agents, codex).
	Source string `json:"source,omitempty"`
	// Name: the skill or bundle (on, off, remove, rollback, programs_*;
	// update: "" for every import); add: the bundle's name, "" for the
	// engine's own.
	Name string `json:"name,omitempty"`
	// Pick: add's skills of a collection chosen before (by name).
	Pick []string `json:"pick,omitempty"`
	// Ref: a branch, tag or commit to take (add, update).
	Ref string `json:"ref,omitempty"`
	// Folder is the project the request is made from (its trust, its
	// skills, the list Project means). The backend always sends one: the
	// app's own home when there is no project.
	Folder string `json:"folder,omitempty"`
	// Project: this project's .kyro/plugins, not yours.
	Project bool `json:"project,omitempty"`
	// Bundle: on and off turn the bundle of that name on or off.
	Bundle bool `json:"bundle,omitempty"`
	// Scope is the copy of a bundle that update, rollback, remove and
	// programs_* act on, as SkillBundle.Scope gives it: user (Kyro
	// Desktop's own), shared (Kyro Code's, shared with it), project.
	Scope string `json:"scope,omitempty"`
	// Yes, Answers, Asked, Picks and PicksFor answer the questions the
	// calls before returned (CONTRACT.md 4b): Answers are the options
	// chosen in the order the questions came, Asked the ask.id of each
	// one, Picks the rows ticked in a pick list (null: none ticked yet)
	// and PicksFor its ask.id. Answer is the first answer when Answers is
	// empty. Every call fetches again: an answer counts only for the
	// question with its id.
	Yes      bool     `json:"yes,omitempty"`
	Answer   int      `json:"answer,omitempty"`
	Answers  []int    `json:"answers,omitempty"`
	Asked    []string `json:"asked,omitempty"`
	Picks    []int    `json:"picks"`
	PicksFor string   `json:"picksFor,omitempty"`
}

// SkillListRequest names the folder whose skills are listed (the project;
// the backend's own home when none).
type SkillListRequest struct {
	Folder string `json:"folder,omitempty"`
}

// SkillList is every skill for a folder, as a session there loads them:
// with where each is from and whether it is on, the imports (Bundles),
// other apps' skills found on this computer (Found), the other tools'
// folders used in place (Folders) and how much of its budget the prompt's
// list of skills takes (bytes).
type SkillList struct {
	Skills       []SkillRow     `json:"skills"`
	Bundles      []SkillBundle  `json:"bundles"`
	Found        []SkillHarness `json:"found"`
	Folders      []SkillFolder  `json:"folders"`
	PromptBytes  int            `json:"promptBytes"`
	PromptBudget int            `json:"promptBudget"`
	// Unshared: how many of Kyro Code's skills added from links are left
	// out while Kyro Desktop does not share with Kyro Code.
	Unshared int `json:"unshared,omitempty"`
}

// SkillRow is one skill. Source: built-in, user, project, plugin <bundle>,
// other (<folder>). State: on, off, user-only (on, started by the user
// only). OffInCode: a skill shared with Kyro Code that Kyro Code has
// turned off (its own choice, read only).
type SkillRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Bundle      string `json:"bundle"`
	Origin      string `json:"origin"`
	From        string `json:"from"`
	State       string `json:"state"`
	AfterReload string `json:"afterReload,omitempty"`
	Hidden      bool   `json:"hidden"`
	OffInCode   bool   `json:"offInCode,omitempty"`
	Dir         string `json:"dir"`
}

// SkillBundle is one plugin: an import (Format set: claude-plugin,
// agent-skills, pi-package, dsh …) or a Kyro plugin. Scope: user,
// project, shared (Kyro Code's imports, for Kyro Desktop). State: on, off,
// problem, replaced.
type SkillBundle struct {
	Name    string `json:"name"`
	Scope   string `json:"scope"`
	From    string `json:"from"`
	Commit  string `json:"commit"`
	Format  string `json:"format"`
	Harness string `json:"harness"`
	State   string `json:"state"`
	// ReplacedBy says whose copy is used instead of a replaced one: "the
	// project's", "Kyro Desktop's own".
	ReplacedBy   string   `json:"replacedBy,omitempty"`
	ProgramsOn   bool     `json:"programsOn"`
	RunsPrograms bool     `json:"runsPrograms"`
	Skills       []string `json:"skills"`
	Problem      string   `json:"problem,omitempty"`
}

// SkillHarness is another app's skills on this computer (Claude Code, pi,
// DeepSeek Harness, the shared .agents folder, Codex, the other Kyro app).
type SkillHarness struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Folders []string `json:"folders"`
	Count   int      `json:"count"`
	Skills  []string `json:"skills"`
	// Descriptions are the skills' lines, in Skills' order.
	Descriptions []string `json:"descriptions"`
	Note         string   `json:"note,omitempty"`
}

// SkillFolder is a folder of other_skills and how many skills Kyro found in
// it (Count), Hidden of them by a skill of the same name (yours, an import's).
type SkillFolder struct {
	Dir    string `json:"dir"`
	Count  int    `json:"count"`
	Hidden int    `json:"hidden,omitempty"`
}

// ---- memory ----

// MemoryRequest is one request of the Memory section. A field left out
// (nil) is not changed.
type MemoryRequest struct {
	// Action: MemoryActions.
	Action string `json:"action"`
	// Folder is the project whose notes "this project" means (the
	// backend's own home when none).
	Folder string `json:"folder,omitempty"`
	// Scope: list, search and stamp "" (yours and this project's), user,
	// project or all (every project's); add and move: where the note goes
	// (user or project).
	Scope string `json:"scope,omitempty"`
	Query string `json:"query,omitempty"`
	// ID names a note as the list gives it (u-…, p-…), or a machine by its
	// key (host_forget; hosts: that machine with every visit).
	ID      string  `json:"id,omitempty"`
	Text    *string `json:"text,omitempty"`
	Subject *string `json:"subject,omitempty"`
	// Kind: a note's (add, change); list and search show only the notes of
	// this kind.
	Kind  *string   `json:"kind,omitempty"`
	Hosts *[]string `json:"hosts,omitempty"`
	// Limit and HostLimit: how many notes and machines a list sends at
	// most (0: all).
	Limit     int `json:"limit,omitempty"`
	HostLimit int `json:"hostLimit,omitempty"`
	// Value: set_settings' {on, auto, shared}, each left out stays.
	Value json.RawMessage `json:"value,omitempty"`
}

// MemoryResult is what memory holds now (the notes asked for, the
// machines), its switches and counts, and what the request did (Line).
type MemoryResult struct {
	Notes    []MemoryNote   `json:"notes"`
	Hosts    []MemoryHost   `json:"hosts"`
	Settings MemorySettings `json:"settings"`
	Counts   MemoryCounts   `json:"counts"`
	Line     string         `json:"line,omitempty"`
	// MoreNotes and MoreHosts: how many matched but were left out (Limit,
	// HostLimit).
	MoreNotes int `json:"moreNotes,omitempty"`
	MoreHosts int `json:"moreHosts,omitempty"`
	// Stamp changes when what a list shows may have (stamp asks for it
	// alone, without reading the notes).
	Stamp string `json:"stamp,omitempty"`
}

// MemoryNote is one note. Kind: user, host, project, decision, command,
// reference, note. Source: user, model, auto. Saved and Updated: Unix ms
// (Updated 0: never changed). Previous: the text an update replaced (undo
// brings it back). ReadOnly: another project's, changed from there.
type MemoryNote struct {
	ID       string   `json:"id"`
	Scope    string   `json:"scope"`
	Project  string   `json:"project"`
	Folder   string   `json:"folder,omitempty"`
	Kind     string   `json:"kind"`
	Subject  string   `json:"subject"`
	Hosts    []string `json:"hosts"`
	Tags     []string `json:"tags"`
	Text     string   `json:"text"`
	Source   string   `json:"source"`
	Saved    int64    `json:"saved"`
	Updated  int64    `json:"updated"`
	Previous string   `json:"previous,omitempty"`
	ReadOnly bool     `json:"readOnly,omitempty"`
}

// MemoryHost is one machine Kyro worked on, its visits newest first (a
// list's newest few; Activities: how many are recorded).
type MemoryHost struct {
	Key        string           `json:"key"`
	Label      string           `json:"label"`
	Address    string           `json:"address"`
	CT         string           `json:"ct"`
	Via        string           `json:"via"`
	Users      []string         `json:"users"`
	Aliases    []string         `json:"aliases"`
	Projects   []string         `json:"projects"`
	First      int64            `json:"first"`
	Last       int64            `json:"last"`
	Activity   []MemoryActivity `json:"activity"`
	Activities int              `json:"activities"`
}

// MemoryActivity is one visit: what a turn ran on the machine.
type MemoryActivity struct {
	At       int64    `json:"at"`
	Project  string   `json:"project"`
	Session  string   `json:"session"`
	Commands []string `json:"commands"`
	OK       bool     `json:"ok"`
}

// MemorySettings are the switches. Shared: Kyro Desktop uses Kyro Code's
// memory and imported skills; SharedAvailable: it can (the installed app,
// with Kyro Code's home on this computer); Where: the folder memory is
// kept in now.
type MemorySettings struct {
	On              bool   `json:"on"`
	Auto            bool   `json:"auto"`
	Shared          bool   `json:"shared"`
	SharedAvailable bool   `json:"sharedAvailable"`
	Where           string `json:"where"`
	// CodeNotes and CodeImports: what Kyro Code keeps that sharing brings
	// (its notes, its skills added from links), said before sharing is
	// turned off.
	CodeNotes   int `json:"codeNotes,omitempty"`
	CodeImports int `json:"codeImports,omitempty"`
}

// MemoryCounts are your notes, this project's and the machines.
type MemoryCounts struct {
	Yours    int `json:"yours"`
	Project  int `json:"project"`
	Machines int `json:"machines"`
}

// Setup values.
var (
	PluginActions = []string{"add", "update", "remove", "enable", "disable"}
	MCPActions    = []string{"add", "remove", "doctor"}
	EngineFiles   = []string{"instructions", "project_instructions", "settings", "project_settings", "memory", "home"}
	// SkillScopes are the copies of a bundle a Skill request names ("" for
	// the engine's own folder).
	SkillScopes = []string{"", "user", "shared", "project"}
	// SkillActions are Skill's (SkillList is the list).
	SkillActions = []string{"add", "update", "remove", "rollback", "on", "off", "programs_on", "programs_off", "link", "unlink"}
	// MemoryScopes are the scopes list, search and stamp take ("": yours and this
	// project's).
	MemoryScopes = []string{"", "user", "project", "all"}
	// MemoryActions are Memory's.
	MemoryActions = []string{"list", "search", "add", "change", "move", "undo", "delete", "hosts", "host_forget", "get_settings", "set_settings", "stamp"}
	// MemoryKinds are the kinds of note.
	MemoryKinds = []string{"user", "host", "project", "decision", "command", "reference", "note"}
)
