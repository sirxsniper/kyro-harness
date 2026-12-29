package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/tui"
)

// kyro mcp: add, list, remove and try MCP servers (mcplogin.go signs in).

// choose asks a question with several answers; tests replace it. The last
// answer is the one for "cancel".
var choose = func(title, detail string, options []string) (int, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return 0, errors.New("this needs an answer and there is no terminal to ask on: run it again with -y to save it as it is")
	}
	i, err := tui.Choose(title, detail, options, nil)
	if errors.Is(err, tui.ErrCancelled) {
		return len(options) - 1, nil
	}
	return i, err
}

type mcpOpts struct {
	yes, project bool
	root         string // the project folder
}

// file is where the servers of the chosen scope are saved, to show it.
func (o mcpOpts) file() string {
	if o.project {
		return ".kyro/settings.json of this project"
	}
	return ext.ShortPath(config.SettingsPath())
}

func mcpUsage() {
	fmt.Print(`MCP servers give the model more tools.

Usage:
  kyro mcp add <name> -- <command> [args]   add one that runs on this computer
  kyro mcp add <name> --url <address>       add one that is reached over HTTP
  kyro mcp list                             the servers and where each is set
  kyro mcp remove <name>                    take one out
  kyro mcp doctor [name]                    start one or all, list the tools, show why one fails
  kyro mcp login <name>                     sign in, in your browser, to one that asks for it
  kyro mcp logout <name>                    forget that sign-in

Options (before the --):
  --env NAME=value      a variable for the command; may be given again
  --header NAME=value   a header for the address; may be given again
  --client-id <id>      the id to sign in with, for an address that does not give one out
  --project             use this project's .kyro/settings.json instead of your settings
  -y, --yes             do not ask before saving or removing

Keep a key out of the file: write ${NAME} for it, in single quotes, and set NAME
in your environment. In a running Kyro Code /reload loads a change and /mcp turns
servers on and off.

  kyro mcp add context7 -- npx -y @upstash/context7-mcp
  kyro mcp add shop --env 'SHOP_KEY=${SHOP_KEY}' -- node shop-server.js
  kyro mcp add github --url https://api.githubcopilot.com/mcp/ --header 'Authorization=Bearer ${GITHUB_TOKEN}'
`)
}

// mcpArgs is a kyro mcp command line, read.
type mcpArgs struct {
	mcpOpts
	words   []string // the command, the name and anything after it
	env     []string
	headers []string
	url     string
	client  string   // --client-id
	command []string // what follows --
	dashes  bool     // there was a --
}

func parseMCPArgs(args []string) (mcpArgs, error) {
	var p mcpArgs
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			p.command, p.dashes = args[i+1:], true
			break
		}
		name, value, given := a, "", false
		if strings.HasPrefix(a, "--") {
			name, value, given = strings.Cut(a, "=")
		}
		switch name {
		case "--url", "--header", "--env", "--client-id":
			if !given {
				if i+1 >= len(args) || args[i+1] == "--" {
					return p, fmt.Errorf("%s needs a value", name)
				}
				i++
				value = args[i]
			}
			switch name {
			case "--url":
				if p.url != "" {
					return p, errors.New("--url was given twice")
				}
				p.url = value
			case "--client-id":
				if p.client = strings.TrimSpace(value); p.client == "" {
					return p, errors.New("--client-id needs a value")
				}
			case "--header":
				p.headers = append(p.headers, value)
			default:
				p.env = append(p.env, value)
			}
			continue
		}
		switch a {
		case "-y", "--yes":
			p.yes = true
		case "--project":
			p.project = true
		case "-h", "--help":
			p.words = []string{"help"}
			return p, nil
		default:
			if strings.HasPrefix(a, "-") {
				if len(p.words) > 2 { // kyro mcp add x npx -y thing
					return p, errDashes(p.words)
				}
				return p, fmt.Errorf("unknown option %s (kyro mcp help lists them)", ext.PlainLine(a))
			}
			p.words = append(p.words, a)
		}
	}
	return p, nil
}

// errDashes is for a server's command given without the -- before it.
func errDashes(words []string) error {
	return fmt.Errorf("the server's command goes after two dashes: kyro mcp add %s -- %s ...", ext.PlainLine(words[1]), ext.PlainLine(words[2]))
}

