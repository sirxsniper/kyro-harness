package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// kyro plugin: install, list, update, remove, enable and disable plugins.

// confirm asks a yes or no question on the terminal; tests replace it.
var confirm = func(title, detail, yes, no string) (bool, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return false, errors.New("this needs a yes or a no and there is no terminal to ask on: run it again with -y to say yes")
	}
	i, err := tui.Choose(title, detail, []string{yes, no}, nil)
	if errors.Is(err, tui.ErrCancelled) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return i == 0, nil
}

type pluginOpts struct {
	yes, project bool
	root         string // the project folder, for --project
	ref          string // --ref: a branch, tag or commit to add
}

// dir is where the plugins of the chosen scope live.
func (o pluginOpts) dir() string {
	if o.project {
		return config.ProjectPluginsDir(o.root)
	}
	return config.PluginsDir()
}

func pluginUsage() {
	fmt.Print(`Plugins bundle skills, commands, hooks, MCP servers and themes.

Usage:
  kyro plugin add <git URL or folder>   install one (shows what it adds and asks first); a GitHub
                                        tree link, owner/repo or --ref <ref> takes a folder or a ref
  kyro plugin list                      the installed plugins and what each adds
  kyro plugin update [name]             bring one or all up to date
  kyro plugin remove <name>             uninstall one
  kyro plugin enable <name>             turn one on again
  kyro plugin disable <name>            turn one off without removing it

Options:
  --ref <ref> a branch, tag or commit (add)
  --project   use this project's .kyro/plugins instead of yours
  -y, --yes   do not ask before installing, updating or removing

Yours live in ` + ext.ShortPath(config.PluginsDir()) + `, a project's in .kyro/plugins
(used once the folder is trusted). Changes apply from the next start (/reload applies them in a session).
`)
}

func runPlugin(args []string) error {
	var o pluginOpts
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if v, ok := strings.CutPrefix(a, "--ref="); ok {
			o.ref = v
			continue
		}
		switch a {
		case "--ref":
			if i+1 >= len(args) {
				return errors.New("--ref needs a branch, tag or commit")
			}
			i++
			o.ref = args[i]
		case "-y", "--yes":
			o.yes = true
		case "--project":
			o.project = true
		case "-h", "--help":
			rest = append(rest, "help")
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("unknown option %s (kyro plugin help lists them)", a)
			}
			rest = append(rest, a)
		}
	}
	root, err := os.Getwd()
	if err != nil {
		return err
	}
	o.root = root
	if len(rest) == 0 {
		pluginUsage()
		return nil
	}
	sub, rest := rest[0], rest[1:]
	one := func(usage string) (string, error) {
		if len(rest) != 1 {
			return "", errors.New("usage: kyro plugin " + usage)
		}
		return rest[0], nil
	}
	switch sub {
	case "add", "install":
		src, err := one("add <git URL or folder>")
		if err != nil {
			return err
		}
		return pluginAdd(src, o)
	case "list", "ls":
		return pluginList(o)
	case "remove", "rm", "uninstall":
		name, err := one("remove <name>")
		if err != nil {
			return err
		}
		return pluginRemove(name, o)
	case "update", "upgrade":
		if len(rest) > 1 {
			return errors.New("usage: kyro plugin update [name]")
		}
		return pluginUpdate(strings.Join(rest, ""), o)
	case "enable", "disable":
		name, err := one(sub + " <name>")
		if err != nil {
			return err
		}
		return pluginEnable(name, sub == "enable", o)
	case "help":
		pluginUsage()
		return nil
	}
	return fmt.Errorf("unknown plugin command %q (kyro plugin help lists them)", sub)
}

// ---- add ----------------------------------------------------------------------

