package tool

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/signin"
)

// The first run's offer to copy what Kyro Code has (its servers and their
// keys, your instructions, skills, commands, agents, guides, plugins, MCP
// servers, memory, the web search key, its other settings) into Kyro
// Desktop's own folder. Kyro Code's folder (~/.kyro, or $KYRO_HOME) is
// only ever read: every file there is opened to read; every write goes to
// this app's home through the engine's own save paths
// (config.Settings.Save, config.SetKey).
//
// Kyro account sign-ins are not copied: the console renews a sign-in's
// refresh token each time it is used, so a copy shared by two apps would
// sign one of them out (Kyro Code, most likely). Kyro Desktop signs in on
// its own (the device code in Settings, Servers, or the connect step); the
// server itself, its address and options are copied.

// ImportOffer is what Kyro Code's folder holds (the window's
// api.ImportOffer).
type ImportOffer struct {
	Available    bool           `json:"available"`
	Declined     bool           `json:"declined"`
	From         string         `json:"from"`
	Servers      []ImportServer `json:"servers"`
	Instructions bool           `json:"instructions"`
	Skills       int            `json:"skills"`
	Commands     int            `json:"commands"`
	Agents       int            `json:"agents"`
	Guides       int            `json:"guides"`
	MCPServers   int            `json:"mcpServers"`
	Plugins      int            `json:"plugins"`
	Memory       int            `json:"memory"`
	// MemoryShared: Kyro Desktop uses Kyro Code's memory itself (sharing
	// is on and Kyro Code's home is reachable), so its memory is never
	// copied: Memory still counts Kyro Code's notes folders.
	MemoryShared bool `json:"memory_shared"`
	// PluginsShared counts Kyro Code's imports (kyro skill add) that Kyro
	// Desktop loads from Kyro Code's folder itself, as it shares it: never
	// copied (a copy would replace the shared one and stay behind its
	// updates). Plugins counts only the others then.
	PluginsShared int  `json:"plugins_shared,omitempty"`
	ExaKey        bool `json:"exaKey"`
	Settings      bool `json:"settings"`
}

// ImportServer is one of Kyro Code's model servers.
type ImportServer struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Preset   string `json:"preset"`
	URL      string `json:"url"`
	HasKey   bool   `json:"hasKey"`
	SignedIn bool   `json:"signedIn"`
	Account  string `json:"account,omitempty"`
	Exists   bool   `json:"exists"`
}

// ImportChoice is what to copy.
type ImportChoice struct {
	Servers      []string `json:"servers"`
	Instructions bool     `json:"instructions"`
	Skills       bool     `json:"skills"`
	Commands     bool     `json:"commands"`
	Agents       bool     `json:"agents"`
	Guides       bool     `json:"guides"`
	MCPServers   bool     `json:"mcpServers"`
	Plugins      bool     `json:"plugins"`
	Memory       bool     `json:"memory"`
	ExaKey       bool     `json:"exaKey"`
	Settings     bool     `json:"settings"`
}

// ImportResult says what was copied, and what could not be.
type ImportResult struct {
	Copied   []string `json:"copied"`
	Problems []string `json:"problems"`
}

// kyroCodeHome is Kyro Code's folder ("" when there is none).
func kyroCodeHome() string {
	h, ok := product.HomeOf(product.KyroCode)
	if !ok {
		return ""
	}
	if st, err := os.Stat(h); err != nil || !st.IsDir() {
		return ""
	}
	if strings.EqualFold(filepath.Clean(h), filepath.Clean(config.Dir())) {
		return "" // the same folder (a test, or KYRO_HOME set to it): nothing to copy
	}
	return h
}

// readSettings reads a settings.json without the engine's defaults.
func readSettings(path string) (*config.Settings, error) {
	s := &config.Settings{}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, s); err != nil {
		return nil, fmt.Errorf("%s cannot be read: %v", path, err)
	}
	return s, nil
}

// count counts the entries of a folder that match.
func count(dir string, match func(e os.DirEntry) bool) int {
	entries, _ := os.ReadDir(dir)
	n := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") && match(e) {
			n++
		}
	}
	return n
}

func isDir(e os.DirEntry) bool { return e.IsDir() }
func isMD(e os.DirEntry) bool {
	return !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".md")
}

