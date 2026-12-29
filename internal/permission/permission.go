// Package permission decides, for each tool call the model wants to make,
// whether it runs straight away, needs the user's say-so, or is refused.
package permission

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// Mode is the user's chosen level of trust.
type Mode int

const (
	Ask Mode = iota
	Auto
	Full
)

// ParseMode reads "ask", "auto" or "full" (any case).
func ParseMode(s string) (Mode, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "ask":
		return Ask, true
	case "auto":
		return Auto, true
	case "bypass", "full":
		return Full, true
	}
	return Ask, false
}

func (m Mode) String() string {
	switch m {
	case Ask:
		return "ask"
	case Auto:
		return "auto"
	case Full:
		return "bypass"
	}
	return fmt.Sprintf("mode(%d)", int(m))
}

// Decision is what happens to a tool call.
type Decision int

const (
	Allow Decision = iota
	AskUser
	Deny
)

func (d Decision) String() string {
	switch d {
	case Allow:
		return "allow"
	case AskUser:
		return "ask"
	case Deny:
		return "deny"
	}
	return fmt.Sprintf("decision(%d)", int(d))
}

// Category says what kind of effect a tool call has.
type Category string

const (
	CatRead     Category = "read"
	CatEdit     Category = "edit"
	CatShell    Category = "shell"
	CatWeb      Category = "web"
	CatDelete   Category = "delete"
	CatDiscard  Category = "discard"
	CatLeave    Category = "leave"
	CatStop     Category = "stop"
	CatSystem   Category = "system"
	CatSecrets  Category = "secrets"
	CatUnclear  Category = "unclear"
	CatDisaster Category = "disaster"
	// CatKyro is a change to Kyro's own files (KYRO.md, .kyro, ~/.kyro): the
	// user is asked every time, in every mode. CatKyroDelete is deleting
	// one: refused in every mode.
	CatKyro       Category = "kyro"
	CatKyroDelete Category = "kyro-delete"
	// CatSecretUse is a command that uses a password or key the user typed
	// into the chat ($KYRO_SECRET_1): asked every time, but in Bypass.
	CatSecretUse Category = "secret-use"
	// CatKyroSecret is reading Kyro's own sign-ins or its keys file, or a
	// folder that holds them: asked every time, in every mode, Bypass
	// included, as a change to Kyro's own files is.
	CatKyroSecret Category = "kyro-secret"
	// CatUnboxed is a command that asks to run outside the sandbox: asked
	// every time, and refused where no one is asked (Bypass).
	CatUnboxed Category = "unboxed"
	// CatOtherStop is a stop of a program Kyro did not start (see
	// Checker.Procs), CatRunAs running a program as another user or with
	// more rights, CatAccount a change to a user account or its rights, and
	// CatDesktopInput keys pressed or clicks on the desktop, where they
	// reach the user's own windows and prompts: asked every time, in every
	// mode, Bypass included, and refused where no one can be asked.
	CatOtherStop    Category = "stop-other"
	CatRunAs        Category = "run-as"
	CatAccount      Category = "account"
	CatDesktopInput Category = "desktop-input"
	CatOther        Category = "other"
)

// Reason strings shown to the user.
const (
	reasonRead      = "reads files"
	reasonEdit      = "edits files"
	reasonShell     = "runs a command"
	reasonWeb       = "uses the web"
	reasonWebAct    = "acts on a page of another site"
	reasonDelete    = "deletes files"
	reasonDiscard   = "can throw away work"
	reasonLeave     = "sends something off this machine"
	reasonStop      = "stops a process or service"
	reasonSystem    = "changes the system"
	reasonSecrets   = "reads a secret file"
	reasonUnclear   = "command is hard to read safely"
	reasonDisaster  = "could destroy the system"
	reasonOutside   = "writes outside the project"
	reasonOther     = "uses a helper tool"
	reasonExternal  = "uses an outside tool"
	reasonExtRead   = "uses an outside tool that only reads"
	reasonExtWipe   = "uses an outside tool that can delete or overwrite"
	reasonAddress   = "address is not a web page or a file"
	reasonConfig    = "changes Kyro's or git's settings"
	reasonKyro      = "changes one of Kyro's own files: asked every time"
	reasonKyroGone  = "would delete one of Kyro's own files: Kyro never deletes them"
	reasonSecretUse = "uses a password or key you typed into the chat: asked every time"
	reasonKyroRead  = "reads Kyro's own sign-ins or keys: asked every time"
	reasonUnboxed   = "runs outside the sandbox: asked every time"
	reasonOtherStop = "stops a program Kyro did not start: asked every time"
	reasonRunAs     = "runs a program as another user or with more rights: asked every time"
	reasonAccount   = "changes a user account: asked every time"
	reasonDesktop   = "presses keys or clicks on the desktop: asked every time"
)

func reasonFor(c Category) string {
	switch c {
	case CatRead:
		return reasonRead
	case CatEdit:
		return reasonEdit
	case CatShell:
		return reasonShell
	case CatWeb:
		return reasonWeb
	case CatDelete:
		return reasonDelete
	case CatDiscard:
		return reasonDiscard
	case CatLeave:
		return reasonLeave
	case CatStop:
		return reasonStop
	case CatSystem:
		return reasonSystem
	case CatKyro:
		return reasonKyro
	case CatKyroDelete:
		return reasonKyroGone
	case CatSecretUse:
		return reasonSecretUse
	case CatKyroSecret:
		return reasonKyroRead
	case CatUnboxed:
		return reasonUnboxed
	case CatOtherStop:
		return reasonOtherStop
	case CatRunAs:
		return reasonRunAs
	case CatAccount:
		return reasonAccount
	case CatDesktopInput:
		return reasonDesktop
	case CatSecrets:
		return reasonSecrets
	case CatUnclear:
		return reasonUnclear
	case CatDisaster:
		return reasonDisaster
	}
	return reasonOther
}

