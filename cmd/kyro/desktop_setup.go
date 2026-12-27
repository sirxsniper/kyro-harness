//go:build desktop

package main

// Kyro Desktop's window asks, outside a session, for what kyro plugin, kyro
// mcp and kyro doctor do (Settings › Extensions; Updates and about › Check
// this setup), for the engine's own files (to open in the user's editor)
// and for the reserved ports: one request per run of the core's program
// (--desktop-tool, internal/desktop/tool), answered here with the command
// line's own code, so the checks, the files written and the words are the
// same, as data. A question the command line asks on the terminal comes
// back as ask: the window asks it, then sends the request again with the
// answer (yes, and the option chosen).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/bg"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/desktop/tool"
	"github.com/sirxsniper/kyro-harness/internal/ext"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/tools"
	"github.com/sirxsniper/kyro-harness/internal/tui"
	"github.com/sirxsniper/kyro-harness/internal/version"
	"github.com/sirxsniper/kyro-harness/internal/web"
)

// Registered before any init runs: desktop.go's init serves the request.
var _ = registerDeskTools()

func registerDeskTools() bool {
	tool.More["plugin"] = deskPlugin
	tool.More["mcp"] = deskMCP
	tool.More["doctor"] = deskDoctor
	tool.More["ports"] = deskPorts
	tool.More["engine_file"] = deskEngineFile
	return true
}

// deskLine is one line a command said: its kind as tui.Say has it (ok,
// warn, error, dim, title, or info for a plain one), or text for what it
// printed itself (a plugin's description, a server's settings).
type deskLine struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// deskAsk is the question the command line would ask on the terminal.
type deskAsk struct {
	Title   string   `json:"title"`
	Detail  string   `json:"detail"`
	Options []string `json:"options"` // the last one is "no"
}

// deskSetup is the answer to a plugin or mcp request.
type deskSetup struct {
	// Done: it was done. Not done: Ask waits for an answer, or it failed
	// (the request's error says why).
	Done  bool       `json:"done"`
	Lines []deskLine `json:"lines"`
	Ask   *deskAsk   `json:"ask,omitempty"`
	// Servers are the MCP servers tried (mcp doctor).
	Servers []deskMCPCheck `json:"servers,omitempty"`
	// Reload: the change is saved; an open session loads it with /reload,
	// else at its next start.
	Reload bool `json:"reload,omitempty"`
}

// errAsked stops a command at a question the window asks.
var errAsked = errors.New("this needs an answer in the window")

// deskRun runs one command of the command line's, keeping what it says.
type deskRun struct {
	yes    bool // the user said yes: questions are answered so
	answer int  // the option chosen, for a question of several
	lines  []deskLine
	ask    *deskAsk
}

var reANSI = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)

// plain is a terminal's line as plain words.
func plain(s string) string { return reANSI.ReplaceAllString(s, "") }

// deskWordsFor are the command line's own words the window says its way.
var deskWordsFor = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(` ?\(kyro (?:plugin|mcp) [^)]*\)`), ""},
	{regexp.MustCompile(`kyro plugin update \S+ brings it up to date`), "updating it brings it up to date"},
	{regexp.MustCompile(`kyro plugin enable \S+ turns it on`), "turn it on in Settings › Extensions"},
	{regexp.MustCompile(`kyro plugin add <git URL or folder> installs one\.`), "Add a plugin installs one."},
	{regexp.MustCompile(`kyro mcp doctor \S+ tries it\.`), "Check tries it."},
	{regexp.MustCompile(`kyro mcp add adds one\.?`), "Add a server adds one."},
	{regexp.MustCompile(`: add --project to remove it`), ": remove it from the project's list"},
	{regexp.MustCompile(`: leave out --project to (?:remove|add) it[^.]*`), ": it is in your own list"},
	{regexp.MustCompile(`not with kyro plugin add`), "not from Kyro"},
	{regexp.MustCompile(`A running Kyro Code (loads|drops)`), "An open session $1"},
	{regexp.MustCompile(`kyro mcp logout \S+ tries again`), "removing it again tries again"},
}

// deskWords is a line of the command line's in the window's words.
func deskWords(s string) string {
	s = plain(s)
	for _, w := range deskWordsFor {
		s = w.re.ReplaceAllString(s, w.to)
	}
	return product.Say(s)
}

