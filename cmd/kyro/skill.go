package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// skillUsage is kyro skill's help.
const skillUsage = `Skills are instructions the model loads when a task needs one. Add them from a link, or from Claude Code, pi or
DeepSeek Harness on this computer.

Usage:
  kyro skill add <link|folder|harness:name>   install (shows what it adds and asks first)
  kyro skill list [--details]                 every skill: on or off, where it is from
  kyro skill on <name> [--bundle]             turn one on (enable works too)
  kyro skill off <name> [--bundle]            turn one off without removing it (disable works too);
                                              --bundle turns a whole import off (its commands, agents, hooks too)
  kyro skill update [bundle] [--check]        bring imports up to date (shows the changes and asks)
  kyro skill remove <name|bundle>             uninstall
  kyro skill rollback <bundle>                go back to the version before the last update
  kyro skill programs on|off <bundle>         let an import's hooks and MCP servers run, or stop them
  kyro skill find [claude|pi|dsh|agents|codex] skills in other tools on this computer
  kyro skill link <folder|claude|pi|dsh|agents|codex>   use another tool's skills in place (other_skills)
  kyro skill unlink <folder|harness>

Options for add:
  --pick a,b     take only these (skills or plugins of a collection or marketplace)
  --all          take everything without asking which
  --ref <ref>    a branch, tag or commit
  --name <name>  the bundle's name
  --project      this project's .kyro/plugins instead of yours (a trusted folder only)
  --with-programs  turn its hooks and MCP servers on (after you saw them)
  -y, --yes      do not ask

Links: GitHub/GitLab/Codeberg repos and their tree/blob/raw links, owner/repo, git:host/path@ref (pi), github:o/r#sha
(dsh), https .zip/.skill/.tgz, npm:<package>, name@marketplace, a folder, claude:/pi:/dsh:/agents:<name>.
A running session is told at once of a skill turned on or off; its list of skills changes at its next new
conversation (/reload or /skills applies changes at once).
`

// skillOpts are kyro skill's options.
type skillOpts struct {
	pick                                         []string
	all, yes, project, programs, details, bundle bool
	check                                        bool
	ref, name                                    string
}

