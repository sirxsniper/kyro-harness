package ext

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/commands"
	"github.com/sirxsniper/kyro-harness/internal/config"
)

// A plugin is a folder that bundles skills, commands, guides, hooks, MCP
// servers and themes, so they can be installed and shared together:
//
//	<name>/plugin.json              name, version, description, hooks, mcp_servers
//	<name>/skills/<skill>/SKILL.md  skills, as in ~/.kyro/skills
//	<name>/commands/<command>.md    commands, as in ~/.kyro/commands
//	<name>/guides/<guide>.md        guides, as in ~/.kyro/guides
//	<name>/themes/<theme>.json      themes
//
// The user's plugins live in ~/.kyro/plugins/, a project's in
// <project>/.kyro/plugins/ (used once the folder is trusted). Every plugin
// is used unless the settings list it in "plugins_disabled".

// PluginManifest is the file that makes a folder a plugin.
const PluginManifest = "plugin.json"

// PluginDirVar names the plugin's folder: ${KYRO_PLUGIN_DIR} in a plugin's
// MCP server settings is replaced by it, and its hooks and servers get it in
// their environment.
const PluginDirVar = "KYRO_PLUGIN_DIR"

var rePluginName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidPluginName reports whether name can name a plugin (and its folder).
func ValidPluginName(name string) bool { return rePluginName.MatchString(name) }

// Manifest is a plugin's plugin.json. Hooks and MCP servers are written
// exactly as in settings.json.
type Manifest struct {
	Name        string                      `json:"name"`
	Version     string                      `json:"version,omitempty"`
	Description string                      `json:"description,omitempty"`
	Hooks       config.Hooks                `json:"hooks,omitzero"`
	MCPServers  map[string]config.MCPServer `json:"mcp_servers,omitempty"`
}

// Plugin is one plugin folder and what it adds.
type Plugin struct {
	Manifest
	Dir      string
	Scope    string // "user" or "project"
	Skills   []Skill
	Commands []*commands.Command
	Guides   []Guide
	Themes   []string // the theme files, themes/*.json
	Warnings []string // what in the folder Kyro does not use, and why
	Disabled bool     // listed in the settings' "plugins_disabled"
	Replaced bool     // a project plugin of the same name is used instead
	Problem  string   // why it could not be read; such a plugin is skipped

	// Import is what its record (.kyro-source.json) says of an import
	// (kyro skill add); its zero value for a plugin added the old way or by
	// hand.
	Import ImportInfo
	// ProgramsOff: an import whose hooks and MCP servers may not run yet
	// (not in plugin_programs_on); they are not loaded.
	ProgramsOff bool
	// ReplacedBy says what is used instead of a replaced plugin ("the
	// project's", "Kyro Desktop's own").
	ReplacedBy string
}

// ImportInfo is what an import's record says Kyro needs to load it.
type ImportInfo struct {
	Format  string `json:"format"`  // what it was: claude-plugin, skill-collection… ("" = not an import)
	Harness string `json:"harness"` // the app it was written for
	Source  string `json:"source"`  // where it came from
	Link    string `json:"link"`    // what the user typed
	Commit  string `json:"commit"`
	// Runs is what its hooks and MCP servers run, as one hash
	// (skillimport.RunsHash): a yes to its programs is for this.
	Runs string `json:"runs"`
}

// Imported reports whether the plugin is an import (kyro skill add), whose
// programs are off until the user turns them on.
func (p Plugin) Imported() bool { return p.Import.Format != "" }

// ProgramsFile is where an import keeps its hooks and MCP servers, beside
// its plugin.json and never in it: Kyro Code 0.1.80 and Kyro Desktop 0.1.2
// run every plugin.json's hooks, with no "programs off" of their own, so an
// import's stay where only a Kyro that keeps them off until a yes reads
// them.
const ProgramsFile = ".kyro-import/programs.json"

// Programs is an import's ProgramsFile: its hooks and MCP servers, written
// as in plugin.json.
type Programs struct {
	Hooks      config.Hooks                `json:"hooks,omitzero"`
	MCPServers map[string]config.MCPServer `json:"mcp_servers,omitempty"`
}

// ReadPrograms reads the ProgramsFile in dir (false: there is none, or it
// cannot be read).
func ReadPrograms(dir string) (Programs, bool) {
	var pr Programs
	b, err := readSmall(filepath.Join(dir, filepath.FromSlash(ProgramsFile)))
	if err != nil || json.Unmarshal([]byte(b), &pr) != nil {
		return Programs{}, false
	}
	return pr, true
}