func runMCP(args []string) error {
	p, err := parseMCPArgs(args)
	if err != nil {
		return err
	}
	if p.root, err = os.Getwd(); err != nil {
		return err
	}
	if len(p.words) == 0 {
		mcpUsage()
		return nil
	}
	sub, rest := p.words[0], p.words[1:]
	if sub != "add" && (p.dashes || p.url+p.client != "" || len(p.env)+len(p.headers) > 0) {
		return errors.New("--url, --env, --header, --client-id and a command after -- are for kyro mcp add")
	}
	one := func(usage string) (string, error) {
		if len(rest) != 1 {
			return "", errors.New("usage: kyro mcp " + usage)
		}
		return rest[0], nil
	}
	switch sub {
	case "add":
		if len(rest) > 1 && !p.dashes && p.url == "" {
			return errDashes(p.words)
		}
		name, err := one("add <name> -- <command>, or kyro mcp add <name> --url <address>")
		if err != nil {
			return err
		}
		return mcpAdd(name, p)
	case "list", "ls":
		if len(rest) > 0 {
			return errors.New("usage: kyro mcp list")
		}
		return mcpList(p.mcpOpts)
	case "remove", "rm":
		name, err := one("remove <name>")
		if err != nil {
			return err
		}
		return mcpRemove(name, p.mcpOpts)
	case "doctor", "test":
		if len(rest) > 1 {
			return errors.New("usage: kyro mcp doctor [name]")
		}
		return mcpDoctor(strings.Join(rest, ""), p.mcpOpts)
	case "login":
		name, err := one("login <name>")
		if err != nil {
			return err
		}
		return mcpLogin(name, p.mcpOpts)
	case "logout":
		name, err := one("logout <name>")
		if err != nil {
			return err
		}
		return mcpLogout(name)
	case "help":
		mcpUsage()
		return nil
	}
	return fmt.Errorf("unknown mcp command %q (kyro mcp help lists them)", sub)
}

// ---- add ----------------------------------------------------------------------

var (
	reServerName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	reHeaderName = regexp.MustCompile(`^[A-Za-z0-9!#$%&'*+.^_|~-]+$`)
)

// serverFrom makes a server's settings from the command line.
func serverFrom(p mcpArgs) (s config.MCPServer, err error) {
	switch {
	case p.url != "" && p.dashes:
		return s, errors.New("give a command after -- or an address with --url, not both")
	case p.url != "":
		if len(p.env) > 0 {
			return s, errors.New("--env goes with a command; a server with an address takes --header")
		}
		if s.URL, err = serverAddress(p.url); err != nil {
			return s, err
		}
		s.ClientID = p.client
	case p.dashes && len(p.command) > 0 && strings.TrimSpace(p.command[0]) != "":
		if len(p.headers) > 0 {
			return s, errors.New("--header goes with --url; a command takes --env")
		}
		if p.client != "" {
			return s, errors.New("--client-id goes with --url: a command signs in by itself")
		}
		s.Command, s.Args = p.command[0], p.command[1:]
	default:
		return s, errors.New("say what to run or where it is: kyro mcp add <name> -- <command>, or kyro mcp add <name> --url <address>")
	}
	for _, e := range p.env {
		k, v, ok := strings.Cut(e, "=")
		if k = strings.TrimSpace(k); !ok || k == "" || strings.ContainsFunc(k, func(r rune) bool { return r <= ' ' }) {
			return s, errors.New("--env needs NAME=value")
		}
		if s.Env == nil {
			s.Env = map[string]string{}
		}
		s.Env[k] = v
	}
	for _, h := range p.headers {
		i := strings.IndexAny(h, "=:") // "Name: value" is how headers are often written
		if i < 0 || !reHeaderName.MatchString(strings.TrimSpace(h[:i])) {
			return s, errors.New("--header needs NAME=value")
		}
		v := strings.TrimSpace(h[i+1:])
		if strings.ContainsAny(v, "\r\n") {
			return s, errors.New("a header's value is one line")
		}
		if s.Headers == nil {
			s.Headers = map[string]string{}
		}
		s.Headers[strings.TrimSpace(h[:i])] = v
	}
	return s, nil
}