// runSkill is kyro skill (and kyro skills).
func runSkill(args []string) error {
	var o skillOpts
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func() (string, error) {
			if _, v, ok := strings.Cut(a, "="); ok {
				return v, nil
			}
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s needs a value", a)
			}
			i++
			return args[i], nil
		}
		switch flag, _, _ := strings.Cut(a, "="); flag {
		case "-y", "--yes":
			o.yes = true
		case "--all":
			o.all = true
		case "--project":
			o.project = true
		case "--with-programs":
			o.programs = true
		case "--details":
			o.details = true
		case "--bundle":
			o.bundle = true
		case "--check":
			o.check = true
		case "--pick":
			v, err := val()
			if err != nil {
				return err
			}
			for _, p := range strings.Split(v, ",") {
				if p = strings.TrimSpace(p); p != "" {
					o.pick = append(o.pick, p)
				}
			}
		case "--ref":
			v, err := val()
			if err != nil {
				return err
			}
			o.ref = v
		case "--name":
			v, err := val()
			if err != nil {
				return err
			}
			o.name = v
		case "-h", "--help":
			rest = append(rest, "help")
		default:
			if strings.HasPrefix(a, "-") && len(rest) > 0 && rest[0] != "add" {
				return fmt.Errorf("unknown option %s (kyro skill help lists them)", a)
			}
			if strings.HasPrefix(a, "--") && len(rest) > 0 && rest[0] == "add" {
				return fmt.Errorf("unknown option %s (kyro skill help lists them)", a)
			}
			rest = append(rest, a)
		}
	}
	if len(rest) == 0 || rest[0] == "help" {
		fmt.Print(skillUsage)
		return nil
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	root, _ := os.Getwd()
	e := cliImporter(s)
	ctx := context.Background()
	sub, rest := rest[0], rest[1:]
	one := func(usage string) (string, error) {
		if len(rest) != 1 {
			return "", errors.New("usage: kyro skill " + usage)
		}
		return rest[0], nil
	}
	var a skillimport.Asker = termAsker{}
	if o.yes {
		a = yesSaid{}
	}
	switch sub {
	case "add", "install":
		if len(rest) == 0 {
			return errors.New("usage: kyro skill add <link|folder|harness:name>")
		}
		// An install command pasted with its spaces counts as one source.
		src := strings.Join(rest, " ")
		res, err := e.Add(ctx, skillimport.Request{Source: src, Ref: o.ref, Name: o.name, Root: root, Pick: o.pick, All: o.all,
			Project: o.project, Yes: o.yes, WithPrograms: o.programs, UserGave: true}, termAsker{})
		switch {
		case errors.Is(err, skillimport.ErrDeclined):
			tui.Say("", "Not installed.")
			return nil
		case err != nil:
			return err
		case res.Already:
			return nil
		}
		tui.Say("ok", installedLine(res))
		if o.project && !config.IsTrusted(root) {
			tui.Say("dim", "Kyro uses this project's skills once the folder is trusted.")
		}
		return nil
	case "list", "ls":
		return skillList(s, root, o.details)
	case "on", "off", "enable", "disable":
		name, err := one(sub + " <name> [--bundle]")
		if err != nil {
			return err
		}
		return skillToggle(s, root, name, sub == "on" || sub == "enable", o.bundle)
	case "update", "upgrade":
		if len(rest) > 1 {
			return errors.New("usage: kyro skill update [bundle] [--check]")
		}
		res, err := e.Update(ctx, strings.Join(rest, ""), skillimport.UpdateOptions{Ref: o.ref, Check: o.check, Project: o.project, Yes: o.yes, Root: root}, termAsker{})
		if errors.Is(err, skillimport.ErrDeclined) {
			tui.Say("", "Kept as it was.")
			return nil
		}
		if o.check && err == nil {
			n := 0
			for _, r := range res {
				if !r.Already {
					n++
				}
			}
			if n == 0 {
				tui.Say("ok", "Everything is up to date.")
			}
		}
		return err
	case "remove", "rm", "uninstall":
		name, err := one("remove <name|bundle>")
		if err != nil {
			return err
		}
		if err := e.Remove(name, o.project, root, a); err != nil {
			if errors.Is(err, skillimport.ErrDeclined) {
				tui.Say("", "Kept "+name+".")
				return nil
			}
			return err
		}
		tui.Say("ok", "Removed "+name+". New conversations leave it out; /reload applies it to a running session.")
		return nil
	case "rollback":
		name, err := one("rollback <bundle>")
		if err != nil {
			return err
		}
		if err := e.Rollback(name, o.project, root, a); err != nil {
			if errors.Is(err, skillimport.ErrDeclined) {
				tui.Say("", "Kept "+name+" as it is.")
				return nil
			}
			return err
		}
		tui.Say("ok", "Went back to the version of "+name+" before its last update.")
		return nil
	case "programs":
		if len(rest) != 2 || rest[0] != "on" && rest[0] != "off" {
			return errors.New("usage: kyro skill programs on|off <bundle>")
		}
		on := rest[0] == "on"
		if err := e.SetPrograms(rest[1], on, a); err != nil {
			if errors.Is(err, skillimport.ErrDeclined) {
				tui.Say("", "Its programs stay off.")
				return nil
			}
			return err
		}
		if on {
			tui.Say("ok", "The hooks and MCP servers of "+rest[1]+" may run now; they start at the next start or /reload.")
		} else {
			tui.Say("ok", "The hooks and MCP servers of "+rest[1]+" are off; a running session stops them at /reload.")
		}
		return nil
	case "find":
		if len(rest) > 1 {
			return errors.New("usage: kyro skill find [claude|pi|dsh|agents|codex]")
		}
		return skillFind(e, s, root, strings.Join(rest, ""))
	case "link":
		target, err := one("link <folder|claude|pi|dsh|agents|codex>")
		if err != nil {
			return err
		}
		added, err := e.Link(target, a)
		if errors.Is(err, skillimport.ErrDeclined) {
			tui.Say("", "Not linked.")
			return nil
		}
		if err != nil {
			return err
		}
		if len(added) == 0 {
			tui.Say("ok", "Kyro already reads "+target+"'s skills.")
			return nil
		}
		for _, d := range added {
			tui.Say("ok", "Kyro reads the skills in "+ext.ShortPath(d)+" (below its own).")
		}
		tui.Say("dim", "New conversations list them; /reload applies it to a running session.")
		return nil
	case "unlink":
		target, err := one("unlink <folder|harness>")
		if err != nil {
			return err
		}
		gone, err := e.Unlink(target)
		if err != nil {
			return err
		}
		if len(gone) == 0 {
			tui.Say("", "Kyro does not read "+target+"'s skills.")
			return nil
		}
		for _, d := range gone {
			tui.Say("ok", "Kyro no longer reads "+ext.ShortPath(d)+".")
		}
		return nil
	}
	return fmt.Errorf("unknown skill command %q (kyro skill help lists them)", sub)
}