// WithPrograms is the plugin with the hooks and MCP servers of the
// ProgramsFile in its folder, when there is one: what an import runs.
func (p Plugin) WithPrograms() Plugin {
	if pr, ok := ReadPrograms(p.Dir); ok {
		p.Hooks, p.MCPServers = pr.Hooks, pr.MCPServers
	}
	return p
}

// PromptLine is a description made one plain line for the system prompt,
// chat-template texts (<|im_start|>, [INST] …) taken out as they are from a
// skill's: what a custom agent's description gets too.
func PromptLine(s string) string { return promptLine(s) }

// Bundle is the name an import is known by (its folder's): what
// plugin_programs_on and kyro skill programs name.
func (p Plugin) Bundle() string {
	if p.Dir == "" {
		return p.Name
	}
	return filepath.Base(p.Dir)
}

// readImport reads an installed plugin's record.
func readImport(dir string) ImportInfo {
	var r ImportInfo
	if b, err := os.ReadFile(filepath.Join(dir, ".kyro-source.json")); err == nil {
		json.Unmarshal(b, &r)
	}
	return r
}

// origin is the app its skills were written for, as the skills note it.
func (p Plugin) origin() string {
	switch p.Import.Harness {
	case "anthropic", "claude", "pi", "dsh", "agents", "kyro":
		return p.Import.Harness
	}
	return ""
}

// hookFormat is how an import's hooks are run: "claude" for one made from a
// Claude Code plugin (Claude's stdin fields, its JSON answer), "kyro" for
// another import's, "" for a plugin of the user's own.
func (p Plugin) hookFormat() string {
	switch p.Import.Format {
	case "":
		return ""
	case "claude-plugin", "claude-marketplace":
		return "claude"
	}
	return "kyro"
}

// Source is how the plugin's skills, commands, hooks and servers are labelled.
func (p Plugin) Source() string { return "plugin " + p.Name }

// Active reports whether the plugin is loaded.
func (p Plugin) Active() bool { return p.Problem == "" && !p.Disabled && !p.Replaced }

// RunsPrograms reports whether the plugin has hooks or MCP servers, which
// run programs on the computer.
func (p Plugin) RunsPrograms() bool { return p.Hooks.Count() > 0 || len(p.MCPServers) > 0 }

// TaggedHooks are the plugin's hooks, each marked with the plugin's name and
// folder (and, for an import, how it is run): every event's.
func (p Plugin) TaggedHooks() config.Hooks {
	format := p.hookFormat()
	tag := func(list []config.Hook) []config.Hook {
		var out []config.Hook
		for _, h := range list {
			h.Plugin, h.Dir, h.Format = p.Name, p.Dir, format
			out = append(out, h)
		}
		return out
	}
	h := p.Hooks
	return config.Hooks{PreTool: tag(h.PreTool), PostTool: tag(h.PostTool), SessionStart: tag(h.SessionStart), UserPrompt: tag(h.UserPrompt), Stop: tag(h.Stop),
		ToolFailed: tag(h.ToolFailed), AgentEnd: tag(h.AgentEnd), PreCompact: tag(h.PreCompact), Attention: tag(h.Attention), SessionEnd: tag(h.SessionEnd)}
}

// Servers are the plugin's MCP servers, with ${KYRO_PLUGIN_DIR} replaced by
// the plugin's folder and set in their environment.
func (p Plugin) Servers() map[string]config.MCPServer {
	if len(p.MCPServers) == 0 {
		return nil
	}
	sub := func(v string) string { return strings.ReplaceAll(v, "${"+PluginDirVar+"}", p.Dir) }
	out := map[string]config.MCPServer{}
	for name, s := range p.MCPServers {
		s.Command, s.URL = sub(s.Command), sub(s.URL)
		args := make([]string, len(s.Args))
		for i, a := range s.Args {
			args[i] = sub(a)
		}
		s.Args = args
		env := map[string]string{PluginDirVar: p.Dir}
		for k, v := range s.Env {
			env[k] = sub(v)
		}
		s.Env = env
		if len(s.Headers) > 0 {
			h := map[string]string{}
			for k, v := range s.Headers {
				h[k] = sub(v)
			}
			s.Headers = h
		}
		out[name] = s
	}
	return out
}