// rank orders categories from harmless to most dangerous. For shell lines the
// strictest finding wins: disaster > unclear > secrets > system > leave >
// discard > delete > stop > shell.
func rank(c Category) int {
	switch c {
	case CatOther:
		return 0
	case CatRead:
		return 1
	case CatEdit:
		return 2
	case CatWeb:
		return 3
	case CatShell:
		return 4
	case CatStop:
		return 5
	case CatDelete:
		return 6
	case CatDiscard:
		return 7
	case CatLeave:
		return 8
	case CatSystem:
		return 9
	case CatSecrets:
		return 10
	case CatUnclear:
		return 11
	case CatKyro:
		return 12
	case CatKyroDelete:
		return 13
	case CatSecretUse, CatKyroSecret, CatOtherStop, CatRunAs, CatAccount, CatDesktopInput:
		return 12
	case CatDisaster:
		return 14
	}
	return 4
}

func stricter(a, b Category) Category {
	if rank(b) > rank(a) {
		return b
	}
	return a
}

// Verdict is the answer for one tool call.
type Verdict struct {
	Decision Decision
	Category Category
	Reason   string // short, plain, lower-case phrase shown to the user
	Detail   string // the sub-command or path that caused it
	// WritesProject is set for shell lines that write a file in the project
	// where Kyro can see it (a redirection, cp, sed -i, git stash...): the
	// roles that change nothing are refused them.
	WritesProject bool
	// PlansOnly is set with WritesProject when every such file is a plan
	// file (.kyro/plans/*.md), which the review phases may still write.
	PlansOnly bool
	// Flags are the risky kinds the check found in the call, each once, in
	// FlagOrder: what it deletes, sends out, stops, changes on the system,
	// throws away, the secrets it reads, a disaster. They are the same in
	// every mode, whatever was decided, and the screen names each on the
	// call's line.
	Flags []Category
	// Unasked is set in Bypass on a call allowed only because of the mode:
	// Auto would have asked about it, or blocked it.
	Unasked bool
	// Refusal, on a Deny, is the tool's own answer to a call it refuses
	// before anything runs: the model is told it as the tool would tell
	// it, and no one is asked.
	Refusal string
	// Ask, on an AskUser, is the question put to the user with what the
	// call would do, when the check words it itself ("Stop ssh.exe (PID
	// 812), which Kyro did not start? ..."); Unanswered is what the model
	// is told where no one can be asked (kyro -p, /bench): why it did not
	// run and what to do instead.
	Ask, Unanswered string
	// Declined, on an AskUser, is what the model is told after the user
	// says no, when the check words it: what else to do (a write into a
	// skill folder: Kyro's own install). "" for the plain words.
	Declined string
}

// FlagOrder is the order a call's danger flags are named in: deletes,
// sends out, stops, system, discards, secrets, disaster.
var FlagOrder = []Category{CatDelete, CatLeave, CatStop, CatSystem, CatDiscard, CatSecrets, CatDisaster}

// flagOf is the danger flag a kind of finding raises ("" for none): a
// typed password used, or Kyro's own sign-ins read, are secrets too.
func flagOf(c Category) Category {
	switch c {
	case CatSecretUse, CatKyroSecret:
		return CatSecrets
	case CatOtherStop:
		return CatStop
	case CatRunAs, CatAccount, CatDesktopInput:
		return CatSystem
	case CatDelete, CatLeave, CatStop, CatSystem, CatDiscard, CatSecrets, CatDisaster:
		return c
	}
	return ""
}

// flagsOf are the danger flags of kinds, each once, in FlagOrder (nil for
// none).
func flagsOf(kinds ...Category) []Category {
	seen := map[Category]bool{}
	for _, k := range kinds {
		if f := flagOf(k); f != "" {
			seen[f] = true
		}
	}
	var out []Category
	for _, f := range FlagOrder {
		if seen[f] {
			out = append(out, f)
		}
	}
	return out
}

// kindSet is the risky kinds a judgement met on its way, as danger flags:
// one bit for each in FlagOrder. The strictest decides the call; the
// others are still named on its line.
type kindSet uint8

// add is s with the danger flag of c (s itself when c raises none).
func (s kindSet) add(c Category) kindSet {
	f := flagOf(c)
	for i, k := range FlagOrder {
		if k == f {
			return s | 1<<i
		}
	}
	return s
}

// without is s less the danger flag of c: a kind the check met, then
// found harmless after all (a delete in Kyro's scratch folder).
func (s kindSet) without(c Category) kindSet {
	return s &^ kindSet(0).add(c)
}

// has reports the danger flag of c in s.
func (s kindSet) has(c Category) bool {
	f := kindSet(0).add(c)
	return f != 0 && s&f == f
}

// list is the kinds in s, in FlagOrder.
func (s kindSet) list() []Category {
	var out []Category
	for i, k := range FlagOrder {
		if s&(1<<i) != 0 {
			out = append(out, k)
		}
	}
	return out
}

// FlagLabel is how the screen names a danger flag: DELETES, SENDS OUT,
// STOPS, SYSTEM, DISCARDS, SECRETS or DISASTER ("" for a kind that is not
// one).
func FlagLabel(c Category) string {
	switch flagOf(c) {
	case CatDelete:
		return "DELETES"
	case CatLeave:
		return "SENDS OUT"
	case CatStop:
		return "STOPS"
	case CatSystem:
		return "SYSTEM"
	case CatDiscard:
		return "DISCARDS"
	case CatSecrets:
		return "SECRETS"
	case CatDisaster:
		return "DISASTER"
	}
	return ""
}

// Rules are the user's saved patterns, e.g. `run_shell_command(npm test)`,
// `write_file(src/*)` or a bare tool name such as `web_fetch`.
type Rules struct {
	Allow, Ask, Deny []string
	AllowDisasters   bool // only honoured in Full mode
}