// hasWords reports a KYRO.md with something outside its comments.
func hasWords(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	s := string(b)
	for {
		i := strings.Index(s, "<!--")
		if i < 0 {
			break
		}
		j := strings.Index(s[i:], "-->")
		if j < 0 {
			s = s[:i]
			break
		}
		s = s[:i] + s[i+j+3:]
	}
	return strings.TrimSpace(s) != ""
}

// Offer says what Kyro Code's folder holds that can be copied.
func Offer(declined bool) (ImportOffer, error) {
	from := kyroCodeHome()
	off := ImportOffer{Servers: []ImportServer{}, Declined: declined}
	if from == "" {
		return off, nil
	}
	off.From = from
	theirs, err := readSettings(filepath.Join(from, "settings.json"))
	if err != nil {
		return off, err
	}
	mine, _ := config.Load()
	have := map[string]bool{}
	if mine != nil {
		for _, p := range mine.Providers {
			have[strings.ToLower(p.Name)] = true
		}
	}
	for _, p := range theirs.Providers {
		s := ImportServer{Name: p.Name, Kind: p.Kind, Preset: p.Preset, URL: p.BaseURL, Exists: have[strings.ToLower(p.Name)]}
		s.HasKey = config.KyroCodeKey(from, p.KeyName) != "" || p.KeyEnv != "" && os.Getenv(p.KeyEnv) != ""
		if name, ok := signin.AccountIn(signin.PathIn(from, p.Name)); ok {
			s.SignedIn, s.Account = true, name
		}
		off.Servers = append(off.Servers, s)
	}
	off.Instructions = hasWords(filepath.Join(from, "KYRO.md"))
	off.Skills = count(filepath.Join(from, "skills"), isDir)
	off.Commands = count(filepath.Join(from, "commands"), isMD)
	off.Agents = count(filepath.Join(from, "agents"), isMD)
	off.Guides = count(filepath.Join(from, "guides"), func(os.DirEntry) bool { return true })
	off.Plugins, off.PluginsShared = pluginsToCopy(mine, from)
	off.MCPServers = len(theirs.MCPServers)
	off.Memory = count(filepath.Join(from, "memory"), isDir)
	off.MemoryShared = memoryShared(mine, from)
	memory := off.Memory
	if off.MemoryShared {
		memory = 0 // nothing to copy: it is the same memory
	}
	off.ExaKey = theirs.ExaKeyName != "" && config.KyroCodeKey(from, theirs.ExaKeyName) != ""
	off.Settings = theirs.Mode != "" || theirs.Effort != "" || len(theirs.Permissions.Allow)+len(theirs.Permissions.Ask)+len(theirs.Permissions.Deny) > 0 ||
		theirs.Model.Provider != "" || theirs.Sandbox != "" || theirs.PlanReview || theirs.Checklist != "" || theirs.FormatAfterEdit || theirs.Alerts != "" ||
		theirs.SearxngURL != ""
	off.Available = !off.Declined && (len(off.Servers) > 0 || off.Instructions || off.Skills+off.Commands+off.Agents+off.Plugins+off.MCPServers+memory+off.Guides > 0 || off.ExaKey || off.Settings)
	return off, nil
}