// ReadPlugin reads the plugin in dir. An error means it cannot be used: no
// plugin.json, JSON that cannot be read, or a missing or unusable name.
func ReadPlugin(dir string) (Plugin, error) {
	p := Plugin{Dir: dir}
	b, err := readSmall(filepath.Join(dir, PluginManifest))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return p, errors.New("it has no plugin.json")
		}
		return p, err
	}
	m, warnings, err := ParseManifest([]byte(b))
	if err != nil {
		return p, err
	}
	p.Manifest, p.Warnings = m, warnings
	p.Import = readImport(dir)
	if p.Imported() {
		p = p.WithPrograms()
	}
	p.Skills = scanSkills(SkillSource{Dir: filepath.Join(dir, "skills"), Source: p.Source()})
	p.Commands = commands.LoadDir(filepath.Join(dir, "commands"), p.Source())
	p.Themes, _ = filepath.Glob(filepath.Join(dir, "themes", "*.json"))
	var guideWarnings []string
	p.Guides, guideWarnings = FindGuides("", "", SkillSource{Dir: filepath.Join(dir, "guides"), Source: p.Source()})
	for _, w := range guideWarnings {
		p.Warnings = append(p.Warnings, "guides/"+w)
	}
	if entries, err := os.ReadDir(filepath.Join(dir, "skills")); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".md") {
				p.Warnings = append(p.Warnings, fmt.Sprintf("skills/%s is not used: a skill is a folder, skills/<name>/SKILL.md", e.Name()))
			}
		}
	}
	if len(p.Skills)+len(p.Commands)+len(p.Guides)+len(p.Themes) == 0 && !p.RunsPrograms() {
		p.Warnings = append(p.Warnings, "it adds nothing: no skills/, commands/, guides/ or themes/, and no hooks or mcp_servers in plugin.json")
	}
	return p, nil
}

// ParseManifest reads a plugin.json. The warnings name what Kyro will not use.
func ParseManifest(b []byte) (Manifest, []string, error) {
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return Manifest{}, nil, errors.New("plugin.json: " + jsonProblem(b, err))
	}
	m.Name = strings.TrimSpace(m.Name)
	switch {
	case m.Name == "":
		return m, nil, errors.New(`plugin.json has no "name"`)
	case !ValidPluginName(m.Name):
		return m, nil, fmt.Errorf(`plugin.json: the name %q may only have letters, digits, ".", "-" and "_", at most 64, starting with a letter or digit`, m.Name)
	}
	var warnings []string
	var raw map[string]json.RawMessage
	json.Unmarshal(b, &raw)
	for _, k := range sortedKeys(raw) {
		switch k {
		case "name", "version", "description", "hooks", "mcp_servers":
		default:
			warnings = append(warnings, fmt.Sprintf("plugin.json: %q is not a field Kyro reads", k))
		}
	}
	var events map[string]json.RawMessage
	if json.Unmarshal(raw["hooks"], &events) == nil {
		var known []string
		for _, e := range (config.Hooks{}).Events() {
			known = append(known, e.Event)
		}
		for _, k := range sortedKeys(events) {
			if !slices.Contains(known, k) {
				warnings = append(warnings, fmt.Sprintf("plugin.json: %q is not a hook event (%s)", k, strings.Join(known, ", ")))
			}
		}
	}
	for _, e := range m.Hooks.Events() {
		for _, h := range e.List {
			if strings.TrimSpace(h.Command) == "" {
				warnings = append(warnings, fmt.Sprintf("plugin.json: a %s hook has no command", e.Event))
			}
		}
	}
	for _, name := range sortedKeys(m.MCPServers) {
		s := m.MCPServers[name]
		if strings.TrimSpace(s.Command) == "" && strings.TrimSpace(s.URL) == "" {
			warnings = append(warnings, fmt.Sprintf("plugin.json: the MCP server %q needs a command or a url", name))
		}
	}
	return m, warnings, nil
}

// jsonProblem says where and how a JSON file is wrong.
func jsonProblem(b []byte, err error) string {
	line := func(off int64) int {
		if off > int64(len(b)) {
			off = int64(len(b))
		}
		return strings.Count(string(b[:off]), "\n") + 1
	}
	var se *json.SyntaxError
	var te *json.UnmarshalTypeError
	switch {
	case errors.As(err, &se):
		return fmt.Sprintf("line %d: %s", line(se.Offset), strings.TrimPrefix(se.Error(), "json: "))
	case errors.As(err, &te):
		field := te.Field
		if field == "" {
			return fmt.Sprintf("line %d: the file should hold one object, not %s", line(te.Offset), jsonWord(te.Value))
		}
		return fmt.Sprintf("line %d: %q should be %s, not %s", line(te.Offset), field, jsonKind(te.Type), jsonWord(te.Value))
	}
	return strings.TrimPrefix(err.Error(), "json: ")
}