func pluginAdd(src string, o pluginOpts) error {
	if viaEngine(src, o) {
		return pluginAddLink(src, o)
	}
	kind, location, err := pluginSource(src)
	if err != nil {
		return err
	}
	if kind == "folder" {
		// Check before copying, so a wrong folder is not copied at all.
		if _, err := ext.ReadPlugin(location); err != nil {
			if os.IsNotExist(err) || strings.Contains(err.Error(), "has no plugin.json") {
				return skillimport.NotAPluginAt(src, location)
			}
			return fmt.Errorf("%s is not a plugin: %v", src, err)
		}
	}
	dir := o.dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	stage, err := os.MkdirTemp(dir, ".add-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	rec := pluginRecord{Kind: kind, Source: location}
	skipped := 0
	if kind == "git" {
		tui.Say("dim", "Fetching "+location+" …")
		if err := gitClone(location, stage); err != nil {
			return err
		}
		if out, err := git(stage, "rev-parse", "HEAD"); err == nil {
			rec.Commit = strings.TrimSpace(out)
		}
		if o.project {
			// A clone inside the project's repository would not be committed
			// with it; the record keeps the address for updates.
			os.RemoveAll(filepath.Join(stage, ".git"))
		}
	} else if skipped, err = copyTree(location, stage); err != nil {
		return err
	}
	p, err := ext.ReadPlugin(stage)
	if err != nil {
		if strings.Contains(err.Error(), "has no plugin.json") {
			return skillimport.NotAPluginAt(src, stage)
		}
		return fmt.Errorf("%s is not a plugin: %v", src, err)
	}
	dest := filepath.Join(dir, p.Name)
	if _, err := os.Stat(dest); err == nil {
		return fmt.Errorf("a plugin called %s is already in %s: kyro plugin update %s brings it up to date, or remove it first", p.Name, ext.ShortPath(dest), p.Name)
	}
	p.Dir = dest
	fmt.Print(describePlugin(p, location))
	if skipped > 0 {
		tui.Say("warn", fmt.Sprintf("%d links in the folder are left out; a plugin is copied as plain files.", skipped))
	}
	fmt.Println()
	if !o.yes {
		detail := "It adds instructions only; nothing in it runs by itself."
		if p.RunsPrograms() {
			detail = tui.Warn("Its hooks and MCP servers run programs on this computer with your permissions") + ",\nwhenever Kyro starts or uses a tool. Install it only if you trust where it came from."
		}
		ok, err := confirm("Install the plugin "+p.Name+"?", detail, "Yes, install it", "No")
		if err != nil {
			return err
		}
		if !ok {
			tui.Say("", "Not installed.")
			return nil
		}
	}
	if err := os.Rename(stage, dest); err != nil {
		return err
	}
	os.Chmod(dest, 0o755)
	if err := writeRecord(dest, rec); err != nil {
		return err
	}
	tui.Say("ok", fmt.Sprintf("Installed %s in %s. Kyro loads it when it next starts; /plugins shows it.", p.Name, ext.ShortPath(dest)))
	if s, err := config.Load(); err == nil && s.PluginDisabled(p.Name) {
		tui.Say("warn", "It is turned off in your settings: kyro plugin enable "+p.Name+" turns it on.")
	}
	if o.project && !config.IsTrusted(o.root) {
		tui.Say("dim", "Kyro uses this project's plugins once the folder is trusted.")
	}
	return nil
}

// viaEngine reports whether kyro plugin add takes src through the import
// engine's fetcher: a tree or blob link, a ref (in the link or --ref), the
// owner/repo shorthand, an archive or an npm package. A plain clone URL or
// a folder goes the old way (a clone the plugin updates itself from).
func viaEngine(src string, o pluginOpts) bool {
	if o.ref != "" {
		return true
	}
	if fi, err := os.Stat(src); err == nil && fi.IsDir() {
		return false
	}
	if strings.HasPrefix(src, "file://") || strings.HasPrefix(src, "ssh://") || reSCP.MatchString(src) {
		return false
	}
	l, err := skillimport.ParseLink(src)
	if err != nil {
		return false
	}
	switch l.Kind {
	case "archive", "npm":
		return true
	case "git":
		return l.Path != "" || l.Ref != "" || l.RefPath != "" || l.File != "" || !strings.Contains(src, "://")
	}
	return false
}

// pluginAddLink adds a Kyro plugin through the import engine (sparse fetch,
// refs, tree links): it must be a Kyro plugin, is copied as it is, and keeps
// the old way's rules (its programs run once installed, as they are shown
// and confirmed now).
func pluginAddLink(src string, o pluginOpts) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	e := skillimport.New(skillimport.Options{Settings: s, UserDir: config.PluginsDir(), ProjectDir: config.ProjectPluginsDir, Trusted: config.IsTrusted,
		Out: func(kind, text string) {
			if strings.Contains(text, "\n") {
				sayBlock(text)
				return
			}
			tui.Say(map[string]string{"info": "dim", "ok": "ok", "warn": "warn"}[kind], text)
		}})
	res, err := e.Add(context.Background(), skillimport.Request{Source: src, Ref: o.ref, Root: o.root, Project: o.project, Yes: o.yes, Native: true, UserGave: true}, confirmAsker{})
	switch {
	case errors.Is(err, skillimport.ErrDeclined):
		tui.Say("", "Not installed.")
		return nil
	case err != nil:
		return err
	}
	tui.Say("ok", fmt.Sprintf("Installed %s in %s. Kyro loads it when it next starts; /plugins shows it.", res.Bundle, ext.ShortPath(res.Dir)))
	if o.project && !config.IsTrusted(o.root) {
		tui.Say("dim", "Kyro uses this project's plugins once the folder is trusted.")
	}
	return nil
}

