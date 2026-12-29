package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/memory"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Memory in a conversation: what the user's message names that memory knows
// comes as a note on that message, a command that reaches a machine memory
// knows gets what it knows on its result, the machines a turn worked on are
// recorded at its end, and when the turn would end a reminder may ask the
// model to save what a later conversation will need. The system prompt never
// holds any of it (its # Memory part is fixed).

// memState is what memory keeps for the conversation under way: what it has
// shown, the machines this turn reached, the reminders given. It has a lock
// of its own: memoryForget is called with a.mu held.
type memState struct {
	mu sync.Mutex
	// For the conversation.
	seen     map[string]bool // what memory showed it (memory.HitKey)
	told     bool            // its first message was told memory or automatic saving is off
	reminded map[string]bool // the machines a reminder asked about
	contact  map[string]bool // the machines a command reached that it was told of
	// For the turn under way.
	remember bool   // the user's message asked to remember something
	saved    bool   // a memory save or update ran
	kyroMD   bool   // a KYRO.md was written or changed
	asked    bool   // the reminder was given (at most one step more a turn)
	shown    string // what the turn's message brought from memory, for the screen ("" none)
	order    []string
	used     map[string]*machineUse // the machines reached, by key
}

// machineUse is one machine a turn reached: how, the commands run there,
// and whether every one of them exited 0.
type machineUse struct {
	uses []memory.HostUse
	cmds []string
	ok   bool
}

// The notes memory gives the model.
const (
	memOffNote      = "[Kyro] Memory is off in this conversation: do not search or save memory."
	memAutoOffNote  = "[Kyro] Automatic memory is off: save to memory only when the user asks you to."
	memRememberNote = "[Kyro] The user asked you to remember something: save a fact with the memory tool, or a rule for how to work in KYRO.md, before you finish, or say why not."
	memRecallBytes  = 1800
)

// reRemember is a message that asks to keep something for later.
var reRemember = regexp.MustCompile(`(?i)\b(remember|don'?t forget|note (that|this)|keep in mind|save (this|that) (to|in) memory)\b`)

// memoryMode is whether memory is on for this conversation, and whether it
// saves by itself; both off without a store.
func (a *Agent) memoryMode() (on, auto bool) {
	if a.cfg.Memory == nil || a.sub != "" {
		return false, false
	}
	if a.cfg.MemoryMode == nil {
		return true, true
	}
	on, auto = a.cfg.MemoryMode()
	return on, on && auto
}

// memoryTurnNote is the note for the user's message of a new turn: what
// memory knows of what it names, and the first message's word when memory
// or automatic saving is off ("" for none).
func (a *Agent) memoryTurnNote(text string) string {
	if a.cfg.Memory == nil || a.sub != "" {
		return ""
	}
	on, auto := a.memoryMode()
	m := &a.mem
	m.mu.Lock()
	defer m.mu.Unlock()
	m.remember = reRemember.MatchString(text)
	m.saved, m.kyroMD, m.asked = false, false, false
	m.used, m.order = nil, nil
	var notes []string
	if !m.told {
		m.told = true
		switch {
		case !on:
			notes = append(notes, memOffNote)
		case !auto:
			notes = append(notes, memAutoOffNote)
		}
	}
	if on {
		if m.seen == nil {
			m.seen = map[string]bool{}
		}
		m.shown = ""
		if hits := a.cfg.Memory.Recall(text, a.cfg.MemProject, m.seen); len(hits) > 0 {
			notes = append(notes, recallNote("the message names "+hitWhys(hits), hits))
			m.shown = "From memory: " + hitNames(hits) + " (the message names " + hitWhys(hits) + ")"
		}
	}
	return strings.Join(notes, "\n\n")
}

// recallNote is what memory found, said with what found it.
func recallNote(why string, hits []memory.Hit) string {
	return "[Kyro] From memory (" + why + "); search memory for more:\n" + memory.FormatHits(hits, memRecallBytes)
}

