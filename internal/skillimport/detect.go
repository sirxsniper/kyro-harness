package skillimport

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/sirxsniper/kyro-harness/internal/config"
)

// Detect finds what a fetched folder holds (§3.4), from its file names
// (relative to root, with /; nil: read from the folder) and the manifests
// in it. The first kind that fits wins.
func Detect(root string, names []string) (Layout, error) {
	if names == nil {
		names = walkNames(root)
	}
	have := map[string]bool{}
	for _, n := range names {
		have[n] = true
	}
	lay := Layout{Servers: map[string]config.MCPServer{}}
	switch {
	case have[".claude-plugin/marketplace.json"]:
		return detectMarketplace(root, names, lay)
	case have[".claude-plugin/plugin.json"]:
		return detectClaudePlugin(root, names, have, lay)
	case have["plugin.json"] && kyroManifest(filepath.Join(root, "plugin.json")):
		// A Kyro plugin's manifest is at its top (a Claude plugin's is in
		// .claude-plugin/), so its commands/ beside skills/ make it no
		// Claude plugin.
		return detectKyroPlugin(root, names, lay)
	case claudeShaped(have, names):
		return detectClaudePlugin(root, names, have, lay)
	}
	if have["package.json"] {
		pkg := readPackage(filepath.Join(root, "package.json"))
		switch {
		case pkg.isPi():
			return detectPi(root, names, pkg, lay)
		case pkg.isDsh():
			return detectDsh(root, names, pkg, lay)
		}
	}
	if have["SKILL.md"] {
		f := readFound(root, "", "")
		lay.Kind, lay.Name = "skill", f.Name
		lay.Skills = []Found{f}
		lay.Harness = harnessOf(f.Flavour)
		addNeeds(&lay, root, names, "")
		return lay, nil
	}
	if skills := collectionSkills(root, names); len(skills) > 0 {
		lay.Kind, lay.Skills = "skill-collection", skills
		lay.Harness = harnessOfAll(skills)
		addNeeds(&lay, root, names, "")
		return lay, nil
	}
	if flat := flatSkills(root, names); len(flat) > 0 {
		lay.Kind, lay.Skills = "flat-skills", flat
		lay.Harness = harnessOfAll(flat)
		return lay, nil
	}
	return lay, errNoSkills(root)
}