// Checker holds everything needed to judge tool calls for one project.
type Checker struct {
	Root  string // absolute project root
	Home  string // user home dir (for ~ and secret paths)
	Mode  Mode
	Rules Rules
	// Scratch is Kyro's own scratch folder, given to commands as $KYRO_TMP:
	// what is made there is throwaway, so deleting it asks nothing in Auto.
	Scratch string
	// KyroHome is Kyro's own folder (~/.kyro, or KYRO_HOME); its files, but
	// the scratch folders in it, are Kyro's own (see CatKyro).
	KyroHome string
	// ToolCategories judges outside tools (MCP servers) by what they say
	// about themselves: CatRead for read-only tools, CatDelete for
	// destructive ones. Tools not listed are CatOther.
	ToolCategories map[string]Category
	// Sandbox is set when the system holds commands to the folders they may
	// write to: one that asks to run outside is then asked about.
	Sandbox bool
	// Host is the machine the file tools and shell commands work on in
	// host mode (user@host), "" for this one; HostRoot is the folder there
	// the work is in, HostHome its home folder and HostScratch the
	// scratch folder Kyro made there ($KYRO_TMP on the host).
	Host, HostRoot, HostHome, HostScratch string
	remote                                bool // judging a call on the host (see onHost)
	// Page gives the address of the page a browser call acts on, as the
	// model was last told it ("" when none is open), and what the call does
	// there in words ("click button "Save""); nil where there is no browser.
	Page func(args map[string]any) (address, what string)
	// Procs lists the processes that run, for a command that stops one it
	// names written out (a PID, a program's name): a process is Own when
	// this Kyro started it. Stopping any other is asked in every mode (see
	// CatOtherStop). nil, or an error, leaves every stop to the mode.
	Procs func() ([]Proc, error)
	// PowerShell is set when the shell that runs the commands is
	// PowerShell (Windows without Git Bash): a line is read as PowerShell's,
	// where kill is Stop-Process and start Start-Process.
	PowerShell bool
}

// Tools that never need a question: they only touch the harness's own state,
// run the project's own checks, or start a subagent (whose every step is
// judged by the same checker).
var helperTools = map[string]bool{
	"agent":          true,
	"todo_write":     true,
	"workflow":       true,
	"ask_user":       true,
	"approve_plan":   true, // asks the user itself and records the answer in Kyro's own store
	"memory":         true,
	"session_search": true,
	"mcp_search":     true, // lists the connected servers' tools
	"verify":         true,
	"skill":          true,
	"jobs":           true, // reads, waits for and stops only work Kyro itself started
	"codemode":       true, // a script whose every tool call is judged by the same checker
}

var readTools = map[string]bool{"read_file": true, "glob": true, "grep_search": true, "lsp": true}
var editTools = map[string]bool{"write_file": true, "edit": true}
var webTools = map[string]bool{"web_search": true, "web_fetch": true, "screenshot": true, "browser": true}

// FileReads is the test for a tool that reads many files of the project by
// itself, as repo_map does: whether a file may be read without asking. It
// says no, in every mode, to a file that may hold secrets and to one a
// deny or ask rule for read_file or grep_search names. The test is for one
// goroutine.
func (c *Checker) FileReads() func(abs string) bool {
	c = c.local()
	pe := c.paths()
	var rules []string
	for _, p := range append(append([]string{}, c.Rules.Deny...), c.Rules.Ask...) {
		if r, ok := parseRule(p); ok && (globMatch(r.tool, "read_file") || globMatch(r.tool, "grep_search")) {
			rules = append(rules, p)
		}
	}
	return func(p string) bool {
		abs := pe.abs(p, pe.root)
		if pe.secret(abs) {
			return false
		}
		if len(rules) == 0 {
			return true
		}
		args := pe.ruleArgs(abs, abs)
		return !c.matchTool(rules, "read_file", args) && !c.matchTool(rules, "grep_search", args)
	}
}

func (c *Checker) paths() *pathEnv {
	if c.remote {
		return newHostPathEnv(c.Root, c.Home, c.Scratch)
	}
	root := c.Root
	if root == "" {
		root, _ = os.Getwd()
	}
	home := c.Home
	if home == "" {
		home, _ = os.UserHomeDir()
	}
	pe := newPathEnv(root, home, c.Scratch)
	pe.ps = c.PowerShell
	kh := c.KyroHome
	if kh == "" && home != "" {
		kh = filepath.Join(home, ".kyro")
	}
	pe.setKyroHome(kh, c.Scratch)
	for _, d := range otherAppHomes(home) {
		pe.setAppHome(d)
	}
	return pe
}

// toolCall is the judged shape of a non-shell tool call before rules apply.
type toolCall struct {
	cat     Category
	reason  string
	detail  string
	helper  bool     // todo_write and friends: allowed in every mode
	refuse  bool     // never allowed, whatever the mode or the rules
	acts    bool     // acts on a site: no remembered use of the web covers it
	ruleArg []string // strings a rule's argument may match
	// ask, noOne and declined are the check's own words (see Verdict).
	ask, noOne, declined string
}

// local is the checker for calls on this machine: without the rules kept
// for hosts.
func (c *Checker) local() *Checker {
	l := *c
	l.Host = ""
	l.Rules.Allow, l.Rules.Ask, l.Rules.Deny = localRules(c.Rules.Allow), localRules(c.Rules.Ask), localRules(c.Rules.Deny)
	return &l
}

// Tool judges one tool call. In Bypass, a call allowed only because of
// the mode is marked Unasked: judged again as in Auto, it would have been
// asked about, or blocked.
func (c *Checker) Tool(name string, args map[string]any) Verdict {
	if c.Procs != nil {
		cc := *c
		cc.Procs = onceProcs(c.Procs) // listed once for both judgements
		c = &cc
	}
	v := c.tool(name, args)
	if c.Mode == Full && v.Decision == Allow {
		auto := *c
		auto.Mode = Auto
		v.Unasked = auto.tool(name, args).Decision != Allow
	}
	if c.Sandbox && c.Host == "" && name == "run_shell_command" && wantsOutside(args) {
		return c.outside(v)
	}
	return v
}

// wantsOutside reports whether a command asks to run outside the sandbox.
// Anything but a plain no counts as asking.
func wantsOutside(args map[string]any) bool {
	switch strings.ToLower(argString(args, "outside_sandbox")) {
	case "", "false":
		return false
	}
	return true
}

