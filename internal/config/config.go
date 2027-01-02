// Package config holds Kyro's settings, folders and stored keys.
package config

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/provider"
)

// Provider is one model server connection.
type Provider struct {
	Name    string `json:"name"`               // short name shown everywhere, e.g. "spark"
	Kind    string `json:"kind"`               // "openai" = any OpenAI-compatible server, "anthropic" = Anthropic's Messages API
	BaseURL string `json:"base_url"`           // e.g. http://10.0.0.20:8888/v1
	KeyEnv  string `json:"key_env,omitempty"`  // read the key from this environment variable
	KeyName string `json:"key_name,omitempty"` // or from the system key store under this name
	Preset  string `json:"preset,omitempty"`   // the kind of server it was added as (provider.Presets)
	// Options are the values chosen for the toggles its models offer, by
	// the control's name (Kyro's console: filters, ultracode). A toggle
	// left out keeps the model's default.
	Options map[string]bool `json:"options,omitempty"`
	// Via is the Kyro console this provider signs in through (Kyro Cloud
	// only; never saved).
	Via string `json:"-"`
}

// Virtual gives providers Kyro makes itself and never saves: Kyro Cloud,
// through each Kyro console that signs in with a Kyro account. Set by
// cmd/kyro; nil in tests and tools that do not need it.
var Virtual func(s *Settings) []Provider

// Key is the key sent to p. Its environment variable is read only where a
// key from the environment may go (provider.EnvKeyAllowed: over https, or
// over http to a machine on the local network), however p was saved: a
// server saved by an earlier version to read it at a plain http address off
// the local network gets the key kept for it in the key store instead, or
// none. held names the variable left unread for that reason ("" when none
// was).
func (p Provider) Key() (key, held string) {
	if p.KeyEnv != "" && os.Getenv(p.KeyEnv) != "" && !provider.EnvKeyAllowed(p.BaseURL) {
		return GetKey(p.KeyName, ""), p.KeyEnv
	}
	return GetKey(p.KeyName, p.KeyEnv), ""
}

// ModelRef points at a model on a provider.
type ModelRef struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

func (m ModelRef) String() string {
	if m.Model == "" {
		return ""
	}
	return m.Provider + "/" + m.Model
}

// ErrNoModel is a start, a message or a run with no model chosen: none
// saved, or the saved one on a server that is not set up. The words are
// the same everywhere they are said.
var ErrNoModel error = &NoModel{Text: "No model is chosen.", Hint: "Pick one with /model."}

// NoModel is no model chosen, in words for why: Text says it, Hint what to
// do, each a sentence of its own (a page shows them apart). Every NoModel
// is ErrNoModel to errors.Is.
type NoModel struct{ Text, Hint string }

func (e *NoModel) Error() string { return e.Text + " " + e.Hint }

// Is makes any NoModel ErrNoModel.
func (e *NoModel) Is(target error) bool { return target == ErrNoModel }

// UsableModel reports whether the saved model can be connected as it is:
// a model named, on a server that is set up.
func UsableModel(s *Settings) bool {
	if s == nil || s.Model.Model == "" {
		return false
	}
	_, ok := s.Provider(s.Model.Provider)
	return ok
}

// Rules are permission patterns (see the permission package).
type Rules struct {
	Allow []string `json:"allow,omitempty"`
	Ask   []string `json:"ask,omitempty"`
	Deny  []string `json:"deny,omitempty"`
}