// Import copies what was chosen into Kyro Desktop's own folder.
func Import(choice ImportChoice) (ImportResult, error) {
	res := ImportResult{Copied: []string{}, Problems: []string{}}
	from := kyroCodeHome()
	if from == "" {
		return res, errors.New("there is no Kyro Code folder on this computer")
	}
	theirs, err := readSettings(filepath.Join(from, "settings.json"))
	if err != nil {
		return res, err
	}
	mine, err := config.Load()
	if err != nil {
		return res, err
	}
	ok := func(f string, a ...any) { res.Copied = append(res.Copied, fmt.Sprintf(f, a...)) }
	bad := func(f string, a ...any) { res.Problems = append(res.Problems, fmt.Sprintf(f, a...)) }
	have := func(name string) bool {
		for _, p := range mine.Providers {
			if strings.EqualFold(p.Name, name) {
				return true
			}
		}
		return false
	}
	changed := false

	// Servers, with their keys.
	want := map[string]bool{}
	for _, n := range choice.Servers {
		want[strings.ToLower(n)] = true
	}
	for _, p := range theirs.Providers {
		if !want[strings.ToLower(p.Name)] {
			continue
		}
		if have(p.Name) {
			bad("%s: Kyro Desktop has a server of that name already; it was kept as it is.", p.Name)
			continue
		}
		key := config.KyroCodeKey(from, p.KeyName)
		if key != "" {
			if err := config.SetKey(p.KeyName, key); err != nil {
				bad("%s: its key could not be kept (%v); the server was not copied.", p.Name, err)
				continue
			}
		}
		mine.Providers = append(mine.Providers, p)
		changed = true
		switch {
		case key != "":
			ok("Server %s (%s) with its key.", p.Name, p.BaseURL)
		case p.KeyEnv != "":
			ok("Server %s (%s), its key read from %s as before.", p.Name, p.BaseURL, p.KeyEnv)
		default:
			ok("Server %s (%s).", p.Name, p.BaseURL)
		}
		if _, signed := signin.AccountIn(signin.PathIn(from, p.Name)); signed {
			bad("%s: sign in to it again in Kyro Desktop (Settings › Servers). A Kyro sign-in belongs to one app: a shared copy would sign Kyro Code out.", p.Name)
		}
	}
	// The models Kyro Code uses, when Kyro Desktop has none yet and their
	// servers are here now.
	if mine.Model.Provider == "" && theirs.Model.Provider != "" && have(theirs.Model.Provider) {
		mine.Model, changed = theirs.Model, true
		ok("The model %s/%s as the model to use.", theirs.Model.Provider, theirs.Model.Model)
		if theirs.VisionModel.Provider != "" && have(theirs.VisionModel.Provider) && mine.VisionModel.Provider == "" {
			mine.VisionModel = theirs.VisionModel
		}
		if theirs.SubagentModel.Provider != "" && have(theirs.SubagentModel.Provider) && mine.SubagentModel.Provider == "" {
			mine.SubagentModel = theirs.SubagentModel
		}
	}

	if choice.Settings {
		importSettings(mine, theirs)
		changed = true
		ok("Settings: mode, reasoning, permission rules, checks and the rest (Kyro Desktop's screen settings stay its own).")
	}
	if choice.MCPServers && len(theirs.MCPServers) > 0 {
		if mine.MCPServers == nil {
			mine.MCPServers = map[string]config.MCPServer{}
		}
		var names []string
		for name, srv := range theirs.MCPServers {
			if _, exists := mine.MCPServers[name]; exists {
				bad("MCP server %s: Kyro Desktop has one of that name already; it was kept.", name)
				continue
			}
			mine.MCPServers[name] = srv
			names = append(names, name)
		}
		if len(names) > 0 {
			sort.Strings(names)
			changed = true
			ok("MCP servers: %s (sign in to those that need it again).", strings.Join(names, ", "))
		}
	}
	if choice.ExaKey && theirs.ExaKeyName != "" {
		if key := config.KyroCodeKey(from, theirs.ExaKeyName); key != "" {
			if err := config.SetKey(theirs.ExaKeyName, key); err != nil {
				bad("The web search key could not be kept: %v.", err)
			} else {
				mine.ExaKeyName, changed = theirs.ExaKeyName, true
				ok("The web search key.")
			}
		}
	}
	if changed {
		if err := mine.Save(); err != nil {
			bad("The settings could not be saved: %v.", err)
		}
	}

	// Files.
	if choice.Instructions && hasWords(filepath.Join(from, "KYRO.md")) {
		dst := config.Path("KYRO.md")
		if hasWords(dst) {
			bad("Your instructions: Kyro Desktop has its own already (%s); they were kept. Kyro Code's are in %s.", dst, filepath.Join(from, "KYRO.md"))
		} else if err := copyFile(filepath.Join(from, "KYRO.md"), dst, true); err != nil {
			bad("Your instructions could not be copied: %v.", err)
		} else {
			ok("Your instructions (KYRO.md).")
		}
	}
	tree := func(on bool, name, what string) {
		if !on {
			return
		}
		n, skipped, err := copyTree(filepath.Join(from, name), config.Path(name))
		files := func(n int) string {
			if n == 1 {
				return "1 file"
			}
			return fmt.Sprintf("%d files", n)
		}
		switch {
		case err != nil:
			bad("%s could not all be copied: %v.", what, err)
		case n > 0:
			ok("%s (%s).", what, files(n))
		}
		switch {
		case skipped == 1:
			bad("%s: 1 file Kyro Desktop has already was kept.", what)
		case skipped > 1:
			bad("%s: %s Kyro Desktop has already were kept.", what, files(skipped))
		}
	}
	tree(choice.Skills, "skills", "Skills")
	tree(choice.Commands, "commands", "Your commands")
	tree(choice.Agents, "agents", "Your agents")
	tree(choice.Guides, "guides", "Guides")
	if choice.Plugins {
		// With sharing, Kyro Code's imports are loaded from its folder:
		// only its other plugins are copied.
		shared := pluginsShared(mine, from)
		n, kept := 0, 0
		entries, _ := os.ReadDir(filepath.Join(from, "plugins"))
		for _, en := range entries {
			dir := filepath.Join(from, "plugins", en.Name())
			if strings.HasPrefix(en.Name(), ".") || !en.IsDir() || shared && imported(dir) {
				continue
			}
			c, k, err := copyTree(dir, config.Path("plugins", en.Name()))
			if err != nil {
				bad("The plugin %s could not all be copied: %v.", en.Name(), err)
			}
			n, kept = n+c, kept+k
		}
		switch {
		case n == 1:
			ok("Plugins (1 file).")
		case n > 1:
			ok("Plugins (%d files).", n)
		}
		if kept > 0 {
			bad("Plugins: %d files Kyro Desktop has already were kept.", kept)
		}
		if shared {
			if _, s := pluginsToCopy(mine, from); s > 0 {
				ok("Imports: shared with Kyro Code, so nothing was copied.")
			}
		}
	}
	if choice.Memory && memoryShared(mine, from) {
		ok("Memory: Kyro Desktop uses Kyro Code's memory, so nothing was copied.")
	} else {
		tree(choice.Memory, "memory", "Memory notes")
	}
	return res, nil
}

