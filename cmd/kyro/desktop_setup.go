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
	"crypto/sha256"
	"encoding/hex"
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
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/product"
	"github.com/sirxsniper/kyro-harness/internal/skillimport"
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
	tool.More["skill"] = deskSkill
	tool.More["memory"] = deskMemory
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
	// Multi: a pick list (kyro skill add's rows of a collection): the
	// window ticks Items (On: ticked at first) and sends the same request
	// again with yes and picks, the indexes ticked; Options are then the
	// dialog's two buttons.
	Multi bool          `json:"multi,omitempty"`
	Items []deskAskItem `json:"items,omitempty"`
	// ID (kyro skill's questions) is what this question shows and what
	// its yes would install: the window sends it back with the answer
	// (asked, or picksFor for a pick list), and an answer counts only for
	// the question with that id.
	ID string `json:"id,omitempty"`
}

// deskAskItem is one row of a pick list.
type deskAskItem struct {
	Label  string `json:"label"`
	Detail string `json:"detail"`
	On     bool   `json:"on"`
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
	// answers are the options chosen for the import engine's questions in
	// the order it asks them (kyro skill), asked the id of the question
	// each one answers, picks the rows ticked in its pick list (nil: not
	// ticked yet) and picksFor that list's id. changed: an answer was for
	// a question that is not asked now (the source changed since, or an
	// earlier question went away).
	answers  []int
	asked    []string
	picks    []int
	picksFor string
	changed  bool
	lines    []deskLine
	ask      *deskAsk
	// words says a line of the command's in the window's words (deskWords
	// when nil); same: it was done and nothing changed (an update that
	// found none, a No), so an open session has nothing to reload.
	words func(string) string
	same  bool
}

// say is a line of the command's in the window's words.
func (r *deskRun) say(s string) string {
	if r.words != nil {
		return r.words(s)
	}
	return deskWords(s)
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
	{regexp.MustCompile(`kyro skill programs on \S+ turns them on \(it shows each command first\)`), "Turn on… in its row in Settings › Skills turns them on"},
	{regexp.MustCompile(`kyro skill update \S+ updates it`), "Settings › Skills updates it (Check for updates)"},
	{regexp.MustCompile(`Add it with kyro skill add \S+:`), "Add it in Settings › Skills (Add from a link):"},
}

// deskWords is a line of the command line's in the window's words.
func deskWords(s string) string {
	s = plain(s)
	for _, w := range deskWordsFor {
		s = w.re.ReplaceAllString(s, w.to)
	}
	return product.Say(s)
}

// deskSkillWordsFor are kyro skill's own words for its commands, said as
// the window's controls for them (Settings › Skills).
var deskSkillWordsFor = []struct {
	re *regexp.Regexp
	to string
}{
	{regexp.MustCompile(`;? ?\(?/reload or /skills applies it at once\)?`), ""},
	{regexp.MustCompile(`Its hooks and servers stop at /reload\.`), "Its hooks and servers stop once the session reloads its extensions."},
	{regexp.MustCompile(`\(off until you turn them on: kyro skill programs on \S+\)`), "(off until you turn them on with Turn on… in its row)"},
	{regexp.MustCompile(` \(kyro skill programs on \S+ turns them on\)`), ": Turn on… in its row turns them on"},
	{regexp.MustCompile(`: kyro skill programs on \S+ turns them on`), ": Turn on… in its row turns them on"},
	{regexp.MustCompile(`, or install for yourself without --project`), ", or untick This project only"},
	{regexp.MustCompile(`kyro plugin remove \S+ removes it`), "remove it in Settings › Extensions › Plugins"},
	{regexp.MustCompile(`kyro plugin update \S+ updates a plugin added the old way`), "Settings › Extensions › Plugins updates a plugin added there"},
	{regexp.MustCompile(` ?\(kyro skill (?:list|find(?: \S+)?) (?:shows|lists) them\)`), ""},
	{regexp.MustCompile(`; kyro skill update \S+ --ref \S+ follows \S+`), ""},
	{regexp.MustCompile(` Turn it off with kyro skill off \S+\.`), ""},
	{regexp.MustCompile(`A running Kyro Code (loads|drops)`), "An open session $1"},
	{regexp.MustCompile(`was not added with kyro skill add`), "was not added from a link or another app"},
}

// deskSkillWords is a line of kyro skill's in the window's words. Unlike
// deskWords it keeps "Kyro Code" as it is: there it names the other app
// (Found on this computer, the shared imports), and a skill's own words
// (its description in a preview) are its own.
func deskSkillWords(s string) string {
	s = plain(s)
	for _, w := range deskSkillWordsFor {
		s = w.re.ReplaceAllString(s, w.to)
	}
	return s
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
				r.lines = append(r.lines, deskLine{"text", r.say(strings.TrimPrefix(l, "  "))})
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
			r.lines = append(r.lines, deskLine{kind, r.say(text)})
		}
	}
	question := func(title, detail string, options []string) {
		r.ask = &deskAsk{Title: r.say(title), Detail: r.say(detail), Options: options}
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
		return errors.New(r.say(err.Error()))
	}
	return nil
}