// Settings is the user's ~/.kyro/settings.json.
type Settings struct {
	Providers      []Provider `json:"providers"`
	KyroCloud      CloudOpts  `json:"kyro_cloud,omitzero"` // {"folder": "", "tools": true}
	Model          ModelRef   `json:"model"`
	VisionModel    ModelRef   `json:"vision_model,omitempty"`
	SubagentModel  ModelRef   `json:"subagent_model,omitempty"`
	Mode           string     `json:"mode,omitempty"`          // ask (default), auto or bypass
	Effort         string     `json:"effort,omitempty"`        // the level picked, sent as it is; provider.DefaultEffort ("default") sends none
	ContextLimit   int        `json:"context_limit,omitempty"` // use at most this much of the window; 0 = all the server reports
	IdleTimeoutSec int        `json:"idle_timeout_sec,omitempty"`
	// EffortPicked says the user picked Effort. Kyro once saved its own
	// default, xhigh, as the level: a saved xhigh without it is that
	// default.
	EffortPicked   bool   `json:"effort_picked,omitempty"`
	Permissions    Rules  `json:"permissions,omitempty"`
	ExaKeyName     string `json:"exa_key_name,omitempty"`
	AllowDisasters bool   `json:"allow_disasters_in_full,omitempty"`
	// SearxngURL is a SearXNG (its JSON API) web search goes to when no Kyro
	// console answers, before Exa; KYRO_SEARXNG_URL wins. "" for none.
	SearxngURL string `json:"searxng_url,omitempty"`
	// Sandbox is whether the system holds the commands the model runs to
	// the folders they may write to: "off" (the default) or "on".
	// SandboxWrite are more folders they may write to. Both are only ever
	// read from the user's own settings, never from a project's.
	Sandbox      string   `json:"sandbox,omitempty"`
	SandboxWrite []string `json:"sandbox_write,omitempty"`
	// FormatAfterEdit runs the project's formatter on each file Kyro writes
	// (gofmt, ruff, prettier...; off by default). Formatters sets the user's
	// own for an extension: {".py": "black -q {file}"}.
	FormatAfterEdit bool `json:"format_after_edit,omitempty"`
	// SnapshotExclude are more patterns (gitignore's form) the undo
	// snapshots leave out; SnapshotMaxFileMB leaves out each file larger
	// than that many MB (0: none). Only read from the user's own settings.
	SnapshotExclude   []string `json:"snapshot_exclude,omitempty"`
	SnapshotMaxFileMB int      `json:"snapshot_max_file_mb,omitempty"`
	// PlanReview has a fresh reviewer go through each plan before you are
	// asked to approve it (off by default: you read the plan yourself).
	PlanReview bool `json:"plan_review,omitempty"`
	// MCPTools: whether MCP tools are in the model's list: "auto" (default:
	// listed while few, else found on demand), "direct" or "on_demand".
	MCPTools   string            `json:"mcp_tools,omitempty"`
	Formatters map[string]string `json:"formatters,omitempty"`
	// MaxSubagents is the most subagents that may run at once beside the
	// main agent (0 turns them off). Unset, it is automatic: as many as the
	// subagent model's server runs at once.
	MaxSubagents *int `json:"max_subagents,omitempty"`
	// ShowThinking is how the model's reasoning is shown: collapsed
	// (default), full or hidden.
	ShowThinking string `json:"show_thinking,omitempty"`
	// Alerts is how Kyro calls you when it needs you or long work ends:
	// on (default: the terminal bell and a desktop notification), bell or off.
	Alerts string `json:"alerts,omitempty"`
	// Updates is what to do when a new version is out: notify (default),
	// auto (install it in the background) or off.
	Updates string `json:"updates,omitempty"`
	// Motion is whether the screen moves where it only decorates: "" (the
	// default: the logo's opening, its light and Bypass's border move) or
	// "reduced" (everything stays still). NO_COLOR, dumb terminals and
	// KYRO_REDUCE_MOTION always keep it still.
	Motion string `json:"motion,omitempty"`
	// MCPServers are the user's own MCP servers, by name (see ext.go).
	MCPServers map[string]MCPServer `json:"mcp_servers,omitempty"`
	// PluginsDisabled names the installed plugins that are not loaded.
	PluginsDisabled []string `json:"plugins_disabled,omitempty"`
	// OtherSkills are more folders of skills, another tool's say
	// ("~/.claude/skills"). Yours only: a project's settings cannot add any.
	OtherSkills []string `json:"other_skills,omitempty"`
	// SkillsDisabled names the skills turned off (any case): left out of the
	// prompt's list, and the skill tool refuses them. Yours only.
	SkillsDisabled []string `json:"skills_disabled,omitempty"`
	// PluginPrograms names the imported plugins whose hooks and MCP servers may
	// run; an imported plugin's programs are off until you say yes. Yours only.
	PluginPrograms []string `json:"plugin_programs_on,omitempty"`
	// PluginProgramsRuns is, for an import in plugin_programs_on, what its
	// hooks and MCP servers ran when you said yes (its record's runs): an
	// update or a rollback that changes what runs needs a new yes, also
	// when the other Kyro app made it in the folder the two share. Yours only.
	PluginProgramsRuns map[string]string `json:"plugin_programs_runs,omitempty"`
	// Memory is "on" (the default) or "off": off, Kyro neither finds nor saves memory.
	Memory string `json:"memory,omitempty"`
	// MemoryAuto is "on" (the default) or "off": on, Kyro records the machines
	// worked on and reminds the model to save what a later chat will need.
	MemoryAuto string `json:"memory_auto,omitempty"`
	// ShareWithCode (Kyro Desktop): use Kyro Code's memory and imported skills
	// (on by default).
	ShareWithCode *bool `json:"share_with_kyro_code,omitempty"`
	// Hooks are commands run around tool calls and turns (see ext.go).
	Hooks Hooks `json:"hooks,omitzero"`
	// Screen is how the screen is laid out: "full" (the default) fills the
	// window in three parts, the conversation scrolling in the middle;
	// "classic" prints the conversation into the terminal's own scrollback.
	Screen string `json:"screen,omitempty"`
	// Theme is the screen's colour theme: kyro (default), mono, ember or
	// the name of a file in ~/.kyro/themes.
	Theme string `json:"theme,omitempty"`
	// Colours is how many colours the screen uses: "auto" (the default:
	// what the terminal says it shows), "truecolor" or "256". The
	// KYRO_COLOURS environment variable, with the same values, wins.
	Colours string `json:"colours,omitempty"`
	// Background is whether the terminal's background is dark: "auto" (the
	// default: Kyro asks the terminal), "dark" or "light". The
	// KYRO_BACKGROUND environment variable, dark or light, wins.
	Background string `json:"background,omitempty"`
	// StatusCommand is a shell command run in the project folder every
	// 10 s; the first line it prints shows on the status line. It is only
	// ever read from the user's own settings, never from a project's.
	StatusCommand string `json:"status_command,omitempty"`
	// IdleCompactMinutes: after this many minutes with nothing happening,
	// Kyro compacts the conversation if it fills at least IdleCompactPercent
	// of the context. Default 10 minutes and 15%; 0 minutes turns it off.
	IdleCompactMinutes *int `json:"idle_compact_minutes,omitempty"`
	IdleCompactPercent int  `json:"idle_compact_percent,omitempty"`
	// BenchOpen opens what a /bench run made, and its report, in the
	// browser once it is judged (on by default).
	BenchOpen *bool `json:"bench_open_browser,omitempty"`
	// GoalTurns is how many automatic turns a goal may take before it
	// pauses (default 20; 0: Kyro never starts one itself).
	GoalTurns *int `json:"goal_turns,omitempty"`
	// Codemode gives the model a tool that runs a short JavaScript script
	// calling the read-only tools, so many reads and searches take one step
	// (an experiment, off by default).
	Codemode bool `json:"codemode,omitempty"`
	// InlinePictures is whether screenshots and attached pictures show as
	// pictures in the conversation: "auto" (the default: in terminals known
	// to draw them), "on" or "off". PictureRows is the most rows one takes
	// (default 12).
	InlinePictures string `json:"inline_pictures,omitempty"`
	PictureRows    int    `json:"picture_rows,omitempty"`
	// ReservedPorts are ports Kyro's commands keep off: no server it starts
	// may listen on one, and no command may name one on this computer
	// (8080, or a range "8090-8092"). Only read from the user's own
	// settings.
	ReservedPorts Ports `json:"reserved_ports,omitempty"`

	// synced is each setting as this process last read or wrote it, to
	// tell on Save what it changed itself (nil: never loaded or saved).
	synced map[string]json.RawMessage
}