// outside judges a command that asks to run outside the sandbox, after v,
// the answer it gets inside: what is denied stays denied, everything else
// is the user's to say, whatever the rules allow, and Bypass, where no one
// is asked, refuses it.
func (c *Checker) outside(v Verdict) Verdict {
	switch {
	case v.Decision == Deny:
		return v
	case c.Mode == Full:
		v.Decision, v.Unasked = Deny, false
		v.Refusal = "Not run: in Bypass no command leaves the sandbox, as no one is asked. Write inside the project or $KYRO_TMP, or say what has to be written elsewhere: the user can add a folder in /settings, Sandbox."
	case v.Decision == AskUser:
		v.Reason = strings.TrimSuffix(v.Reason, ": asked every time") + ", and " + reasonUnboxed
		if v.Ask != "" {
			v.Ask += " It runs outside the sandbox too."
		}
	default:
		v.Decision, v.Reason = AskUser, reasonUnboxed
	}
	v.Category = CatUnboxed
	return v
}

func (c *Checker) tool(name string, args map[string]any) Verdict {
	if c.Host != "" && hostTools[name] {
		return c.onHost().tool(name, args)
	}
	if !c.remote {
		c = c.local()
	}
	if name == "run_shell_command" {
		return c.Shell(c.shellLine(args))
	}
	if name == "try_checks" {
		return c.tryChecks(args)
	}
	if lines := checkLines(name, args); len(lines) > 0 {
		return c.judgeChecks(name, lines)
	}
	tc := c.judgeTool(name, args)
	if (name == "write_file" || name == "edit") && tc.cat != CatKyro && tc.cat != CatKyroDelete && argsNameSecret(args) {
		// Kyro writes the typed password itself where the model wrote its name.
		tc.cat, tc.reason = CatSecretUse, reasonSecretUse
	}
	v := Verdict{Category: tc.cat, Reason: tc.reason, Detail: tc.detail, Flags: flagsOf(tc.cat), Ask: tc.ask, Unanswered: tc.noOne, Declined: tc.declined}
	switch {
	case tc.refuse, c.matchTool(c.Rules.Deny, name, tc.ruleArg):
		v.Decision = Deny
	case tc.cat == CatKyro || tc.cat == CatKyroDelete || tc.cat == CatSecretUse || tc.cat == CatKyroSecret: // no rule lets it through unasked
		v.Decision = c.modeDecision(tc.cat, false, false)
	case c.matchTool(c.Rules.Ask, name, tc.ruleArg):
		v.Decision = AskUser
	case c.matchTool(c.Rules.Allow, name, tc.ruleArg), !tc.acts && c.kindAllowsTool(tc.cat, name):
		v.Decision = Allow
	default:
		v.Decision = c.modeDecision(tc.cat, false, tc.helper)
	}
	return v
}

func (c *Checker) judgeTool(name string, args map[string]any) toolCall {
	pe := c.paths()
	switch {
	case readTools[name]:
		key := "file_path"
		if name == "glob" || name == "grep_search" {
			key = "path"
		}
		raw := toolPath(args, key)
		abs := pe.abs(raw, pe.root)
		tc := toolCall{cat: CatRead, reason: reasonRead, detail: raw, ruleArg: pe.ruleArgs(raw, abs)}
		if tc.detail == "" {
			tc.detail = argString(args, "pattern")
		}
		secret := pe.secret(abs)
		if !secret && name == "grep_search" {
			// A search reads every file under its folder that its glob lets
			// through: a folder holding a secret folder (home, ~/.config...)
			// reads that too, and a glob naming secret files reads them.
			secret = pe.holdsSecret(abs) || pe.secretGlob(toolPath(args, "glob"), abs)
		}
		if !secret && name == "glob" {
			// A plain (glob-free) pattern names a file directly.
			if p := argString(args, "pattern"); p != "" && !hasGlob(p) {
				secret = pe.secret(pe.abs(p, abs))
			} else if p != "" && secretBase(path.Base(p)) {
				secret = true
			}
		}
		if secret {
			tc.cat, tc.reason = secretCat(pe)
		}
		return tc
	case name == "repo_map":
		// It leaves out by itself what may not be read (see FileReads).
		focus := toolPath(args, "focus")
		return toolCall{cat: CatRead, reason: reasonRead, detail: focus, ruleArg: pe.ruleArgs(focus, pe.abs(focus, pe.root))}
	case editTools[name]:
		raw := toolPath(args, "file_path")
		abs := pe.abs(raw, pe.root)
		tc := toolCall{cat: CatEdit, reason: reasonEdit, detail: raw, ruleArg: pe.ruleArgs(raw, abs)}
		if h, ok := pe.skillWrite(abs, raw); ok {
			// Into a skill folder, outside Kyro's own install: asked every
			// time, with what Kyro's install does instead.
			tc.cat = CatKyro
			tc.reason, tc.ask, tc.noOne, tc.declined = skillWords([]skillHit{h}, false)
			return tc
		}
		switch {
		case pe.kyroFile(abs):
			tc.cat, tc.reason = CatKyro, reasonKyro
		case pe.secret(abs):
			tc.cat, tc.reason = CatSecrets, reasonSecrets
		case pe.outsideWrite(abs):
			tc.cat, tc.reason = CatSystem, reasonOutside
		case pe.configFile(abs):
			tc.cat, tc.reason = CatSystem, reasonConfig
		}
		return tc
	case name == "web_search":
		raw := argString(args, "query")
		return toolCall{cat: CatWeb, reason: reasonWeb, detail: raw, ruleArg: []string{raw}}
	case name == "browser":
		return c.judgeBrowser(pe, args)
	case name == "screenshot" && strings.TrimSpace(argString(args, "url")) == "" && strings.TrimSpace(argString(args, "window")) != "":
		// A window of a program this session started: it only looks, and
		// the tool pictures no other window.
		return toolCall{cat: CatOther, reason: reasonOther, detail: "screenshot", helper: true, ruleArg: []string{""}}
	case webTools[name]:
		return c.judgeAddress(pe, name, argString(args, "url"))
	case name == "make_picture" || name == "retouch_picture" || name == "make_song":
		return c.judgeCloud(pe, name, args)
	case helperTools[name]:
		return toolCall{cat: CatOther, reason: reasonOther, detail: name, helper: true, ruleArg: []string{""}}
	}
	switch c.ToolCategories[name] {
	case CatRead:
		return toolCall{cat: CatRead, reason: reasonExtRead, detail: name, ruleArg: []string{""}}
	case CatDelete:
		return toolCall{cat: CatDelete, reason: reasonExtWipe, detail: name, ruleArg: []string{""}}
	}
	return toolCall{cat: CatOther, reason: reasonExternal, detail: name, ruleArg: []string{""}}
}

