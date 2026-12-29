// Package skillimport installs skills and plugins from a link, a folder or
// another app on this computer (Claude Code, pi, DeepSeek Harness), as Kyro
// plugin folders ("bundles") with a record of where each came from, so they
// can be updated, rolled back, turned off and removed. One engine serves the
// CLI (kyro skill add), the screen (/skills), the chat (the skill tool's
// install) and Kyro Desktop; only the Asker differs.
//
// Nothing in an import runs when it is installed: the files are fetched
// over https (or copied), shown, and written once the user says yes. An
// import's hooks and MCP servers stay off until the user turns them on.
package skillimport

import (
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// ErrNotYet was what the engine's calls answered before it was in; kept
// for callers that still compare with it.
var ErrNotYet = errors.New("importing skills from a link is not available in this build yet")

// ErrNoOneToAsk is what an Asker answers when no one can answer here (no
// terminal, a headless run): the engine turns it into E15, or E14 for a
// link the user did not give.
var ErrNoOneToAsk = errors.New("no one can answer here")

// Limits cap what one import fetches and unpacks.
type Limits struct {
	MaxDownload int64         // an archive or package downloaded: 50 MB
	MaxBytes    int64         // fetched or unpacked in all: 100 MB
	MaxFiles    int           // 5000
	MaxFile     int64         // one file: 20 MB
	Timeout     time.Duration // 3 minutes
}

// DefaultLimits are the limits an import has unless set otherwise.
func DefaultLimits() Limits {
	return Limits{MaxDownload: 50 << 20, MaxBytes: 100 << 20, MaxFiles: 5000, MaxFile: 20 << 20, Timeout: 3 * time.Minute}
}

// Options set the engine up.
type Options struct {
	Settings   *config.Settings         // read and saved (skills_disabled, plugins_disabled, plugin_programs_on, other_skills)
	UserDir    string                   // config.ImportsDir(s)
	ProjectDir func(root string) string // config.ProjectPluginsDir
	Trusted    func(root string) bool   // config.IsTrusted
	Home       string                   // the user's folder, for other apps' skills
	Git        string                   // "git"
	HTTP       *http.Client             // nil: a client that follows https redirects only
	Limits     Limits                   // zero: DefaultLimits
	Out        func(kind, text string)  // progress lines ("info", "ok", "warn"); nil: none
	// Registry is the npm registry ("" = https://registry.npmjs.org).
	Registry string
	// Others are more plugins folders a new bundle's name must not clash
	// with (Kyro Desktop's own, when it imports into Kyro Code's folder).
	Others []string
	// Shared: UserDir is the other Kyro app's plugins folder (Kyro Desktop
	// sharing Kyro Code's imports). A bundle's plugin.json there says
	// whether that app runs its MCP servers, so this app never turns them
	// on or off in it: its own plugin_programs_on (and the runs said yes
	// to) decides what runs here.
	Shared bool
	// OtherHome is the other Kyro app's home folder, for kyro: and
	// desktop: names ("" for none), and OtherID which of the two it is
	// ("kyro" for Kyro Code's, "desktop" for Kyro Desktop's): only that
	// one is listed and named, never this app itself under the other's
	// name. "" takes OtherHome for either.
	OtherHome, OtherID string
	// Now is the clock records are stamped with (nil: time.Now).
	Now func() time.Time
}

// Asker asks the user. An answer of tools.NoAnswer (Esc), a typed answer
// that is not one of the options, or an error, is No; ErrNoOneToAsk says
// no one can answer here.
type Asker interface {
	Confirm(title, detail, yes, no string) (bool, error)
	Choose(title, detail string, options []string) (int, error) // the last option is No
	ChooseMany(title, detail string, items []Item) ([]int, error)
}

// Item is one row of a pick list.
type Item struct {
	Label, Detail string
	On            bool
}

// Request is one install.
type Request struct {
	Source, Ref, Name, Root string
	Pick                    []string
	All, Project, Yes       bool
	WithPrograms            bool
	Model                   bool // from the skill tool
	UserGave                bool // the source is in the user's own words this conversation
	Bypass                  bool // the session's mode is Bypass
	// Native is kyro plugin add: the source must be a Kyro plugin, which
	// is copied as it is and keeps the old way's rules (its programs run
	// once it is installed, as it was confirmed with them shown).
	Native bool
}

// Skipped is an item an import leaves out, and why.
type Skipped struct{ Item, Why string }

// Result is what an install, an update or a rollback did.
type Result struct {
	Bundle, Dir, Commit               string
	Skills, Commands, Agents, Servers []string
	Hooks                             int
	ProgramsOn                        bool
	Skipped                           []Skipped
	Needs                             []string
	// Added are, when skills were added to a bundle installed already, the
	// skills this install added (or, Already, the ones asked for).
	Added []string
	// More are the other bundles one link installed (the plugins picked
	// from a marketplace, each a bundle of its own).
	More []Result
	// Already: nothing new to install, it is there (no question was asked).
	Already bool
	// Bytes is what the fetch took on disk (the quarantine folder before it
	// was cleaned up), and Took how long the whole import took.
	Bytes int64
	Took  time.Duration
	// Report is what the preview said.
	Report string
	// Unasked: it was installed with no question to the user (Bypass, one
	// bundle that runs nothing; or -y).
	Unasked bool
}

// UpdateOptions say how to update.
type UpdateOptions struct {
	Ref                 string
	Check, Project, Yes bool
	Root                string
}

// Link is what a link, a folder or an install command names.
type Link struct {
	Kind    string   // "git", "archive", "npm", "file", "local", "harness", "marketplace-entry", "index"
	Command string   // the install command the link was read out of ("" for a plain link)
	Repo    string   // https clone URL, or a local folder or git repository; npm: the package; marketplace-entry: the marketplace
	Ref     string   // branch, tag or full commit; "" = the default branch; npm: the version
	Path    string   // folder inside the repository ("" = its root)
	File    string   // a single file named in the link (SKILL.md, marketplace.json)
	Pick    []string // names the link itself picks
	Harness string   // "claude", "pi", "dsh", "agents", "codex", "kyro", "desktop" for harness:name
	URL     string   // archive, npm tarball or raw file URL (a local archive: its path)
	Typed   string   // the link as the user gave it
	// RefPath is "<ref>/<path>" of a tree or blob link, as written: a ref
	// with / in it is told from the path by the refs the repository has.
	RefPath string
	// Note is a line to show about how the link was read ("Using https://…").
	Note string
}

// Entry is one plugin a marketplace or an index lists.
type Entry struct {
	Name, Description, Category string
	Source                      any // the entry's source as the marketplace gives it
	// Skills are the skill folders a "strict": false entry names (relative
	// to the marketplace's root).
	Skills  []string
	Strict  *bool
	Version string
}

// Found is one skill, command or agent an import or another app holds.
type Found struct {
	Name, Description string
	Dir               string // relative to what was fetched, or a full path for another app's
	Flavour           string // "anthropic", "claude", "pi", "dsh", "agents", "kyro"
	Compat, License   string
	Flags             []string // scripts, another app's tools, !`commands`, keys named
	// File is the one file a flat skill, a command or an agent is (relative
	// like Dir); "" for a skill folder.
	File string
	// Group is the plugin a marketplace lists it under.
	Group string
}

// ClaudeHook is one hook of a Claude Code plugin's hooks/hooks.json.
type ClaudeHook struct {
	Event, Matcher, Type, Command string
	Timeout                       int
}

// Layout is what a fetched folder holds.
type Layout struct {
	Kind     string // "claude-marketplace", "claude-plugin", "kyro-plugin", "pi-package", "dsh-bundle", "skill", "skill-collection", "flat-skills"
	Harness  string // "anthropic", "claude", "pi", "dsh", "agents", "kyro"
	Name     string // the proposed bundle name
	Plugins  []Entry
	Skills   []Found
	Commands []Found
	Agents   []Found
	Servers  map[string]config.MCPServer
	Hooks    []ClaudeHook
	Skipped  []Skipped
	Needs    []string
	// Version and Description are the plugin's own, when it says.
	Version, Description string
	// More counts the skills only seen by name (past phase 1's cap).
	More int
}

// Harness is another app's skills on this computer.
type Harness struct {
	ID, Title string
	Folders   []string
	Skills    []Found
	Commands  []Found
	Agents    []Found
	Note      string
}

// Record is an import's .kyro-source.json: where it came from and what was
// installed. New fields are left out when empty, so older records read.
type Record struct {
	Kind    string            `json:"kind"`              // "git", "folder", "archive", "npm", "url", "harness"
	Source  string            `json:"source"`            // clone URL, folder, archive or npm URL (never with a secret)
	Ref     string            `json:"ref,omitempty"`     // as asked ("" = default branch)
	Path    string            `json:"path,omitempty"`    // folder inside the source
	Commit  string            `json:"commit,omitempty"`  // full sha; archive or npm: sha256 or integrity
	Format  string            `json:"format,omitempty"`  // Layout.Kind; "" = a Kyro plugin added the old way
	Harness string            `json:"harness,omitempty"` // anthropic, claude, pi, dsh, agents, kyro
	Picked  []string          `json:"picked,omitempty"`  // skills or plugins taken from a collection
	Link    string            `json:"link,omitempty"`    // what the user typed
	Files   map[string]string `json:"files,omitempty"`   // sha256 of each installed file
	Added   string            `json:"added,omitempty"`
	Updated string            `json:"updated,omitempty"`
	// Entry is the marketplace entry it was taken from, and Marketplace that
	// marketplace's name (for name@marketplace later).
	Entry       string `json:"entry,omitempty"`
	Marketplace string `json:"marketplace,omitempty"`
	// Runs is what its hooks and MCP servers run, as one hash (RunsHash);
	// "" for an import that runs nothing.
	Runs string `json:"runs,omitempty"`
}

// Engine runs imports.
type Engine struct {
	o Options

	// saidNo are the links the model found itself that the user said no
	// to looking at, each with the turn it was in (the user's words then):
	// the model's next try in that turn (another scope, the same link) is
	// not asked about again.
	mu     sync.Mutex
	saidNo map[string]string
}

// New is an engine with these options.
func New(o Options) *Engine {
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits()
	}
	if o.Git == "" {
		o.Git = "git"
	}
	if o.Registry == "" {
		o.Registry = "https://registry.npmjs.org"
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Engine{o: o}
}

// The engine is the skill tool's installer.
var _ ext.Installer = (*Engine)(nil)

// Settings is the settings the engine reads and saves.
func (e *Engine) Settings() *config.Settings { return e.o.Settings }

// UserDir is where imports for the user go.
func (e *Engine) UserDir() string { return e.o.UserDir }

// out writes a progress line.
func (e *Engine) out(kind, text string) {
	if e.o.Out != nil {
		e.o.Out(kind, text)
	}
}

// SetOut sets where the engine's progress lines go (nil: nowhere).
func (e *Engine) SetOut(f func(kind, text string)) { e.o.Out = f }