func serverAddress(s string) (string, error) {
	s = strings.TrimSpace(s)
	if strings.Contains(s, "${") {
		return s, nil // known only when it is used
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("--url needs a full address, such as https://docs.example.com/mcp")
	}
	return s, nil
}

// nearHost reports whether an address is on this computer or this network,
// where plain http is usual.
func nearHost(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	h := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
	}
	return h == "localhost" || strings.HasSuffix(h, ".localhost") || !strings.Contains(h, ".")
}

// refName is the environment variable to keep a secret in: an environment
// value's own name, github's Authorization header as GITHUB_TOKEN.
func refName(server, header string) string {
	n := server + "_" + header
	if strings.EqualFold(header, "authorization") {
		n = server + "_token"
	}
	n = strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, strings.ToUpper(n))
	if n[0] >= '0' && n[0] <= '9' {
		n = "MCP_" + n
	}
	return n
}

// withReferences is a server's settings with ${NAME} in the place of each
// secret written out in its environment and headers, and the names used.
func withReferences(name string, s config.MCPServer) (config.MCPServer, []string) {
	var names []string
	swap := func(m map[string]string, ref func(k string) string) map[string]string {
		if m == nil {
			return nil
		}
		out := map[string]string{}
		for _, k := range sortedKeys(m) {
			out[k] = m[k]
			if ext.IsSecret(k, m[k]) {
				n := ref(k)
				names = append(names, n)
				out[k] = ext.ReplaceSecret(k, m[k], "${"+n+"}")
			}
		}
		return out
	}
	s.Env = swap(s.Env, func(k string) string {
		if n := "${" + k + "}"; slices.Equal(ext.VarsIn(n), []string{k}) {
			return k
		}
		return refName(name, k)
	})
	s.Headers = swap(s.Headers, func(k string) string { return refName(name, k) })
	return s, names
}

// serverJSON is a server's settings as they are saved, its secrets masked.
func serverJSON(name string, s config.MCPServer) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("  ", "  ")
	e.Encode(ext.MaskServer(s))
	return "  \"" + name + "\": " + strings.TrimSpace(b.String()) + "\n"
}