func (r *deskRun) result() deskSetup {
	return deskSetup{Done: r.ask == nil, Lines: nonNilLines(r.lines), Ask: r.ask, Reload: r.ask == nil && !r.same}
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
		if name != "" && e.held != "" {
			return nil, errors.New(deskWords(e.heldLine()))
		}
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
		// Memory between conversations: the shared folder when Kyro Desktop
		// shares Kyro Code's (yours, every project's and the machines), else
		// its own.
		s, err := config.Load()
		if err != nil {
			return nil, err
		}
		return folder(config.MemoryRoot(s))
	case "home":
		return folder(config.Dir())
	}
	return nil, fmt.Errorf("Kyro keeps no file called %q", req.Which)
}

func fileThere(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// ---- skills ---------------------------------------------------------------------

// deskSkillRequest is what kyro skill's command line says.
type deskSkillRequest struct {
	// Action: add, update, remove, rollback, on, off, programs_on,
	// programs_off, link, unlink, find or list.
	Action string `json:"action"`
	// Source: add's link, folder or harness:name; link's and unlink's
	// folder or app (Name works too).
	Source string `json:"source"`
	// Name: the skill or bundle (on, off, update "" for every one, remove,
	// rollback, programs_*); add: the bundle's name, "" for the engine's.
	Name string   `json:"name"`
	Pick []string `json:"pick"`
	Ref  string   `json:"ref"`
	// Folder is the project the request is made from (its trust, its
	// skills, and the list Project means).
	Folder  string `json:"folder"`
	Project bool   `json:"project"`
	// Bundle: on and off turn the bundle of that name on or off.
	Bundle bool `json:"bundle"`
	// Scope is the copy a bundle's update, rollback, remove and programs
	// mean, as skill list gives it: user (Kyro Desktop's own, in its own
	// folder when it shares Kyro Code's), shared (Kyro Code's, which Kyro
	// Desktop shares), project; "" for the engine's own folder.
	Scope string `json:"scope"`
	// Yes, Answer, Answers and Picks answer the questions a call before
	// returned: Answers are the options chosen, in the order the questions
	// came (Answer is the first when Answers is empty), with Asked the id
	// of the question each one answers (ask.id), and Picks the rows ticked
	// in a pick list (ask.multi), with PicksFor its id. Each call fetches
	// again: an answer counts only for the question with its id, so when
	// what a question shows or would install changed since, it comes back
	// as a new ask.
	Yes      bool     `json:"yes"`
	Answer   int      `json:"answer"`
	Answers  []int    `json:"answers"`
	Asked    []string `json:"asked"`
	Picks    []int    `json:"picks"`
	PicksFor string   `json:"picksFor"`
}

// deskSkillList is the answer to skill list (and find): every skill for
// the folder, with where each is from and whether it is on, the imports,
// other apps' skills found on this computer, the other tools' folders used
// in place, and how much of its budget the prompt's list of skills takes.
type deskSkillList struct {
	Skills       []deskSkillRow     `json:"skills"`
	Bundles      []deskSkillBundle  `json:"bundles"`
	Found        []deskSkillHarness `json:"found"`
	Folders      []deskSkillFolder  `json:"folders"`
	PromptBytes  int                `json:"promptBytes"`
	PromptBudget int                `json:"promptBudget"`
	// Unshared is how many of Kyro Code's skills added from links Kyro
	// Desktop leaves out while it does not share with Kyro Code (Settings
	// › Memory's switch): the section says so.
	Unshared int `json:"unshared,omitempty"`
}

// deskSkillRow is one skill. State: on, off or user-only (on, started by
// the user only: /skill:name). OffInCode: a skill Kyro Desktop shares with
// Kyro Code that Kyro Code has turned off (its own choice, never written
// here).
type deskSkillRow struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Source      string `json:"source"`
	Bundle      string `json:"bundle"`
	Origin      string `json:"origin"`
	From        string `json:"from"`
	State       string `json:"state"`
	AfterReload string `json:"afterReload,omitempty"`
	Hidden      bool   `json:"hidden"`
	OffInCode   bool   `json:"offInCode,omitempty"`
	Dir         string `json:"dir"`
}

// deskSkillBundle is one plugin: an import (Format set) or a Kyro plugin.
type deskSkillBundle struct {
	Name    string `json:"name"`
	Scope   string `json:"scope"` // user, project, shared (Kyro Code's, for Kyro Desktop)
	From    string `json:"from"`
	Commit  string `json:"commit"`
	Format  string `json:"format"`
	Harness string `json:"harness"`
	State   string `json:"state"` // on, off, problem, replaced
	// ReplacedBy: a replaced bundle's, whose copy is used instead (the
	// project's, Kyro Desktop's own).
	ReplacedBy   string   `json:"replacedBy,omitempty"`
	ProgramsOn   bool     `json:"programsOn"`
	RunsPrograms bool     `json:"runsPrograms"`
	Skills       []string `json:"skills"`
	Problem      string   `json:"problem,omitempty"`
}

// deskSkillHarness is another app's skills on this computer.
type deskSkillHarness struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Folders []string `json:"folders"`
	Count   int      `json:"count"`
	Skills  []string `json:"skills"`
	// Descriptions are the skills' lines, in Skills' order.
	Descriptions []string `json:"descriptions"`
	Note         string   `json:"note,omitempty"`
}

// deskSkillFolder is a folder of other_skills and the skills found in it:
// Count those there, Hidden those of them a skill of the same name hides
// (yours, an import's).
type deskSkillFolder struct {
	Dir    string `json:"dir"`
	Count  int    `json:"count"`
	Hidden int    `json:"hidden,omitempty"`
}

// deskSkillBudget is the most the prompt's list of skills takes (ext's).
const deskSkillBudget = 32 << 10