// installedLine says what an install did, for the terminal.
func installedLine(res skillimport.Result) string {
	var names []string
	for _, r := range append([]skillimport.Result{res}, res.More...) {
		names = append(names, r.Bundle)
	}
	line := "Installed " + strings.Join(names, ", ") + ". New conversations list it; a running session can load it now."
	off := res.Bundle
	if len(res.Skills) == 1 {
		off = res.Skills[0]
	}
	if len(res.More) == 0 && len(res.Added) > 0 {
		line = "Added " + strings.Join(res.Added, ", ") + " to the bundle " + res.Bundle + ". New conversations list it; a running session can load it now."
		off = res.Added[0]
		if len(res.Added) > 1 {
			off = "<name>" // one of the skills added
		}
	}
	if len(res.More) == 0 {
		line += " Turn it off with kyro skill off " + off + "."
	}
	if res.Hooks > 0 || len(res.Servers) > 0 {
		if res.ProgramsOn {
			line += " Its hooks and MCP servers are on."
		} else {
			line += " Its hooks and MCP servers are off: kyro skill programs on " + res.Bundle + " turns them on."
		}
	}
	return line
}

// newImporter is the import engine for this app's settings: imports go to
// config.ImportsDir (Kyro Code's plugins folder; Kyro Desktop's own or, when
// it shares, Kyro Code's). It says nothing by itself; the screens that use
// it set where its progress goes (SetOut).
func newImporter(s *config.Settings) *skillimport.Engine {
	return newImporterIn(s, config.ImportsDir(s))
}

// newImporterIn is the import engine for the plugins folder dir: this
// app's own (config.PluginsDir) or, for Kyro Desktop when it shares, Kyro
// Code's (config.ImportsDir).
func newImporterIn(s *config.Settings, dir string) *skillimport.Engine {
	home, _ := os.UserHomeDir()
	o := skillimport.Options{
		Settings: s, UserDir: dir, ProjectDir: config.ProjectPluginsDir, Trusted: config.IsTrusted,
		Home: home, Git: "git", HTTP: http.DefaultClient,
	}
	own, shared := config.PluginsDir(), config.SharedPluginsDir(s)
	switch {
	case filepath.Clean(own) != filepath.Clean(dir):
		o.Others = []string{own} // Kyro Desktop's own plugins: a shared import's name must not clash with one
		o.Shared = true          // Kyro Code's folder: its plugin.json files are Kyro Code's
	case shared != "":
		o.Others = []string{shared} // Kyro Desktop's own folder: nor with a shared one
	}
	other, otherID := product.KyroDesktop, "desktop"
	if product.Get().ID == product.KyroDesktop.ID {
		other, otherID = product.KyroCode, "kyro"
	}
	if d, ok := product.HomeOf(other); ok {
		if fi, err := os.Stat(d); err == nil && fi.IsDir() && filepath.Clean(d) != filepath.Clean(config.Dir()) {
			o.OtherHome, o.OtherID = d, otherID
		}
	}
	return skillimport.New(o)
}