// run runs f with what it says kept as lines and its questions answered by
// the request (or the first one kept as ask, f stopping there).
func (r *deskRun) run(f func() error) error {
	out, err := os.CreateTemp("", "kyro-desktop-out-")
	if err != nil {
		return err
	}
	defer os.Remove(out.Name())
	defer out.Close()
	read := 0
	printed := func() {
		b, _ := os.ReadFile(out.Name())
		if len(b) <= read {
			return
		}
		for _, l := range strings.Split(strings.TrimRight(string(b[read:]), "\r\n"), "\n") {
			if l = strings.TrimRight(plain(l), " \r\t"); strings.TrimSpace(l) != "" {
				r.lines = append(r.lines, deskLine{"text", deskWords(strings.TrimPrefix(l, "  "))})
			}
		}
		read = len(b)
	}
	stdout, sayTo, ask, pick := os.Stdout, tui.SayTo, confirm, choose
	os.Stdout = out
	defer func() { os.Stdout, tui.SayTo, confirm, choose = stdout, sayTo, ask, pick }()
	tui.SayTo = func(kind, text string) {
		printed()
		if kind == "" {
			kind = "info"
		}
		if text = strings.TrimSpace(text); text != "" && !strings.Contains(text, errAsked.Error()) {
			r.lines = append(r.lines, deskLine{kind, deskWords(text)})
		}
	}
	question := func(title, detail string, options []string) {
		r.ask = &deskAsk{Title: deskWords(title), Detail: deskWords(detail), Options: options}
	}
	confirm = func(title, detail, yes, no string) (bool, error) {
		if r.yes {
			return true, nil
		}
		question(title, detail, []string{yes, no})
		return false, errAsked
	}
	choose = func(title, detail string, options []string) (int, error) {
		if r.yes {
			if r.answer >= 0 && r.answer < len(options) {
				return r.answer, nil
			}
			return 0, nil
		}
		question(title, detail, options)
		return 0, errAsked
	}
	err = f()
	printed()
	if r.ask != nil {
		return nil // asked: nothing was done yet
	}
	if err != nil {
		return errors.New(deskWords(err.Error()))
	}
	return nil
}

func (r *deskRun) result() deskSetup {
	return deskSetup{Done: r.ask == nil, Lines: nonNilLines(r.lines), Ask: r.ask, Reload: r.ask == nil}
}

func nonNilLines(l []deskLine) []deskLine {
	if l == nil {
		return []deskLine{}
	}
	return l
}

// deskFolder is the project folder a request names (its own folder when
// none: the window's).
func deskFolder(folder string) string {
	if folder = strings.TrimSpace(folder); folder != "" {
		if abs, err := filepath.Abs(folder); err == nil {
			return abs
		}
		return folder
	}
	root, _ := os.Getwd()
	return root
}

// ---- plugins --------------------------------------------------------------------

// deskPluginRequest is what kyro plugin's command line says.
type deskPluginRequest struct {
	Action  string `json:"action"` // add, update, remove, enable, disable
	Source  string `json:"source"` // add: a git address or a folder
	Name    string `json:"name"`   // update ("" every one), remove, enable, disable
	Folder  string `json:"folder"` // the project (--project, and its trust)
	Project bool   `json:"project"`
	Yes     bool   `json:"yes"`
}

func deskPlugin(raw json.RawMessage) (any, error) {
	var req deskPluginRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	o := pluginOpts{project: req.Project, root: deskFolder(req.Folder)}
	r := &deskRun{yes: req.Yes}
	name := strings.TrimSpace(req.Name)
	var f func() error
	switch req.Action {
	case "add":
		if strings.TrimSpace(req.Source) == "" {
			return nil, errors.New("give a git address or a folder to add the plugin from")
		}
		f = func() error { return pluginAdd(strings.TrimSpace(req.Source), o) }
	case "update":
		f = func() error { return pluginUpdate(name, o) }
	case "remove", "enable", "disable":
		if name == "" {
			return nil, errors.New("name the plugin")
		}
		switch req.Action {
		case "remove":
			f = func() error { return pluginRemove(name, o) }
		default:
			f = func() error { return pluginEnable(name, req.Action == "enable", o) }
		}
	default:
		return nil, fmt.Errorf("unknown plugin action %q", req.Action)
	}
	if err := r.run(f); err != nil {
		return nil, err
	}
	return r.result(), nil
}