// confirmAsker asks kyro plugin's yes-or-no through confirm.
type confirmAsker struct{}

func (confirmAsker) Confirm(title, detail, yes, no string) (bool, error) {
	return confirm(title, detail, yes, no)
}

func (confirmAsker) Choose(title, detail string, options []string) (int, error) {
	ok, err := confirm(title, detail, options[0], options[len(options)-1])
	if err != nil || !ok {
		return len(options) - 1, err
	}
	return 0, nil
}

func (confirmAsker) ChooseMany(title, detail string, items []skillimport.Item) ([]int, error) {
	return nil, errors.New("pick one: kyro plugin add takes one plugin")
}

// describePlugin shows exactly what a plugin adds.
func describePlugin(p ext.Plugin, from string) string {
	var b strings.Builder
	head := tui.Bold(p.Name)
	if p.Version != "" {
		head += " " + tui.Dim(p.Version)
	}
	fmt.Fprintf(&b, "\n  %s\n", head)
	if p.Description != "" {
		fmt.Fprintf(&b, "  %s\n", p.Description)
	}
	if from != "" {
		fmt.Fprintf(&b, "  %s\n", tui.Dim("from "+from))
	}
	fmt.Fprintf(&b, "  %s\n", tui.Dim("into "+ext.ShortPath(p.Dir)))
	section := func(title string, n int, note string) {
		line := "\n  " + tui.Bold(fmt.Sprintf("%s (%d)", title, n))
		if note != "" {
			line += "  " + tui.Warn(note)
		}
		b.WriteString(line + "\n")
	}
	if len(p.Skills) > 0 {
		section("Skills", len(p.Skills), "")
		for _, sk := range p.Skills {
			fmt.Fprintf(&b, "    %-22s %s\n", sk.Name, tui.Dim(sk.Description))
		}
	}
	if len(p.Commands) > 0 {
		section("Commands", len(p.Commands), "")
		for _, c := range p.Commands {
			fmt.Fprintf(&b, "    %-22s %s\n", "/"+c.Name, tui.Dim(c.Description))
		}
	}
	if hooks := hookLines(p.Hooks); len(hooks) > 0 {
		section("Hooks", len(hooks), "run commands on this computer")
		for _, h := range hooks {
			b.WriteString("    " + strings.ReplaceAll(h, "\n", "\n      ") + "\n")
		}
		b.WriteString("    " + tui.Dim("Each runs through the shell in the project folder, with $"+ext.PluginDirVar+" set to the plugin's folder.") + "\n")
	}
	if len(p.MCPServers) > 0 {
		section("MCP servers", len(p.MCPServers), "run programs or connect to servers")
		resolved := p.Servers()
		for _, name := range sortedKeys(p.MCPServers) {
			s, r := p.MCPServers[name], resolved[name]
			line := name + ": "
			if strings.TrimSpace(s.Command) != "" {
				line += strings.TrimSpace(r.Command + " " + strings.Join(r.Args, " "))
			} else {
				line += r.URL
			}
			if !s.IsEnabled() {
				line += tui.Dim(" (off)")
			}
			b.WriteString("    " + line + "\n")
			if len(s.Env) > 0 {
				var env []string
				for _, k := range sortedKeys(s.Env) {
					env = append(env, k+"="+s.Env[k])
				}
				b.WriteString("      " + tui.Dim("env "+strings.Join(env, " ")) + "\n")
			}
			if len(s.Headers) > 0 {
				b.WriteString("      " + tui.Dim("headers "+strings.Join(sortedKeys(s.Headers), ", ")) + "\n")
			}
		}
	}
	if len(p.Themes) > 0 {
		section("Themes", len(p.Themes), "")
		b.WriteString("    " + strings.Join(themeNames(p), ", ") + "\n")
	}
	if len(p.Skills)+len(p.Commands)+len(p.Themes) == 0 && !p.RunsPrograms() {
		b.WriteString("\n  " + tui.Dim("It adds nothing yet.") + "\n")
	}
	if len(p.Warnings) > 0 {
		b.WriteString("\n")
	}
	for _, w := range p.Warnings {
		b.WriteString("  " + tui.Warn("! ") + w + "\n")
	}
	return b.String()
}