func mcpAdd(name string, p mcpArgs) error {
	if !reServerName.MatchString(name) {
		return errors.New("a server's name is letters, digits, dots, dashes and underscores, 64 at most")
	}
	server, err := serverFrom(p)
	if err != nil {
		return err
	}
	s, err := config.Load()
	if err != nil {
		return err
	}
	_, inProject, perr := config.ProjectMCPServer(p.root, name)
	if p.project {
		if samePathName(filepath.Join(p.root, ".kyro"), config.Dir()) {
			return errors.New("this folder's .kyro is Kyro's own: leave out --project to add the server to your settings")
		}
		if perr != nil {
			return perr
		}
	}
	_, mine := s.MCPServers[name]
	if exists := map[bool]bool{true: len(inProject) > 0, false: mine}[p.project]; exists {
		return fmt.Errorf("there is already an MCP server called %s in %s: remove it first (kyro mcp remove %s%s)", name, p.file(), name, map[bool]string{true: " --project"}[p.project])
	}

	fmt.Printf("\n%s\n", serverJSON(name, server))
	if p.url != "" && strings.HasPrefix(strings.ToLower(server.URL), "http://") && !nearHost(server.URL) {
		tui.Say("warn", "The address is http, not https: others on the way can read what is sent, keys too.")
	}
	if ext.SecretInTarget(server) {
		tui.Say("warn", "What looks like a key is written in "+map[bool]string{true: "the address", false: "the command"}[p.url != ""]+" and saved with it. Write ${NAME} for it instead, and set NAME in your environment.")
	}
	switch {
	case p.project && mine:
		tui.Say("warn", "Your own settings have a server called "+name+" too: that one is used, not this.")
	case !p.project && len(inProject) > 0:
		tui.Say("dim", "This project has a server called "+name+" too: yours is used in its place.")
	}
	where := "Save it in " + p.file() + "."
	runs := "Kyro runs this command on this computer with your permissions whenever it starts."
	if p.url != "" {
		runs = "Kyro connects to this address whenever it starts, and its tools can send there what the model gives them."
	}
	runs = tui.Warn(runs) + "\n" + tui.Dim(where)
	safe, refs := withReferences(name, server)
	switch {
	case p.yes:
		if len(refs) > 0 {
			t := "A key is saved in the file as it is."
			if p.project {
				t = "A key is saved in the project's file as it is: everyone who gets the project can read it."
			}
			tui.Say("warn", t+" ${"+refs[0]+"} in its place would keep it out.")
		}
	case len(refs) > 0:
		detail := runs + "\nA key is written out in it. " + tui.Dim("Kyro can save ${"+strings.Join(refs, "}, ${")+"} in its place and read it from your environment.")
		asIs := "Yes, with the key in the file"
		if p.project {
			asIs += " (everyone who gets the project can read it)"
		}
		i, err := choose("Add the MCP server "+name+"?", detail, []string{"Yes, with ${" + strings.Join(refs, "}, ${") + "} in the key's place", asIs, "No"})
		if err != nil {
			return err
		}
		switch i {
		case 0:
			server = safe
			fmt.Printf("%s\n", serverJSON(name, server))
		case 1:
		default:
			tui.Say("", "Not added.")
			return nil
		}
	default:
		ok, err := confirm("Add the MCP server "+name+"?", runs, "Yes, add it", "No")
		if err != nil {
			return err
		}
		if !ok {
			tui.Say("", "Not added.")
			return nil
		}
	}

	if p.project {
		err = config.AddProjectMCPServer(p.root, name, server)
	} else {
		err = s.EditMCPServers(func(all map[string]config.MCPServer) error {
			if _, ok := all[name]; ok {
				return fmt.Errorf("there is already an MCP server called %s in %s", name, p.file())
			}
			all[name] = server
			return nil
		})
	}
	if err != nil {
		return err
	}
	tui.Say("ok", "Added "+name+" to "+p.file()+".")
	if vars := ext.UnsetVars(server); len(vars) > 0 {
		tui.Say("warn", sayUnset(vars)+" Set "+map[bool]string{true: "it", false: "them"}[len(vars) == 1]+" before you start Kyro.")
	}
	if p.project && !config.IsTrusted(p.root) {
		tui.Say("dim", "Kyro uses this project's servers once the folder is trusted.")
		return nil
	}
	tui.Say("dim", "kyro mcp doctor "+name+" tries it. A running Kyro Code loads it with /reload, else the next start does.")
	return nil
}

// sayUnset names the environment variables that are missing.
func sayUnset(vars []string) string {
	if len(vars) == 1 {
		return vars[0] + " is not set in your environment."
	}
	return strings.Join(vars, ", ") + " are not set in your environment."
}

// ---- list ---------------------------------------------------------------------

// mcpEntry is one MCP server as the settings and plugins name it.
type mcpEntry struct {
	name, source string
	cfg          config.MCPServer
	usedFrom     string // another source has the same name and wins
	// held names the import whose hooks and MCP servers are off in this
	// app (no yes to what it runs now): never started, even when named.
	held string
}

// heldLine says why an import's server is not tried.
func (e mcpEntry) heldLine() string {
	return ext.PlainLine(e.name) + " belongs to " + e.held + ", whose hooks and MCP servers are off: kyro skill programs on " + e.held + " turns them on (it shows each command first)."
}

// from is the source in words, as /mcp says it.
func (e mcpEntry) from() string {
	if e.source == "user" {
		return "yours"
	}
	return e.source
}