// ---- MCP servers ----------------------------------------------------------------

// deskMCPRequest is what kyro mcp's command line says.
type deskMCPRequest struct {
	Action   string            `json:"action"` // add, remove, doctor
	Name     string            `json:"name"`   // doctor: "" every one
	Folder   string            `json:"folder"`
	Project  bool              `json:"project"`
	Command  string            `json:"command"` // add: the program to run, or
	Args     []string          `json:"args"`
	URL      string            `json:"url"` // the address to reach
	Env      map[string]string `json:"env"`
	Headers  map[string]string `json:"headers"`
	ClientID string            `json:"clientId"`
	Yes      bool              `json:"yes"`
	Answer   int               `json:"answer"`
}

// deskMCPCheck is one server tried, as kyro mcp doctor shows it.
type deskMCPCheck struct {
	Name      string   `json:"name"`
	From      string   `json:"from"`
	Transport string   `json:"transport"`
	Target    string   `json:"target"`
	State     string   `json:"state"` // connected, off, failed
	TookMs    int64    `json:"tookMs,omitempty"`
	Tools     []string `json:"tools"`
	Why       string   `json:"why,omitempty"`
	Log       string   `json:"log,omitempty"` // its last lines
	Unset     []string `json:"unset,omitempty"`
}

func deskMCP(raw json.RawMessage) (any, error) {
	var req deskMCPRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	o := mcpOpts{project: req.Project, root: deskFolder(req.Folder)}
	name := strings.TrimSpace(req.Name)
	r := &deskRun{yes: req.Yes, answer: req.Answer}
	switch req.Action {
	case "add":
		p := mcpArgs{mcpOpts: o, words: []string{"add", name}, url: strings.TrimSpace(req.URL), client: strings.TrimSpace(req.ClientID)}
		if c := strings.TrimSpace(req.Command); c != "" {
			p.command, p.dashes = append([]string{c}, req.Args...), true
		}
		for _, k := range sortedKeys(req.Env) {
			p.env = append(p.env, k+"="+req.Env[k])
		}
		for _, k := range sortedKeys(req.Headers) {
			p.headers = append(p.headers, k+"="+req.Headers[k])
		}
		if err := r.run(func() error { return mcpAdd(name, p) }); err != nil {
			return nil, err
		}
	case "remove":
		if name == "" {
			return nil, errors.New("name the server")
		}
		if err := r.run(func() error { return mcpRemove(name, o) }); err != nil {
			return nil, err
		}
	case "doctor":
		var checks []deskMCPCheck
		err := r.run(func() (err error) { checks, err = deskMCPDoctor(name, o); return err })
		if err != nil {
			return nil, err
		}
		res := r.result()
		res.Servers, res.Reload = checks, false
		return res, nil
	default:
		return nil, fmt.Errorf("unknown mcp action %q", req.Action)
	}
	return r.result(), nil
}