// CloudOpts are Kyro Cloud's settings (kyro_cloud): where its pictures and
// songs go and whether its tools are offered. They apply from the next
// session.
type CloudOpts struct {
	// Folder is an absolute folder for the pictures and songs Kyro Cloud
	// makes, {project} replaced by the project's slug; "" is
	// <home>/media/{project}.
	Folder string `json:"folder,omitempty"`
	// Tools: false keeps make_picture, retouch_picture and make_song off
	// even when Kyro Cloud is on (nil: on).
	Tools *bool `json:"tools,omitempty"`
}

// ToolsOn reports whether Kyro Cloud's tools may be offered.
func (k CloudOpts) ToolsOn() bool { return k.Tools == nil || *k.Tools }

// OpenBenchResults reports whether a bench's result and report open in
// the browser when it has been judged.
func (s *Settings) OpenBenchResults() bool { return s == nil || s.BenchOpen == nil || *s.BenchOpen }

// SandboxOn reports whether the commands the model runs go in the sandbox:
// a value Kyro does not know counts as on, so a typing error never leaves
// it off unseen.
func (s *Settings) SandboxOn() bool {
	v := strings.TrimSpace(s.Sandbox)
	return v != "" && !strings.EqualFold(v, "off")
}

// IdleCompact returns when to compact a quiet conversation: after minutes
// (0: never) once it fills percent of the context.
func (s *Settings) IdleCompact() (minutes, percent int) {
	minutes, percent = 10, 15
	if s.IdleCompactMinutes != nil {
		minutes = max(*s.IdleCompactMinutes, 0)
	}
	if s.IdleCompactPercent > 0 {
		percent = min(s.IdleCompactPercent, 90)
	}
	return minutes, percent
}

// SubagentsAuto is the subagent limit when none is set: as many at once as
// the subagent model's server runs (see agent.Agent.HelpersAtOnce).
const SubagentsAuto = -1

// Subagents returns the subagent limit: the number set, or SubagentsAuto.
// A number saved before the limit became automatic keeps working as one.
func (s *Settings) Subagents() int {
	if s.MaxSubagents == nil {
		return SubagentsAuto
	}
	return max(*s.MaxSubagents, 0)
}

// PickEffort keeps the reasoning level the user picked for later sessions;
// provider.DefaultEffort picks none.
func (s *Settings) PickEffort(level string) {
	s.Effort, s.EffortPicked = level, level != provider.DefaultEffort
}

// SetSubagents changes the subagent limit; a negative n makes it automatic.
func (s *Settings) SetSubagents(n int) {
	if n < 0 {
		s.MaxSubagents = nil
		return
	}
	n = min(n, 8)
	s.MaxSubagents = &n
}

// MemoryOn reports whether memory is on: Kyro finds and saves memory unless
// the user turned it off.
func (s *Settings) MemoryOn() bool {
	return s == nil || !strings.EqualFold(strings.TrimSpace(s.Memory), "off")
}

