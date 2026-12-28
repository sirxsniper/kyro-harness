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
//
// This file holds the engine's types and calls as the rest of Kyro uses
// them; their work comes with the import engine (until then every call says
// it is not available yet).
package skillimport

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// ErrNotYet is what the engine's calls answer until it is in.
var ErrNotYet = errors.New("importing skills from a link is not available in this build yet")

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
	HTTP       *http.Client             // nil: http.DefaultClient
	Limits     Limits                   // zero: DefaultLimits
	Out        func(kind, text string)  // progress lines ("info", "ok", "warn"); nil: none
}

// Asker asks the user. An answer of tools.NoAnswer (Esc), a typed answer
// that is not one of the options, or an error, is No.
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
	Repo    string   // https clone URL, or a local folder or git repository
	Ref     string   // branch, tag or full commit; "" = the default branch
	Path    string   // folder inside the repository ("" = its root)
	File    string   // a single file named in the link (SKILL.md, marketplace.json)
	Pick    []string // names the link itself picks
	Harness string   // "claude", "pi", "dsh", "agents", "codex", "kyro" for harness:name
	URL     string   // archive, npm tarball or raw file URL
	Typed   string   // the link as the user gave it
}

// Entry is one plugin a marketplace or an index lists.
type Entry struct {
	Name, Description, Category string
	Source                      any // the entry's source as the marketplace gives it
}

// Found is one skill, command or agent an import or another app holds.
type Found struct {
	Name, Description string
	Dir               string // relative to what was fetched, or a full path for another app's
	Flavour           string // "anthropic", "claude", "pi", "dsh", "agents", "kyro"
	Compat, License   string
	Flags             []string // scripts, another app's tools, !`commands`, keys named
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
}

// Engine runs imports.
type Engine struct{ o Options }

// New is an engine with these options.
func New(o Options) *Engine {
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits()
	}
	if o.Git == "" {
		o.Git = "git"
	}
	return &Engine{o: o}
}

// The engine is the skill tool's installer.
var _ ext.Installer = (*Engine)(nil)

// Add installs what r names: it shows what it adds and asks once.
func (e *Engine) Add(ctx context.Context, r Request, a Asker) (Result, error) {
	return Result{}, ErrNotYet
}

// Update brings an import (every one, for bundle "") up to date.
func (e *Engine) Update(ctx context.Context, bundle string, o UpdateOptions, a Asker) ([]Result, error) {
	return nil, ErrNotYet
}

// Remove uninstalls an import, or one skill of it.
func (e *Engine) Remove(name string, project bool, root string, a Asker) error { return ErrNotYet }

// Rollback goes back to the version before an import's last update.
func (e *Engine) Rollback(bundle string, project bool, root string, a Asker) error { return ErrNotYet }

// SetPrograms lets an import's hooks and MCP servers run, or stops them.
func (e *Engine) SetPrograms(bundle string, on bool, a Asker) error { return ErrNotYet }

// Local is the other apps' skills on this computer.
func (e *Engine) Local(root string) []Harness { return nil }

// Link uses another app's skills folders in place (other_skills).
func (e *Engine) Link(target string, a Asker) ([]string, error) { return nil, ErrNotYet }

// Unlink stops using them.
func (e *Engine) Unlink(target string) ([]string, error) { return nil, ErrNotYet }

// ParseLink reads a link, a folder or an install command.
func ParseLink(s string) (Link, error) { return Link{}, ErrNotYet }

// Detect finds what a fetched folder holds, from its file names (names) and
// the manifests in it.
func Detect(root string, names []string) (Layout, error) { return Layout{}, ErrNotYet }

// Install is the skill tool's install: the user is asked through env.Ask.
func (e *Engine) Install(ctx context.Context, env *tools.Env, req ext.InstallRequest) tools.Result {
	return tools.Result{Content: "Installing skills from a link is not available in this build yet: the user can add them later with kyro skill add <link>.", IsError: true}
}