// walkNames lists the files under root (no .git, no node_modules).
func walkNames(root string) []string {
	var out []string
	filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if d.Type().IsRegular() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// claudeShaped: commands/, agents/, hooks/hooks.json or .mcp.json beside
// skills/<name>/SKILL.md, a Claude Code plugin with no manifest.
func claudeShaped(have map[string]bool, names []string) bool {
	skills, other := false, have["hooks/hooks.json"] || have[".mcp.json"]
	for _, n := range names {
		if strings.HasPrefix(n, "skills/") && strings.Count(n, "/") == 2 && path.Base(n) == "SKILL.md" {
			skills = true
		}
		if strings.HasPrefix(n, "commands/") && strings.HasSuffix(n, ".md") || strings.HasPrefix(n, "agents/") && strings.HasSuffix(n, ".md") {
			other = true
		}
	}
	return skills && other
}

// kyroManifest: a plugin.json that is a Kyro plugin's (a name, and no
// field of another app's that would make it something else).
func kyroManifest(p string) bool {
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(b, &m) != nil {
		return false
	}
	_, name := m["name"]
	return name
}

// ---- front matter --------------------------------------------------------------

// frontMatter reads a Markdown file's front matter: key: value lines,
// quoted values, block scalars (| and >), inline [a, b] lists and "- item"
// lines joined with ", ", nested maps skipped.
func frontMatter(text string) (map[string]string, string) {
	text = strings.TrimPrefix(strings.ReplaceAll(text, "\r\n", "\n"), string(rune(0xFEFF)))
	if !strings.HasPrefix(text, "---\n") {
		return map[string]string{}, text
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return map[string]string{}, text
	}
	head := text[4 : 4+end]
	body := text[4+end+4:]
	if i := strings.IndexByte(body, '\n'); i >= 0 {
		body = body[i+1:]
	} else {
		body = ""
	}
	out := map[string]string{}
	lines := strings.Split(head, "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		if strings.TrimSpace(line) == "" || strings.HasPrefix(strings.TrimSpace(line), "#") || line[0] == ' ' || line[0] == '\t' {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		var kids []string
		for i+1 < len(lines) && (strings.HasPrefix(lines[i+1], " ") || strings.HasPrefix(lines[i+1], "\t") || strings.TrimSpace(lines[i+1]) == "") {
			i++
			kids = append(kids, lines[i])
		}
		out[k] = frontValue(v, kids)
	}
	return out, body
}

// rawFront is a front matter key's value as written on its line (only
// its quotes taken off): an argument-hint's [brackets] are its own.
func rawFront(text, key string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !strings.HasPrefix(text, "---\n") {
		return ""
	}
	end := strings.Index(text[4:], "\n---")
	if end < 0 {
		return ""
	}
	for _, line := range strings.Split(text[4:4+end], "\n") {
		if k, v, ok := strings.Cut(line, ":"); ok && strings.TrimSpace(k) == key {
			return unquote(strings.TrimSpace(v))
		}
	}
	return ""
}

var reNested = regexp.MustCompile(`^\s+[A-Za-z0-9_.-]+\s*:(\s|$)`)

func frontValue(v string, kids []string) string {
	switch {
	case v == "|" || v == ">" || v == "|-" || v == ">-" || v == "|+" || v == ">+":
		var parts []string
		for _, k := range kids {
			parts = append(parts, strings.TrimSpace(k))
		}
		sep := " "
		if strings.HasPrefix(v, "|") {
			sep = "\n"
		}
		return strings.TrimSpace(strings.Join(parts, sep))
	case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
		var items []string
		for _, it := range strings.Split(v[1:len(v)-1], ",") {
			if it = unquote(strings.TrimSpace(it)); it != "" {
				items = append(items, it)
			}
		}
		return strings.Join(items, ", ")
	case v == "":
		var items []string
		for _, k := range kids {
			t := strings.TrimSpace(k)
			if strings.HasPrefix(t, "- ") {
				items = append(items, unquote(strings.TrimSpace(t[2:])))
			} else if reNested.MatchString(k) {
				return "" // a map: its children are not one value
			} else if t != "" {
				items = append(items, t)
			}
		}
		return strings.Join(items, ", ")
	}
	v = unquote(v)
	for _, k := range kids {
		if t := strings.TrimSpace(k); t != "" {
			v += " " + t
		}
	}
	return v
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '"' && v[len(v)-1] == '"' || v[0] == '\'' && v[len(v)-1] == '\'') {
		inner := v[1 : len(v)-1]
		if v[0] == '"' {
			inner = strings.NewReplacer(`\"`, `"`, `\n`, " ", `\\`, `\`).Replace(inner)
		} else {
			inner = strings.ReplaceAll(inner, "''", "'")
		}
		return inner
	}
	return v
}

// oneLine is a description as one line: whitespace collapsed.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func cutLine(s string, n int) string {
	s = oneLine(s)
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && !utf8Start(s[i]) {
		i--
	}
	return s[:i] + "..."
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

var reSkillName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// skillName is a skill's name in Kyro: the front matter's when it fits
// ^[a-z0-9][a-z0-9-]{0,63}$, else the folder's made to fit ("" when
// nothing is left).
func skillName(front, folder string) string {
	if n := strings.TrimSpace(front); reSkillName.MatchString(n) {
		return n
	}
	return sanitiseName(folder)
}

// sanitiseName makes a name of letters, digits and dashes (lower case, at
// most 64).
func sanitiseName(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(strings.TrimSpace(s)) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 64 {
		out = strings.Trim(out[:64], "-")
	}
	return out
}

var (
	reAPIKey    = regexp.MustCompile(`\b[A-Z][A-Z0-9]*_(API_KEY|TOKEN|SECRET|KEY)\b`)
	reOtherTool = regexp.MustCompile(`\b(Read|Write|Edit|MultiEdit|Bash|Grep|Glob|WebFetch|WebSearch|Task|TodoWrite|AskUserQuestion|NotebookEdit)\b`)
	reBangCmd   = regexp.MustCompile("(^|\\s)!`[^`\n]+`|```!")
	reClaudeP   = regexp.MustCompile(`\bclaude\s+(-p|--print)\b`)
)

// readFound reads the skill in dir (relative to root; "" = root itself), or
// the flat skill file.
func readFound(root, dir, file string) Found {
	p := filepath.Join(root, filepath.FromSlash(dir), "SKILL.md")
	folder := path.Base(dir)
	if dir == "" {
		folder = filepath.Base(root)
	}
	if file != "" {
		p = filepath.Join(root, filepath.FromSlash(file))
		folder = strings.TrimSuffix(path.Base(file), path.Ext(file))
	}
	b, _ := readCapped(p, 1<<20)
	front, body := frontMatter(b)
	f := Found{Dir: dir, File: file}
	f.Name = skillName(front["name"], folder)
	f.Description = oneLine(front["description"])
	if f.Description == "" {
		for _, l := range strings.Split(body, "\n") {
			if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" && strings.Trim(l, "-`*=_") != "" {
				f.Description = l
				break
			}
		}
	}
	f.Compat, f.License = oneLine(front["compatibility"]), oneLine(front["license"])
	_, dsh := front["whenToUse"]
	_, tools := front["allowed-tools"]
	_, when := front["when_to_use"]
	switch {
	case dsh:
		f.Flavour = "dsh"
	case strings.Contains(body, "{baseDir}"):
		f.Flavour = "pi"
	case strings.Contains(body, "${CLAUDE_") || tools || when:
		f.Flavour = "claude"
	}
	if tools {
		f.Flags = append(f.Flags, "allowed-tools: "+front["allowed-tools"]+" (Kyro never pre-approves tools: dropped)")
	}
	if names := otherTools(body); len(names) > 0 {
		f.Flags = append(f.Flags, "Uses tools from another app: "+strings.Join(names, ", ")+" (Kyro maps them)")
	}
	if reBangCmd.MatchString(body) {
		f.Flags = append(f.Flags, "Has commands meant to run before reading it (!`...`): Kyro never runs those")
	}
	if keys := uniq(reAPIKey.FindAllString(body, -1)); len(keys) > 0 {
		sort.Strings(keys)
		if len(keys) > 4 {
			keys = keys[:4]
		}
		f.Flags = append(f.Flags, "Mentions "+strings.Join(keys, ", "))
	}
	if strings.Contains(body, "pi-subagents") || strings.Contains(body, "subagent_") && f.Flavour == "pi" {
		f.Flags = append(f.Flags, "written for pi-subagents' own tools")
	}
	if v, ok := frontBool(front["disable-model-invocation"]); ok && v {
		f.Flags = append(f.Flags, "only the user starts it (/skill:"+f.Name+")")
	}
	return f
}

// otherTools are the other apps' tool names a body uses as tools.
func otherTools(body string) []string {
	var out []string
	for _, m := range reOtherTool.FindAllStringIndex(body, -1) {
		w := body[m[0]:m[1]]
		after := strings.ToLower(body[m[1]:min(len(body), m[1]+8)])
		before := strings.ToLower(body[max(0, m[0]-8):m[0]])
		if strings.Contains(after, "tool") || strings.Contains(before, "tool") || strings.HasPrefix(after, "(") {
			out = append(out, w)
		}
	}
	out = uniq(out)
	sort.Strings(out)
	return out
}

func frontBool(v string) (val, ok bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "yes", "on", "1":
		return true, true
	case "false", "no", "off", "0":
		return false, true
	}
	return false, false
}