// MemoryAutoOn reports whether automatic saving is on: Kyro records the
// machines worked on and reminds the model to save what a later chat needs.
func (s *Settings) MemoryAutoOn() bool {
	return s == nil || !strings.EqualFold(strings.TrimSpace(s.MemoryAuto), "off")
}

// SharesWithCode reports whether Kyro Desktop uses Kyro Code's memory and
// imported skills (on unless turned off). Kyro Code ignores it.
func (s *Settings) SharesWithCode() bool {
	return s == nil || s.ShareWithCode == nil || *s.ShareWithCode
}

// CodeHome is Kyro Code's home folder (~/.kyro, or $KYRO_HOME), whichever
// app runs: Kyro Desktop shares its memory and imports from there. It is
// not ok when there is none (Kyro Code is not on this computer: no
// settings.json and no bin folder there, so Kyro Desktop keeps its own
// memory and imports, and makes no ~/.kyro; installing Kyro Code later
// starts the sharing at Kyro Desktop's next start), and when Kyro Desktop
// runs on a home of its own ($KYRO_DESKTOP_HOME: a test, or the portable
// app) with no $KYRO_HOME, so an isolated home never reaches the real
// ~/.kyro.
func CodeHome() (string, bool) {
	if product.Get().ID == product.KyroDesktop.ID && os.Getenv(product.KyroDesktop.HomeEnv) != "" && os.Getenv(product.KyroCode.HomeEnv) == "" {
		return "", false
	}
	d, ok := product.HomeOf(product.KyroCode)
	if !ok || !CodeThere(d) {
		return "", false
	}
	return d, true
}

// CodeThere reports a Kyro Code home that Kyro Code made: its settings.json
// (its first start) or its bin folder (its installer). A ~/.kyro with
// neither is not Kyro Code's.
func CodeThere(home string) bool {
	for _, p := range []string{"settings.json", "bin"} {
		if _, err := os.Stat(filepath.Join(home, p)); err == nil {
			return true
		}
	}
	return false
}

// sharedHome is Kyro Code's home when this app is Kyro Desktop and shares
// with it, else "".
func sharedHome(s *Settings) string {
	if product.Get().ID != product.KyroDesktop.ID || !s.SharesWithCode() {
		return ""
	}
	if d, ok := CodeHome(); ok && filepath.Clean(d) != filepath.Clean(Dir()) {
		return d
	}
	return ""
}

// MemoryRoot is the folder memory lives in: <home>/memory for Kyro Code;
// for Kyro Desktop, Kyro Code's when it shares with it (and may: CodeHome),
// else its own. Each project's notes are in a folder of its own inside it.
func MemoryRoot(s *Settings) string {
	if d := sharedHome(s); d != "" {
		return filepath.Join(d, "memory")
	}
	return Path("memory")
}

// Dir is Kyro's home folder (~/.kyro, or $KYRO_HOME): the app's own
// (product.Home), so Kyro Desktop keeps its settings, sessions and
// sign-ins in a folder of its own.
func Dir() string {
	if d, ok := product.Home(); ok {
		return d
	}
	return ".kyro"
}

// Path joins parts under Kyro's home folder.
func Path(parts ...string) string { return filepath.Join(append([]string{Dir()}, parts...)...) }

// SettingsPath is the user settings file.
func SettingsPath() string { return Path("settings.json") }

// Exists reports whether first-run setup has been done.
func Exists() bool {
	_, err := os.Stat(SettingsPath())
	return err == nil
}

// Load reads the user settings and applies defaults.
func Load() (*Settings, error) {
	s := &Settings{}
	b, err := ReadShared(SettingsPath())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(b) > 0 {
		if err := json.Unmarshal(b, s); err != nil {
			return nil, errors.New("cannot read " + SettingsPath() + ": " + err.Error())
		}
	}
	s.defaults()
	s.synced = s.fields()
	return s, nil
}

func (s *Settings) defaults() {
	if s.Mode == "" || IsBypass(s.Mode) { // a session never starts in Bypass by default
		s.Mode = "ask"
	}
	switch {
	case s.Effort == "" || s.Effort == provider.DefaultEffort || s.Effort == "xhigh" && !s.EffortPicked:
		s.Effort, s.EffortPicked = provider.DefaultEffort, false
	default:
		s.EffortPicked = true
	}
	if s.IdleTimeoutSec == 0 {
		s.IdleTimeoutSec = 180 // silence, keep-alive lines aside; a long prompt read still sends those
	}
	for i := range s.Providers {
		p := &s.Providers[i]
		if p.Kind == "" {
			p.Kind = "openai"
		}
		// The kind follows from the preset and the address, both ways. A
		// server added before Anthropic had its own kind (its preset, or an
		// address on api.anthropic.com) was saved as OpenAI-compatible: it
		// is Anthropic's Messages API now. One whose address was moved off
		// api.anthropic.com is a server by address again, never left on
		// Anthropic's API.
		if p.Kind == provider.KindOpenAI || p.Kind == provider.KindAnthropic {
			p.Preset, p.Kind = provider.ServerAt(p.Preset, p.BaseURL)
		}
		// Anthropic's API saved as http is reached over https: its key is
		// never sent in plain text.
		p.BaseURL = provider.SecureAddress(p.BaseURL)
		// A server moved off api.anthropic.com is one by address: the key
		// variable of the Anthropic preset it was saved with is not its own.
		if p.Preset == provider.CustomPreset.ID && p.KeyEnv == anthropicKeyEnv() && p.Kind != provider.KindAnthropic {
			p.KeyEnv = ""
		}
	}
}

