package skillimport

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/ext"
)

// Other apps' skills on this computer (§3.10): only the folders named
// here are read, never anything else of theirs (no sign-ins, sessions or
// models).

// harnessTitles are the apps Kyro reads skills from.
var harnessTitles = map[string]string{
	"claude": "Claude Code", "pi": "pi", "dsh": "DeepSeek Harness", "agents": "Shared .agents folder", "codex": "Codex",
	"kyro": "Kyro Code", "desktop": "Kyro Desktop",
}

// HarnessIDs are the apps in the order they are listed.
var HarnessIDs = []string{"claude", "pi", "dsh", "agents", "codex", "kyro", "desktop"}

func (e *Engine) home() string {
	if e.o.Home != "" {
		return e.o.Home
	}
	h, _ := os.UserHomeDir()
	return h
}

// otherApp reports whether id (kyro or desktop) is the other Kyro app, whose
// home OtherHome is.
func (e *Engine) otherApp(id string) bool {
	return e.o.OtherHome != "" && (e.o.OtherID == "" || e.o.OtherID == id)
}

// skillFolders are the folders of skill folders an app keeps, as they are
// on this computer (root: a trusted project's own, "" for none).
func (e *Engine) skillFolders(id, root string) []string {
	home := e.home()
	trusted := root != "" && (e.o.Trusted == nil || e.o.Trusted(root))
	var out []string
	add := func(d string) {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() {
			out = append(out, d)
		}
	}
	switch id {
	case "claude":
		add(filepath.Join(home, ".claude", "skills"))
		for _, p := range e.claudePlugins() {
			add(filepath.Join(p, "skills"))
		}
		if trusted {
			add(filepath.Join(root, ".claude", "skills"))
		}
	case "pi":
		agent := filepath.Join(home, ".pi", "agent")
		add(filepath.Join(agent, "skills"))
		for _, d := range piSettingsSkills(agent) {
			add(d)
		}
		for _, pkg := range piPackages(agent) {
			p := readPackage(filepath.Join(pkg, "package.json"))
			roots := []string{"skills"}
			if p.Pi != nil {
				if r := rawPaths(p.Pi.Skills); len(r) > 0 {
					roots = r
				}
			}
			for _, r := range roots {
				add(filepath.Join(pkg, filepath.FromSlash(cleanPath(r))))
			}
		}
		if trusted {
			add(filepath.Join(root, ".pi", "skills"))
		}
	case "dsh":
		add(filepath.Join(home, ".dsh", "skills"))
		if trusted {
			add(filepath.Join(root, ".dsh", "skills"))
		}
	case "agents":
		add(filepath.Join(home, ".agents", "skills"))
		if trusted {
			add(filepath.Join(root, ".agents", "skills"))
		}
	case "codex":
		add(filepath.Join(home, ".codex", "skills"))
	case "kyro", "desktop":
		if e.otherApp(id) {
			add(filepath.Join(e.o.OtherHome, "skills"))
			plugins := filepath.Join(e.o.OtherHome, "plugins")
			if filepath.Clean(plugins) == filepath.Clean(e.o.UserDir) {
				break // the plugins folder this app shares and loads already
			}
			if entries, err := os.ReadDir(plugins); err == nil {
				for _, en := range entries {
					if !strings.HasPrefix(en.Name(), ".") {
						add(filepath.Join(e.o.OtherHome, "plugins", en.Name(), "skills"))
					}
				}
			}
		}
	}
	return out
}

// claudePlugins are the folders of the plugins Claude Code installed
// (installed_plugins.json) and of the plugins its cloned marketplaces hold
// in their own repository.
func (e *Engine) claudePlugins() []string {
	base := filepath.Join(e.home(), ".claude", "plugins")
	var out []string
	if b, err := os.ReadFile(filepath.Join(base, "installed_plugins.json")); err == nil {
		var m struct {
			Plugins map[string]json.RawMessage `json:"plugins"`
		}
		if json.Unmarshal(b, &m) == nil {
			for _, k := range sortedKeys(m.Plugins) {
				var list []struct {
					InstallPath string `json:"installPath"`
				}
				if json.Unmarshal(m.Plugins[k], &list) != nil {
					var one struct {
						InstallPath string `json:"installPath"`
					}
					json.Unmarshal(m.Plugins[k], &one)
					list = append(list, one)
				}
				for _, it := range list {
					if it.InstallPath != "" {
						out = append(out, it.InstallPath)
					}
				}
			}
		}
	}
	for _, name := range e.claudeMarketplaceNames() {
		dir, ok := e.localMarketplace(name)
		if !ok {
			continue
		}
		lay, err := detectMarketplace(dir, walkNames(dir), Layout{})
		if err != nil {
			continue
		}
		for _, en := range lay.Plugins {
			if f, ok := entryFolder(en); ok && f != "" {
				out = append(out, filepath.Join(dir, filepath.FromSlash(f)))
			}
		}
	}
	return out
}