// hitWhys are the things the message named that found hits, each once.
// hitNames are what memory brought, as the screen names them: a note's
// subject (or its first words), a machine's label.
func hitNames(hits []memory.Hit) string {
	var out []string
	for _, h := range hits {
		switch {
		case h.Note != nil && h.Note.Subject != "":
			out = append(out, h.Note.Subject)
		case h.Note != nil:
			out = append(out, cutWords(h.Note.Text, 6))
		case h.Host != nil:
			out = append(out, h.Host.Label())
		}
	}
	return strings.Join(out, "; ")
}

// cutWords is text's first n words, … when there were more.
func cutWords(text string, n int) string {
	w := strings.Fields(text)
	if len(w) <= n {
		return strings.Join(w, " ")
	}
	return strings.Join(w[:n], " ") + " …"
}

// takeMemoryShown is the line saying what the turn's message brought from
// memory, once.
func (a *Agent) takeMemoryShown() string {
	m := &a.mem
	m.mu.Lock()
	defer m.mu.Unlock()
	s := m.shown
	m.shown = ""
	return s
}

func hitWhys(hits []memory.Hit) string {
	var out []string
	seen := map[string]bool{}
	for _, h := range hits {
		for _, w := range strings.Split(h.Why, ", ") {
			if k := strings.ToLower(w); w != "" && !seen[k] {
				seen[k] = true
				out = append(out, w)
			}
		}
	}
	return strings.Join(out, ", ")
}