// anthropicKeyEnv is the key variable of Anthropic's preset.
func anthropicKeyEnv() string {
	for _, p := range provider.Presets {
		if p.Kind == provider.KindAnthropic {
			return p.KeyEnv
		}
	}
	return ""
}

// provMu guards the list of servers and their Options, which the agent
// reads as it sends while the screen changes them.
var provMu sync.Mutex

// Options are the toggles chosen for a server's models (a copy; nil when
// none were).
func (s *Settings) Options(server string) map[string]bool {
	provMu.Lock()
	defer provMu.Unlock()
	for _, p := range s.Providers {
		if p.Name == server && len(p.Options) > 0 {
			out := make(map[string]bool, len(p.Options))
			for k, v := range p.Options {
				out[k] = v
			}
			return out
		}
	}
	return nil
}

// SetOption keeps the value chosen for a toggle of a server's models. The
// model's default (def) is kept as no choice at all, so nothing is sent
// for it.
func (s *Settings) SetOption(server, name string, v, def bool) {
	provMu.Lock()
	defer provMu.Unlock()
	for i := range s.Providers {
		p := &s.Providers[i]
		if p.Name != server {
			continue
		}
		opts := make(map[string]bool, len(p.Options)+1)
		for k, x := range p.Options {
			opts[k] = x
		}
		if v == def {
			delete(opts, name)
		} else {
			opts[name] = v
		}
		if len(opts) == 0 {
			opts = nil
		}
		p.Options = opts
		return
	}
}

// IsBypass reports whether mode is Bypass (once called Full), which is
// never kept as the default mode: it is chosen for one session only.
func IsBypass(mode string) bool {
	m := strings.ToLower(strings.TrimSpace(mode))
	return m == "bypass" || m == "full"
}

// fields is each setting as JSON, by its name in settings.json.
func (s *Settings) fields() map[string]json.RawMessage {
	b, _ := json.Marshal(s)
	m := map[string]json.RawMessage{}
	json.Unmarshal(b, &m)
	return m
}

// saveMu keeps the saves of one process in turn.
var saveMu sync.Mutex

// Save writes the user settings. Only what this process changed since it
// loaded (or last saved) them is written; whatever else is in settings.json,
// such as a server added by kyro setup in another terminal, or a setting only
// a newer Kyro knows, is kept. Bypass is never saved as the default mode.
func (s *Settings) Save() error {
	saveMu.Lock()
	defer saveMu.Unlock()
	cur := s.fields()
	if IsBypass(s.Mode) { // the mode on file stays what it was
		if v, ok := s.synced["mode"]; ok {
			cur["mode"] = v
		} else {
			delete(cur, "mode")
		}
	}
	out := cur
	if s.synced != nil {
		disk, err := readFields(SettingsPath())
		if err != nil {
			return err
		}
		out = disk
		for k, v := range cur {
			if !bytes.Equal(v, s.synced[k]) {
				out[k] = v
			}
		}
		for k := range s.synced {
			if _, ok := cur[k]; !ok { // emptied here, so left out on save
				delete(out, k)
			}
		}
	}
	b, err := settingsText(out)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	if err := writeAtomic(SettingsPath(), append(b, '\n'), 0o600); err != nil {
		return err
	}
	s.synced = cur
	return nil
}

// settingsText is settings.json with these settings: the ones Kyro knows in
// the struct's order, without the empty ones, then those it does not know, as
// they are. A newer Kyro's settings so outlive a while on this version. What
// was not changed goes back as it was read, with what is unknown inside it.
func settingsText(all map[string]json.RawMessage) ([]byte, error) {
	merged, _ := json.Marshal(all)
	var file Settings
	if err := json.Unmarshal(merged, &file); err != nil {
		return nil, err
	}
	known := file.fields()
	var b bytes.Buffer
	add := func(name string, v json.RawMessage) {
		if b.Len() > 0 {
			b.WriteByte(',')
		}
		k, _ := json.Marshal(name)
		b.Write(append(append(k, ':'), v...))
	}
	names := map[string]bool{} // in lower case: that is how settings are read
	for f := range reflect.TypeFor[Settings]().Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		names[strings.ToLower(name)] = true
		if v, ok := known[name]; ok {
			if raw, ok := all[name]; ok {
				v = raw
			}
			add(name, v)
		}
	}
	for _, name := range slices.Sorted(maps.Keys(all)) {
		if !names[strings.ToLower(name)] {
			add(name, all[name])
		}
	}
	var out bytes.Buffer
	if err := json.Indent(&out, []byte("{"+b.String()+"}"), "", "  "); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// TakeExtensions sets the MCP servers, hooks, rules, plugin and skill