func jsonKind(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Struct, reflect.Map:
		return "an object"
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.String:
		return "text"
	case reflect.Bool:
		return "true or false"
	case reflect.Pointer:
		return jsonKind(t.Elem())
	}
	return "a number"
}

func jsonWord(v string) string {
	switch v {
	case "string":
		return "text"
	case "array":
		return "a list"
	case "object":
		return "an object"
	case "bool":
		return "true or false"
	}
	if strings.HasPrefix(v, "number") {
		return "a number"
	}
	return v
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// FindPlugins reads the plugin folders in userDir and, when projectDir is
// not empty, projectDir: the user's first, then the project's, each sorted
// by folder name. Broken plugins are returned too, with their Problem set. A
// project plugin replaces the user's plugin of the same name.
func FindPlugins(userDir, projectDir string, disabled []string) []Plugin {
	return findPlugins("", userDir, projectDir, disabled)
}

// findPlugins is FindPlugins with Kyro Code's plugins folder first, for
// Kyro Desktop when it shares with it: only its imports load from there
// (what kyro skill add put in), and a plugin of Kyro Desktop's own of the
// same name replaces one.
func findPlugins(shared, userDir, projectDir string, disabled []string) []Plugin {
	if projectDir != "" && filepath.Clean(projectDir) == filepath.Clean(userDir) {
		projectDir = "" // a project in the home folder: its .kyro/plugins are the user's
	}
	if shared != "" && filepath.Clean(shared) == filepath.Clean(userDir) {
		shared = ""
	}
	off := map[string]bool{}
	for _, n := range disabled {
		off[strings.ToLower(n)] = true
	}
	var out []Plugin
	inUse := map[string]int{} // lower-case name → index in out
	for _, d := range []struct{ dir, scope string }{{shared, "shared"}, {userDir, "user"}, {projectDir, "project"}} {
		if d.dir == "" {
			continue
		}
		entries, err := os.ReadDir(d.dir)
		if err != nil {
			continue
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			dir := filepath.Join(d.dir, e.Name())
			if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
				continue
			}
			p, err := ReadPlugin(dir)
			p.Scope = d.scope
			if d.scope == "shared" && (err != nil || !p.Imported()) {
				continue // Kyro Code's own plugins stay its own
			}
			if err != nil {
				p.Name, p.Problem = e.Name(), err.Error()
				out = append(out, p)
				continue
			}
			key := strings.ToLower(p.Name)
			if i, ok := inUse[key]; ok {
				if out[i].Scope == d.scope {
					p.Problem = "another plugin here has the same name: " + ShortPath(out[i].Dir)
					out = append(out, p)
					continue
				}
				out[i].Replaced = true
				out[i].ReplacedBy = map[string]string{"user": "Kyro Desktop's own", "project": "the project's"}[d.scope]
			}
			p.Disabled = off[key]
			inUse[key] = len(out)
			out = append(out, p)
		}
	}
	return out
}

// serversOn is a plugin's MCP servers, each on.
func serversOn(m map[string]config.MCPServer) map[string]config.MCPServer {
	if len(m) == 0 {
		return m
	}
	out := make(map[string]config.MCPServer, len(m))
	for k, s := range m {
		s.Enabled = nil
		out[k] = s
	}
	return out
}

// Plugins is the session's set of plugins; it grows once a folder is trusted.
type Plugins struct {
	mu      sync.Mutex
	list    []Plugin
	notices []string
	told    map[string]bool // problems already reported
}

// Load reads the user's plugins and, when projectDir is not empty, the
// project's, leaving out the disabled ones.
func (ps *Plugins) Load(userDir, projectDir string, disabled []string) {
	ps.LoadWith(LoadOptions{UserDir: userDir, ProjectDir: projectDir, Disabled: disabled})
}

// LoadOptions say where plugins load from and which are on.
type LoadOptions struct {
	UserDir, ProjectDir string
	// Shared is Kyro Code's plugins folder, whose imported bundles Kyro
	// Desktop loads too when it shares with it ("" for none).
	Shared   string
	Disabled []string
	// ProgramsOn reports whether an imported plugin's hooks and MCP servers
	// may run (plugin_programs_on); nil: none may.
	ProgramsOn func(name string) bool
	// ProgramsFor, when set, says it for what the import runs now (its
	// record's runs: config.Settings.ProgramsOnFor), in place of ProgramsOn.
	ProgramsFor func(name, runs string) bool
}