// deskAsker asks the import engine's questions in the window. Each call
// runs the engine from the start, so it fetches again: an answer the
// request carries counts only for the question with the id it was given
// for (ask.id: the question's words and options with what its yes would
// install, skillimport.Pinner). The first question with no answer, or with
// an answer given for another (the source changed since, or an earlier
// question went away), comes back as ask; the engine stops there and
// nothing is written. A collection's "which?" goes straight to its pick
// list.
type deskAsker struct {
	r       *deskRun
	n       int    // the answers taken
	fetched string // what the engine fetched for the next question
	verb    string // what the pick list's yes does: Install, Update
}

// Fetched is told what the engine fetched (skillimport.Pinner).
func (a *deskAsker) Fetched(identity string) { a.fetched = identity }

// id is a question's id: what it shows, its options or rows, and what was
// fetched for it.
func (a *deskAsker) id(kind, title, detail string, options []string, items []skillimport.Item) string {
	h := sha256.New()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00", kind, a.fetched, title, detail)
	for _, o := range options {
		fmt.Fprintf(h, "%s\x00", o)
	}
	for _, it := range items {
		fmt.Fprintf(h, "%s\x00%s\x00%t\x00", it.Label, it.Detail, it.On)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// next is the answer the request carries for the question with this id.
func (a *deskAsker) next(id string) (int, bool) {
	if !a.r.yes || a.n >= len(a.r.answers) {
		return 0, false
	}
	if a.n >= len(a.r.asked) || a.r.asked[a.n] != id {
		if a.n < len(a.r.asked) {
			a.r.changed = true
		}
		a.n = len(a.r.answers) // nor is any later answer taken
		return 0, false
	}
	v := a.r.answers[a.n]
	a.n++
	return v, true
}

// ask keeps the question for the window, and says when it is asked again
// because what it shows changed.
func (a *deskAsker) ask(q *deskAsk) error {
	if a.r.changed {
		a.r.lines = append(a.r.lines, deskLine{"warn", "What this would install changed since you were asked: look at it again."})
	}
	a.r.ask = q
	return errAsked
}

func (a *deskAsker) Confirm(title, detail, yes, no string) (bool, error) {
	id := a.id("confirm", title, detail, []string{yes, no}, nil)
	if v, ok := a.next(id); ok {
		return v == 0, nil
	}
	return false, a.ask(&deskAsk{Title: a.r.say(title), Detail: a.r.say(detail), Options: []string{yes, no}, ID: id})
}

func (a *deskAsker) Choose(title, detail string, options []string) (int, error) {
	if len(options) == 3 && options[1] == "Choose" {
		// "All N / Choose / No": the window's pick list has All itself;
		// its yes installs, or updates ("Update all N").
		a.verb = "Install"
		if strings.HasPrefix(options[0], "Update") {
			a.verb = "Update"
		}
		return 1, nil
	}
	id := a.id("choose", title, detail, options, nil)
	if v, ok := a.next(id); ok {
		if v < 0 || v >= len(options) {
			return len(options) - 1, nil
		}
		return v, nil
	}
	return 0, a.ask(&deskAsk{Title: a.r.say(title), Detail: a.r.say(detail), Options: options, ID: id})
}

func (a *deskAsker) ChooseMany(title, detail string, items []skillimport.Item) ([]int, error) {
	id := a.id("multi", title, detail, nil, items)
	if a.r.yes && a.r.picks != nil {
		if a.r.picksFor == id {
			var out []int
			for _, i := range a.r.picks {
				if i >= 0 && i < len(items) {
					out = append(out, i)
				}
			}
			return out, nil
		}
		a.r.changed = a.r.changed || a.r.picksFor != ""
	}
	verb := a.verb
	if verb == "" {
		verb = "Install"
	}
	ask := &deskAsk{Title: a.r.say(title), Detail: a.r.say(detail), Options: []string{verb, "No"}, Multi: true, ID: id}
	for _, it := range items {
		ask.Items = append(ask.Items, deskAskItem{Label: it.Label, Detail: a.r.say(it.Detail), On: it.On})
	}
	return nil, a.ask(ask)
}

func deskSkill(raw json.RawMessage) (any, error) {
	var req deskSkillRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	folder := deskFolder(req.Folder)
	s, err := config.Load()
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(req.Name)
	src := strings.TrimSpace(req.Source)
	switch req.Action {
	case "list", "find":
		return deskSkills(s, folder), nil
	}
	switch req.Scope {
	case "", "user", "shared":
	case "project":
		req.Project = true
	default:
		return nil, fmt.Errorf("unknown scope %q: user, shared or project", req.Scope)
	}
	r := &deskRun{yes: req.Yes, answers: req.Answers, asked: req.Asked, picks: req.Picks, picksFor: req.PicksFor, words: deskSkillWords}
	if req.Yes && len(r.answers) == 0 {
		r.answers = []int{req.Answer}
	}
	e := newImporter(s)
	if own := config.PluginsDir(); !req.Project && config.SharedPluginsDir(s) != "" &&
		(req.Scope == "user" || req.Action == "add" && strings.HasPrefix(strings.ToLower(src), "kyro:")) {
		// Kyro Desktop's own copy of a bundle is in its own folder, not
		// in Kyro Code's that it shares; and a skill of Kyro Code's own
		// is copied there too, never into Kyro Code's folder beside the
		// one Kyro Code has.
		e = newImporterIn(s, own)
	}
	out := func(kind, text string) {
		level := map[string]string{"ok": "ok", "warn": "warn"}[kind]
		if level == "" {
			level = "info"
		}
		if strings.Contains(strings.TrimSpace(text), "\n") {
			for _, l := range strings.Split(strings.TrimRight(text, "\n"), "\n") {
				r.lines = append(r.lines, deskLine{"text", r.say(l)})
			}
			return
		}
		r.lines = append(r.lines, deskLine{level, r.say(text)})
	}
	e.SetOut(out)
	ask := &deskAsker{r: r}
	ctx := context.Background()
	need := func(what string) error {
		if what == "" {
			return fmt.Errorf("name the skill or import to %s", strings.ReplaceAll(req.Action, "_", " "))
		}
		return nil
	}
	said := func(level, text string) { r.lines = append(r.lines, deskLine{level, r.say(text)}) }
	declined := func(err error) error {
		if errors.Is(err, skillimport.ErrDeclined) && r.ask == nil {
			said("info", "Nothing changed.")
			r.same = true
			return nil
		}
		return err
	}
	var f func() error
	switch req.Action {
	case "add":
		if src == "" {
			return nil, errors.New("give a link, a folder or harness:name to add skills from")
		}
		f = func() error {
			res, err := e.Add(ctx, skillimport.Request{Source: src, Ref: req.Ref, Name: name, Root: folder, Pick: req.Pick, Project: req.Project, UserGave: true}, ask)
			if err != nil {
				return declined(err)
			}
			if !res.Already {
				said("ok", skillimport.ResultText(res, false))
			}
			r.same = res.Already
			return nil
		}
	case "update":
		applied := func(res []skillimport.Result) bool {
			return slices.ContainsFunc(res, func(x skillimport.Result) bool { return !x.Already })
		}
		// Check for updates with sharing: Kyro Desktop's own imports too (a
		// skill of Kyro Code's own is copied there), once the shared ones
		// had nothing new: one question at a time.
		var own *skillimport.Engine
		if dir := config.PluginsDir(); name == "" && !req.Project && req.Scope == "" && config.SharedPluginsDir(s) != "" {
			if o := newImporterIn(s, dir); len(o.Installed(false, "")) > 0 {
				own = o
				own.SetOut(out)
			}
		}
		f = func() error {
			res, err := e.Update(ctx, name, skillimport.UpdateOptions{Ref: req.Ref, Project: req.Project, Root: folder}, ask)
			did := applied(res)
			if err == nil && r.ask == nil && !did && own != nil {
				res, err = own.Update(ctx, "", skillimport.UpdateOptions{Root: folder}, ask)
				did = applied(res)
			}
			// only up to date: nothing for an open session to reload
			r.same = !did
			return declined(err)
		}
	case "remove", "rollback":
		if err := need(name); err != nil {
			return nil, err
		}
		f = func() error {
			var err error
			if req.Action == "remove" {
				err = e.Remove(name, req.Project, folder, ask)
			} else {
				err = e.Rollback(name, req.Project, folder, ask)
			}
			if err == nil {
				said("ok", map[string]string{"remove": "Removed ", "rollback": "Rolled back "}[req.Action]+name+". New conversations use the change.")
			}
			return declined(err)
		}
	case "on", "off":
		if err := need(name); err != nil {
			return nil, err
		}
		f = func() error { return skillToggle(s, folder, name, req.Action == "on", req.Bundle) }
	case "programs_on", "programs_off":
		if err := need(name); err != nil {
			return nil, err
		}
		on := req.Action == "programs_on"
		f = func() error {
			err := e.SetProgramsIn(name, req.Project, folder, on, ask)
			if err == nil {
				said("ok", name+"'s hooks and MCP servers are "+map[bool]string{true: "on", false: "off"}[on]+": they "+map[bool]string{true: "start", false: "stop"}[on]+" when the session reloads its extensions.")
			}
			return declined(err)
		}
	case "link", "unlink":
		target := firstNonBlank(src, name)
		if target == "" {
			return nil, errors.New("give the folder or app (claude, pi, dsh, agents, codex) to " + req.Action)
		}
		f = func() error {
			var dirs []string
			var err error
			if req.Action == "link" {
				dirs, err = e.Link(target, ask)
			} else {
				dirs, err = e.Unlink(target)
			}
			if err != nil {
				return declined(err)
			}
			for _, d := range dirs {
				if req.Action == "link" {
					said("ok", "Kyro reads the skills in "+ext.ShortPath(d)+" in place.")
				} else {
					said("ok", "Kyro no longer reads "+ext.ShortPath(d)+".")
				}
			}
			if len(dirs) == 0 {
				said("info", "Nothing changed.")
				r.same = true
			}
			return nil
		}
	default:
		return nil, fmt.Errorf("unknown skill action %q", req.Action)
	}
	if err := r.run(f); err != nil {
		return nil, err
	}
	return r.result(), nil
}

func firstNonBlank(v ...string) string {
	for _, s := range v {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

// deskSkills is skill list: the skills as a session in folder loads them,
// with no session needed.
func deskSkills(s *config.Settings, folder string) deskSkillList {
	set := loadedSkills(s, folder)
	out := deskSkillList{Skills: []deskSkillRow{}, Bundles: []deskSkillBundle{}, Found: []deskSkillHarness{}, Folders: []deskSkillFolder{}, PromptBudget: deskSkillBudget}
	if home, ok := config.CodeHome(); ok && product.Get().ID == product.KyroDesktop.ID && !s.SharesWithCode() {
		out.Unshared = codeImports(home)
	}
	codeOff := codeSkillsOff(s)
	var active []ext.Skill
	for _, sk := range set.skills {
		state := "on"
		switch {
		case sk.Off:
			state = "off"
		case sk.UserOnly:
			state = "user-only"
		}
		if !sk.Off && !sk.UserOnly {
			active = append(active, sk)
		}
		row := deskSkillRow{Name: sk.Name, Description: sk.Description, Source: sk.Source, Bundle: sk.Bundle, Origin: sk.Origin, From: sk.From,
			State: state, Hidden: sk.Hidden, Dir: sk.Dir}
		row.OffInCode = codeOff[strings.ToLower(sk.Name)] && sharedSkill(set.plugins, sk)
		out.Skills = append(out.Skills, row)
	}
	for _, p := range set.plugins {
		state := "on"
		switch {
		case p.Problem != "":
			state = "problem"
		case p.Replaced:
			state = "replaced"
		case p.Disabled:
			state = "off"
		}
		b := deskSkillBundle{Name: p.Name, Scope: p.Scope, From: firstNonBlank(p.Import.Link, p.Import.Source), Commit: p.Import.Commit, Format: p.Import.Format,
			Harness: p.Import.Harness, State: state, ProgramsOn: p.RunsPrograms() && !p.ProgramsOff, RunsPrograms: p.RunsPrograms(), Skills: []string{}, Problem: p.Problem}
		if p.Replaced {
			b.ReplacedBy = p.ReplacedBy
		}
		for _, sk := range p.Skills {
			b.Skills = append(b.Skills, sk.Name)
		}
		out.Bundles = append(out.Bundles, b)
		if p.Disabled { // a bundle turned off: its skills are listed off
			for _, sk := range p.Skills {
				out.Skills = append(out.Skills, deskSkillRow{Name: sk.Name, Description: sk.Description, Source: p.Source(), Bundle: p.Name, State: "off", Dir: sk.Dir,
					OffInCode: p.Scope == "shared" && codeOff[strings.ToLower(sk.Name)]})
			}
		}
	}
	out.PromptBytes = len(ext.SkillsPrompt(active))
	for _, h := range newImporter(s).Local(folder) {
		fh := deskSkillHarness{ID: h.ID, Title: h.Title, Folders: append([]string{}, h.Folders...), Count: len(h.Skills), Skills: []string{}, Descriptions: []string{}, Note: h.Note}
		for _, sk := range h.Skills {
			fh.Skills = append(fh.Skills, sk.Name)
			fh.Descriptions = append(fh.Descriptions, ext.PromptLine(sk.Description))
		}
		out.Found = append(out.Found, fh)
	}
	for _, d := range s.OtherSkills {
		// Every skill in the folder, also one a skill of the same name
		// hides: "empty" is for a folder with none.
		f := deskSkillFolder{Dir: d}
		for _, src := range ext.OtherSkillSources([]string{d}) {
			loaded := 0
			for _, sk := range set.skills {
				if sk.Source == src.Source {
					loaded++
				}
			}
			there := 0
			for _, sk := range ext.FindSkills("", "", src) {
				if sk.Source == src.Source || slices.Contains(sk.Hides, src.Source) {
					there++
				}
			}
			if there < loaded {
				there = loaded
			}
			f.Count += there
			f.Hidden += there - loaded
		}
		out.Folders = append(out.Folders, f)
	}
	return out
}

// sharedSkill reports a skill Kyro Desktop loads from Kyro Code's imports.
func sharedSkill(plugins []ext.Plugin, sk ext.Skill) bool {
	for _, p := range plugins {
		if p.Scope == "shared" && strings.EqualFold(p.Name, sk.Bundle) {
			return true
		}
	}
	return false
}

// codeSkillsOff are the skills Kyro Code has turned off, for Kyro Desktop
// when it shares Kyro Code's imports (read from its settings.json, never
// written); none otherwise.
func codeSkillsOff(s *config.Settings) map[string]bool {
	out := map[string]bool{}
	if config.SharedPluginsDir(s) == "" {
		return out
	}
	home, ok := config.CodeHome()
	if !ok {
		return out
	}
	b, err := os.ReadFile(filepath.Join(home, "settings.json"))
	if err != nil {
		return out
	}
	var theirs struct {
		Off []string `json:"skills_disabled"`
	}
	json.Unmarshal(b, &theirs)
	for _, n := range theirs.Off {
		out[strings.ToLower(strings.TrimSpace(n))] = true
	}
	return out
}

// ---- memory ---------------------------------------------------------------------

// deskMemoryRequest is a request of the window's Memory section, which
// works with no session open: the notes, the machines and the switches.
type deskMemoryRequest struct {
	// Action: list, search, add, change, delete, move, undo, hosts,
	// host_forget, get_settings, set_settings or stamp.
	Action string `json:"action"`
	// Folder is the project whose notes "this project" means.
	Folder string `json:"folder"`
	// Scope: list and search "" (yours and this project's), "user",
	// "project" or "all" (every project's); add and move: where the note
	// goes ("user" or "project").
	Scope string `json:"scope"`
	Query string `json:"query"`
	// ID names a note as list gives it (u-…, p-…, p:<slug>/…), or a machine
	// by its key or a name it goes by (host_forget).
	ID      string  `json:"id"`
	Text    *string `json:"text"`
	Subject *string `json:"subject"`
	// Kind is a note's kind (add, change); list and search show only the
	// notes of this kind ("" or none: every kind).
	Kind  *string   `json:"kind"`
	Hosts *[]string `json:"hosts"`
	// Limit and HostLimit are how many notes and machines a list sends at
	// most (0: all): the window shows a page and asks for more, where 2,000
	// notes and 200 machines were sent and drawn at once. MoreNotes and
	// MoreHosts say how many were left out.
	Limit     int `json:"limit"`
	HostLimit int `json:"hostLimit"`
	// Value: set_settings' {"on", "auto", "shared"} (each left out stays).
	Value json.RawMessage `json:"value"`
}

// deskMemoryResult is what memory holds now, and what the request did.
type deskMemoryResult struct {
	Notes    []deskMemoryNote   `json:"notes"`
	Hosts    []deskMemoryHost   `json:"hosts"`
	Settings deskMemorySettings `json:"settings"`
	Counts   deskMemoryCounts   `json:"counts"`
	Line     string             `json:"line,omitempty"`
	// MoreNotes and MoreHosts: how many notes and machines matched but
	// were left out (Limit, HostLimit).
	MoreNotes int `json:"moreNotes,omitempty"`
	MoreHosts int `json:"moreHosts,omitempty"`
	// Stamp changes when what the list shows may have (memory.Stamp):
	// the window's focus asks for it alone (stamp) and reads the list
	// again only when it changed.
	Stamp string `json:"stamp,omitempty"`
}

// deskMemoryNote is one note. ReadOnly: another project's, changed from
// that project.
type deskMemoryNote struct {
	ID       string   `json:"id"`
	Scope    string   `json:"scope"`
	Project  string   `json:"project"`
	Folder   string   `json:"folder,omitempty"`
	Kind     string   `json:"kind"`
	Subject  string   `json:"subject"`
	Hosts    []string `json:"hosts"`
	Tags     []string `json:"tags"`
	Text     string   `json:"text"`
	Source   string   `json:"source"`
	Saved    int64    `json:"saved"`
	Updated  int64    `json:"updated"`
	Previous string   `json:"previous,omitempty"`
	ReadOnly bool     `json:"readOnly,omitempty"`
}

// deskMemoryHost is one machine Kyro worked on, its visits newest first:
// in a list its newest hostVisits (Activities says how many there are),
// all of them for hosts with its id (Show what was done).
type deskMemoryHost struct {
	Key      string               `json:"key"`
	Label    string               `json:"label"`
	Address  string               `json:"address"`
	CT       string               `json:"ct"`
	Via      string               `json:"via"`
	Users    []string             `json:"users"`
	Aliases  []string             `json:"aliases"`
	Projects []string             `json:"projects"`
	First    int64                `json:"first"`
	Last     int64                `json:"last"`
	Activity []deskMemoryActivity `json:"activity"`
	// Activities is how many visits are recorded.
	Activities int `json:"activities"`
}

// hostVisits is how many of a machine's visits a list sends.
const hostVisits = 3

// deskMemoryActivity is one visit: what a turn ran on the machine.
type deskMemoryActivity struct {
	At       int64    `json:"at"`
	Project  string   `json:"project"`
	Session  string   `json:"session"`
	Commands []string `json:"commands"`
	OK       bool     `json:"ok"`
}

// deskMemorySettings are the switches. Shared: Kyro Desktop uses Kyro
// Code's memory and imported skills (share_with_kyro_code); SharedAvailable:
// it can (the installed app, with Kyro Code's home reachable); Where: the
// folder memory is kept in now. CodeNotes and CodeImports: what Kyro Code
// keeps that sharing brings (its notes, its skills added from links), for
// the question before sharing is turned off.
type deskMemorySettings struct {
	On              bool   `json:"on"`
	Auto            bool   `json:"auto"`
	Shared          bool   `json:"shared"`
	SharedAvailable bool   `json:"sharedAvailable"`
	Where           string `json:"where"`
	CodeNotes       int    `json:"codeNotes,omitempty"`
	CodeImports     int    `json:"codeImports,omitempty"`
}

// deskMemoryCounts are yours, this project's notes and the machines.
type deskMemoryCounts struct {
	Yours    int `json:"yours"`
	Project  int `json:"project"`
	Machines int `json:"machines"`
}

func deskMemory(raw json.RawMessage) (any, error) {
	var req deskMemoryRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return nil, err
	}
	s, err := config.Load()
	if err != nil {
		return nil, err
	}
	folder := deskFolder(req.Folder)
	slug := config.ProjectSlug(config.ProjectFolder(folder))
	st := memory.Open(config.MemoryRoot(s), memory.Options{Guard: func(text string) error { return tools.MemoryGuard(text) }})
	st.SetFolder(slug, config.ProjectFolder(folder))
	scope := memory.Scope(strings.TrimSpace(req.Scope))
	res := deskMemoryResult{}
	note := func(n memory.Note) deskMemoryNote {
		out := deskMemoryNote{ID: memory.Ref(n, slug), Scope: string(n.Scope), Project: n.Project, Kind: n.Kind, Subject: n.Subject,
			Hosts: nonNil(n.Hosts), Tags: nonNil(n.Tags), Text: n.Text, Source: n.Source, Saved: n.Saved.UnixMilli(), Previous: n.Previous}
		if !n.Updated.IsZero() {
			out.Updated = n.Updated.UnixMilli()
		}
		if n.Scope == memory.Project && n.Project != "" {
			out.Folder = st.Folder(n.Project)
			out.ReadOnly = n.Project != slug
		}
		return out
	}
	ref := func() (memory.Scope, string, string, error) {
		sc, p, id, ok := memory.ParseRef(req.ID, slug)
		if !ok {
			return "", "", "", fmt.Errorf("there is no memory note %q", req.ID)
		}
		if sc == memory.Project && p != slug {
			return "", "", "", errors.New("that note is another project's: change it from that project")
		}
		return sc, p, id, nil
	}
	kind := ""
	if req.Kind != nil && (req.Action == "" || req.Action == "list" || req.Action == "search") {
		kind = *req.Kind
	}
	switch req.Action {
	case "", "list", "get_settings", "hosts":
	case "stamp":
		// The window's focus: whether to read the list again. Nothing is
		// read or counted (a list reads every note).
		return deskMemoryResult{Notes: []deskMemoryNote{}, Hosts: []deskMemoryHost{}, Stamp: st.Stamp(scope, slug)}, nil
	case "search":
		for _, h := range st.Search(memory.Query{Text: req.Query, Project: slug, Scope: scope, Limit: 50}) {
			switch {
			case h.Note != nil:
				if kind == "" || h.Note.Kind == kind {
					res.Notes = append(res.Notes, note(*h.Note))
				}
			case h.Host != nil:
				res.Hosts = append(res.Hosts, deskHost(*h.Host, hostVisits))
			}
		}
	case "add":
		if req.Text == nil || strings.TrimSpace(*req.Text) == "" {
			return nil, errors.New("give the note's text")
		}
		n := memory.Note{Text: *req.Text, Source: "user", Scope: memory.Project, Project: slug}
		if scope == memory.User {
			n.Scope, n.Project = memory.User, ""
		}
		if req.Subject != nil {
			n.Subject = *req.Subject
		}
		if req.Kind != nil {
			n.Kind = *req.Kind
		}
		if n.Kind == "" {
			n.Kind = map[memory.Scope]string{memory.User: "user", memory.Project: "project"}[n.Scope]
		}
		if req.Hosts != nil {
			n.Hosts = *req.Hosts
		}
		saved, err := st.Add(n)
		if err != nil {
			return nil, deskMemoryErr(err)
		}
		res.Line = "Memory saved: " + saved.Text
	case "change":
		sc, p, id, err := ref()
		if err != nil {
			return nil, err
		}
		up, _, err := st.Update(sc, p, id, memory.Patch{Text: req.Text, Subject: req.Subject, Kind: req.Kind, Hosts: req.Hosts})
		if err != nil {
			return nil, deskMemoryErr(err)
		}
		res.Line = "Memory changed: " + up.Text
	case "move":
		sc, p, id, err := ref()
		if err != nil {
			return nil, err
		}
		if scope != memory.User && scope != memory.Project {
			return nil, errors.New("move a note to user (yours) or project (this project's)")
		}
		if sc == memory.User {
			p = slug // a note of yours moves to this project
		}
		up, _, err := st.Update(sc, p, id, memory.Patch{Scope: &scope})
		if err != nil {
			return nil, deskMemoryErr(err)
		}
		res.Line = "Memory moved to " + map[memory.Scope]string{memory.User: "yours (every project)", memory.Project: "this project's"}[up.Scope] + ": " + up.Text
	case "undo":
		sc, p, id, err := ref()
		if err != nil {
			return nil, err
		}
		up, err := st.Undo(sc, p, id)
		if err != nil {
			return nil, deskMemoryErr(err)
		}
		res.Line = "Memory back to: " + up.Text
	case "delete":
		sc, p, id, err := ref()
		if err != nil {
			return nil, err
		}
		gone, err := st.Forget(sc, p, id)
		if err != nil {
			return nil, deskMemoryErr(err)
		}
		res.Line = "Memory deleted: " + gone.Text
	case "host_forget":
		h, ok := st.Host(req.ID)
		if !ok {
			return nil, fmt.Errorf("memory has no machine %q", req.ID)
		}
		if err := st.ForgetHost(h.Key); err != nil {
			return nil, err
		}
		res.Line = "Kyro forgot the machine " + h.Label() + "."
	case "set_settings":
		var v struct {
			On, Auto, Shared *bool
		}
		if err := json.Unmarshal(req.Value, &v); err != nil {
			return nil, errors.New("the switches are on, auto and shared, each true or false")
		}
		sharedBefore := s.SharesWithCode()
		if v.On != nil {
			s.Memory = map[bool]string{true: "", false: "off"}[*v.On]
		}
		if v.Auto != nil {
			s.MemoryAuto = map[bool]string{true: "", false: "off"}[*v.Auto]
		}
		if v.Shared != nil {
			if *v.Shared {
				s.ShareWithCode = nil
			} else {
				off := false
				s.ShareWithCode = &off
			}
		}
		if err := s.Save(); err != nil {
			return nil, err
		}
		var said []string
		if v.On != nil || v.Auto != nil {
			said = append(said, "Sessions take it at their next new conversation.")
		}
		if v.Shared != nil && *v.Shared != sharedBefore {
			// Each session's core takes its memory folder once, as it
			// starts (main.go's memRoot): the sessions opened after this
			// share or not, an open one keeps its folder until it ends.
			// What turning it off leaves with Kyro Code the window asks
			// about first (codeNotes, codeImports).
			said = append(said, "Sharing with Kyro Code applies to the sessions opened from now on: an open session keeps the memory it started with until it ends.")
		}
		res.Line = strings.TrimSpace("Saved. " + strings.Join(said, " "))
		st = memory.Open(config.MemoryRoot(s), memory.Options{})
	default:
		return nil, fmt.Errorf("unknown memory action %q", req.Action)
	}
	// Taken before the list is read: a note saved while it is read
	// changes the next stamp.
	res.Stamp = st.Stamp(scope, slug)
	hostList := func() {
		all := st.Hosts()
		if req.HostLimit > 0 && len(all) > req.HostLimit {
			res.MoreHosts, all = len(all)-req.HostLimit, all[:req.HostLimit]
		}
		for _, h := range all {
			res.Hosts = append(res.Hosts, deskHost(h, hostVisits))
		}
	}
	switch req.Action {
	case "search":
	case "hosts":
		if req.ID == "" {
			hostList()
			break
		}
		// One machine with every visit (Show what was done).
		h, ok := st.Host(req.ID)
		if !ok {
			return nil, fmt.Errorf("memory has no machine %q", req.ID)
		}
		res.Hosts = append(res.Hosts, deskHost(h, 0))
	default:
		var notes []memory.Note
		list := func(sc memory.Scope, p string) {
			for _, n := range st.Notes(sc, p) {
				if kind == "" || n.Kind == kind {
					notes = append(notes, n)
				}
			}
		}
		switch scope {
		case memory.User:
			list(memory.User, "")
		case memory.Project:
			list(memory.Project, slug)
		case memory.All:
			list(memory.All, "") // yours and every project's
		default:
			list(memory.User, "")
			list(memory.Project, slug)
		}
		if req.Limit > 0 && len(notes) > req.Limit {
			res.MoreNotes, notes = len(notes)-req.Limit, notes[:req.Limit]
		}
		for _, n := range notes {
			res.Notes = append(res.Notes, note(n))
		}
		hostList()
	}
	if res.Notes == nil {
		res.Notes = []deskMemoryNote{}
	}
	if res.Hosts == nil {
		res.Hosts = []deskMemoryHost{}
	}
	u, p, h := st.Count(slug)
	res.Counts = deskMemoryCounts{Yours: u, Project: p, Machines: h}
	_, codeOK := config.CodeHome()
	res.Settings = deskMemorySettings{On: s.MemoryOn(), Auto: s.MemoryAutoOn(), Shared: s.SharesWithCode() && codeOK,
		SharedAvailable: product.Get().ID == product.KyroDesktop.ID && codeOK, Where: config.MemoryRoot(s)}
	if res.Settings.SharedAvailable {
		res.Settings.CodeNotes, res.Settings.CodeImports = codeShares()
	}
	// The line is the window's own words, a note's text the user's: neither
	// is the command line's (deskWords would make "Kyro Code" Kyro Desktop).
	res.Line = plain(res.Line)
	return res, nil
}

// codeShares is what Kyro Code keeps that Kyro Desktop uses while it
// shares with it: the notes in its memory (by their files' names, none
// read) and its imports (skills added from links); 0 and 0 where Kyro
// Code's home is not there.
func codeShares() (notes, imports int) {
	home, ok := config.CodeHome()
	if !ok {
		return 0, 0
	}
	notes = memory.Open(filepath.Join(home, "memory"), memory.Options{}).CountAllFiles()
	return notes, codeImports(home)
}

// codeImports is how many imports (kyro skill add) Kyro Code's home holds.
func codeImports(home string) int {
	n := 0
	entries, _ := os.ReadDir(filepath.Join(home, "plugins"))
	for _, en := range entries {
		if en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
			if r, ok := skillimport.ReadRecord(filepath.Join(home, "plugins", en.Name())); ok && r.Format != "" {
				n++ // an import: a plugin added the old way (format "") is Kyro Code's alone
			}
		}
	}
	return n
}

// deskHost is a machine as the window shows it, with its newest visits
// (at most visits of them; 0: all).
func deskHost(h memory.Host, visits int) deskMemoryHost {
	out := deskMemoryHost{Key: h.Key, Label: h.Label(), Address: h.Address, CT: h.CT, Via: h.Via, Users: nonNil(h.Users), Aliases: nonNil(h.Aliases),
		Projects: nonNil(h.Projects), First: h.First.UnixMilli(), Last: h.Last.UnixMilli(), Activity: []deskMemoryActivity{}, Activities: len(h.Activity)}
	for i := len(h.Activity) - 1; i >= 0; i-- { // newest first
		if visits > 0 && len(out.Activity) == visits {
			break
		}
		a := h.Activity[i]
		out.Activity = append(out.Activity, deskMemoryActivity{At: a.At.UnixMilli(), Project: a.Project, Session: a.Session, Commands: nonNil(a.Commands), OK: a.OK})
	}
	return out
}

// deskMemoryErr says a store's error plainly.
func deskMemoryErr(err error) error {
	switch {
	case errors.Is(err, memory.ErrSecret):
		return errors.New("this looks like it holds a password, key or token, and memory never keeps those; save how to get in instead (for example: key login as root)")
	case errors.Is(err, memory.ErrTooLong):
		return errors.New("a memory note holds one fact in at most 600 characters: split it into notes of their own")
	case errors.Is(err, memory.ErrFull):
		return errors.New("memory holds 1,000 notes there, the most it keeps: delete or merge some first")
	}
	return err
}

// nonNil is a list as JSON shows it: [] for none.
func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}