func readCapped(p string, max int64) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b := make([]byte, max)
	n, _ := f.Read(b)
	for n < len(b) {
		m, err := f.Read(b[n:])
		n += m
		if err != nil || m == 0 {
			break
		}
	}
	return string(b[:n]), nil
}

// harnessOf is the app a skill flavour points to.
func harnessOf(flavour string) string {
	switch flavour {
	case "dsh", "pi", "claude":
		return flavour
	}
	return "agents"
}

func harnessOfAll(list []Found) string {
	count := map[string]int{}
	for _, f := range list {
		count[harnessOf(f.Flavour)]++
	}
	best := "agents"
	for _, h := range []string{"claude", "pi", "dsh"} {
		if count[h] > count[best] {
			best = h
		}
	}
	return best
}

// ---- collections ----------------------------------------------------------------

// collectionSkills are the skill folders in root: under skills/,
// .claude/skills/, .agents/skills/, .pi/skills/, .dsh/skills/, or any
// folder up to four deep (not .git, node_modules or hidden folders); a
// folder with a SKILL.md is one skill, not looked into further.
func collectionSkills(root string, names []string) []Found {
	var dirs []string
	for _, n := range names {
		if path.Base(n) != "SKILL.md" {
			continue
		}
		dir := path.Dir(n)
		if dir == "." || strings.Count(n, "/") > 4 {
			continue
		}
		hidden := false
		for _, part := range strings.Split(dir, "/") {
			if part == "node_modules" || part == ".git" || strings.HasPrefix(part, ".") && !knownHidden(part) {
				hidden = true
			}
		}
		if !hidden {
			dirs = append(dirs, dir)
		}
	}
	sort.Strings(dirs)
	// A skill folder inside another skill's folder is that skill's file.
	var keep []string
	for _, d := range dirs {
		inner := false
		for _, k := range keep {
			if strings.HasPrefix(d, k+"/") {
				inner = true
				break
			}
		}
		if !inner {
			keep = append(keep, d)
		}
	}
	var out []Found
	seen := map[string]bool{}
	for _, d := range keep {
		f := readFound(root, d, "")
		if f.Name == "" || seen[f.Name] {
			continue
		}
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(d), "SKILL.md")); err != nil {
			f.Description = "" // past phase 1's cap: its name only
		}
		seen[f.Name] = true
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func knownHidden(part string) bool {
	switch part {
	case ".claude", ".agents", ".pi", ".dsh", ".codex", ".kyro", ".opencode":
		return true
	}
	return false
}

// flatSkills are <name>.md files with a name and a description in their
// front matter, in a skills folder (or root when it is one).
func flatSkills(root string, names []string) []Found {
	var out []Found
	seen := map[string]bool{}
	for _, n := range names {
		if !strings.HasSuffix(strings.ToLower(n), ".md") || strings.EqualFold(path.Base(n), "SKILL.md") || strings.EqualFold(path.Base(n), "README.md") {
			continue
		}
		dir := path.Dir(n)
		if !(dir == "." && filepath.Base(root) == "skills" || path.Base(dir) == "skills") {
			continue
		}
		b, err := readCapped(filepath.Join(root, filepath.FromSlash(n)), 1<<20)
		if err != nil {
			continue
		}
		front, _ := frontMatter(b)
		if strings.TrimSpace(front["name"]) == "" || strings.TrimSpace(front["description"]) == "" {
			continue
		}
		f := readFound(root, "", n)
		if f.Name == "" || seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		out = append(out, f)
	}
	return out
}