// hookLines describes hooks as "pre_tool run_shell_command: ./guard.sh".
func hookLines(h config.Hooks) []string {
	var out []string
	for _, e := range h.Events() {
		for _, hk := range e.List {
			line := e.Event
			if e.Tool {
				match := hk.Match
				if match == "" || match == "*" {
					match = "every tool"
				}
				line += " " + match
			}
			out = append(out, line+": "+strings.TrimSpace(hk.Command))
		}
	}
	return out
}

func themeNames(p ext.Plugin) []string {
	var out []string
	for _, t := range p.Themes {
		out = append(out, strings.TrimSuffix(filepath.Base(t), ".json"))
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ---- list ---------------------------------------------------------------------

func pluginList(o pluginOpts) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	trusted := config.IsTrusted(o.root)
	var list []ext.Plugin
	if trusted {
		list = ext.FindPlugins(config.PluginsDir(), config.ProjectPluginsDir(o.root), s.PluginsDisabled)
	} else {
		// The project's plugins wait for the folder to be trusted, so they
		// replace none of the user's yet.
		list = append(ext.FindPlugins(config.PluginsDir(), "", s.PluginsDisabled), ext.FindPlugins("", config.ProjectPluginsDir(o.root), s.PluginsDisabled)...)
	}
	if len(list) == 0 {
		tui.Say("", "No plugins installed. kyro plugin add <git URL or folder> installs one.")
		return nil
	}
	tui.Say("title", fmt.Sprintf("%d plugin%s", len(list), map[bool]string{true: "", false: "s"}[len(list) == 1]))
	for _, p := range list {
		// An import's hooks and servers wait for the user's yes.
		p.ProgramsOff = p.Imported() && p.RunsPrograms() && !s.ProgramsOn(p.Bundle())
		fmt.Print(listEntry(p, p.Scope == "project" && !trusted))
	}
	fmt.Println()
	tui.Say("dim", "Changes apply from the next start. kyro plugin help lists the commands.")
	return nil
}

// listEntry shows one plugin for kyro plugin list; waiting means it is a
// project's plugin in a folder that is not trusted yet.
func listEntry(p ext.Plugin, waiting bool) string {
	var b strings.Builder
	dot, state := tui.Accent("●"), "on"
	switch {
	case p.Problem != "":
		dot, state = tui.Warn("✗"), "not loaded"
	case waiting:
		dot, state = tui.Dim("○"), "not loaded until this folder is trusted"
	case p.Replaced:
		dot, state = tui.Dim("○"), "replaced by the project's plugin of the same name"
	case p.Disabled:
		dot, state = tui.Dim("○"), "off"
	}
	head := tui.Bold(p.Name)
	if p.Version != "" {
		head += " " + tui.Dim(p.Version)
	}
	fmt.Fprintf(&b, "\n  %s %s  %s\n", dot, head, tui.Dim(p.Scope+" · "+state))
	if p.Problem != "" {
		fmt.Fprintf(&b, "    %s\n", tui.Warn(p.Problem))
	} else if p.Description != "" {
		fmt.Fprintf(&b, "    %s\n", p.Description)
	}
	fmt.Fprintf(&b, "    %s\n", tui.Dim(ext.ShortPath(p.Dir)+" · "+installedFrom(p.Dir)))
	if p.ProgramsOff {
		fmt.Fprintf(&b, "    %s\n", tui.Warn("hooks and servers off: kyro skill programs on "+p.Bundle()))
	}
	if p.Problem != "" {
		return b.String()
	}
	var parts []string
	var names []string
	for _, sk := range p.Skills {
		names = append(names, sk.Name)
	}
	if len(names) > 0 {
		parts = append(parts, "skills: "+strings.Join(names, ", "))
	}
	names = nil
	for _, c := range p.Commands {
		names = append(names, "/"+c.Name)
	}
	if len(names) > 0 {
		parts = append(parts, "commands: "+strings.Join(names, ", "))
	}
	if n := p.Hooks.Count(); n > 0 {
		var events []string
		for _, l := range hookLines(p.Hooks) {
			events = append(events, strings.SplitN(l, ":", 2)[0])
		}
		parts = append(parts, "hooks: "+strings.Join(events, ", "))
	}
	if len(p.MCPServers) > 0 {
		parts = append(parts, "MCP servers: "+strings.Join(sortedKeys(p.MCPServers), ", "))
	}
	if len(p.Themes) > 0 {
		parts = append(parts, "themes: "+strings.Join(themeNames(p), ", "))
	}
	if len(parts) == 0 {
		parts = []string{"nothing"}
	}
	fmt.Fprintf(&b, "    adds %s\n", strings.Join(parts, " · "))
	for _, w := range p.Warnings {
		fmt.Fprintf(&b, "    %s %s\n", tui.Warn("!"), w)
	}
	return b.String()
}

// installedFrom says where a plugin came from.
func installedFrom(dir string) string {
	if r, ok := readRecord(dir); ok {
		return "from " + r.Source
	}
	if out, err := git(dir, "remote", "get-url", "origin"); err == nil {
		return "from " + strings.TrimSpace(out)
	}
	return "copied in by hand"
}

// ---- remove -------------------------------------------------------------------

// findPlugin finds an installed plugin by its name or its folder's name.
func findPlugin(dir, name string) (ext.Plugin, bool) {
	for _, p := range ext.FindPlugins(dir, "", nil) {
		if strings.EqualFold(p.Name, name) || strings.EqualFold(filepath.Base(p.Dir), name) {
			return p, true
		}
	}
	return ext.Plugin{}, false
}

func pluginRemove(name string, o pluginOpts) error {
	p, ok := findPlugin(o.dir(), name)
	if !ok {
		if !o.project {
			if _, ok := findPlugin(config.ProjectPluginsDir(o.root), name); ok {
				return fmt.Errorf("%s is one of this project's plugins: add --project to remove it", name)
			}
		}
		return fmt.Errorf("no plugin called %s in %s (kyro plugin list shows them)", name, ext.ShortPath(o.dir()))
	}
	if !o.yes {
		ok, err := confirm("Remove the plugin "+p.Name+"?", tui.Dim(ext.ShortPath(p.Dir)+" is deleted."), "Yes, remove it", "No")
		if err != nil {
			return err
		}
		if !ok {
			tui.Say("", "Kept "+p.Name+".")
			return nil
		}
	}
	if p.Imported() {
		// An import: the import engine removes it with its yeses (its
		// programs', its skills' off), so a later install starts clean.
		s, err := config.Load()
		if err != nil {
			return err
		}
		e := newImporterIn(s, filepath.Dir(p.Dir))
		e.SetOut(func(string, string) {})
		if err := e.Remove(p.Bundle(), o.project, o.root, skillimport.YesAsker{}); err != nil {
			return err
		}
		tui.Say("ok", "Removed "+p.Name+". Kyro stops loading it at the next start.")
		return nil
	}
	if err := os.RemoveAll(p.Dir); err != nil {
		return err
	}
	if !o.project {
		if s, err := config.Load(); err == nil && s.SetPluginEnabled(p.Name, true) {
			s.Save() // a later install of the same name starts on
		}
	}
	tui.Say("ok", "Removed "+p.Name+". Kyro stops loading it at the next start.")
	return nil
}

// ---- update -------------------------------------------------------------------

// candidate is a newer version of an installed plugin, not applied yet.
type candidate struct {
	manifest ext.Manifest
	changes  []fileChange
	from     string // e.g. "a1b2c3d → e4f5a6b"
	apply    func() error
	cleanup  func()
}

func pluginUpdate(name string, o pluginOpts) error {
	var list []ext.Plugin
	if name != "" {
		p, ok := findPlugin(o.dir(), name)
		if !ok {
			return fmt.Errorf("no plugin called %s in %s (kyro plugin list shows them)", name, ext.ShortPath(o.dir()))
		}
		list = []ext.Plugin{p}
	} else {
		list = ext.FindPlugins(o.dir(), "", nil)
		if len(list) == 0 {
			tui.Say("", "No plugins to update in "+ext.ShortPath(o.dir())+".")
			return nil
		}
	}
	failed := 0
	for _, p := range list {
		if err := updateOne(p, o); err != nil {
			tui.Say("error", p.Name+": "+err.Error())
			failed++
		}
	}
	if failed > 0 {
		return fmt.Errorf("%d of %d plugins could not be updated", failed, len(list))
	}
	return nil
}

func updateOne(p ext.Plugin, o pluginOpts) error {
	if p.Imported() {
		// An import's record names what it was made from (a Claude plugin,
		// a skills folder…), never a plugin of Kyro's: kyro skill updates it.
		tui.Say("dim", p.Name+" was added with kyro skill add: kyro skill update "+p.Bundle()+" updates it.")
		return nil
	}
	rec, hasRec := readRecord(p.Dir)
	var c *candidate
	var err error
	// Only what kyro plugin add installed is updated: a clone or a folder
	// put there by hand may be someone's own work.
	switch _, gitErr := os.Stat(filepath.Join(p.Dir, ".git")); {
	case hasRec && rec.Kind == "git" && gitErr == nil:
		c, err = pullCandidate(p.Dir, rec)
	case hasRec && rec.Kind == "git":
		c, err = cloneCandidate(p.Dir, rec)
	case hasRec && rec.Kind == "folder":
		c, err = folderCandidate(p.Dir, rec)
	default:
		tui.Say("dim", p.Name+" was put there by hand, not with kyro plugin add, so Kyro does not update it.")
		return nil
	}
	if err != nil {
		return err
	}
	if c == nil {
		tui.Say("ok", p.Name+" is up to date.")
		return nil
	}
	defer c.cleanup()
	if p.Problem == "" && !strings.EqualFold(c.manifest.Name, p.Name) {
		return fmt.Errorf("the new version is called %q: remove %s and add it again", c.manifest.Name, p.Name)
	}
	ok, err := reviewUpdate(p, c, o.yes)
	if err != nil {
		return err
	}
	if !ok {
		tui.Say("", "Kept "+p.Name+" as it was.")
		return nil
	}
	if err := c.apply(); err != nil {
		return err
	}
	msg := "Updated " + p.Name
	if v := versionChange(p.Version, c.manifest.Version); v != "" {
		msg += " " + v
	}
	tui.Say("ok", msg+". Kyro loads the new version at the next start.")
	return nil
}

// pullCandidate fetches the newest commit of a cloned plugin; applying it
// moves the clone there, as git pull would. A clone with changes or commits
// of its own is left alone.
func pullCandidate(dir string, rec pluginRecord) (*candidate, error) {
	if out, err := git(dir, "status", "--porcelain"); err != nil {
		return nil, err
	} else if strings.TrimSpace(out) != "" {
		return nil, fmt.Errorf("it has changes of its own in %s (git status lists them), so Kyro leaves it as it is", ext.ShortPath(dir))
	}
	head, err := git(dir, "rev-parse", "HEAD")
	if err != nil {
		return nil, err
	}
	head = strings.TrimSpace(head)
	if rec.Commit != "" && head != rec.Commit {
		return nil, fmt.Errorf("it is no longer at the commit Kyro installed (git log in %s shows it), so Kyro leaves it as it is", ext.ShortPath(dir))
	}
	if _, err := git(dir, "fetch", "--depth", "1", "--quiet", "origin", "HEAD"); err != nil {
		return nil, err
	}
	next, err := git(dir, "rev-parse", "FETCH_HEAD")
	if err != nil {
		return nil, err
	}
	next = strings.TrimSpace(next)
	if head == next {
		return nil, nil
	}
	changes, err := gitChanges(dir, head, next)
	if err != nil {
		return nil, err
	}
	b, err := git(dir, "show", next+":"+ext.PluginManifest)
	if err != nil {
		return nil, errors.New("the new version has no plugin.json")
	}
	m, _, err := ext.ParseManifest([]byte(b))
	if err != nil {
		return nil, fmt.Errorf("the new version is not a usable plugin: %v", err)
	}
	return &candidate{manifest: m, changes: changes, from: shortHash(head) + " → " + shortHash(next),
		apply: func() error {
			if _, err := git(dir, "reset", "--hard", "--quiet", next); err != nil {
				return err
			}
			rec.Commit = next
			return writeRecord(dir, rec)
		},
		cleanup: func() {}}, nil
}

// cloneCandidate clones a plugin that was installed from git without its
// .git folder (a project's plugin) again and compares the files.
func cloneCandidate(dir string, rec pluginRecord) (*candidate, error) {
	var stage, commit string
	var drop func()
	if rec.Path != "" || rec.Ref != "" {
		// Added from a folder or a ref of the repository: the same again,
		// fetched as the import engine does.
		var err error
		if stage, commit, err = fetchRecord(rec, dir); err != nil {
			return nil, err
		}
		drop = func() { os.RemoveAll(stage) }
	} else {
		var err error
		if stage, err = os.MkdirTemp(filepath.Dir(dir), ".update-"); err != nil {
			return nil, err
		}
		drop = func() { os.RemoveAll(stage) }
		if err := gitClone(rec.Source, stage); err != nil {
			drop()
			return nil, err
		}
		if out, err := git(stage, "rev-parse", "HEAD"); err == nil {
			commit = strings.TrimSpace(out)
		}
	}
	os.RemoveAll(filepath.Join(stage, ".git"))
	changes := diffTrees(dir, stage)
	if len(changes) == 0 {
		drop()
		return nil, nil
	}
	np, err := ext.ReadPlugin(stage)
	if err != nil {
		drop()
		return nil, fmt.Errorf("the new version is not a usable plugin: %v", err)
	}
	return &candidate{manifest: np.Manifest, changes: changes, from: shortHash(rec.Commit) + " → " + shortHash(commit),
		apply: func() error {
			if err := moveInto(stage, dir); err != nil {
				return err
			}
			rec.Commit = commit
			return writeRecord(dir, rec)
		},
		cleanup: drop}, nil
}

// folderCandidate compares a plugin with the folder it was added from.
func folderCandidate(dir string, rec pluginRecord) (*candidate, error) {
	if fi, err := os.Stat(rec.Source); err != nil || !fi.IsDir() {
		return nil, fmt.Errorf("the folder it was added from, %s, is gone", rec.Source)
	}
	np, err := ext.ReadPlugin(rec.Source)
	if err != nil {
		return nil, fmt.Errorf("%s is no longer a plugin: %v", rec.Source, err)
	}
	changes := diffTrees(dir, rec.Source)
	if len(changes) == 0 {
		return nil, nil
	}
	var stage string
	return &candidate{manifest: np.Manifest, changes: changes, from: "from " + rec.Source,
		apply: func() error {
			var err error
			if stage, err = os.MkdirTemp(filepath.Dir(dir), ".update-"); err != nil {
				return err
			}
			if _, err := copyTree(rec.Source, stage); err != nil {
				return err
			}
			if err := moveInto(stage, dir); err != nil {
				return err
			}
			return writeRecord(dir, rec)
		},
		cleanup: func() {
			if stage != "" {
				os.RemoveAll(stage)
			}
		}}, nil
}

// reviewUpdate shows what an update changes and asks again when it changes
// what runs: the hooks, the MCP servers, or files they may run.
func reviewUpdate(p ext.Plugin, c *candidate, yes bool) (bool, error) {
	head := tui.Bold(p.Name)
	if v := versionChange(p.Version, c.manifest.Version); v != "" {
		head += " " + v
	}
	fmt.Printf("\n  %s  %s\n", head, tui.Dim(c.from))
	for i, ch := range c.changes {
		if i == 15 {
			fmt.Printf("    %s\n", tui.Dim(fmt.Sprintf("and %d more files", len(c.changes)-i)))
			break
		}
		fmt.Printf("    %s %s\n", tui.Dim(fmt.Sprintf("%-8s", ch.Kind)), ch.Path)
	}
	hooks := diffHooks(p.Hooks, c.manifest.Hooks)
	servers := diffServers(p.MCPServers, c.manifest.MCPServers)
	if len(hooks) > 0 {
		fmt.Printf("\n  %s  %s\n", tui.Bold("Hooks"), tui.Warn("changed"))
		for _, l := range hooks {
			fmt.Println("    " + strings.ReplaceAll(l, "\n", "\n      "))
		}
	}
	if len(servers) > 0 {
		fmt.Printf("\n  %s  %s\n", tui.Bold("MCP servers"), tui.Warn("changed"))
		for _, l := range servers {
			fmt.Println("    " + l)
		}
	}
	var runs []string
	if c.manifest.Hooks.Count() > 0 || len(c.manifest.MCPServers) > 0 {
		for _, ch := range c.changes {
			if ch.Kind != "removed" && mayRun(ch.Path) {
				runs = append(runs, ch.Path)
			}
		}
	}
	fmt.Println()
	if len(hooks)+len(servers)+len(runs) == 0 || yes {
		return true, nil
	}
	var why []string
	if len(hooks) > 0 {
		why = append(why, "its hooks changed")
	}
	if len(servers) > 0 {
		why = append(why, "its MCP servers changed")
	}
	if len(runs) > 0 {
		why = append(why, "files its hooks or servers may run changed ("+strings.Join(runs, ", ")+")")
	}
	detail := tui.Warn("This update changes what runs on this computer: "+strings.Join(why, "; ")+".") + "\nUpdate only if you trust where it came from."
	return confirm("Update the plugin "+p.Name+"?", detail, "Yes, update it", "No, keep the installed version")
}

// diffHooks lists the hooks added (+) and removed (-).
func diffHooks(old, next config.Hooks) []string {
	count := func(h config.Hooks) map[string]int {
		m := map[string]int{}
		for _, l := range hookLines(h) {
			m[l]++
		}
		return m
	}
	a, b := count(old), count(next)
	var out []string
	for l, n := range b {
		for i := a[l]; i < n; i++ {
			out = append(out, "+ "+l)
		}
	}
	for l, n := range a {
		for i := b[l]; i < n; i++ {
			out = append(out, "- "+l)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][2:] < out[j][2:] || out[i][2:] == out[j][2:] && out[i] < out[j] })
	return out
}