// importSettings copies Kyro Code's own settings, not its servers (copied
// one by one) and not what only a terminal has (its screen, colours,
// background, status line, pictures in the terminal) or Kyro Code's
// updates.
func importSettings(mine, theirs *config.Settings) {
	if theirs.Mode != "" {
		mine.Mode = theirs.Mode // Bypass is never saved as the mode to start in
	}
	if theirs.Effort != "" {
		mine.Effort, mine.EffortPicked = theirs.Effort, theirs.EffortPicked
	}
	if theirs.ContextLimit > 0 {
		mine.ContextLimit = theirs.ContextLimit
	}
	if theirs.IdleTimeoutSec > 0 {
		mine.IdleTimeoutSec = theirs.IdleTimeoutSec
	}
	mine.Permissions.Allow = appendNew(mine.Permissions.Allow, theirs.Permissions.Allow)
	mine.Permissions.Ask = appendNew(mine.Permissions.Ask, theirs.Permissions.Ask)
	mine.Permissions.Deny = appendNew(mine.Permissions.Deny, theirs.Permissions.Deny)
	if theirs.Sandbox != "" {
		mine.Sandbox = theirs.Sandbox
	}
	mine.SandboxWrite = appendNew(mine.SandboxWrite, theirs.SandboxWrite)
	mine.FormatAfterEdit = mine.FormatAfterEdit || theirs.FormatAfterEdit
	mine.PlanReview = mine.PlanReview || theirs.PlanReview
	if mine.Checklist == "" {
		mine.Checklist = theirs.Checklist
	}
	if theirs.MCPTools != "" {
		mine.MCPTools = theirs.MCPTools
	}
	if len(theirs.Formatters) > 0 {
		if mine.Formatters == nil {
			mine.Formatters = map[string]string{}
		}
		for k, v := range theirs.Formatters {
			if _, ok := mine.Formatters[k]; !ok {
				mine.Formatters[k] = v
			}
		}
	}
	if theirs.MaxSubagents != nil {
		n := *theirs.MaxSubagents
		mine.MaxSubagents = &n
	}
	if theirs.ShowThinking != "" {
		mine.ShowThinking = theirs.ShowThinking
	}
	if theirs.Alerts != "" {
		mine.Alerts = theirs.Alerts
	}
	mine.PluginsDisabled = appendNew(mine.PluginsDisabled, theirs.PluginsDisabled)
	mine.OtherSkills = appendNew(mine.OtherSkills, theirs.OtherSkills)
	if theirs.IdleCompactMinutes != nil {
		n := *theirs.IdleCompactMinutes
		mine.IdleCompactMinutes = &n
	}
	if theirs.IdleCompactPercent > 0 {
		mine.IdleCompactPercent = theirs.IdleCompactPercent
	}
	if theirs.GoalTurns != nil {
		n := *theirs.GoalTurns
		mine.GoalTurns = &n
	}
	mine.Codemode = mine.Codemode || theirs.Codemode
	if theirs.SearxngURL != "" && mine.SearxngURL == "" {
		mine.SearxngURL = theirs.SearxngURL // web search's SearXNG, before Exa
	}
	if len(theirs.ReservedPorts) > 0 {
		mine.ReservedPorts = append(mine.ReservedPorts, theirs.ReservedPorts...)
	}
	mine.AllowDisasters = theirs.AllowDisasters && mine.AllowDisasters // never turned on by a copy
}