// addNeeds adds what the skills say they need: compatibility, a
// package.json's dependencies, a requirements.txt, keys named.
func addNeeds(lay *Layout, root string, names []string, under string) {
	for _, f := range lay.Skills {
		if f.Compat != "" {
			lay.Needs = append(lay.Needs, f.Name+": "+f.Compat)
		}
	}
	for _, n := range names {
		if under != "" && !strings.HasPrefix(n, under+"/") {
			continue
		}
		switch path.Base(n) {
		case "package.json":
			if strings.Count(n, "/") <= 3 {
				pkg := readPackage(filepath.Join(root, filepath.FromSlash(n)))
				if len(pkg.Dependencies) > 0 {
					lay.Needs = append(lay.Needs, n+": its Node packages ("+strings.Join(firstKeys(pkg.Dependencies, 5), ", ")+"); npm install is not run")
				}
			}
		case "requirements.txt":
			lay.Needs = append(lay.Needs, n+": Python packages; pip install is not run")
		}
	}
	lay.Needs = uniq(lay.Needs)
}

func firstKeys(m map[string]string, n int) []string {
	var keys []string
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > n {
		keys = append(keys[:n], "…")
	}
	return keys
}

// ---- marketplaces -----------------------------------------------------------------

type marketplaceFile struct {
	Name     string `json:"name"`
	Metadata struct {
		PluginRoot  string `json:"pluginRoot"`
		Description string `json:"description"`
		Version     string `json:"version"`
	} `json:"metadata"`
	Description string `json:"description"`
	Plugins     []struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Category    string          `json:"category"`
		Version     string          `json:"version"`
		Source      json.RawMessage `json:"source"`
		Strict      *bool           `json:"strict"`
		Skills      json.RawMessage `json:"skills"`
	} `json:"plugins"`
}

// detectMarketplace lists a Claude marketplace's plugins (§3.5).
func detectMarketplace(root string, names []string, lay Layout) (Layout, error) {
	b, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "marketplace.json"))
	if err != nil {
		return lay, errNoSkills(root)
	}
	var m marketplaceFile
	if err := json.Unmarshal(b, &m); err != nil {
		return lay, fail("E10", "The marketplace.json in %s cannot be read: %v.", root, err)
	}
	lay.Kind, lay.Harness, lay.Name = "claude-marketplace", "claude", m.Name
	lay.Description = m.Description
	if lay.Description == "" {
		lay.Description = m.Metadata.Description
	}
	lay.Version = m.Metadata.Version
	for _, p := range m.Plugins {
		if strings.TrimSpace(p.Name) == "" {
			continue
		}
		e := Entry{Name: p.Name, Description: oneLine(p.Description), Category: p.Category, Strict: p.Strict, Version: p.Version}
		var src any
		json.Unmarshal(p.Source, &src)
		if s, ok := src.(string); ok && m.Metadata.PluginRoot != "" && !strings.HasPrefix(s, ".") && !strings.Contains(s, "/") {
			src = path.Join(m.Metadata.PluginRoot, s)
		}
		e.Source = src
		var list []string
		if json.Unmarshal(p.Skills, &list) != nil {
			var one string
			if json.Unmarshal(p.Skills, &one) == nil && one != "" {
				list = []string{one}
			}
		}
		for _, s := range list {
			e.Skills = append(e.Skills, cleanPath(s))
		}
		lay.Plugins = append(lay.Plugins, e)
	}
	// The skills of entries that live in this repository's own folders.
	for _, e := range lay.Plugins {
		for _, d := range entrySkillDirs(e, names) {
			f := readFound(root, d, "")
			f.Group = e.Name
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(d), "SKILL.md")); err != nil {
				f.Description = ""
			}
			lay.Skills = append(lay.Skills, f)
		}
	}
	if len(lay.Plugins) == 0 {
		return lay, errNoSkills(root)
	}
	return lay, nil
}

// entryFolder is a relative entry's folder in the marketplace's repository
// ("" for the root, ok false for an entry from elsewhere).
func entryFolder(e Entry) (string, bool) {
	s, ok := e.Source.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "./") || s == "." || !strings.Contains(s, "://") && !strings.Contains(s, ":") {
		return cleanPath(s), true
	}
	return "", false
}

// entrySkillDirs are the skill folders of an entry that lives in the
// marketplace's repository: its skills list, else skills/<name> under its
// folder.
func entrySkillDirs(e Entry, names []string) []string {
	folder, ok := entryFolder(e)
	if !ok {
		return nil
	}
	if len(e.Skills) > 0 {
		var out []string
		for _, s := range e.Skills {
			out = append(out, cleanPath(path.Join(folder, s)))
		}
		return out
	}
	var out []string
	prefix := ""
	if folder != "" {
		prefix = folder + "/"
	} else {
		return nil // a root entry with no skills list: the whole repository is the plugin
	}
	for _, n := range names {
		rel := strings.TrimPrefix(n, prefix)
		if strings.HasPrefix(n, prefix) && strings.HasPrefix(rel, "skills/") && strings.Count(rel, "/") == 2 && path.Base(rel) == "SKILL.md" {
			out = append(out, path.Dir(n))
		}
	}
	return out
}

// ---- Claude Code plugins ---------------------------------------------------------