// judgeBrowser judges a call of the browser tool. Opening a page is judged
// by its address, as a screenshot of it is. Acting on a page of this
// machine (LocalPage) is testing it and asks nothing; acting on any other
// site uses the web there, and what is remembered for it is that site
// alone, never the web as a whole. The rest only looks at the page open.
func (c *Checker) judgeBrowser(pe *pathEnv, args map[string]any) toolCall {
	looks := toolCall{cat: CatOther, reason: reasonOther, detail: "browser", helper: true, ruleArg: []string{""}}
	switch strings.ToLower(strings.TrimSpace(argString(args, "action"))) {
	case "open":
		return c.judgeAddress(pe, "browser", argString(args, "url"))
	case "click", "type", "press", "select":
		if c.Page == nil {
			return looks
		}
		page, what := c.Page(args)
		if page == "" || LocalPage(page) {
			return looks // with no page open the tool only says so
		}
		host := page
		if u, err := url.Parse(page); err == nil && u.Host != "" {
			host = strings.ToLower(u.Host)
		}
		return toolCall{cat: CatWeb, reason: reasonWebAct, detail: what, ruleArg: []string{"act on " + host}, acts: true}
	}
	return looks
}

// LocalPage reports whether a page is this machine's own: a file, or one
// served at localhost, a name under it or a loopback address. A name that
// merely leads here is not taken for one.
func LocalPage(address string) bool {
	u, err := url.Parse(address)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "file":
		return u.Host == "" || strings.EqualFold(u.Host, "localhost")
	case "http", "https":
		h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if h == "localhost" || strings.HasSuffix(h, ".localhost") {
			return true
		}
		ip := net.ParseIP(h)
		return ip != nil && ip.IsLoopback()
	}
	return false
}

// judgeAddress judges the address web_fetch reads or screenshot and
// browser open. A file:// address is a read of that file. Those two hand
// their address to a browser and open anything without "://" as a local
// file, so for them an address starting with "-" (a browser option) or with
// any scheme but http, https and file is refused, and a plain path is a
// read of that file.
func (c *Checker) judgeAddress(pe *pathEnv, name, raw string) toolCall {
	u := strings.TrimSpace(raw)
	tc := toolCall{cat: CatWeb, reason: reasonWeb, detail: raw, ruleArg: []string{u}}
	refuse := func() toolCall {
		tc.cat, tc.reason, tc.refuse = CatUnclear, reasonAddress, true
		return tc
	}
	read := func(p string) toolCall {
		tc.cat, tc.reason = CatRead, reasonRead
		if abs := pe.abs(p, pe.root); pe.secret(abs) || pe.holdsSecret(abs) {
			tc.cat, tc.reason = secretCat(pe)
		}
		return tc
	}
	shot := name == "screenshot" || name == "browser"
	if shot && strings.HasPrefix(u, "-") {
		return refuse()
	}
	scheme, _, hasScheme := strings.Cut(u, "://")
	if !hasScheme {
		if shot && u != "" {
			return read(u)
		}
		return tc
	}
	switch strings.ToLower(scheme) {
	case "http", "https":
		return tc
	case "file":
		pu, err := url.Parse(u)
		if err != nil || pu.Host != "" && !strings.EqualFold(pu.Host, "localhost") {
			tc.cat, tc.reason = CatUnclear, reasonUnclear
			return tc
		}
		p := pu.Path
		if len(p) >= 3 && p[0] == '/' && p[2] == ':' { // file:///C:/x on Windows
			p = p[1:]
		}
		return read(p)
	}
	if shot {
		return refuse()
	}
	return tc
}

// secretCat is the kind of a read the path checks found secret: Kyro's
// own sign-ins or keys when they were among what it reads, else secrets.
func secretCat(pe *pathEnv) (Category, string) {
	if pe.kyroRead {
		return CatKyroSecret, reasonKyroRead
	}
	return CatSecrets, reasonSecrets
}

// modeDecision is the default before any rule applies.
func (c *Checker) modeDecision(cat Category, readOnly, helper bool) Decision {
	switch cat {
	case CatRead:
		return Allow
	case CatOther:
		if helper || c.Mode == Full {
			return Allow
		}
		return AskUser
	case CatEdit, CatWeb:
		if c.Mode == Ask {
			return AskUser
		}
		return Allow
	case CatShell:
		if c.Mode == Ask && !readOnly {
			return AskUser
		}
		return Allow
	case CatDisaster:
		if c.Mode == Full && c.Rules.AllowDisasters {
			return Allow
		}
		return Deny
	case CatKyro:
		return AskUser
	case CatKyroDelete:
		return Deny
	case CatSecretUse:
		if c.Mode == Full {
			return Allow
		}
		return AskUser
	case CatKyroSecret, CatOtherStop, CatRunAs, CatAccount, CatDesktopInput:
		return AskUser
	}
	// delete, discard, leave, stop, system, secrets, unclear
	if c.Mode == Full {
		return Allow
	}
	return AskUser
}

// shellLine is the line a run_shell_command call really runs: its command,
// as "cd <folder> && <command>" when it names a folder other than the
// project's root, so paths resolve against that folder and a folder outside
// the project is seen. The folder is resolved as the tool does it.
func (c *Checker) shellLine(args map[string]any) string {
	cmd := argString(args, "command")
	d := toolPath(args, "directory")
	if d == "" {
		return cmd
	}
	pe := c.paths()
	dir := pe.lexicalAbs(d, pe.root)
	if dir == pe.root {
		return cmd
	}
	return "cd " + shellQuote(dir) + " && " + strings.TrimSpace(cmd)
}

// reKeptSecret finds a password or key the user typed into the chat, which
// Kyro hands to the commands that name it.
var reKeptSecret = regexp.MustCompile(`\bKYRO_SECRET_[0-9]+\b`)