// knownMarketplace is one of Claude Code's marketplaces
// (known_marketplaces.json).
type knownMarketplace struct {
	Source struct {
		Source string `json:"source"`
		Repo   string `json:"repo"`
		URL    string `json:"url"`
	} `json:"source"`
	InstallLocation string `json:"installLocation"`
	LastUpdated     string `json:"lastUpdated"`
}

func (e *Engine) claudeMarketplaces() map[string]knownMarketplace {
	out := map[string]knownMarketplace{}
	b, err := os.ReadFile(filepath.Join(e.home(), ".claude", "plugins", "known_marketplaces.json"))
	if err == nil {
		json.Unmarshal(b, &out)
	}
	return out
}

// claudeMarketplaceNames are Claude Code's marketplaces: those it knows and
// those cloned in its marketplaces folder.
func (e *Engine) claudeMarketplaceNames() []string {
	names := sortedKeys(e.claudeMarketplaces())
	entries, _ := os.ReadDir(filepath.Join(e.home(), ".claude", "plugins", "marketplaces"))
	for _, en := range entries {
		if en.IsDir() && !strings.HasPrefix(en.Name(), ".") && !hasName(names, en.Name()) {
			names = append(names, en.Name())
		}
	}
	sort.Strings(names)
	return names
}

// localMarketplace is the folder Claude Code cloned a marketplace into.
func (e *Engine) localMarketplace(name string) (string, bool) {
	m, ok := e.claudeMarketplaces()[name]
	dir := m.InstallLocation
	if !ok || dir == "" {
		dir = filepath.Join(e.home(), ".claude", "plugins", "marketplaces", name)
	}
	if _, err := os.Stat(filepath.Join(dir, ".claude-plugin", "marketplace.json")); err != nil {
		return "", false
	}
	return dir, true
}

// wellKnownMarketplaces are the marketplaces READMEs name in their install
// lines, known with no Claude Code on this computer: Claude Code's own
// (/plugin install commit-commands@claude-plugins-official, which Claude
// Code knows from the start) and Anthropic's skills (/plugin install
// document-skills@anthropic-agent-skills, after /plugin marketplace add
// anthropics/skills).
var wellKnownMarketplaces = map[string]string{
	"claude-plugins-official": "https://github.com/anthropics/claude-plugins-official.git",
	"anthropic-agent-skills":  "https://github.com/anthropics/skills.git",
}

// resolveMarketplace finds name@marketplace: in Claude Code's marketplaces
// (fetched from the marketplace's own repository, so updates follow it) or
// in one Kyro imported from before. local: only Claude Code's copy is known.
func (e *Engine) resolveMarketplace(l Link) (Link, string, bool, error) {
	name := l.Repo
	known := e.claudeMarketplaces()
	if m, ok := known[name]; ok {
		repo := ""
		switch {
		case m.Source.Repo != "":
			repo = "https://github.com/" + strings.TrimSuffix(m.Source.Repo, ".git") + ".git"
		case m.Source.URL != "":
			if ml, err := parseOne(m.Source.URL, "", ""); err == nil && (ml.Kind == "git" || ml.Kind == "local") {
				repo = ml.Repo
			}
		}
		if repo != "" {
			return Link{Kind: "git", Repo: repo, Pick: l.Pick, Typed: l.Typed}, name, false, nil
		}
		if dir, ok := e.localMarketplace(name); ok {
			return Link{Kind: "local", Repo: dir, Pick: l.Pick, Typed: l.Typed}, name, true, nil
		}
	}
	for _, rec := range e.records(e.o.UserDir) {
		if strings.EqualFold(rec.Marketplace, name) && rec.Kind == "git" {
			return Link{Kind: "git", Repo: rec.Source, Pick: l.Pick, Typed: l.Typed}, name, false, nil
		}
	}
	if repo, ok := wellKnownMarketplaces[strings.ToLower(name)]; ok {
		return Link{Kind: "git", Repo: repo, Pick: l.Pick, Typed: l.Typed}, name, false, nil
	}
	names := e.claudeMarketplaceNames()
	if len(names) == 0 {
		return Link{}, "", false, fail("E1", "Kyro knows no marketplace called %s: give its link (owner/repo or https://…) instead.", name)
	}
	return Link{}, "", false, fail("E1", "Kyro knows no marketplace called %s. It knows: %s.", name, strings.Join(names, ", "))
}