// cliImporter is the engine for kyro skill: its progress goes to the
// terminal.
func cliImporter(s *config.Settings) *skillimport.Engine {
	e := newImporter(s)
	e.SetOut(func(kind, text string) {
		if kind == "info" && strings.Contains(text, "\n") {
			sayBlock(text)
			return
		}
		tui.Say(map[string]string{"info": "dim"}[kind]+map[string]string{"ok": "ok", "warn": "warn"}[kind], text)
	})
	return e
}

// sayBlock prints a preview, indented.
func sayBlock(text string) {
	fmt.Println()
	for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
		fmt.Println("  " + l)
	}
	fmt.Println()
}

// skillInstaller is what the skill tool installs with.
func skillInstaller(e *skillimport.Engine) ext.Installer {
	if e == nil {
		return nil
	}
	return e
}

// ---- the terminal's questions ------------------------------------------------------

// skillChoose asks one of kyro skill's questions on the terminal; tests
// replace it.
var skillChoose = func(title, detail string, options []string) (int, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return -1, skillimport.ErrNoOneToAsk
	}
	i, err := tui.Choose(title, detail, options, nil)
	if errors.Is(err, tui.ErrCancelled) {
		return len(options) - 1, nil
	}
	return i, err
}

// readLine reads the numbers typed for a pick list; tests replace it.
var readLine = func(prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", skillimport.ErrNoOneToAsk
	}
	fmt.Print("  " + prompt + " ")
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err != nil && line == "" {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

// yesSaid answers kyro skill's questions yes (-y) and prints what it said
// yes to: the hooks and MCP servers programs on lets run, what a remove
// deletes, the folders link reads.
type yesSaid struct{}

func (yesSaid) Confirm(title, detail, yes, no string) (bool, error) {
	sayYes(title, detail, yes)
	return true, nil
}

func (yesSaid) Choose(title, detail string, options []string) (int, error) {
	sayYes(title, detail, options[0])
	return 0, nil
}

func (yesSaid) ChooseMany(title, detail string, items []skillimport.Item) ([]int, error) {
	return skillimport.YesAsker{}.ChooseMany(title, detail, items)
}

// sayYes prints a question -y answered and the answer.
func sayYes(title, detail, answer string) {
	tui.Say("title", title)
	if strings.TrimSpace(detail) != "" {
		sayBlock(detail)
	}
	tui.Say("dim", "-y: "+answer+".")
}

// termAsker asks on the terminal: a pick list is a numbered list and the
// numbers typed.
type termAsker struct{}

func (termAsker) Confirm(title, detail, yes, no string) (bool, error) {
	i, err := skillChoose(title, detail, []string{yes, no})
	return err == nil && i == 0, err
}

func (termAsker) Choose(title, detail string, options []string) (int, error) {
	return skillChoose(title, detail, options)
}

func (termAsker) ChooseMany(title, detail string, items []skillimport.Item) ([]int, error) {
	fmt.Println()
	tui.Say("title", title)
	for i, it := range items {
		line := fmt.Sprintf("%3d  %s", i+1, it.Label)
		if it.Detail != "" {
			line += "  " + tui.Dim(it.Detail)
		}
		fmt.Println("  " + line)
	}
	fmt.Println()
	ans, err := readLine("Type the numbers to install, for example 1 3 5:")
	if err != nil {
		return nil, err
	}
	var out []int
	for _, w := range strings.FieldsFunc(ans, func(r rune) bool { return r == ' ' || r == ',' }) {
		if n, err := strconv.Atoi(w); err == nil && n >= 1 && n <= len(items) {
			out = append(out, n-1)
		}
	}
	return out, nil
}

// ---- list, on and off ---------------------------------------------------------------

// skillSet is every skill Kyro would load here, with the plugins.
type skillSet struct {
	skills  []ext.Skill
	plugins []ext.Plugin
}

// loadedSkills reads the skills as a session here would (no MCP server,
// no hook), the off ones marked.
func loadedSkills(s *config.Settings, root string) skillSet {
	trusted := config.IsTrusted(root)
	projPlugins, projSkills := "", ""
	if trusted {
		projPlugins, projSkills = config.ProjectPluginsDir(root), filepath.Join(root, ".kyro", "skills")
	}
	var ps ext.Plugins
	ps.LoadWith(ext.LoadOptions{UserDir: config.PluginsDir(), ProjectDir: projPlugins, Shared: config.SharedPluginsDir(s), Disabled: s.PluginsDisabled, ProgramsOn: s.ProgramsOn, ProgramsFor: s.ProgramsOnFor})
	srcs := ps.SkillSources()
	if trusted {
		srcs = append([]ext.SkillSource{{Dir: filepath.Join(root, ".agents", "skills"), Source: "project (.agents)"}}, srcs...)
	}
	srcs = append(ext.OtherSkillSources(s.OtherSkills), srcs...)
	var sk ext.Skills
	sk.Load(config.SkillsDir(), projSkills, srcs...)
	sk.SetDisabled(s.SkillsDisabled)
	return skillSet{skills: sk.List(), plugins: ps.List()}
}

func skillList(s *config.Settings, root string, details bool) error {
	set := loadedSkills(s, root)
	type row struct{ state, name, where, desc, dir string }
	var rows []row
	for _, sk := range set.skills {
		state := "on"
		switch {
		case sk.Off:
			state = "off"
		case sk.UserOnly:
			state = "user-only"
		}
		rows = append(rows, row{state, sk.Name, skillWhere(sk), sk.Description, sk.Dir})
	}
	// The skills of a bundle turned off are not loaded: listed as off.
	for _, p := range set.plugins {
		if !p.Disabled {
			continue
		}
		for _, sk := range p.Skills {
			rows = append(rows, row{"off", sk.Name, "plugin " + p.Name + " (turned off: kyro skill on " + p.Name + " --bundle)", sk.Description, sk.Dir})
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].name < rows[j].name })
	if len(rows) == 0 {
		tui.Say("", "No skills. kyro skill add <link> installs some.")
		return nil
	}
	for _, r := range rows {
		fmt.Printf("%-9s %-24s %s\n", r.state, r.name, tui.Dim(r.where))
		if details {
			if r.desc != "" {
				fmt.Printf("%-9s %s\n", "", r.desc)
			}
			if r.dir != "" && !strings.HasPrefix(r.dir, "builtin") {
				fmt.Printf("%-9s %s\n", "", tui.Dim(ext.ShortPath(r.dir)))
			}
		}
	}
	if details {
		for _, p := range set.plugins {
			if p.Imported() {
				state := "programs on"
				if p.ProgramsOff {
					state = "programs off: kyro skill programs on " + p.Bundle()
				}
				if !p.RunsPrograms() {
					state = "instructions only"
				}
				fmt.Printf("\n%s  %s\n  %s\n", tui.Bold(p.Name), tui.Dim(p.Import.Format+" · "+state), tui.Dim(ext.ShortPath(filepath.Join(p.Dir, skillimport.ImportDir, "report.txt"))))
			}
		}
	}
	return nil
}