// argsNameSecret reports whether a tool call's arguments name a kept secret.
func argsNameSecret(args map[string]any) bool {
	b, _ := json.Marshal(args)
	return reKeptSecret.Match(b)
}

// Shell judges one shell command line.
func (c *Checker) Shell(command string) (v Verdict) {
	if !c.remote {
		c = c.local()
	}
	pe := c.paths()
	fs := classifyWith(command, pe)
	c.judgeOthers(fs)
	defer func() {
		other := false
		var kinds []Category
		for _, f := range fs {
			v.WritesProject = v.WritesProject || f.projWrite
			other = other || f.otherWrite
			kinds = append(kinds, f.Category, f.redirCat)
			kinds = append(kinds, f.kinds.list()...)
		}
		v.PlansOnly = v.WritesProject && !other
		if reKeptSecret.MatchString(command) { // a typed password used, in every mode
			kinds = append(kinds, CatSecretUse)
		}
		v.Flags = flagsOf(kinds...)
	}()
	secretUse := c.Mode != Full && reKeptSecret.MatchString(command)
	if len(fs) == 0 {
		if secretUse {
			return Verdict{Decision: AskUser, Category: CatSecretUse, Reason: reasonSecretUse, Detail: strings.TrimSpace(command)}
		}
		return Verdict{Decision: Allow, Category: CatShell, Reason: reasonShell, Detail: strings.TrimSpace(command)}
	}
	worst := strictest(fs)
	disastersOK := c.Mode == Full && c.Rules.AllowDisasters
	if !disastersOK {
		for _, f := range fs {
			if f.Category == CatDisaster {
				return verdictOf(Deny, f)
			}
		}
	}
	for _, f := range fs {
		if f.Category == CatKyroDelete { // Kyro's own files are never deleted, in any mode
			return verdictOf(Deny, f)
		}
	}
	line := normSpace(command)
	if f, ok := c.matchShell(c.Rules.Deny, line, fs); ok {
		return verdictOf(Deny, f)
	}
	for _, f := range fs {
		// A change to Kyro's own files, a read of its sign-ins, a stop of a
		// program Kyro did not start or a run as another user: asked every
		// time.
		switch f.Category {
		case CatKyro, CatKyroSecret, CatOtherStop, CatRunAs:
			asked := verdictOf(AskUser, f)
			if f.Category == CatKyro {
				skillVerdict(&asked, fs) // writes into skill folders: what they write, and Kyro's install
			}
			return asked
		}
	}
	for _, f := range fs {
		// A change to a user account, or keys pressed or clicks on the
		// desktop: asked every time too, after a run as another user in the
		// same line, which names the command.
		switch f.Category {
		case CatAccount, CatDesktopInput:
			return verdictOf(AskUser, f)
		}
	}
	if secretUse { // no saved rule lets a typed password go out unasked
		return Verdict{Decision: AskUser, Category: CatSecretUse, Reason: reasonSecretUse, Detail: strings.TrimSpace(command)}
	}
	if f, ok := c.matchShell(c.Rules.Ask, line, fs); ok {
		return verdictOf(AskUser, f)
	}
	// A command word nobody can read may be the very program a deny or ask
	// rule names, and no allow rule can say what it is.
	unknown, hdoc := false, false
	for _, f := range fs {
		if f.unknownCmd {
			if c.hasShellArgRule(c.Rules.Deny) || c.hasShellArgRule(c.Rules.Ask) {
				v := verdictOf(AskUser, f)
				v.Category, v.Reason = CatUnclear, reasonUnclear
				return v
			}
			unknown = true
		}
		hdoc = hdoc || f.hdoc
	}
	// An exact (wildcard-free) allow rule for the whole line covers all of
	// it; a line with a heredoc only with its body exactly as saved.
	for _, p := range c.Rules.Allow {
		r, ok := parseRule(p)
		if !ok || !globMatch(r.tool, "run_shell_command") {
			continue
		}
		if !r.hasArg {
			return verdictOf(Allow, worst)
		}
		if unknown || strings.Contains(r.arg, "*") {
			continue
		}
		if hdoc && strings.TrimSpace(r.arg) == strings.TrimSpace(command) || !hdoc && normSpace(r.arg) == line {
			return verdictOf(Allow, worst)
		}
	}
	// Otherwise every simple command must be allowed on its own.
	decision := Allow
	var culprit Finding
	for _, f := range fs {
		d := c.findingDecision(f)
		if d == Allow {
			continue
		}
		if d > decision || (d == decision && rank(f.Category) > rank(culprit.Category)) ||
			d == decision && f.Category == CatUnclear && culprit.Category == CatUnclear && rereads(f) && !rereads(culprit) {
			decision, culprit = d, f
		}
	}
	if decision == Allow {
		return verdictOf(Allow, worst)
	}
	if culprit.Category == CatUnclear && !rereads(culprit) {
		// An eval or source in the line leaves every variable after it
		// unknown: that is the part to name, even when it is allowed itself.
		for _, f := range fs {
			if rereads(f) {
				culprit.Detail = f.Detail
				break
			}
		}
	}
	return verdictOf(decision, culprit)
}

// findingDecision is the decision for one simple command, allow rules and
// mode defaults considered.
func (c *Checker) findingDecision(f Finding) Decision {
	if c.kindAllows(f) {
		if f.redirCat == "" || f.redirCat == CatShell {
			return Allow
		}
		return c.modeDecision(f.redirCat, false, false)
	}
	for _, p := range c.Rules.Allow {
		r, ok := parseRule(p)
		if !ok || !globMatch(r.tool, "run_shell_command") {
			continue
		}
		if !r.hasArg {
			return Allow
		}
		if f.unknownCmd {
			continue // nobody can say which program it is
		}
		pat := normSpace(r.arg)
		if !strings.Contains(pat, "*") {
			// An exact command, its redirections included; one that reads a
			// heredoc only as a whole line, its body with it.
			if !f.hdoc && (pat == normSpace(f.Detail) || f.Detail == f.cmdText && len(f.words) > 0 && pat == normSpace(f.words[0])) {
				return Allow
			}
			continue
		}
		// A wildcard rule covers the command itself; what its redirections do
		// is judged on its own, so `npm test*` cannot write to /etc.
		if globMatch(pat, normSpace(f.cmdText)) || (f.cmdText == "" && globMatch(pat, normSpace(f.Detail))) || len(f.words) > 0 && globMatch(pat, normSpace(f.words[0])) {
			if f.redirCat == "" || f.redirCat == CatShell {
				return Allow
			}
			return c.modeDecision(f.redirCat, false, false)
		}
	}
	return c.modeDecision(f.Category, f.readOnly, false)
}