func appendNew(dst, src []string) []string {
	seen := map[string]bool{}
	for _, s := range dst {
		seen[s] = true
	}
	for _, s := range src {
		if !seen[s] {
			dst, seen[s] = append(dst, s), true
		}
	}
	return dst
}

// copyFile copies a file (replace: over one there).
func copyFile(src, dst string, replace bool) error {
	if !replace {
		if _, err := os.Lstat(dst); err == nil {
			return fs.ErrExist
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".kd-import"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, dst)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// copyTree copies the files of a folder that the destination does not
// have; links are not followed. It gives the files copied and kept.
func copyTree(src, dst string) (copied, kept int, err error) {
	if st, e := os.Stat(src); e != nil || !st.IsDir() {
		return 0, 0, nil
	}
	err = filepath.WalkDir(src, func(p string, e os.DirEntry, werr error) error {
		if werr != nil {
			return nil
		}
		rel, rerr := filepath.Rel(src, p)
		if rerr != nil || rel == "." {
			return nil
		}
		if e.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if e.IsDir() {
			if e.Name() == ".git" || e.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		switch cerr := copyFile(p, filepath.Join(dst, rel), false); {
		case errors.Is(cerr, fs.ErrExist):
			kept++
		case cerr != nil:
			return cerr
		default:
			copied++
		}
		return nil
	})
	return copied, kept, err
}

// pluginsShared reports a Kyro Desktop that loads Kyro Code's imports from
// Kyro Code's plugins folder itself (share_with_kyro_code).
func pluginsShared(mine *config.Settings, from string) bool {
	if mine == nil || from == "" {
		return false
	}
	d := config.SharedPluginsDir(mine)
	return d != "" && strings.EqualFold(filepath.Clean(d), filepath.Clean(filepath.Join(from, "plugins")))
}

// imported reports a plugin folder that is an import (kyro skill add): its
// record names a format.
func imported(dir string) bool {
	b, err := os.ReadFile(filepath.Join(dir, ".kyro-source.json"))
	if err != nil {
		return false
	}
	var r struct {
		Format string `json:"format"`
	}
	return json.Unmarshal(b, &r) == nil && r.Format != ""
}

// pluginsToCopy counts Kyro Code's plugins that can be copied, and those
// that are shared (its imports, when Kyro Desktop shares them).
func pluginsToCopy(mine *config.Settings, from string) (copy, shared int) {
	share := pluginsShared(mine, from)
	entries, _ := os.ReadDir(filepath.Join(from, "plugins"))
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") || !en.IsDir() {
			continue
		}
		if share && imported(filepath.Join(from, "plugins", en.Name())) {
			shared++
		} else {
			copy++
		}
	}
	return copy, shared
}

// memoryShared reports a Kyro Desktop that keeps its memory in Kyro Code's
// folder itself (share_with_kyro_code, the installed app): copying it
// would copy it onto itself.
func memoryShared(mine *config.Settings, from string) bool {
	if mine == nil || from == "" {
		return false
	}
	return strings.EqualFold(filepath.Clean(config.MemoryRoot(mine)), filepath.Clean(filepath.Join(from, "memory")))
}