// skillWhere says where a skill is from, for kyro skill list.
func skillWhere(sk ext.Skill) string {
	where := sk.Source
	if sk.From != "" {
		from := strings.TrimSuffix(strings.TrimPrefix(sk.From, "https://"), ".git")
		from = strings.TrimPrefix(from, "github.com/")
		if r, ok := skillimport.ReadRecord(filepath.Dir(filepath.Dir(sk.Dir))); ok && len(r.Commit) >= 7 && !strings.Contains(r.Commit, ":") && !strings.Contains(r.Commit, "-") {
			from += "@" + r.Commit[:7]
		}
		where += " · from " + from
	}
	return where
}

// skillToggle turns a skill (or, when it is only a bundle's name or with
// --bundle, a bundle) on or off: a skill of that name wins (§3.12).
func skillToggle(s *config.Settings, root, name string, on, bundle bool) error {
	set := loadedSkills(s, root)
	state := map[bool]string{true: "on", false: "off"}[on]
	var skill *ext.Skill
	for i, sk := range set.skills {
		if strings.EqualFold(sk.Name, name) {
			skill = &set.skills[i]
		}
	}
	var plugin *ext.Plugin
	for i, p := range set.plugins {
		if strings.EqualFold(p.Name, name) {
			plugin = &set.plugins[i]
		}
	}
	if bundle || skill == nil && plugin != nil {
		if plugin == nil {
			return fmt.Errorf("no import called %s (kyro skill list shows them)", name)
		}
		if !s.SetPluginEnabled(plugin.Name, on) {
			tui.Say("", "The bundle "+plugin.Name+" is already "+state+".")
			return nil
		}
		if err := s.Save(); err != nil {
			return err
		}
		line := fmt.Sprintf("Turned the bundle %s %s (its skills, commands and agents). New conversations use the change; /reload or /skills applies it at once.", plugin.Name, state)
		if !on && plugin.RunsPrograms() && !plugin.ProgramsOff {
			line += " Its hooks and servers stop at /reload."
		}
		tui.Say("ok", line)
		return nil
	}
	if skill == nil {
		var names []string
		for _, sk := range set.skills {
			names = append(names, sk.Name)
		}
		for _, p := range set.plugins {
			names = append(names, p.Name)
		}
		msg := "no skill or import called " + name
		if close := closest(name, names); len(close) > 0 {
			msg += " (did you mean " + strings.Join(close, ", ") + "?)"
		}
		return errors.New(msg)
	}
	if !s.SetSkillEnabled(skill.Name, on) {
		tui.Say("", "The skill "+skill.Name+" is already "+state+".")
		return nil
	}
	if err := s.Save(); err != nil {
		return err
	}
	now := "can load it now"
	if !on {
		now = "no longer loads it"
	}
	tui.Say("ok", fmt.Sprintf("Turned %s %s. A running session is told at once and %s; its list of skills changes at its next new conversation (/reload or /skills applies it at once).", skill.Name, state, now))
	return nil
}