// matchShell reports the first finding (or the whole line) a deny or ask
// rule matches. These rules are matched generously: the whole line, each
// simple command, the command without its redirections, and the command
// without wrappers such as sudo or env.
func (c *Checker) matchShell(patterns []string, line string, fs []Finding) (Finding, bool) {
	for _, p := range patterns {
		r, ok := parseRule(p)
		if !ok || !globMatch(r.tool, "run_shell_command") {
			continue
		}
		if !r.hasArg {
			return strictest(fs), true
		}
		pat := normSpace(r.arg)
		for _, f := range fs {
			for _, s := range append([]string{f.Detail, f.cmdText, f.effText}, f.words...) {
				if s != "" && globMatch(pat, normSpace(s)) {
					return f, true
				}
			}
		}
		if globMatch(pat, line) {
			return strictest(fs), true
		}
	}
	return Finding{}, false
}

// hasShellArgRule reports a shell rule that names a command.
func (c *Checker) hasShellArgRule(patterns []string) bool {
	for _, p := range patterns {
		if r, ok := parseRule(p); ok && r.hasArg && globMatch(r.tool, "run_shell_command") {
			return true
		}
	}
	return false
}

func (c *Checker) matchTool(patterns []string, tool string, args []string) bool {
	for _, p := range patterns {
		r, ok := parseRule(p)
		if !ok || !globMatch(r.tool, tool) {
			continue
		}
		if !r.hasArg {
			return true
		}
		for _, a := range args {
			if globMatch(r.arg, a) {
				return true
			}
		}
	}
	return false
}

func verdictOf(d Decision, f Finding) Verdict {
	return Verdict{Decision: d, Category: f.Category, Reason: f.Reason, Detail: f.Detail, Ask: f.ask, Unanswered: f.noOne}
}

func strictest(fs []Finding) Finding {
	var w Finding
	for i, f := range fs {
		if i == 0 || rank(f.Category) > rank(w.Category) ||
			f.Category == CatUnclear && w.Category == CatUnclear && rereads(f) && !rereads(w) {
			w = f
		}
	}
	return w
}

// rereads reports a command such as eval or source, which can change every
// variable after it: when several parts of a line are unclear, it is the
// reason to name, not a later command whose variable it left unknown.
func rereads(f Finding) bool {
	t := strings.TrimSpace(f.effText)
	if t == "" {
		t = strings.TrimSpace(f.cmdText)
	}
	w, _, _ := strings.Cut(t, " ")
	switch w {
	case "eval", "source", ".", "trap", "alias", "enable", "hash":
		return true
	}
	return false
}

type rule struct {
	tool   string
	arg    string
	hasArg bool
}

func parseRule(p string) (rule, bool) {
	p = strings.TrimSpace(p)
	if p == "" {
		return rule{}, false
	}
	i := strings.IndexByte(p, '(')
	if i < 0 {
		return rule{tool: p}, true
	}
	if !strings.HasSuffix(p, ")") || i == 0 {
		return rule{}, false
	}
	return rule{tool: strings.TrimSpace(p[:i]), arg: strings.TrimSpace(p[i+1 : len(p)-1]), hasArg: true}, true
}

// globMatch matches s against a pattern where `*` matches anything (spaces
// and slashes included) and every other character matches itself.
func globMatch(pattern, s string) bool {
	p, n := 0, 0
	star, mark := -1, 0
	for n < len(s) {
		switch {
		case p < len(pattern) && pattern[p] == '*':
			star, mark = p, n
			p++
		case p < len(pattern) && pattern[p] == s[n]:
			p++
			n++
		case star >= 0:
			p = star + 1
			mark++
			n = mark
		default:
			return false
		}
	}
	for p < len(pattern) && pattern[p] == '*' {
		p++
	}
	return p == len(pattern)
}

func normSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// toolPath is a file tool's path argument as the tools read it: with the
// spaces around it removed (tools.Resolve trims it before use), so " ~/x"
// is judged as the file the tool really opens.
func toolPath(args map[string]any, key string) string {
	return strings.TrimSpace(argString(args, key))
}

func argString(args map[string]any, key string) string {
	v, ok := args[key]
	if !ok || v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return fmt.Sprint(v)
}

// Pattern is the rule an "always allow for this project" answer should save:
// the tool and the exact command for the shell, the tool and the path for
// file tools, the tool and the address for web tools, and the bare tool name
// for everything else.
func Pattern(tool string, args map[string]any) string {
	var arg string
	switch {
	case tool == "run_shell_command":
		arg = strings.TrimSpace(argString(args, "command"))
	case tool == "glob" || tool == "grep_search":
		arg = toolPath(args, "path")
		if arg == "" {
			arg = "."
		}
	case readTools[tool] || editTools[tool]:
		arg = toolPath(args, "file_path")
	case tool == "web_search":
		arg = argString(args, "query")
	case webTools[tool]:
		arg = argString(args, "url")
	default:
		return tool
	}
	return tool + "(" + arg + ")"
}

// Pattern is like the package-level Pattern, but file paths inside the
// project are saved relative to the project root.
func (c *Checker) Pattern(tool string, args map[string]any) string {
	key := ""
	switch {
	case tool == "glob" || tool == "grep_search":
		key = "path"
	case readTools[tool] || editTools[tool]:
		key = "file_path"
	default:
		return Pattern(tool, args)
	}
	pe := c.paths()
	raw := toolPath(args, key)
	abs := pe.abs(raw, pe.root)
	if rel, ok := pe.rel(abs); ok {
		return tool + "(" + rel + ")"
	}
	return Pattern(tool, args)
}