// records are the import records of the bundles in a plugins folder.
func (e *Engine) records(dir string) []Record {
	var out []Record
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".") || !en.IsDir() {
			continue
		}
		if r, ok := ReadRecord(filepath.Join(dir, en.Name())); ok {
			out = append(out, r)
		}
	}
	return out
}

// dirEntryIsDir reports a folder, also one that is a link to a folder (the
// skills CLI links skills into ~/.claude/skills; a junction on Windows),
// as kyro skill find lists it.
func dirEntryIsDir(en os.DirEntry, p string) bool {
	if en.IsDir() {
		return true
	}
	if en.Type()&(os.ModeSymlink|os.ModeIrregular) == 0 {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

// resolveHarness finds harness:name in that app's folders: one of its
// skills, or one of its plugins (Claude Code).
func (e *Engine) resolveHarness(l Link, root string) (Link, string, string, error) {
	id := l.Harness
	if (id == "kyro" || id == "desktop") && !e.otherApp(id) {
		return Link{}, "", "", fail("E5", "There is no other Kyro app's folder on this computer to take %s from.", strings.Join(l.Pick, ""))
	}
	want := ""
	if len(l.Pick) > 0 {
		want = l.Pick[0]
	}
	for _, dir := range e.skillFolders(id, root) {
		entries, _ := os.ReadDir(dir)
		for _, en := range entries {
			p := filepath.Join(dir, en.Name())
			if dirEntryIsDir(en, p) {
				if _, err := os.Stat(filepath.Join(p, "SKILL.md")); err != nil {
					continue
				}
				f := readFound(p, "", "")
				if strings.EqualFold(f.Name, want) || strings.EqualFold(en.Name(), want) {
					return Link{Kind: "local", Repo: p, Typed: l.Typed}, id, sanitiseName(id + "-" + f.Name), nil
				}
			} else if strings.HasSuffix(strings.ToLower(en.Name()), ".md") && strings.EqualFold(strings.TrimSuffix(en.Name(), filepath.Ext(en.Name())), want) {
				return Link{Kind: "local", Repo: dir, File: en.Name(), Pick: []string{want}, Typed: l.Typed}, id, sanitiseName(id + "-" + want), nil
			}
		}
	}
	if id == "claude" {
		for _, p := range e.claudePlugins() {
			if strings.EqualFold(filepath.Base(p), want) || strings.EqualFold(filepath.Base(filepath.Dir(p)), want) {
				return Link{Kind: "local", Repo: p, Typed: l.Typed}, id, sanitiseName("claude-" + want), nil
			}
		}
	}
	return Link{}, "", "", fail("E5", "%s has no skill called %s here (kyro skill find %s lists them).", harnessTitles[id], want, id)
}

// Local is the other apps' skills on this computer (root: a project whose
// own folders count when it is trusted).
func (e *Engine) Local(root string) []Harness {
	var out []Harness
	for _, id := range HarnessIDs {
		if (id == "kyro" || id == "desktop") && !e.otherApp(id) {
			continue
		}
		h := Harness{ID: id, Title: harnessTitles[id], Folders: e.skillFolders(id, root)}
		seen := map[string]bool{}
		for _, dir := range h.Folders {
			src := ext.SkillSource{Dir: dir, Source: "other (" + dir + ")", Below: true}
			for _, sk := range findIn(src) {
				if seen[strings.ToLower(sk.Name)] {
					continue
				}
				seen[strings.ToLower(sk.Name)] = true
				h.Skills = append(h.Skills, Found{Name: sk.Name, Description: sk.Description, Dir: sk.Dir, Flavour: sk.Origin, Compat: sk.Compat, License: sk.License})
			}
		}
		switch id {
		case "pi":
			agent := filepath.Join(e.home(), ".pi", "agent")
			for _, n := range listMD(filepath.Join(agent, "prompts")) {
				h.Commands = append(h.Commands, readDoc(filepath.Join(agent, "prompts"), n, ""))
			}
			for _, n := range listMD(filepath.Join(agent, "agents")) {
				h.Agents = append(h.Agents, readDoc(filepath.Join(agent, "agents"), n, ""))
			}
		case "dsh":
			if len(h.Skills) == 0 {
				h.Note = "No DeepSeek Harness skills on this computer (it may run on another machine): give its skills' git link, or copy their folder here"
			}
		}
		sort.Slice(h.Skills, func(i, j int) bool { return h.Skills[i].Name < h.Skills[j].Name })
		if len(h.Folders) == 0 && h.Note == "" {
			continue
		}
		out = append(out, h)
	}
	return out
}

// findIn reads the skills in one folder (flat <name>.md ones too), with
// Kyro's own reading of them.
func findIn(src ext.SkillSource) []ext.Skill {
	var out []ext.Skill
	for _, sk := range ext.FindSkills("", "", src) {
		if sk.Source == src.Source {
			out = append(out, sk)
		}
	}
	return out
}

func listMD(dir string) []string {
	entries, _ := os.ReadDir(dir)
	var out []string
	for _, en := range entries {
		if !en.IsDir() && strings.HasSuffix(strings.ToLower(en.Name()), ".md") {
			out = append(out, en.Name())
		}
	}
	return out
}

// piSettingsSkills are the skill folders pi's settings.json names (relative
// to ~/.pi/agent; ! and - entries left out).
func piSettingsSkills(agent string) []string {
	b, err := os.ReadFile(filepath.Join(agent, "settings.json"))
	if err != nil {
		return nil
	}
	var m struct {
		Skills []string `json:"skills"`
	}
	json.Unmarshal(b, &m)
	var out []string
	for _, s := range m.Skills {
		s = strings.TrimSpace(strings.TrimPrefix(s, "+"))
		if s == "" || strings.HasPrefix(s, "!") || strings.HasPrefix(s, "-") || strings.ContainsAny(s, "*?") {
			continue
		}
		if rest, ok := strings.CutPrefix(s, "~"); ok {
			home, _ := os.UserHomeDir()
			s = filepath.Join(home, rest)
		}
		if !filepath.IsAbs(s) {
			s = filepath.Join(agent, s)
		}
		out = append(out, filepath.Clean(s))
	}
	return out
}

// piPackages are the folders of the packages pi installed (npm and git).
func piPackages(agent string) []string {
	var out []string
	nm := filepath.Join(agent, "npm", "node_modules")
	entries, _ := os.ReadDir(nm)
	for _, en := range entries {
		if !en.IsDir() {
			continue
		}
		if strings.HasPrefix(en.Name(), "@") {
			inner, _ := os.ReadDir(filepath.Join(nm, en.Name()))
			for _, in := range inner {
				if in.IsDir() {
					out = append(out, filepath.Join(nm, en.Name(), in.Name()))
				}
			}
			continue
		}
		if !strings.HasPrefix(en.Name(), ".") {
			out = append(out, filepath.Join(nm, en.Name()))
		}
	}
	filepath.WalkDir(filepath.Join(agent, "git"), func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && strings.Count(strings.TrimPrefix(p, filepath.Join(agent, "git")), string(filepath.Separator)) > 4 {
			return filepath.SkipDir
		}
		if !d.IsDir() && d.Name() == "package.json" {
			out = append(out, filepath.Dir(p))
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

// ---- link and unlink (other_skills) ---------------------------------------------

// linkFolders are the concrete skills folders a link target means: an app's
// folders, or a folder (a Claude plugin or marketplace expanded to its
// skills/ folders).
func (e *Engine) linkFolders(target string) ([]string, error) {
	t := strings.ToLower(strings.TrimSpace(target))
	if _, ok := harnessTitles[t]; ok {
		dirs := e.skillFolders(t, "")
		if len(dirs) == 0 {
			return nil, fail("E5", "%s has no skills folder on this computer.", harnessTitles[t])
		}
		return dirs, nil
	}
	p, ok := localPath(target, "", e.home())
	if !ok {
		return nil, fail("E5", "There is no folder %s.", target)
	}
	if _, err := os.Stat(filepath.Join(p, ".claude-plugin", "marketplace.json")); err == nil {
		lay, err := detectMarketplace(p, walkNames(p), Layout{})
		if err != nil {
			return nil, err
		}
		var out []string
		for _, en := range lay.Plugins {
			if f, ok := entryFolder(en); ok && f != "" {
				if fi, err := os.Stat(filepath.Join(p, filepath.FromSlash(f), "skills")); err == nil && fi.IsDir() {
					out = append(out, filepath.Join(p, filepath.FromSlash(f), "skills"))
				}
			}
		}
		return out, nil
	}
	if fi, err := os.Stat(filepath.Join(p, "skills")); err == nil && fi.IsDir() {
		if _, err := os.Stat(filepath.Join(p, ".claude-plugin")); err == nil {
			return []string{filepath.Join(p, "skills")}, nil
		}
	}
	return []string{p}, nil
}

// Link uses another app's skills folders in place: they are added to
// other_skills (lowest priority, nothing copied) after one question.
func (e *Engine) Link(target string, a Asker) ([]string, error) {
	s := e.o.Settings
	if s == nil {
		return nil, errors.New("there are no settings to change")
	}
	dirs, err := e.linkFolders(target)
	if err != nil {
		return nil, err
	}
	var add []string
	for _, d := range dirs {
		if !hasPath(s.OtherSkills, d) {
			add = append(add, d)
		}
	}
	if len(add) == 0 {
		return nil, nil
	}
	if a != nil {
		var b strings.Builder
		for _, d := range add {
			n := len(findIn(ext.SkillSource{Dir: d, Source: "other (" + d + ")", Below: true}))
			fmt.Fprintf(&b, "  %s (%d skills)\n", ext.ShortPath(d), n)
		}
		b.WriteString("Kyro reads them in place, below its own skills; they change when the other app changes them.\n")
		ok, err := a.Confirm("Use these skills folders?", b.String(), "Use them", "No")
		if errors.Is(err, ErrNoOneToAsk) {
			return nil, errHeadlessDo("Linking "+target, "link "+target)
		}
		if err != nil || !ok {
			return nil, ErrDeclined
		}
	}
	s.OtherSkills = append(s.OtherSkills, add...)
	if err := s.Save(); err != nil {
		return nil, err
	}
	return add, nil
}

// Unlink stops using the skills folders a target means (an app's, or a
// folder).
func (e *Engine) Unlink(target string) ([]string, error) {
	s := e.o.Settings
	if s == nil {
		return nil, errors.New("there are no settings to change")
	}
	var drop []string
	if dirs, err := e.linkFolders(target); err == nil {
		drop = dirs
	} else if p, ok := localPath(target, "", e.home()); ok {
		drop = []string{p}
	} else {
		drop = []string{target}
	}
	var keep, gone []string
	for _, d := range s.OtherSkills {
		if hasPath(drop, expandHome(d, e.home())) || hasPath(drop, d) {
			gone = append(gone, d)
		} else {
			keep = append(keep, d)
		}
	}
	if len(gone) == 0 {
		return nil, nil
	}
	s.OtherSkills = keep
	if err := s.Save(); err != nil {
		return nil, err
	}
	return gone, nil
}

func expandHome(d, home string) string {
	if rest, ok := strings.CutPrefix(d, "~"); ok && (rest == "" || rest[0] == '/' || rest[0] == '\\') {
		return filepath.Join(home, rest)
	}
	return d
}

// hasPath reports whether list holds p (cleaned; any case on Windows).
func hasPath(list []string, p string) bool {
	for _, x := range list {
		if strings.EqualFold(filepath.Clean(x), filepath.Clean(p)) {
			return true
		}
	}
	return false
}

// claudeCopyDate is when Claude Code last updated its copy of a marketplace.
func (e *Engine) claudeCopyDate(name string) string {
	m := e.claudeMarketplaces()[name]
	if t, err := time.Parse(time.RFC3339, m.LastUpdated); err == nil {
		return t.Format("2 Jan 2006")
	}
	return "an unknown date"
}