// closest are the names most like name (a shared start, or one inside the
// other).
func closest(name string, names []string) []string {
	name = strings.ToLower(name)
	var out []string
	seen := map[string]bool{}
	for _, n := range names {
		l := strings.ToLower(n)
		if seen[l] {
			continue
		}
		short := min(3, len(name), len(l))
		if strings.Contains(l, name) || strings.Contains(name, l) || short > 0 && l[:short] == name[:short] {
			seen[l] = true
			out = append(out, n)
		}
	}
	sort.Strings(out)
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// skillFind lists other apps' skills on this computer.
func skillFind(e *skillimport.Engine, s *config.Settings, root, only string) error {
	loaded := map[string]bool{}
	for _, sk := range loadedSkills(s, root).skills {
		loaded[strings.ToLower(sk.Name)] = true
	}
	shown, id := 0, "pi"
	for _, h := range e.Local(root) {
		if only != "" && h.ID != only {
			continue
		}
		shown++
		if shown == 1 || only != "" {
			id = h.ID
		}
		tui.Say("title", fmt.Sprintf("%s (%s)", h.Title, h.ID))
		for _, d := range h.Folders {
			tui.Say("dim", ext.ShortPath(d))
		}
		if h.Note != "" {
			tui.Say("", h.Note+".")
		}
		for _, sk := range h.Skills {
			line := fmt.Sprintf("%-24s %s", sk.Name, tui.Dim(cutWords(sk.Description, 90)))
			if loaded[strings.ToLower(sk.Name)] {
				line += "  " + tui.Accent("already on")
			}
			fmt.Println("    " + line)
		}
		for _, c := range h.Commands {
			fmt.Printf("    %-24s %s\n", "/"+c.Name, tui.Dim("prompt: "+cutWords(c.Description, 80)))
		}
		for _, a := range h.Agents {
			fmt.Printf("    %-24s %s\n", a.Name, tui.Dim("agent: "+cutWords(a.Description, 80)))
		}
	}
	if shown == 0 {
		tui.Say("", "No other tool's skills found on this computer.")
		return nil
	}
	fmt.Println()
	tui.Say("dim", "kyro skill add "+id+":<name> copies one in; kyro skill link "+id+" uses that tool's folders in place.")
	return nil
}

func cutWords(s string, n int) string {
	if len(s) <= n {
		return s
	}
	i := n
	for i > 0 && s[i]&0xC0 == 0x80 {
		i--
	}
	return s[:i] + "…"
}