// choices and the memory switches from a fresh Load, as /reload does. They
// count as read from the file, not as changed here, so a later save does not
// write them back over newer ones.
func (s *Settings) TakeExtensions(fresh *Settings) {
	saveMu.Lock()
	defer saveMu.Unlock()
	s.MCPServers, s.Hooks, s.Permissions, s.PluginsDisabled = fresh.MCPServers, fresh.Hooks, fresh.Permissions, fresh.PluginsDisabled
	s.OtherSkills = fresh.OtherSkills
	s.SkillsDisabled, s.PluginPrograms, s.PluginProgramsRuns = fresh.SkillsDisabled, fresh.PluginPrograms, fresh.PluginProgramsRuns
	s.Memory, s.MemoryAuto, s.ShareWithCode = fresh.Memory, fresh.MemoryAuto, fresh.ShareWithCode
	s.syncedFrom(fresh, "mcp_servers", "hooks", "permissions", "plugins_disabled", "other_skills",
		"skills_disabled", "plugin_programs_on", "plugin_programs_runs", "memory", "memory_auto", "share_with_kyro_code")
}

// TakeSkillSettings sets the skill and plugin choices from a fresh Load: what
// another process (kyro skill off in another terminal, Kyro Desktop, a hand
// edit) changed in settings.json, which the next new conversation's list of
// skills follows. As with TakeExtensions, they count as read from the file.
// The memory switches are not taken here: a session loads its skills again
// in the middle of a conversation, and a conversation keeps the memory
// switches it started with (TakeMemorySettings, at the next new one). A
// later save of this process's still leaves the file's switches as they
// are, as a save writes only what changed here.
func (s *Settings) TakeSkillSettings(fresh *Settings) {
	saveMu.Lock()
	defer saveMu.Unlock()
	s.SkillsDisabled, s.PluginsDisabled, s.PluginPrograms, s.OtherSkills = fresh.SkillsDisabled, fresh.PluginsDisabled, fresh.PluginPrograms, fresh.OtherSkills
	s.PluginProgramsRuns = fresh.PluginProgramsRuns
	s.syncedFrom(fresh, SkillSettingKeys...)
}

// MemorySettingKeys are the memory switches: whether memory is on, and
// whether Kyro saves to it by itself. They are not in a prompt (memory never
// is), so they are no part of the skills' fingerprint; a running session
// takes them as they are in settings.json at each new conversation.
var MemorySettingKeys = []string{"memory", "memory_auto"}

// TakeMemorySettings sets the memory switches from a fresh Load, as they are
// in settings.json now (another process may have changed them), counted as
// read from the file.
func (s *Settings) TakeMemorySettings(fresh *Settings) {
	saveMu.Lock()
	defer saveMu.Unlock()
	s.Memory, s.MemoryAuto = fresh.Memory, fresh.MemoryAuto
	s.syncedFrom(fresh, MemorySettingKeys...)
}

// syncedFrom marks keys as fresh has them as read from the file. Call with
// saveMu held.
func (s *Settings) syncedFrom(fresh *Settings, keys ...string) {
	if s.synced == nil {
		return
	}
	now := fresh.fields()
	for _, k := range keys {
		if v, ok := now[k]; ok {
			s.synced[k] = v
		} else {
			delete(s.synced, k)
		}
	}
}

// SkillSettingKeys are the settings that decide which skills a new
// conversation lists: the skills and plugins turned off, the imports whose
// programs may run, and the other tools' skill folders.
var SkillSettingKeys = []string{"skills_disabled", "plugins_disabled", "plugin_programs_on", "plugin_programs_runs", "other_skills"}

// SkillSettingsText is the SkillSettingKeys of settings.json as the file
// holds them now (another process may have changed them), one per line, for
// a fingerprint of the skills: the same file gives the same text.
func SkillSettingsText() string {
	m, err := readFields(SettingsPath())
	if err != nil {
		return "unreadable: " + err.Error()
	}
	var b strings.Builder
	for _, k := range SkillSettingKeys {
		b.WriteString(k + "=" + string(bytes.TrimSpace(m[k])) + "\n")
	}
	return b.String()
}

// readFields reads settings.json setting by setting; a missing file has none.
func readFields(path string) (map[string]json.RawMessage, error) {
	m := map[string]json.RawMessage{}
	b, err := ReadShared(path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return m, nil
	}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, fmt.Errorf("cannot read %s, so nothing was saved: %v", path, err)
	}
	return m, nil
}