type claudeManifest struct {
	Name        string          `json:"name"`
	Version     string          `json:"version"`
	Description string          `json:"description"`
	Skills      json.RawMessage `json:"skills"`
	Commands    json.RawMessage `json:"commands"`
	Agents      json.RawMessage `json:"agents"`
	Hooks       json.RawMessage `json:"hooks"`
	MCPServers  json.RawMessage `json:"mcpServers"`
	LSPServers  json.RawMessage `json:"lspServers"`
	OutputStyle json.RawMessage `json:"outputStyles"`
	Workflows   json.RawMessage `json:"workflows"`
	Channels    json.RawMessage `json:"channels"`
	UserConfig  json.RawMessage `json:"userConfig"`
}

func rawPaths(raw json.RawMessage) []string {
	var list []string
	if json.Unmarshal(raw, &list) == nil {
		return list
	}
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	return nil
}

// detectClaudePlugin reads a Claude Code plugin: its skills, commands,
// agents, MCP servers and hooks, and what Kyro leaves out of it.
func detectClaudePlugin(root string, names []string, have map[string]bool, lay Layout) (Layout, error) {
	lay.Kind, lay.Harness = "claude-plugin", "claude"
	var m claudeManifest
	if b, err := os.ReadFile(filepath.Join(root, ".claude-plugin", "plugin.json")); err == nil {
		json.Unmarshal(b, &m)
	}
	lay.Name = sanitiseName(m.Name)
	if lay.Name == "" {
		lay.Name = sanitiseName(filepath.Base(root))
	}
	lay.Version, lay.Description = m.Version, oneLine(m.Description)
	// Skills: skills/<name>/SKILL.md, the manifest's extra folders, or the
	// plugin itself when it is one skill.
	var dirs []string
	for _, n := range names {
		if strings.HasPrefix(n, "skills/") && path.Base(n) == "SKILL.md" && strings.Count(n, "/") == 2 {
			dirs = append(dirs, path.Dir(n))
		}
	}
	for _, p := range rawPaths(m.Skills) {
		p = cleanPath(p)
		if p == "" {
			continue
		}
		if have[p+"/SKILL.md"] {
			dirs = append(dirs, p)
			continue
		}
		for _, n := range names {
			if strings.HasPrefix(n, p+"/") && path.Base(n) == "SKILL.md" && strings.Count(strings.TrimPrefix(n, p+"/"), "/") == 1 {
				dirs = append(dirs, path.Dir(n))
			}
		}
	}
	if len(dirs) == 0 && have["SKILL.md"] {
		dirs = []string{""}
	}
	sort.Strings(dirs)
	seen := map[string]bool{}
	for _, d := range uniq(dirs) {
		f := readFound(root, d, "")
		if f.Name == "" || seen[f.Name] {
			continue
		}
		seen[f.Name] = true
		if f.Flavour == "" {
			f.Flavour = "claude"
		}
		lay.Skills = append(lay.Skills, f)
	}
	// Commands and agents.
	for _, n := range names {
		switch {
		case strings.HasPrefix(n, "commands/") && strings.HasSuffix(n, ".md"):
			lay.Commands = append(lay.Commands, readDoc(root, n, "commands/"))
		case strings.HasPrefix(n, "agents/") && strings.HasSuffix(n, ".md"):
			lay.Agents = append(lay.Agents, readDoc(root, n, "agents/"))
		}
	}
	// MCP servers: plugin.json's own and .mcp.json's, merged as Claude
	// Code does (.mcp.json's win a name both have); what cannot be read is
	// said, never dropped unsaid.
	unread := func(what string) {
		lay.Skipped = append(lay.Skipped, Skipped{what, "it could not be read as JSON Kyro knows"})
	}
	if len(m.MCPServers) > 0 {
		if s := string(m.MCPServers); strings.HasPrefix(strings.TrimSpace(s), "{") {
			if !readClaudeServers(m.MCPServers, &lay) {
				unread("MCP servers in plugin.json")
			}
		} else {
			for _, p := range rawPaths(m.MCPServers) {
				if strings.HasSuffix(p, ".mcpb") || strings.HasSuffix(p, ".dxt") || strings.HasPrefix(p, "https://") {
					lay.Skipped = append(lay.Skipped, Skipped{"MCP bundle " + p, "Kyro cannot fetch or run this kind of source"})
				} else if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cleanPath(p)))); err != nil || !readClaudeServers(b, &lay) {
					unread("MCP servers in " + p)
				}
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, ".mcp.json")); err == nil && !readClaudeServers(b, &lay) {
		unread("MCP servers in .mcp.json")
	}
	// Hooks: hooks/hooks.json, and plugin.json's own (inline, or the files
	// it names).
	if b, err := os.ReadFile(filepath.Join(root, "hooks", "hooks.json")); err == nil {
		if !readClaudeHooks(b, &lay) {
			unread("hooks in hooks/hooks.json")
		}
	} else if s := strings.TrimSpace(string(m.Hooks)); strings.HasPrefix(s, "{") {
		if !readClaudeHooks(m.Hooks, &lay) {
			unread("hooks in plugin.json")
		}
	} else {
		for _, p := range rawPaths(m.Hooks) {
			if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cleanPath(p)))); err != nil || !readClaudeHooks(b, &lay) {
				unread("hooks in " + p)
			}
		}
	}
	// What Kyro leaves out.
	if have[".lsp.json"] || len(m.LSPServers) > 0 {
		lay.Skipped = append(lay.Skipped, Skipped{"language servers (.lsp.json)", "language servers come from Kyro's own code intelligence settings"})
	}
	for _, x := range []struct{ prefix, item string }{
		{"output-styles/", "output styles"}, {"themes/", "Claude themes"}, {"workflows/", "workflows"}, {"monitors/", "monitors"},
	} {
		for _, n := range names {
			if strings.HasPrefix(n, x.prefix) {
				lay.Skipped = append(lay.Skipped, Skipped{x.item, "a Claude Code feature Kyro does not have"})
				break
			}
		}
	}
	if len(m.Channels) > 0 {
		lay.Skipped = append(lay.Skipped, Skipped{"channels", "a Claude Code feature Kyro does not have"})
	}
	for _, n := range names {
		if strings.HasPrefix(n, "bin/") {
			lay.Skipped = append(lay.Skipped, Skipped{"bin/", "has command-line tools in bin/; Kyro does not put them on PATH (the model can run them by their full path)"})
			break
		}
	}
	if len(m.UserConfig) > 2 {
		lay.Needs = append(lay.Needs, "settings the plugin asks for in Claude Code (userConfig): set them as environment variables")
	}
	for _, n := range names {
		if (strings.HasSuffix(n, ".py") || strings.HasSuffix(n, ".sh") || strings.HasSuffix(n, ".js") || strings.HasSuffix(n, ".ts")) && strings.Count(n, "/") <= 4 {
			if b, err := readCapped(filepath.Join(root, filepath.FromSlash(n)), 256<<10); err == nil && reClaudeP.MatchString(b) {
				lay.Skipped = append(lay.Skipped, Skipped{n, "imported, but parts of it call Claude Code (claude -p) and will not work here"})
			}
		}
	}
	addNeeds(&lay, root, names, "")
	if len(lay.Skills)+len(lay.Commands)+len(lay.Agents)+len(lay.Servers)+len(lay.Hooks) == 0 {
		return lay, errNoSkills(root)
	}
	return lay, nil
}