// mcpServers lists the servers in the order a start takes them: the user's,
// the project's once the folder is trusted, then the plugins'. untrusted
// says the project has settings that were left out.
func mcpServers(root string) (list []mcpEntry, untrusted bool, err error) {
	s, err := config.Load()
	if err != nil {
		return nil, false, err
	}
	add := func(servers map[string]config.MCPServer, source string) {
		for _, n := range sortedKeys(servers) {
			e := mcpEntry{name: n, source: source, cfg: servers[n]}
			if i := slices.IndexFunc(list, func(x mcpEntry) bool { return x.name == n }); i >= 0 {
				e.usedFrom = list[i].from()
			}
			list = append(list, e)
		}
	}
	add(s.MCPServers, "user")
	projPlugins := ""
	if config.IsTrusted(root) {
		servers, _, err := config.ProjectExtensions(root)
		if err != nil {
			tui.Say("warn", err.Error())
		}
		add(servers, "project")
		projPlugins = config.ProjectPluginsDir(root)
	} else if !samePathName(filepath.Join(root, ".kyro"), config.Dir()) {
		for _, f := range []string{"settings.json", "settings.local.json"} {
			if _, err := os.Stat(filepath.Join(root, ".kyro", f)); err == nil {
				untrusted = true
			}
		}
	}
	for _, p := range ext.FindPlugins(config.PluginsDir(), projPlugins, s.PluginsDisabled) {
		if !p.Active() {
			continue
		}
		n := len(list)
		add(p.Servers(), p.Source())
		if !p.Imported() || !p.RunsPrograms() {
			continue
		}
		// An import's servers run on this app's own yes to what it runs
		// now, whatever its files say (as a session loads them).
		on := s.ProgramsOnFor(p.Bundle(), p.Import.Runs)
		off := false
		for i := n; i < len(list); i++ {
			if on {
				list[i].cfg.Enabled = nil
			} else {
				list[i].cfg.Enabled, list[i].held = &off, p.Bundle()
			}
		}
	}
	return list, untrusted, nil
}

const saidUntrusted = "This folder is not trusted yet, so servers in its .kyro folder are not used or shown."

func mcpList(o mcpOpts) error {
	list, untrusted, err := mcpServers(o.root)
	if err != nil {
		return err
	}
	if len(list) == 0 {
		tui.Say("", "No MCP servers yet. kyro mcp add adds one (kyro mcp help shows how).")
	} else {
		tui.Say("title", plural(len(list), "MCP server"))
	}
	for _, e := range list {
		dot, state := tui.Accent("●"), "on"
		switch {
		case e.usedFrom != "":
			dot, state = tui.Dim("○"), "not used: "+e.usedFrom+" has the same name"
		case e.held != "":
			dot, state = tui.Dim("○"), "off until kyro skill programs on "+e.held
		case !e.cfg.IsEnabled():
			dot, state = tui.Dim("○"), "off"
		}
		fmt.Print(mcpEntryHead(dot, e, state))
		if vars := ext.UnsetVars(e.cfg); len(vars) > 0 && e.usedFrom == "" && e.cfg.IsEnabled() {
			fmt.Printf("    %s\n", tui.Warn(sayUnset(vars)))
		}
	}
	fmt.Println()
	if untrusted {
		tui.Say("dim", saidUntrusted)
	}
	if len(list) > 0 {
		tui.Say("dim", "kyro mcp doctor tries them. kyro mcp help lists the commands.")
	}
	return nil
}

func mcpEntryHead(dot string, e mcpEntry, state string) string {
	target := ext.Target(e.cfg)
	if target == "" {
		target = "needs a command or a url in its settings"
	}
	return fmt.Sprintf("\n  %s %s  %s\n    %s\n", dot, tui.Bold(ext.PlainLine(e.name)), tui.Dim(e.from()+" · "+ext.Transport(e.cfg)+" · "+state), target)
}

// ---- remove -------------------------------------------------------------------

func mcpRemove(name string, o mcpOpts) error {
	s, err := config.Load()
	if err != nil {
		return err
	}
	server, found := s.MCPServers[name]
	inProject, files, perr := config.ProjectMCPServer(o.root, name)
	if o.project {
		if perr != nil {
			return perr
		}
		server, found = inProject, len(files) > 0
	}
	if !found {
		shown := ext.PlainLine(name)
		if !o.project && len(files) > 0 {
			return fmt.Errorf("%s is one of this project's servers: add --project to remove it", shown)
		}
		if o.project && s.MCPServers[name].Command+s.MCPServers[name].URL != "" {
			return fmt.Errorf("%s is one of your own servers: leave out --project to remove it", shown)
		}
		return fmt.Errorf("no MCP server called %s in %s (kyro mcp list shows them)", shown, o.file())
	}
	if !o.yes {
		where := o.file()
		if o.project {
			where = ".kyro/" + strings.Join(files, " and .kyro/") + " of this project"
		}
		ok, err := confirm("Remove the MCP server "+ext.PlainLine(name)+"?", ext.Target(server)+"\n"+tui.Dim("It is taken out of "+where+"."), "Yes, remove it", "No")
		if err != nil {
			return err
		}
		if !ok {
			tui.Say("", "Kept "+ext.PlainLine(name)+".")
			return nil
		}
	}
	if o.project {
		err = config.RemoveProjectMCPServer(o.root, name)
	} else {
		err = s.EditMCPServers(func(all map[string]config.MCPServer) error { delete(all, name); return nil })
	}
	if err != nil {
		return err
	}
	gone := ""
	had, err := ext.ForgetSignIn(name, server)
	if had && err == nil {
		gone = " and your sign-in to it"
	}
	tui.Say("ok", "Removed "+ext.PlainLine(name)+gone+". A running Kyro Code drops it with /reload.")
	if err != nil {
		return fmt.Errorf("your sign-in to it could not be removed (kyro mcp logout %s tries again): %w", ext.PlainLine(name), err)
	}
	return nil
}