// writeAtomic replaces path with data through a temporary file of its own in
// the same folder, so a reader never sees half a file and saves that overlap
// do not share one temporary file.
func writeAtomic(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, perm)
	}
	if err == nil {
		err = retryShared(func() error { return os.Rename(tmp, path) }) // another Kyro may be reading it
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// Provider finds a provider by name: a saved one, else one Kyro makes
// itself (Virtual), so a saved model of Kyro Cloud is usable.
func (s *Settings) Provider(name string) (Provider, bool) {
	for _, p := range s.Providers {
		if p.Name == name {
			return p, true
		}
	}
	for _, p := range s.virtual() {
		if p.Name == name {
			return p, true
		}
	}
	return Provider{}, false
}

// AllProviders is Providers, then the virtual ones whose names no saved
// one takes.
func (s *Settings) AllProviders() []Provider {
	out := append([]Provider(nil), s.Providers...)
	return append(out, s.virtual()...)
}

// virtual are the providers Kyro makes itself whose names no saved one
// takes.
func (s *Settings) virtual() []Provider {
	if Virtual == nil || s == nil {
		return nil
	}
	var out []Provider
	for _, v := range Virtual(s) {
		taken := false
		for _, p := range s.Providers {
			taken = taken || p.Name == v.Name
		}
		if !taken {
			out = append(out, v)
		}
	}
	return out
}

// UpsertProvider adds or replaces a provider by name. A provider Kyro makes
// itself (Via set) is never kept.
func (s *Settings) UpsertProvider(p Provider) {
	if p.Via != "" {
		return
	}
	provMu.Lock()
	defer provMu.Unlock()
	for i := range s.Providers {
		if s.Providers[i].Name == p.Name {
			s.Providers[i] = p
			return
		}
	}
	s.Providers = append(s.Providers, p)
}

// RemoveProvider removes a provider by name.
func (s *Settings) RemoveProvider(name string) {
	provMu.Lock()
	defer provMu.Unlock()
	var keep []Provider
	for _, p := range s.Providers {
		if p.Name != name {
			keep = append(keep, p)
		}
	}
	s.Providers = keep
}

// projectFiles are a project's settings files, in the order they apply.
var projectFiles = []string{"settings.json", "settings.local.json"}

// readProjectFile reads .kyro/<name> of a project into v. A missing or empty
// file gives false and no error; one that cannot be read or is not valid
// JSON gives an error that names it.
func readProjectFile(root, name string, v any) (bool, error) {
	b, err := ReadShared(filepath.Join(root, ".kyro", name))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf(".kyro/%s cannot be read: %v", name, err)
	}
	if len(bytes.TrimSpace(b)) == 0 {
		return false, nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line := 1 + bytes.Count(b[:min(int(se.Offset), len(b))], []byte("\n"))
			return false, fmt.Errorf(".kyro/%s is not valid JSON (line %d: %v)", name, line, err)
		}
		return false, fmt.Errorf(".kyro/%s cannot be read as settings (%v)", name, err)
	}
	return true, nil
}

// ProjectRules merges .kyro/settings.json and .kyro/settings.local.json of a
// project; a file that cannot be read is left out (ReadProjectRules says so).
func ProjectRules(root string) Rules {
	r, _ := ReadProjectRules(root)
	return r
}

// ReadProjectRules is ProjectRules that also reports the files left out
// because they cannot be read.
func ReadProjectRules(root string) (Rules, error) {
	var out Rules
	var errs []error
	for _, f := range projectFiles {
		var p struct {
			Permissions Rules `json:"permissions"`
		}
		ok, err := readProjectFile(root, f, &p)
		if err != nil {
			errs = append(errs, err)
		}
		if ok {
			out.Allow = append(out.Allow, p.Permissions.Allow...)
			out.Ask = append(out.Ask, p.Permissions.Ask...)
			out.Deny = append(out.Deny, p.Permissions.Deny...)
		}
	}
	return out, errors.Join(errs...)
}

// AddProjectAllow saves an "always allow in this project" answer. A
// settings.local.json that cannot be read is left as it is, with an error:
// rewriting it would lose its servers, hooks and rules.
func AddProjectAllow(root, pattern string) error {
	return AddProjectRule(root, false, "allow", pattern)
}

// AddProjectRule saves a rule for the project: shared, in
// .kyro/settings.json, or only on this computer, in settings.local.json
// (which git is told to ignore). effect is allow, ask or deny. A file that
// cannot be read is left as it is, with an error: rewriting it would lose
// its servers, hooks and rules.
func AddProjectRule(root string, shared bool, effect, pattern string) error {
	if effect != "allow" && effect != "ask" && effect != "deny" {
		return fmt.Errorf("a rule allows, asks or denies, not %q", effect)
	}
	name := "settings.local.json"
	if shared {
		name = "settings.json"
	}
	dir := filepath.Join(root, ".kyro")
	m := map[string]any{}
	if _, err := readProjectFile(root, name, &m); err != nil {
		return fmt.Errorf("%v; fix the file to save rules there", err)
	}
	perms, ok := m["permissions"].(map[string]any)
	if !ok && m["permissions"] != nil {
		return fmt.Errorf(`.kyro/%s has "permissions" that is not an object; the rule was not saved`, name)
	}
	if perms == nil {
		perms = map[string]any{}
	}
	var list []any
	if a, ok := perms[effect].([]any); ok {
		list = a
	} else if perms[effect] != nil {
		return fmt.Errorf(`.kyro/%s has "%s" that is not a list; the rule was not saved`, name, effect)
	}
	for _, x := range list {
		if x == pattern {
			return nil
		}
	}
	perms[effect] = append(list, pattern)
	m["permissions"] = perms
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	if err := writeAtomic(filepath.Join(dir, name), append(b, '\n'), 0o644); err != nil {
		return err
	}
	if !shared {
		ensureGitignored(root, ".kyro/settings.local.json")
	}
	return nil
}