// readDoc reads a command's or an agent's description.
func readDoc(root, n, prefix string) Found {
	b, _ := readCapped(filepath.Join(root, filepath.FromSlash(n)), 1<<20)
	front, body := frontMatter(b)
	rel := strings.TrimSuffix(strings.TrimPrefix(n, prefix), ".md")
	name := sanitiseName(strings.ReplaceAll(rel, "/", "-"))
	if prefix == "agents/" {
		if fn := strings.TrimSpace(front["name"]); fn != "" {
			if i := strings.LastIndex(fn, ":"); i >= 0 {
				fn = fn[i+1:]
			}
			if s := sanitiseName(fn); s != "" {
				name = s
			}
		}
	}
	d := oneLine(front["description"])
	if d == "" {
		for _, l := range strings.Split(body, "\n") {
			if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "#")); l != "" {
				d = l
				break
			}
		}
	}
	return Found{Name: name, Description: d, File: n}
}

// readClaudeServers reads .mcp.json (the mcpServers wrapper optional).
func readClaudeServers(b []byte, lay *Layout) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return false
	}
	if inner, ok := top["mcpServers"]; ok {
		top = nil
		json.Unmarshal(inner, &top)
	}
	for name, raw := range top {
		var s struct {
			Type          string            `json:"type"`
			Command       string            `json:"command"`
			Args          []string          `json:"args"`
			Env           map[string]string `json:"env"`
			URL           string            `json:"url"`
			Headers       map[string]string `json:"headers"`
			HeadersHelper string            `json:"headersHelper"`
		}
		if json.Unmarshal(raw, &s) != nil {
			lay.Skipped = append(lay.Skipped, Skipped{"MCP server " + name, "its settings could not be read"})
			continue
		}
		switch {
		case s.Type == "ws" || strings.HasPrefix(s.URL, "ws"):
			lay.Skipped = append(lay.Skipped, Skipped{"MCP server " + name, "Kyro cannot fetch or run this kind of source"})
			continue
		case s.HeadersHelper != "":
			lay.Skipped = append(lay.Skipped, Skipped{"MCP server " + name + " (headersHelper)", "Kyro cannot fetch or run this kind of source"})
			continue
		case s.Command == "" && s.URL == "":
			lay.Skipped = append(lay.Skipped, Skipped{"MCP server " + name, "it has no command or url"})
			continue
		}
		lay.Servers[name] = config.MCPServer{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers}
	}
	return true
}