// diffServers lists the MCP servers added (+), changed (~) and removed (-).
func diffServers(old, next map[string]config.MCPServer) []string {
	target := func(s config.MCPServer) string {
		if strings.TrimSpace(s.Command) != "" {
			return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
		}
		return s.URL
	}
	var out []string
	for _, name := range sortedKeys(next) {
		s := next[name]
		o, ok := old[name]
		switch {
		case !ok:
			out = append(out, "+ "+name+": "+target(s))
		default:
			a, _ := json.Marshal(o)
			b, _ := json.Marshal(s)
			if string(a) != string(b) {
				out = append(out, "~ "+name+": "+target(s)+tui.Dim(" (settings changed)"))
			}
		}
	}
	for _, name := range sortedKeys(old) {
		if _, ok := next[name]; !ok {
			out = append(out, "- "+name+": "+target(old[name]))
		}
	}
	return out
}

func versionChange(old, next string) string {
	switch {
	case old == next || next == "":
		return ""
	case old == "":
		return next
	}
	return old + " → " + next
}

func shortHash(h string) string {
	if len(h) > 7 {
		return h[:7]
	}
	if h == "" {
		return "?"
	}
	return h
}

// ---- enable and disable -------------------------------------------------------

func pluginEnable(name string, on bool, o pluginOpts) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	found := ""
	for _, p := range ext.FindPlugins(config.PluginsDir(), config.ProjectPluginsDir(o.root), nil) {
		if strings.EqualFold(p.Name, name) {
			found = p.Name
		}
	}
	if found == "" {
		if !on || !s.PluginDisabled(name) {
			return fmt.Errorf("no plugin called %s here (kyro plugin list shows them)", name)
		}
		found = name // turned off once, since removed by hand
	}
	state := map[bool]string{true: "on", false: "off"}[on]
	if !s.SetPluginEnabled(found, on) {
		tui.Say("", "The plugin "+found+" is already "+state+".")
		return nil
	}
	if err := s.Save(); err != nil {
		return err
	}
	tui.Say("ok", fmt.Sprintf("Plugin %s turned %s; this applies from the next start.", found, state))
	return nil
}