// RemoveProjectRule deletes a rule from the project's settings files.
func RemoveProjectRule(root, pattern string) error {
	for _, f := range []string{"settings.local.json", "settings.json"} {
		path := filepath.Join(root, ".kyro", f)
		b, err := ReadShared(path)
		if err != nil {
			continue
		}
		m := map[string]any{}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		perms, _ := m["permissions"].(map[string]any)
		if perms == nil {
			continue
		}
		changed := false
		for _, k := range []string{"allow", "ask", "deny"} {
			list, _ := perms[k].([]any)
			var keep []any
			for _, x := range list {
				if x == pattern {
					changed = true
					continue
				}
				keep = append(keep, x)
			}
			perms[k] = keep
		}
		if changed {
			out, _ := json.MarshalIndent(m, "", "  ")
			return os.WriteFile(path, append(out, '\n'), 0o644)
		}
	}
	return errors.New("rule not found")
}

func ensureGitignored(root, entry string) {
	if _, err := os.Stat(filepath.Join(root, ".git")); err != nil {
		return
	}
	f := filepath.Join(root, ".gitignore")
	b, _ := os.ReadFile(f)
	for _, l := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(l) == entry {
			return
		}
	}
	s := string(b)
	if s != "" && !strings.HasSuffix(s, "\n") {
		s += "\n"
	}
	os.WriteFile(f, []byte(s+entry+"\n"), 0o644)
}

var reSlug = regexp.MustCompile(`[^a-zA-Z0-9]+`)

// ProjectSlug is a stable folder name for a project root. On Windows the
// same folder written in another case (c:\code\app, C:\Code\App) has the
// same slug; elsewhere the slug is made from the path as it is.
func ProjectSlug(root string) string {
	if caseless {
		return slugOf(pathKey(root))
	}
	return slugOf(root)
}

func slugOf(root string) string {
	h := sha256.Sum256([]byte(root))
	base := strings.Trim(reSlug.ReplaceAllString(filepath.Base(root), "-"), "-")
	if base == "" {
		base = "root"
	}
	if len(base) > 40 {
		base = base[:40]
	}
	return base + "-" + hex.EncodeToString(h[:4])
}

// projectData are the folders under Kyro's own that are kept per project,
// each in a folder named by its slug (approvals: a file <slug>.json).
var projectData = []string{"sessions", "memory", "snapshots", "logs", "tmp"}

// MoveProjectData moves a project's sessions, memory and the rest from the
// folder named by the slug of earlier versions (made from the path in the
// case it was typed) to the one ProjectSlug gives, where the two differ
// (Windows). A folder already in the new place is left as it is.
func MoveProjectData(root string) {
	old, now := slugOf(root), ProjectSlug(root)
	if old == now {
		return
	}
	move := func(from, to string) {
		if _, err := os.Stat(from); err != nil {
			return
		}
		if _, err := os.Stat(to); err == nil {
			return
		}
		os.MkdirAll(filepath.Dir(to), 0o700)
		os.Rename(from, to)
	}
	for _, d := range projectData {
		move(Path(d, old), Path(d, now))
	}
	move(Path("approvals", old+".json"), Path("approvals", now+".json"))
}

// userNotesHint is what a new ~/.kyro/KYRO.md holds: a comment only, so the
// model reads nothing until something is written.
const userNotesHint = `<!--
Your instructions to Kyro for every project: how you like to work, your
languages and tools, what Kyro should always or never do. Kyro reads
everything outside comments like this one. Add to it here, with
/instructions, or by asking Kyro (it asks you before it changes this file).
-->
`

// ProjectNotesHint is what a project's new KYRO.md starts with.
const ProjectNotesHint = `# Project instructions

<!--
What Kyro should know about this project: how to build and run it, its
conventions, what to leave alone. A "## Checks" list sets the commands Kyro
runs to check its changes. Kyro reads everything outside comments like
this one, and asks you before it changes this file.
-->
`

// EnsureFiles makes Kyro's own files and folders when they are missing:
// your instructions for every project (~/.kyro/KYRO.md) and the folders for
// your own agents, commands and skills. Nothing there is ever replaced.
func EnsureFiles() {
	os.MkdirAll(Dir(), 0o700)
	for _, d := range []string{"agents", "commands", "skills"} {
		os.MkdirAll(Path(d), 0o700)
	}
	p := Path("KYRO.md")
	if _, err := os.Stat(p); os.IsNotExist(err) {
		os.WriteFile(p, []byte(userNotesHint), 0o600)
	}
}