// readClaudeHooks reads hooks/hooks.json: {"hooks": {Event: [{matcher,
// hooks: [{type, command, timeout}]}]}} (the wrapper optional).
func readClaudeHooks(b []byte, lay *Layout) bool {
	var top map[string]json.RawMessage
	if json.Unmarshal(b, &top) != nil {
		return false
	}
	if inner, ok := top["hooks"]; ok {
		top = nil
		json.Unmarshal(inner, &top)
	}
	if _, ok := top["modules"]; ok {
		lay.Skipped = append(lay.Skipped, Skipped{"hook modules (JavaScript)", "a kind of hook Kyro cannot run"})
	}
	for _, event := range sortedKeys(top) {
		if event == "modules" || event == "description" {
			continue
		}
		var groups []struct {
			Matcher string `json:"matcher"`
			Hooks   []struct {
				Type    string   `json:"type"`
				Command string   `json:"command"`
				Args    []string `json:"args"`
				Timeout int      `json:"timeout"`
			} `json:"hooks"`
		}
		if json.Unmarshal(top[event], &groups) != nil {
			lay.Skipped = append(lay.Skipped, Skipped{"hooks for " + event, "they could not be read"})
			continue
		}
		for _, g := range groups {
			for _, h := range g.Hooks {
				cmd := h.Command
				if cmd == "" && len(h.Args) > 0 {
					cmd = joinCommand(h.Args)
				}
				lay.Hooks = append(lay.Hooks, ClaudeHook{Event: event, Matcher: g.Matcher, Type: h.Type, Command: cmd, Timeout: h.Timeout})
			}
		}
	}
	return true
}