// memoryAfterTool looks at a finished tool call (a command that reached a
// machine, by its exit code in res.Exit) and returns a note for the end of
// its result ("" for none).
func (a *Agent) memoryAfterTool(name string, args map[string]any, res tools.Result) string {
	on, auto := a.memoryMode()
	if !on {
		return ""
	}
	m := &a.mem
	switch name {
	case "memory":
		if !res.IsError && (strings.HasPrefix(res.Display, "saved") || strings.HasPrefix(res.Display, "updated")) {
			m.mu.Lock()
			m.saved = true
			m.mu.Unlock()
		}
		return ""
	case "write_file", "edit":
		if p, _ := args["file_path"].(string); !res.IsError && strings.EqualFold(filepath.Base(strings.ReplaceAll(p, `\`, "/")), "KYRO.md") {
			m.mu.Lock()
			m.kyroMD = true
			m.mu.Unlock()
		}
		return ""
	case "run_shell_command":
	default:
		return ""
	}
	if bg, _ := args["is_background"].(bool); !auto || bg || !res.Ran {
		return ""
	}
	cmd, _ := args["command"].(string)
	uses := a.commandUses(cmd, res)
	if len(uses) == 0 {
		return ""
	}
	store := a.cfg.Memory
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.used == nil {
		m.used = map[string]*machineUse{}
	}
	if m.contact == nil {
		m.contact = map[string]bool{}
	}
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	var notes []string
	for _, u := range uses {
		key := memory.HostKey(u)
		mu := m.used[key]
		if mu == nil {
			mu = &machineUse{ok: true}
			m.used[key] = mu
			m.order = append(m.order, key)
		}
		mu.uses = append(mu.uses, u)
		did := u.Remote
		if did == "" {
			did = cmd
		}
		did = tools.Hide(a.ScrubSecrets(strings.Join(strings.Fields(did), " ")))
		if !containsFold(mu.cmds, did) {
			mu.cmds = append(mu.cmds, did)
		}
		mu.ok = mu.ok && res.Exit == 0
		// The first time a command reaches a machine memory knows: what it
		// knows of it, once a conversation.
		if !m.contact[key] {
			m.contact[key] = true
			if hits := store.RecallMachine(u, a.cfg.MemProject, m.seen); len(hits) > 0 {
				notes = append(notes, recallNote("this command reaches "+memory.Label(u), hits))
			}
		}
	}
	if len(notes) == 0 {
		return ""
	}
	return noteBlock(notes)
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// reSSHFailed are ssh's own words when it reached no machine, with the
// machine they name when they name one.
var reSSHFailed = regexp.MustCompile(`(?m)^\s*(?:ssh: connect to host (\S+)|ssh: Could not resolve hostname ([^:\s]+)|Connection closed by (\S+) port|kex_exchange_identification|Host key verification failed|\S*@?\S*: Permission denied \((?:publickey|password|keyboard))`)

// commandUses are the machines a command reached, as it ended: an ssh or
// mosh unless ssh itself failed (exit 255, no output when it was stopped,
// its own words for no connection), a copy only when it exited 0; a bare
// pct or qm is a container on host mode's machine, or on this computer
// when it is the Proxmox host. In host mode the command is work on that
// machine too.
func (a *Agent) commandUses(cmd string, res tools.Result) []memory.HostUse {
	store := a.cfg.Memory
	host := a.env.Remote.Get()
	if host == nil && len(memory.ParseHostCommands(cmd, nil)) == 0 {
		return nil // a command that reaches no machine: the ssh config is not read
	}
	cfg := store.SSH()
	shell := a.env.Shell
	if shell == "" {
		shell = tools.DefaultShell() // what run_shell_command runs it with
	}
	var target *memory.HostUse
	if h := host; h != nil {
		target = hostUse(h.Target, cfg)
		shell = "/bin/sh" // the command runs on that machine's shell
	}
	output := strings.Contains(res.Content, "stdout:\n") || strings.Contains(res.Content, "stderr:\n")
	generic, failed := false, map[string]bool{}
	for _, m := range reSSHFailed.FindAllStringSubmatch(res.Content, -1) {
		named := false
		for _, g := range m[1:] {
			if g != "" {
				failed[strings.ToLower(strings.Trim(g, "[]"))] = true
				named = true
			}
		}
		generic = generic || !named
	}
	stopped := res.Exit == 255 || res.Exit == -1 && !output
	reached := func(u memory.HostUse) bool {
		switch u.Kind {
		case "copy":
			return res.Exit == 0
		case "pct", "qm":
			if strings.Contains(res.Content, "does not exist") {
				return false
			}
		}
		if stopped {
			return false
		}
		if u.Kind == "pct" && u.Via == "" || u.Kind == "qm" && u.Via == "" {
			return true // on this machine or the host mode one, no ssh of its own
		}
		return !generic && !failed[strings.ToLower(u.Address)] && !failed[strings.ToLower(u.Alias)]
	}
	var out []memory.HostUse
	if target != nil && !stopped {
		t := *target
		t.Remote = cmd
		out = append(out, t)
	}
	for _, u := range memory.ParseHostCommandsIn(cmd, shell, cfg) {
		if u.Address == "" { // a bare pct or qm
			switch {
			case target != nil:
				u.Address, u.User, u.Port = target.Address, target.User, target.Port
			case localPct():
				u.Address = localName()
			default:
				continue
			}
			if !reached(u) {
				continue
			}
			u.Via = u.Address
			out = append(out, u)
			continue
		}
		if !reached(u) {
			continue
		}
		if target != nil && u.Via == "" {
			u.Via = target.Address
		}
		out = append(out, u)
	}
	return out
}

// hostUse is the machine host mode works on (user@host, or a name from
// ~/.ssh/config).
func hostUse(target string, cfg *memory.SSHConfig) *memory.HostUse {
	uses := memory.ParseHostCommands("ssh "+target, cfg)
	if len(uses) != 1 {
		return nil
	}
	u := uses[0]
	u.Kind = "host"
	return &u
}

var (
	pctOnce  sync.Once
	pctHere  bool
	hostName string
)

// localPct reports this computer as a Proxmox host (it has pct): Kyro runs
// on the machine whose containers a bare pct reaches.
func localPct() bool {
	pctOnce.Do(func() {
		_, err := exec.LookPath("pct")
		pctHere = err == nil
		hostName, _ = os.Hostname()
	})
	return pctHere && hostName != ""
}

func localName() string {
	localPct()
	return strings.ToLower(hostName)
}

// memoryEndNote is a reminder for the model when the turn would end, once
// its proof is settled: save what a later conversation will need ("" for
// none; at most one step more a turn).
func (a *Agent) memoryEndNote() string {
	on, auto := a.memoryMode()
	if !on || !auto || a.cfg.Answer != nil { // a reply that must be JSON alone gets no step more
		return ""
	}
	m := &a.mem
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.asked {
		return ""
	}
	var notes []string
	if m.remember && !m.saved && !m.kyroMD {
		notes = append(notes, memRememberNote)
	}
	var labels, hints []string
	for _, key := range m.order {
		mu := m.used[key]
		if m.reminded[key] || mu == nil || len(mu.uses) == 0 {
			continue
		}
		noted := false
		for _, u := range mu.uses {
			if a.cfg.Memory.HasNote(u, a.cfg.MemProject) {
				noted = true
				break
			}
		}
		if noted {
			continue
		}
		if m.reminded == nil {
			m.reminded = map[string]bool{}
		}
		m.reminded[key] = true
		u := mu.uses[0]
		labels = append(labels, memory.Label(u))
		hint := "hosts: "
		if u.Alias != "" && u.CT == "" {
			hint += u.Alias + ", "
		}
		hint += u.Address
		if u.CT != "" {
			hint += ", CT " + u.CT
		}
		hints = append(hints, hint+" and the name the user calls it")
	}
	switch len(labels) {
	case 0:
	case 1:
		notes = append(notes, "[Kyro] You worked on "+labels[0]+" and memory has no note about it. If you learned what a later conversation will need (what runs there, where its files are, how to deploy), save it with the memory tool (kind host, "+hints[0]+"); otherwise just finish.")
	default:
		notes = append(notes, "[Kyro] You worked on "+strings.Join(labels[:len(labels)-1], ", ")+" and "+labels[len(labels)-1]+" and memory has no note about them. If you learned what a later conversation will need (what runs there, where its files are, how to deploy), save it with the memory tool, a note for each (kind host; "+strings.Join(hints, "; ")+"); otherwise just finish.")
	}
	if len(notes) == 0 {
		return ""
	}
	m.asked = true
	return strings.Join(notes, "\n\n")
}

// memoryTurnDone records what the turn did on the machines it reached.
func (a *Agent) memoryTurnDone() {
	if a.cfg.Memory == nil || a.sub != "" {
		return
	}
	m := &a.mem
	m.mu.Lock()
	used, order := m.used, m.order
	m.used, m.order = nil, nil
	m.mu.Unlock()
	on, auto := a.memoryMode()
	if !on || !auto || len(order) == 0 {
		return
	}
	project, session := a.memoryPlace()
	at := a.clock()
	for _, key := range order {
		mu := used[key]
		a.cfg.Memory.Record(mu.uses, memory.Activity{At: at, Project: project, Session: session, Commands: mu.cmds, OK: mu.ok})
	}
}

// memoryPlace is the project's folder (a worktree's is its project's) and
// the session's id, for what a machine's record says of a visit.
func (a *Agent) memoryPlace() (project, session string) {
	if a.cfg.Root != "" {
		project = config.ProjectFolder(a.cfg.Root)
	}
	if a.cfg.Log != nil {
		session = strings.TrimSuffix(filepath.Base(a.cfg.Log.Path), ".jsonl")
	}
	return project, session
}

// memoryHostOn is what memory knows of the machine host mode now works
// on, for the host-on note ("" for nothing), and records the visit.
func (a *Agent) memoryHostOn(h *tools.Host) string {
	on, auto := a.memoryMode()
	if !on || h == nil {
		return ""
	}
	store := a.cfg.Memory
	u := hostUse(h.Target, store.SSH())
	if u == nil {
		return ""
	}
	m := &a.mem
	m.mu.Lock()
	if m.seen == nil {
		m.seen = map[string]bool{}
	}
	if m.contact == nil {
		m.contact = map[string]bool{}
	}
	m.contact[memory.HostKey(*u)] = true
	hits := store.RecallMachine(*u, a.cfg.MemProject, m.seen)
	m.mu.Unlock()
	if auto {
		project, session := a.memoryPlace()
		store.Record([]memory.HostUse{*u}, memory.Activity{At: a.clock(), Project: project, Session: session, OK: true})
	}
	if len(hits) == 0 {
		return ""
	}
	return recallNote("host mode works on "+memory.Label(*u), hits)
}

// memoryForget forgets what memory showed the conversation, for a new one,
// one reopened or a compaction's summary. It is called with a.mu held.
func (a *Agent) memoryForget() {
	m := &a.mem
	m.mu.Lock()
	m.seen, m.reminded, m.contact, m.told = nil, nil, nil, false
	m.mu.Unlock()
}