// checkLines are the shell lines a verify or workflow call gives to run:
// verify's checks, and the checks a workflow start or a change of checks
// sets (every later verify runs those). verify with no checks of its own
// runs the project's checks only and stays a helper. A workflow start with
// no plan file runs nothing (it answers with the steps to plan first), so it
// stays a helper too.
func checkLines(name string, args map[string]any) []string {
	switch name {
	case "verify":
	case "workflow":
		switch strings.TrimSpace(argString(args, "action")) {
		case "start":
			if strings.TrimSpace(argString(args, "plan_file")) == "" {
				return nil
			}
		case "checks":
		default:
			return nil
		}
	default:
		return nil
	}
	return listArg(args["checks"])
}

// listArg reads a list of commands the way the tools may get it: an array
// (items that are not strings as the tools print them), or a string holding
// a JSON array or one command. Blank items run nothing and are left out.
func listArg(v any) []string {
	var raw []string
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			if x == nil {
				continue
			}
			if s, ok := x.(string); ok {
				raw = append(raw, s)
			} else {
				raw = append(raw, fmt.Sprint(x))
			}
		}
	case []string:
		raw = v
	case string:
		if err := json.Unmarshal([]byte(v), &raw); err != nil {
			raw = []string{v}
		}
	}
	var out []string
	for _, s := range raw {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// judgeChecks judges commands a tool runs as shell lines: each exactly as
// run_shell_command would be, the strictest verdict for all. Deny and ask
// rules for the tool itself still apply; an allow rule for the tool does
// not cover the commands, which have rules of their own.
func (c *Checker) judgeChecks(name string, lines []string) Verdict {
	worst := Verdict{Decision: Allow, Category: CatShell, Reason: reasonShell}
	writes, other := false, false
	var flags []Category
	for _, l := range lines {
		v := c.Shell(l)
		writes = writes || v.WritesProject
		other = other || v.WritesProject && !v.PlansOnly
		flags = append(flags, v.Flags...)
		if rankDecision(v.Decision) > rankDecision(worst.Decision) ||
			v.Decision == worst.Decision && rank(v.Category) > rank(worst.Category) {
			worst = v
		}
	}
	worst.WritesProject, worst.PlansOnly, worst.Flags = writes, writes && !other, flagsOf(flags...)
	switch {
	case c.matchTool(c.Rules.Deny, name, []string{""}):
		worst.Decision = Deny
	case c.matchTool(c.Rules.Ask, name, []string{""}) && worst.Decision == Allow:
		worst.Decision = AskUser
	}
	return worst
}

// tryChecks judges try_checks as its commands run in its folder: each one
// as "cd <folder> && <command>", the strictest verdict for all. A folder
// other than the project, the clean copy of the last commit or one inside
// the scratch folder is refused outright, in every mode, with the tool's
// own answer: nothing would run there, so there is nothing to ask.
func (c *Checker) tryChecks(args map[string]any) Verdict {
	lines, refused := c.tryCheckLines(args)
	if refused != nil {
		return *refused
	}
	return c.judgeChecks("try_checks", lines)
}

// tryCheckLines are try_checks' commands as the lines it runs, or the
// verdict when its folder is not one it may use. Planted bugs (variants)
// are made in fresh copies of the project under the scratch folder, as
// where copy is, so the checks are judged as run there and the project is
// not written.
func (c *Checker) tryCheckLines(args map[string]any) ([]string, *Verdict) {
	pe := c.paths()
	dir := pe.root
	where := strings.TrimSpace(argString(args, "where"))
	if hasVariants(args) {
		where = "copy"
	}
	switch where {
	case "", "project", ".":
	case "head", "copy":
		if pe.scratch == "" {
			return nil, tryRefused(where, TryNoScratch(where))
		}
		dir = path.Join(pe.scratch, where)
	default:
		p := strings.ReplaceAll(strings.ReplaceAll(where, "${KYRO_TMP}", pe.scratch), "$KYRO_TMP", pe.scratch)
		if !isAbsPath(p) {
			p = path.Join(pe.scratch, pe.canon(p))
		}
		if pe.scratch == "" || !pe.inScratch(pe.abs(p, "/")) {
			return nil, tryRefused(where, TryWhereRefusal(where))
		}
		dir = p
	}
	var lines []string
	for _, ch := range listArg(args["checks"]) {
		lines = append(lines, "cd "+shellQuote(dir)+" && "+ch)
	}
	return lines, nil
}

// TryWhereRefusal is try_checks' answer to a folder that is not the
// project, the clean copy of the last commit or one inside the scratch
// folder: the tool gives it, and the checker refuses the call with it.
func TryWhereRefusal(where string) string {
	return fmt.Sprintf("where must be project, head, or a folder under $KYRO_TMP; %s is not", where)
}

// TryNoScratch is the answer to a copy asked for where Kyro has no
// scratch folder to make it in.
func TryNoScratch(where string) string {
	return fmt.Sprintf("where %s needs Kyro's scratch folder ($KYRO_TMP), and there is none here: leave where out to run the checks in the project", where)
}

// tryRefused is the verdict on a try_checks folder it may not use.
func tryRefused(where, msg string) *Verdict {
	return &Verdict{Decision: Deny, Category: CatUnclear, Reason: reasonUnclear, Detail: where, Refusal: msg}
}

// hasVariants reports whether a try_checks call plants bugs, read the way
// the tool reads them: a list that is not empty, or one given as text. A
// list with nothing in it ("[ ]", "null") plants nothing, and the checks
// run in the project, so they are judged there. Anything the tool cannot
// read makes it refuse the call, and nothing runs.
func hasVariants(args map[string]any) bool {
	switch v := args["variants"].(type) {
	case nil:
		return false
	case []any:
		return len(v) > 0
	case []map[string]any:
		return len(v) > 0
	case string:
		if strings.TrimSpace(v) == "" {
			return false
		}
		var list []any
		if json.Unmarshal([]byte(v), &list) != nil {
			return true
		}
		return len(list) > 0
	}
	return true
}

func rankDecision(d Decision) int {
	switch d {
	case Deny:
		return 2
	case AskUser:
		return 1
	}
	return 0
}