func joinCommand(args []string) string {
	var parts []string
	for _, a := range args {
		if strings.ContainsAny(a, " \t\"'$") {
			a = `"` + strings.ReplaceAll(a, `"`, `\"`) + `"`
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---- Kyro plugins ------------------------------------------------------------------

func detectKyroPlugin(root string, names []string, lay Layout) (Layout, error) {
	var m struct {
		Name, Version, Description string
	}
	b, _ := os.ReadFile(filepath.Join(root, "plugin.json"))
	json.Unmarshal(b, &m)
	lay.Kind, lay.Harness = "kyro-plugin", "kyro"
	lay.Name, lay.Version, lay.Description = strings.TrimSpace(m.Name), m.Version, oneLine(m.Description)
	for _, n := range names {
		if strings.HasPrefix(n, "skills/") && path.Base(n) == "SKILL.md" && strings.Count(n, "/") == 2 {
			lay.Skills = append(lay.Skills, readFound(root, path.Dir(n), ""))
		}
		if strings.HasPrefix(n, "commands/") && strings.Count(n, "/") == 1 && strings.HasSuffix(n, ".md") {
			lay.Commands = append(lay.Commands, readDoc(root, n, "commands/"))
		}
		if strings.HasPrefix(n, "agents/") && strings.Count(n, "/") == 1 && strings.HasSuffix(n, ".md") {
			lay.Agents = append(lay.Agents, readDoc(root, n, "agents/"))
		}
	}
	return lay, nil
}

// ---- pi packages and DeepSeek Harness bundles ----------------------------------------

type packageFile struct {
	Name             string            `json:"name"`
	Version          string            `json:"version"`
	Description      string            `json:"description"`
	Keywords         []string          `json:"keywords"`
	Dependencies     map[string]string `json:"dependencies"`
	PeerDependencies map[string]string `json:"peerDependencies"`
	Pi               *struct {
		Skills     json.RawMessage `json:"skills"`
		Prompts    json.RawMessage `json:"prompts"`
		Extensions json.RawMessage `json:"extensions"`
		Themes     json.RawMessage `json:"themes"`
	} `json:"pi"`
	Dsh *struct {
		Bundle json.RawMessage `json:"bundle"`
	} `json:"dsh"`
	Scripts map[string]string `json:"scripts"`
}

func readPackage(p string) packageFile {
	var pkg packageFile
	if b, err := os.ReadFile(p); err == nil {
		json.Unmarshal(b, &pkg)
	}
	return pkg
}

func (p packageFile) has(word string) bool {
	for _, k := range p.Keywords {
		if strings.EqualFold(k, word) {
			return true
		}
	}
	return false
}

func (p packageFile) isPi() bool { return p.Pi != nil || p.has("pi-package") }

func (p packageFile) isDsh() bool {
	if p.Dsh != nil && len(p.Dsh.Bundle) > 0 || p.has("dsh-plugin") {
		return true
	}
	for k := range p.PeerDependencies {
		if strings.HasPrefix(k, "@deepseek-ai/dsh") {
			return true
		}
	}
	return false
}

// detectPi reads a pi package: skills from pi.skills or skills/, prompts
// from pi.prompts or prompts/; its extensions are reported (§3.4 rule 4).
func detectPi(root string, names []string, pkg packageFile, lay Layout) (Layout, error) {
	lay.Kind, lay.Harness = "pi-package", "pi"
	lay.Name = sanitiseName(strings.TrimPrefix(pkg.Name[strings.LastIndex(pkg.Name, "/")+1:], "@"))
	lay.Version, lay.Description = pkg.Version, oneLine(pkg.Description)
	var skillRoots, promptRoots []string
	if pkg.Pi != nil {
		skillRoots = rawPaths(pkg.Pi.Skills)
		promptRoots = rawPaths(pkg.Pi.Prompts)
		if len(rawPaths(pkg.Pi.Extensions)) > 0 {
			lay.Skipped = append(lay.Skipped, Skipped{"pi extensions (" + strings.Join(rawPaths(pkg.Pi.Extensions), ", ") + ")", "a pi extension (TypeScript code for pi); Kyro cannot run it"})
		}
		if len(rawPaths(pkg.Pi.Themes)) > 0 {
			lay.Skipped = append(lay.Skipped, Skipped{"pi themes", "a pi feature Kyro does not have"})
		}
	}
	if len(skillRoots) == 0 {
		skillRoots = []string{"skills"}
	}
	if len(promptRoots) == 0 {
		promptRoots = []string{"prompts"}
	}
	seen := map[string]bool{}
	for _, sr := range skillRoots {
		sr = cleanPath(sr)
		var dirs []string
		for _, n := range names {
			if path.Base(n) != "SKILL.md" {
				continue
			}
			d := path.Dir(n)
			if d == sr || sr == "" || strings.HasPrefix(d, sr+"/") {
				dirs = append(dirs, d)
			}
		}
		sort.Strings(dirs)
		var keep []string
		for _, d := range dirs {
			inner := false
			for _, k := range keep {
				if strings.HasPrefix(d, k+"/") {
					inner = true
				}
			}
			if !inner && !strings.Contains(d, "node_modules") {
				keep = append(keep, d)
			}
		}
		for _, d := range keep {
			f := readFound(root, d, "")
			if f.Flavour == "" {
				f.Flavour = "pi"
			}
			if f.Name != "" && !seen[f.Name] {
				seen[f.Name] = true
				lay.Skills = append(lay.Skills, f)
			}
		}
		// Flat <name>.md skills directly in a skills folder.
		for _, n := range names {
			if path.Dir(n) == sr && strings.HasSuffix(n, ".md") && !strings.EqualFold(path.Base(n), "SKILL.md") && !strings.EqualFold(path.Base(n), "README.md") {
				b, _ := readCapped(filepath.Join(root, filepath.FromSlash(n)), 1<<20)
				front, _ := frontMatter(b)
				if front["name"] != "" && front["description"] != "" {
					f := readFound(root, "", n)
					if f.Name != "" && !seen[f.Name] {
						seen[f.Name] = true
						lay.Skills = append(lay.Skills, f)
					}
				}
			}
		}
	}
	for _, pr := range promptRoots {
		pr = cleanPath(pr)
		for _, n := range names {
			if path.Dir(n) == pr && strings.HasSuffix(n, ".md") && !strings.EqualFold(path.Base(n), "README.md") {
				lay.Commands = append(lay.Commands, readDoc(root, n, pr+"/"))
			}
		}
	}
	for _, n := range names {
		if strings.HasPrefix(n, "agents/") && strings.Count(n, "/") == 1 && strings.HasSuffix(n, ".md") {
			lay.Agents = append(lay.Agents, readDoc(root, n, "agents/"))
		}
	}
	if b, err := os.ReadFile(filepath.Join(root, "mcp.json")); err == nil {
		readPiServers(b, &lay)
	}
	addNeeds(&lay, root, names, "")
	if len(lay.Skills)+len(lay.Commands) == 0 {
		return lay, errPiExtension(lay.Name)
	}
	return lay, nil
}

// readPiServers reads pi's mcp.json: command, args, env, url, headers,
// enabled 1:1 (auth and exposure left out).
func readPiServers(b []byte, lay *Layout) {
	var m struct {
		MCPServers map[string]struct {
			Command string            `json:"command"`
			Args    []string          `json:"args"`
			Env     map[string]string `json:"env"`
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for name, s := range m.MCPServers {
		if s.Command == "" && s.URL == "" {
			continue
		}
		lay.Servers[name] = config.MCPServer{Command: s.Command, Args: s.Args, Env: s.Env, URL: s.URL, Headers: s.Headers}
	}
}

// detectDsh reads a DeepSeek Harness bundle: only the SKILL.md files in it
// can come; its program code is reported.
func detectDsh(root string, names []string, pkg packageFile, lay Layout) (Layout, error) {
	lay.Kind, lay.Harness = "dsh-bundle", "dsh"
	lay.Name = sanitiseName(pkg.Name[strings.LastIndex(pkg.Name, "/")+1:])
	lay.Version, lay.Description = pkg.Version, oneLine(pkg.Description)
	lay.Skipped = append(lay.Skipped, Skipped{"the bundle's code (" + pkg.Name + ")", "DeepSeek Harness program code; Kyro cannot run it"})
	var dirs []string
	for _, n := range names {
		if path.Base(n) == "SKILL.md" && !strings.Contains(n, "node_modules/") {
			dirs = append(dirs, path.Dir(n))
		}
	}
	sort.Strings(dirs)
	seen := map[string]bool{}
	for _, d := range dirs {
		f := readFound(root, d, "")
		if d == "." {
			f = readFound(root, "", "")
		}
		if f.Flavour == "" {
			f.Flavour = "dsh"
		}
		if f.Name != "" && !seen[f.Name] {
			seen[f.Name] = true
			lay.Skills = append(lay.Skills, f)
		}
	}
	if len(lay.Skills) == 0 {
		return lay, errDsh(pkg.Name)
	}
	return lay, nil
}