// LoadWith loads the plugins as o says: Kyro Code's imports from Shared
// (below Kyro Desktop's own), the user's, the project's. An import's hooks
// and MCP servers stay out until ProgramsOn says they may run; a plugin
// added the old way (kyro plugin add, or by hand) keeps them, as it was
// installed with them shown.
func (ps *Plugins) LoadWith(o LoadOptions) {
	if ps == nil {
		return
	}
	list := findPlugins(o.Shared, o.UserDir, o.ProjectDir, o.Disabled)
	for i := range list {
		p := &list[i]
		if !p.Imported() || !p.RunsPrograms() {
			continue
		}
		on := false
		switch {
		case o.ProgramsFor != nil:
			on = o.ProgramsFor(p.Bundle(), p.Import.Runs)
		case o.ProgramsOn != nil:
			on = o.ProgramsOn(p.Bundle())
		}
		p.ProgramsOff = !on
		if on {
			// This app's yes runs its servers: an import's plugin.json
			// keeps them off until a yes, and in the folder Kyro Desktop
			// shares with Kyro Code that file says Kyro Code's own.
			p.MCPServers = serversOn(p.MCPServers)
		}
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	ps.list = list
	if ps.told == nil {
		ps.told = map[string]bool{}
	}
	for _, p := range list {
		if key := p.Dir + "\n" + p.Problem; p.Problem != "" && !ps.told[key] {
			ps.told[key] = true
			ps.notices = append(ps.notices, fmt.Sprintf("The plugin in %s is not loaded: %s", ShortPath(p.Dir), p.Problem))
		}
	}
}

// AgentDirs are the agents folders of the plugins in use, for their custom
// agents (an import's converted agents, or a Kyro plugin's agents/).
func (ps *Plugins) AgentDirs() []string {
	var out []string
	for _, p := range ps.Active() {
		d := filepath.Join(p.Dir, "agents")
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	return out
}

// List returns every plugin found, the broken and disabled ones included.
func (ps *Plugins) List() []Plugin {
	if ps == nil {
		return nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return append([]Plugin(nil), ps.list...)
}

// Active returns the plugins in use.
func (ps *Plugins) Active() []Plugin {
	var out []Plugin
	for _, p := range ps.List() {
		if p.Active() {
			out = append(out, p)
		}
	}
	return out
}

// SkillSources are the skills folders of the plugins in use, each with
// the plugin's name and, for an import, the app its skills were written for
// and where they came from.
func (ps *Plugins) SkillSources() []SkillSource {
	var out []SkillSource
	for _, p := range ps.Active() {
		out = append(out, SkillSource{Dir: filepath.Join(p.Dir, "skills"), Source: p.Source(), Bundle: p.Name, Origin: p.origin(), From: p.Import.Source})
	}
	return out
}

// GuideSources are the guides folders of the plugins in use.
func (ps *Plugins) GuideSources() []SkillSource {
	var out []SkillSource
	for _, p := range ps.Active() {
		out = append(out, SkillSource{Dir: filepath.Join(p.Dir, "guides"), Source: p.Source()})
	}
	return out
}

// CommandDirs are the commands folders of the plugins in use.
func (ps *Plugins) CommandDirs() []commands.Dir {
	var out []commands.Dir
	for _, p := range ps.Active() {
		out = append(out, commands.Dir{Path: filepath.Join(p.Dir, "commands"), Source: p.Source()})
	}
	return out
}

// Hooks are the hooks of the plugins in use; an import's only once its
// programs are on.
func (ps *Plugins) Hooks() config.Hooks {
	var out config.Hooks
	for _, p := range ps.Active() {
		if !p.ProgramsOff {
			out = out.Append(p.TaggedHooks())
		}
	}
	return out
}

// StartServers starts the MCP servers of the plugins in use (an import's
// only once its programs are on); a server named like one already started
// (the user's, the project's or another plugin's) is left out with a
// notice.
func (ps *Plugins) StartServers(m *MCP) {
	for _, p := range ps.Active() {
		if !p.ProgramsOff {
			m.Start(p.Servers(), p.Source())
		}
	}
}

// ThemeFiles are the theme files (themes/*.json) of the plugins in use, for
// the list of themes.
func (ps *Plugins) ThemeFiles() []string {
	var out []string
	for _, p := range ps.Active() {
		out = append(out, p.Themes...)
	}
	return out
}

// TakeNotices returns the problems not reported yet.
func (ps *Plugins) TakeNotices() []string {
	if ps == nil {
		return nil
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	n := ps.notices
	ps.notices = nil
	return n
}

// ShortPath writes a path under the home folder as ~/….
func ShortPath(p string) string {
	if h, err := os.UserHomeDir(); err == nil && h != "" && strings.HasPrefix(p, h+string(filepath.Separator)) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}