// deskMCPDoctor starts one server, or each that is on, as mcpDoctor does,
// and gives what each did.
func deskMCPDoctor(name string, o mcpOpts) ([]deskMCPCheck, error) {
	list, untrusted, err := mcpServers(o.root)
	if err != nil {
		return nil, err
	}
	list = slices.DeleteFunc(list, func(e mcpEntry) bool { return e.usedFrom != "" || name != "" && e.name != name })
	if len(list) == 0 {
		if name != "" {
			return nil, errNoServer(name, untrusted)
		}
		if untrusted {
			tui.Say("dim", saidUntrusted)
		}
		return []deskMCPCheck{}, nil
	}
	dir, err := os.MkdirTemp("", "kyro-mcp-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	m := ext.NewMCP(o.root, dir)
	defer m.Close()
	for _, e := range list {
		if name != "" && !e.cfg.IsEnabled() {
			e.cfg.Enabled = nil // named: tried though it is off
		}
		m.Start(map[string]config.MCPServer{e.name: e.cfg}, e.source)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	m.WaitAll(ctx)
	out := []deskMCPCheck{}
	for i, st := range m.Status() {
		e := list[i]
		c := deskMCPCheck{Name: e.name, From: e.from(), Transport: ext.Transport(e.cfg), Target: ext.Target(e.cfg), Tools: []string{}}
		switch st.State {
		case ext.StateConnected:
			c.State, c.TookMs, c.Tools = "connected", st.Took.Milliseconds(), append(c.Tools, st.Tools...)
		case ext.StateOff:
			c.State = "off"
		default:
			c.State = "failed"
			c.Why, c.Log = m.WhyFailed(st.Name, logLines)
			c.Why = deskWords(c.Why)
			if c.Log == "" && strings.HasPrefix(c.Why, "no answer") && st.Transport == "stdio" {
				c.Why += " A command such as npx may still be downloading the first time: try once more."
			}
		}
		if vars := ext.UnsetVars(e.cfg); len(vars) > 0 {
			c.Unset = vars
		}
		out = append(out, c)
	}
	if untrusted {
		tui.Say("dim", saidUntrusted)
	}
	return out, nil
}

// ---- doctor ---------------------------------------------------------------------

// deskDoctorRow is one finding of the setup check.
type deskDoctorRow struct {
	Group  string `json:"group"` // Kyro Desktop, Servers, This folder, Tools
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Level  string `json:"level"` // ok, warn, info
}

// deskDoctor checks this setup as kyro doctor does, without what belongs
// to a terminal (its colours, the logo's glyphs, kyro on the PATH).
func deskDoctor(raw json.RawMessage) (any, error) {
	var req struct {
		Folder string `json:"folder"`
	}
	json.Unmarshal(raw, &req)
	var rows []deskDoctorRow
	add := func(group, level, label, detail string) {
		if level == "dim" || level == "" {
			level = "info"
		}
		rows = append(rows, deskDoctorRow{Group: group, Label: deskWords(label), Detail: deskWords(detail), Level: level})
	}
	split := func(group, level, line string) { // "keys: kept in …" as its label and detail
		label, detail, ok := strings.Cut(line, ": ")
		if !ok {
			label, detail = line, ""
		}
		if label = strings.TrimSpace(label); label != "" {
			label = strings.ToUpper(label[:1]) + label[1:]
		}
		add(group, level, label, detail)
	}
	self, _ := os.Executable()
	add(product.Name(), "ok", "Engine "+version.Version, self)
	add(product.Name(), "ok", "Home folder", config.Dir())
	python := func() string { return "" }
	if runtime.GOOS == "windows" {
		python = func() string { return findPython(pythonRuns) }
	}
	for _, l := range platformLines(runtime.GOOS, "", true, tools.DefaultShell(), python) {
		if !strings.HasPrefix(l[1], "terminal: ") {
			split(product.Name(), l[0], l[1])
		}
	}
	if !config.Exists() {
		add("Servers", "warn", "Not set up yet", "connect a model server: the first session asks, or /connect")
		return map[string]any{"lines": rows}, nil
	}
	if sessions, _ := bg.Clean(); len(sessions) > 0 {
		add(product.Name(), "ok", plural(len(sessions), "background session")+" running", "")
	}
	s, err := config.Load()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, c := range connections(ctx, s, web.New(web.Options{ExaKey: config.GetKey(s.ExaKeyName, "EXA_API_KEY")})) {
		detail := strings.Join(slices.DeleteFunc([]string{c.Address, c.Account, map[bool]string{true: c.Ping, false: c.Detail}[c.OK]}, func(x string) bool { return x == "" }), " · ")
		add("Servers", map[bool]string{true: "ok", false: "warn"}[c.OK], c.Name, detail)
	}
	if line := modelLine(s); line != "" {
		split("Servers", "warn", line)
	}
	root := deskFolder(req.Folder)
	if line := notesLine(root); line != "" {
		add("This folder", "ok", "Instructions", strings.TrimPrefix(line, "instructions in this folder: "))
	}
	if config.IsTrusted(root) {
		add("This folder", "ok", "Trusted", root)
	} else {
		add("This folder", "info", "Not trusted yet", "its first session asks")
	}
	add("Tools", "ok", "Keys", "kept in "+config.KeyStore())
	if note := config.KeyStoreNote(); note != "" {
		add("Tools", "info", "Keys", note)
	}
	for _, l := range sandboxLines(s) {
		split("Tools", l[0], l[1])
	}
	if _, err := exec.LookPath("git"); err == nil {
		add("Tools", "ok", "git", "found: snapshots and /undo work")
	} else {
		add("Tools", "warn", "git not found", "/undo and the done gate's change detection are off")
	}
	if _, err := exec.LookPath("rg"); err == nil {
		add("Tools", "ok", "ripgrep", "found: fast search")
	} else {
		add("Tools", "info", "ripgrep not found", "search uses the built-in engine")
	}
	if b := tools.FindBrowser(); b != "" {
		add("Tools", "ok", "Browser for screenshots", b)
	} else {
		add("Tools", "warn", "No browser for screenshots", "no Chrome, Chromium, Edge or Brave: screenshots are off")
	}
	return map[string]any{"lines": rows}, nil
}

// ---- reserved ports -------------------------------------------------------------

// deskPorts reads the reserved ports, or saves them (set): ports Kyro's
// commands keep off, in the user's own settings only.
func deskPorts(raw json.RawMessage) (any, error) {
	var req struct {
		Set   bool     `json:"set"`
		Ports []string `json:"ports"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	s, err := config.Load()
	if err != nil {
		return nil, err
	}
	if req.Set {
		var ps config.Ports
		for _, p := range req.Ports {
			if p = strings.TrimSpace(p); p == "" {
				continue
			}
			var r config.PortRange
			if err := r.UnmarshalJSON([]byte(strconv.Quote(p))); err != nil {
				return nil, fmt.Errorf("%s is not a port or a range such as 8090-8092", p)
			}
			if !slices.Contains(ps, r) {
				ps = append(ps, r)
			}
		}
		s.ReservedPorts = ps
		if err := s.Save(); err != nil {
			return nil, err
		}
	}
	out := []string{}
	for _, r := range s.ReservedPorts {
		out = append(out, r.String())
	}
	return out, nil
}

// ---- the engine's files ---------------------------------------------------------

// deskEngineFile is where one of the engine's files is, made first when
// missing as the engine makes it, for the window to open in the editor:
// instructions (yours, every project), project_instructions (this
// project's KYRO.md), settings, project_settings, memory (this project's
// memory folder), home (the app's folder).
func deskEngineFile(raw json.RawMessage) (any, error) {
	var req struct {
		Which  string `json:"which"`
		Folder string `json:"folder"`
	}
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	root := deskFolder(req.Folder)
	made := func(p string, body string) (any, error) {
		if _, err := os.Stat(p); os.IsNotExist(err) {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				return nil, err
			}
		}
		return map[string]any{"path": p, "dir": false}, nil
	}
	folder := func(p string) (any, error) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
		return map[string]any{"path": p, "dir": true}, nil
	}
	switch req.Which {
	case "instructions":
		config.EnsureFiles()
		return map[string]any{"path": config.Path("KYRO.md"), "dir": false}, nil
	case "project_instructions":
		if req.Folder == "" {
			return nil, errors.New("name the project")
		}
		if name, _, _ := agent.ProjectNotes(root, ""); name != "" && name != "KYRO.md" && !strings.Contains(name, "KYRO.md") {
			// The project's instructions are another file (CLAUDE.md,
			// AGENTS.md): that one, as Kyro reads it.
			if p := filepath.Join(root, strings.Fields(name)[0]); fileThere(p) {
				return map[string]any{"path": p, "dir": false}, nil
			}
		}
		return made(filepath.Join(root, "KYRO.md"), config.ProjectNotesHint)
	case "settings":
		return made(config.SettingsPath(), "{}\n")
	case "project_settings":
		if req.Folder == "" {
			return nil, errors.New("name the project")
		}
		if samePathName(filepath.Join(root, ".kyro"), config.Dir()) {
			return nil, errors.New("this folder's .kyro is Kyro's own: open your settings instead")
		}
		return made(filepath.Join(root, ".kyro", "settings.json"), "{}\n")
	case "memory":
		return folder(config.Path("memory", config.ProjectSlug(config.ProjectFolder(root))))
	case "home":
		return folder(config.Dir())
	}
	return nil, fmt.Errorf("Kyro keeps no file called %q", req.Which)
}

func fileThere(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}