// ---- doctor -------------------------------------------------------------------

// logLines is how much of a failed server's log is shown.
const logLines = 10

// mcpDoctor starts one server, or each that is on, lists its tools and says
// why one fails.
func mcpDoctor(name string, o mcpOpts) error {
	list, untrusted, err := mcpServers(o.root)
	if err != nil {
		return err
	}
	list = slices.DeleteFunc(list, func(e mcpEntry) bool { return e.usedFrom != "" || name != "" && e.name != name })
	if len(list) == 0 {
		if name != "" {
			return errNoServer(name, untrusted)
		}
		tui.Say("", "No MCP servers to try. kyro mcp add adds one.")
		if untrusted {
			tui.Say("dim", saidUntrusted)
		}
		return nil
	}
	// A log folder of its own: a running session's log is not this one's.
	dir, err := os.MkdirTemp("", "kyro-mcp-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	m := ext.NewMCP(o.root, dir)
	defer m.Close()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	for _, e := range list {
		if name != "" && e.held != "" {
			tui.Say("", e.heldLine())
			return nil
		}
		if name != "" && !e.cfg.IsEnabled() {
			tui.Say("dim", ext.PlainLine(e.name)+" is off; it is tried because you named it.")
			e.cfg.Enabled = nil
		}
		m.Start(map[string]config.MCPServer{e.name: e.cfg}, e.source)
	}
	tui.Say("dim", "Trying "+plural(len(list), "MCP server")+" …")
	m.WaitAll(ctx)
	if ctx.Err() != nil {
		return errors.New("stopped")
	}
	failed := 0
	status := m.Status()
	for i, st := range status {
		e := list[i]
		switch st.State {
		case ext.StateConnected:
			fmt.Print(mcpEntryHead(tui.Accent("●"), e, "connected in "+st.Took.Round(10*time.Millisecond).String()))
			fmt.Printf("    %s\n", plural(len(st.Tools), "tool"))
			for _, t := range st.Tools {
				fmt.Printf("      %s\n", t)
			}
		case ext.StateOff:
			fmt.Print(mcpEntryHead(tui.Dim("○"), e, "off, not tried"))
		default:
			failed++
			fmt.Print(mcpEntryHead(tui.Warn("✗"), e, "failed"))
			why, log := m.WhyFailed(st.Name, logLines)
			fmt.Printf("    %s\n", tui.Warn(strings.ReplaceAll(why, "\n", "\n    ")))
			if vars := ext.UnsetVars(e.cfg); len(vars) > 0 {
				fmt.Printf("    %s\n", sayUnset(vars))
			}
			if log != "" {
				fmt.Printf("    %s\n      %s\n", tui.Dim("the last lines it wrote:"), strings.ReplaceAll(log, "\n", "\n      "))
			} else if strings.HasPrefix(why, "no answer") && st.Transport == "stdio" {
				fmt.Printf("    %s\n", tui.Dim("A command such as npx may still be downloading the first time: try once more."))
			}
		}
	}
	fmt.Println()
	if untrusted {
		tui.Say("dim", saidUntrusted)
	}
	if failed > 0 {
		return fmt.Errorf("%s could not be used", plural(failed, "MCP server"))
	}
	return nil
}
