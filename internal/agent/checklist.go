package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
	"github.com/sirxsniper/kyro-harness/internal/permission"
	"github.com/sirxsniper/kyro-harness/internal/provider"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// The locked checklist's gates (docs/checklist.md): the change gate, which
// locks Kyro's own list for a big task at its first change when no plan
// locked one (gate B), the before nudge, and the done gate at the end of a
// turn, which reruns what went stale, holds the turn at most twice, has a
// fresh auditor check the result once, and ends the reply with Kyro's own
// count. The harness holds the process, so a weak model that never plans,
// never proves or claims it is done still ends with an honest account.

// clGate is the done gate's record across turns.
type clGate struct {
	holds, holdProven int       // holds given since the user last wrote, and the proven count at the last
	gateAt            time.Time // the last clear stop: nothing to hold for until something changes
	rerunAt           time.Time // Kyro's last rerun of the held commands
	block             string    // the last block shown
	blockAt           time.Time
	audited           bool      // the audit ran for the work as it is
	auditAt           time.Time // when it ran
	pending           string    // the block for this turn's reply
	wrote             string    // the user's last message, as the gate read it
	// ownHeld is the list Kyro locked itself (by its lock time) that was held
	// once with nothing proven: such a list, often a small task the words
	// made look big, is held once, not once per message.
	ownHeld time.Time
}

// checklistOn reports the checklist setting.
func (a *Agent) checklistOn() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.cfg.Checklist != "off"
}

// SetChecklist turns the locked checklist for big tasks on or off. Off
// stops only new lists: one already active stays until it is done, or
// /checklist off drops it.
func (a *Agent) SetChecklist(on bool) {
	a.mu.Lock()
	if on {
		a.cfg.Checklist = ""
	} else {
		a.cfg.Checklist = "off"
	}
	a.mu.Unlock()
	a.env.Checklist = on
}

// judgeCheck reports whether a command may be held as a check that runs
// on every verify and in Kyro's own rerun: the permission check lets it
// run without asking in this mode, and it changes nothing of the system
// or another machine.
func (a *Agent) judgeCheck(cmd string) bool {
	a.perm.RLock()
	v := a.checker.Shell(cmd)
	a.perm.RUnlock()
	if v.Decision != permission.Allow {
		return false
	}
	for _, c := range append([]permission.Category{v.Category}, v.Flags...) {
		switch c {
		case permission.CatLeave, permission.CatSystem, permission.CatStop, permission.CatDelete, permission.CatDisaster, permission.CatOtherStop:
			return false
		}
	}
	return true
}

// completeHelper asks the helper model one question with no tools: the
// checklist's critic.
func (a *Agent) completeHelper(ctx context.Context, system, prompt string) (string, error) {
	m := a.helperModel(ctx, "checklist")
	if m.Client == nil {
		return "", ErrNoModel
	}
	res, err := m.Client.Complete(ctx, provider.Request{
		Model:     m.Info.ID,
		Messages:  []provider.Message{{Role: "system", Content: system}, {Role: "user", Content: prompt}},
		MaxTokens: 2000,
		Conv:      "checklist-critic", ConvLabel: "checklist critic", Priority: a.priority(),
	})
	a.logUsage("checklist_critic", "", res)
	if err != nil {
		return "", err
	}
	return res.Content, nil
}

// reDryRun is a command that says it changes nothing (pip install
// --dry-run, -WhatIf): no change, whatever it would do.
var reDryRun = regexp.MustCompile(`(?i)(^|\s)(--dry-?run|--what-?if|-whatif|--simulate|--no-act|--just-print|--check-only)\b`)

// reRemoteChange is a command run over SSH that changes the machine it
// runs on (the local check cannot judge a pct or qm command; its verb can).
var (
	reRemoteChange = regexp.MustCompile(`(?i)\b(create|destroy|start|stop|restart|reload|reboot|shutdown|poweroff|enable|disable|mask|install|remove|purge|upgrade|update|set|add|del|delete|rm|rmdir|mv|cp|mkdir|chmod|chown|tee|ln|useradd|usermod|userdel|passwd|mount|umount|apply|push|restore|rollback|snapshot|resize|migrate|clone|kill|pkill)\b|\bsed\s+-i|(^|[^0-9&>])>+\s*[^&\s]`)
	reNullRedir    = regexp.MustCompile(`\d?>+\s*/dev/null|\d>&\d|&>\s*/dev/null`)
)

// sshCommand is what an ssh command line runs on the other machine ("" for
// none, an interactive login), and whether it is an ssh line at all.
func sshCommand(cmd string) (remote string, isSSH bool) {
	f := strings.Fields(firstCmdLine(cmd))
	if len(f) == 0 || strings.TrimSuffix(strings.ToLower(filepath.Base(f[0])), ".exe") != "ssh" {
		return "", false
	}
	withArg := "bcDEeFIiJLlmOopQRSWw"
	for i := 1; i < len(f); i++ {
		a := f[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			if strings.ContainsRune(withArg, rune(a[len(a)-1])) && len(a) == 2 {
				i++ // the flag's value
			}
			continue
		}
		return strings.Trim(strings.Join(f[i+1:], " "), `"'`), true
	}
	return "", true
}

func firstCmdLine(cmd string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(cmd), "\n")
	return line
}

// changeKind says what a call changes, as the checklist counts it: a
// project file (a plan, Kyro's own files and a notes file aside), or the
// system (a command that changes this machine or another one, a file
// written outside the project, anything done on a host). Starting a
// builder, or an agent of the user's that edits files, is a change of the
// project: its work is the main agent's.
func (a *Agent) changeKind(name string, args map[string]any, v permission.Verdict) (project, system bool) {
	host := a.env.Remote.Get() != nil
	switch name {
	case "agent":
		role := fmt.Sprint(args["role"])
		if c, ok := a.customAgent(role); role == "builder" || ok && c.Edits() {
			return true, false
		}
		return false, false
	case "write_file", "edit":
		if host {
			return false, true
		}
		p := tools.Resolve(a.cfg.Root, fmt.Sprint(args["file_path"]))
		rel, err := filepath.Rel(a.cfg.Root, p)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			scratch := tools.ScratchPath(a.cfg.TmpDir)
			if r, err := filepath.Rel(scratch, p); err == nil && !strings.HasPrefix(r, "..") {
				return false, false
			}
			return false, true
		}
		rel = filepath.ToSlash(rel)
		if strings.HasPrefix(rel, ".kyro/") || tools.NotesFile(p) {
			return false, false
		}
		return true, false
	case "run_shell_command":
		cmd := fmt.Sprint(args["command"])
		if reDryRun.MatchString(cmd) {
			return false, false
		}
		if v.WritesProject && !v.PlansOnly {
			return true, false
		}
		if host && v.Category != permission.CatRead {
			return false, true
		}
		for _, c := range append([]permission.Category{v.Category}, v.Flags...) {
			switch c {
			case permission.CatSystem, permission.CatStop, permission.CatDelete, permission.CatOtherStop, permission.CatDisaster:
				return false, true
			case permission.CatLeave:
				// Leaving this computer is no change by itself (a download,
				// reading over SSH): what runs on the other machine is.
				if remote, ok := sshCommand(cmd); ok {
					if remote != "" && reRemoteChange.MatchString(reNullRedir.ReplaceAllString(remote, " ")) {
						return false, true
					}
					continue
				}
				if base := strings.ToLower(filepath.Base(strings.Fields(firstCmdLine(cmd) + " x")[0])); base == "scp" || base == "rsync" || base == "sftp" || strings.Contains(base, "deploy") {
					return false, true
				}
			}
		}
	}
	return false, false
}

// checklistGate is the change gate, in prepTool: refuse is the call's
// refused result (the before nudge), note what its result gets after it
// (the list Kyro locked). A call that is no change goes by untouched.
func (a *Agent) checklistGate(name string, args map[string]any, v permission.Verdict) (refuse, note string) {
	if v.Decision == permission.Deny {
		return "", ""
	}
	project, system := a.changeKind(name, args, v)
	if !project && !system {
		return "", ""
	}
	s := a.state
	if a.sub != "" {
		// A builder, or an agent that edits the main agent's files: its
		// changes are the work's. It locks no list and is never refused
		// (the main agent's call that started it was gated).
		if a.sharesState {
			s.NoteChangeCounted()
		}
		return "", ""
	}
	if !s.ChecklistActive() {
		if m3 := s.ActivateKeptChecklist(a.env); m3 != "" {
			// A plan kept for later, built now without approve_plan: its
			// locked list starts with the first change.
			a.logState()
			note = "\n\n[Kyro] The locked checklist of the plan kept for later starts with this change. " + m3
		} else if note = a.lockOwnList("before"); note == "" {
			return "", ""
		}
	}
	msg, making := a.beforeNudge(name, args)
	if msg != "" {
		return strings.TrimSpace(note + "\n\n" + msg), ""
	}
	if !making { // the refused call sent again, or the restore point being made
		s.NoteChangeCounted()
	}
	return "", note
}

// checklistAfterShell is gate B after a command that wrote project files
// the permission check could not see it would (a generator, a node or
// python script): the note its result gets when Kyro locked its own list.
func (a *Agent) checklistAfterShell(since time.Time) string {
	if a.sub != "" || a.state.ChecklistActive() || !a.state.ChecklistLastWork().After(since) {
		return ""
	}
	if m3 := a.state.ActivateKeptChecklist(a.env); m3 != "" {
		a.logState()
		return "\n\n[Kyro] The locked checklist of the plan kept for later starts with this change. " + m3
	}
	return a.lockOwnList("after")
}

// lockOwnList is gate B: for a big task with no locked list, at its first
// change (when "before" the call runs, "after" one whose change showed only
// once it ran), Kyro locks its own list. The note for the call's result,
// or "" when it does not apply.
func (a *Agent) lockOwnList(when string) string {
	s := a.state
	if !a.checklistOn() || a.turnCmd == "plan" || a.turnCmd == "ask" {
		return ""
	}
	all := a.userWords()
	words := tools.ChecklistWords(s, strings.Join(all, "\n"))
	if checklist.Off(words) {
		return ""
	}
	shapes := checklist.MergeShapes(s.Shapes(), checklist.Classify(words))
	pending := s.DraftPending()
	// Only a strong shape, or a plan whose draft was asked for: a weak one
	// (install nginx, fix the printer) is a small job, and no list.
	if !pending && !checklist.Strong(shapes) {
		return ""
	}
	if len(shapes) == 0 { // a plan's draft was asked for on its size alone
		shapes = []checklist.Shape{{Name: "build", Strong: true}}
	}
	first := ""
	if len(all) > 0 {
		first = all[0]
	}
	floor := checklist.Floor(checklist.FloorIn{Shapes: shapes, Text: words, Words: words, WebOn: a.env.Web != nil})
	l := checklist.Merge(checklist.MergeIn{Floor: floor, Words: tools.ChecklistWords(s, first)})
	l.Shapes = checklist.ShapeNames(shapes)
	m3 := s.LockChecklist(a.env, l, "Kyro (no plan)", true)
	c := s.Checklist().Counts()
	a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: fmt.Sprintf("Checklist locked by Kyro (no plan was made): %d must-do items. /checklist shows them.", c.Must)})
	a.cfg.Log.Event("checklist_locked", map[string]any{"by": "Kyro (no plan)", "must": c.Must, "pending_draft": pending, "when": when})
	a.logState()
	why := "no plan was approved"
	if pending {
		why = "the plan's checklist was not finished before the first change"
	}
	return "\n\n[Kyro] This is " + checklist.ShapeWord(shapes) + " and " + why + ", so Kyro locked its own checklist. " + m3
}

// DropChecklist is /checklist off, from the terminal and Kyro Desktop: the
// list goes, its commands leave a running workflow's checks, and the
// session log records it at once (a resume does not bring it back).
func (a *Agent) DropChecklist(why string) bool {
	if !a.state.DropChecklistAt(a.cfg.Root, why) {
		return false
	}
	a.cfg.Log.Event("checklist_dropped", map[string]any{"why": why})
	a.logState()
	return true
}

// beforeNudge is M6: the first change after the lock, while a before item
// is open, is refused once; the same call sent again passes. making: the
// call is no first change (the refused call sent again, or one made while
// the before item is still open after the nudge).
func (a *Agent) beforeNudge(name string, args map[string]any) (msg string, making bool) {
	b, _ := json.Marshal(args)
	due, making := a.state.ChecklistBeforeDue(name + " " + string(b))
	if len(due) == 0 {
		return "", making
	}
	var what []string
	for _, it := range due {
		what = append(what, it.ID+" ("+it.Text+")")
	}
	a.cfg.Log.Event("checklist_before", map[string]any{"items": len(due)})
	return "[Kyro] The locked checklist puts " + strings.Join(what, "; ") + " before any change. If this call makes it, or only looks, send it again unchanged; otherwise do that first.", false
}

// checklistUserWrote starts the user's new message: the holds are theirs
// again, and an audit is due again once something changed after it.
func (a *Agent) checklistUserWrote(words string) {
	if a.sub != "" || a.state == nil || words == a.cl.wrote && words != "" {
		return // the same message read twice (a goal's turn with one waiting)
	}
	a.cl.wrote = words
	a.state.NoteWords(words)
	a.state.ChecklistNewTurn()
	a.cl.holds, a.cl.holdProven = 0, 0
	if a.cl.audited && a.state.ChecklistLastWork().After(a.cl.auditAt) {
		a.cl.audited = false
	}
}

// checklistEnd is the done gate, at a reply that ends the turn: it returns
// the note to hold the turn with, or "" (and the block for the reply is
// pending). asking: the reply ends on a question, which skips the holds but
// never the block.
func (a *Agent) checklistEnd(ctx context.Context, asking bool) string {
	if a.sub != "" || ctx.Err() != nil {
		return ""
	}
	v := a.state.Checklist()
	if v == nil || !v.Active || v.Done {
		return ""
	}
	// A running workflow's own gates hold on the list's commands: no holds
	// then, but the reply still ends with the count.
	_, wf := a.state.Snapshot()
	inFlow := wf != nil && wf.Phase != "done" && wf.Stopped == ""
	last := a.state.ChecklistLastWork()
	if !asking && !inFlow && (a.cl.gateAt.IsZero() || last.After(a.cl.gateAt)) {
		if a.cl.rerunAt.IsZero() || last.After(a.cl.rerunAt) {
			if stale := staleHeld(v); len(stale) > 0 {
				// Kyro reruns the held commands itself: time, not tokens,
				// shown as its automatic checks are.
				a.cl.rerunAt = time.Now()
				e := *a.env
				id := autoCallID()
				e.Progress = func(line string) { a.ui.Event(Event{Kind: EvToolProgress, Tool: "verify", CallID: id, Text: line}) }
				summary := "the locked checklist's " + fmt.Sprint(len(stale)) + " checks"
				a.ui.Event(Event{Kind: EvToolStart, Tool: "verify", CallID: id, Args: map[string]any{"checks": anyList(stale)}, Summary: summary, Auto: true})
				start := time.Now()
				res := tools.Verify{}.Run(ctx, &e, map[string]any{})
				a.ui.Event(Event{Kind: EvToolEnd, Tool: "verify", CallID: id, Took: time.Since(start), Summary: summary, Display: res.Display, IsError: res.IsError, Auto: true})
				a.cfg.Log.Event("checklist_rerun", map[string]any{"stale": len(stale), "error": res.IsError})
				v = a.state.Checklist()
			}
		}
		open := v.Next(1000)
		proven := v.Counts().Proven
		// Kyro's own list that nothing was ever proven of is held once in
		// all: the words may have made a small task look big.
		ownIdle := v.By == "Kyro (no plan)" && proven == 0 && !a.cl.ownHeld.IsZero() && a.cl.ownHeld.Equal(v.LockedAt)
		if len(open) > 0 && !ownIdle && a.cl.holds < 2 && (a.cl.holds == 0 || proven > a.cl.holdProven) {
			a.cl.holds++
			a.cl.holdProven = proven
			if v.By == "Kyro (no plan)" && proven == 0 {
				a.cl.ownHeld = v.LockedAt
			}
			a.cfg.Log.Event("checklist_hold", map[string]any{"open": len(open), "hold": a.cl.holds})
			a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: fmt.Sprintf("The locked checklist is not done: %d must items open; the model is proving them.", len(open))})
			return tools.OpenNote(v, "")
		}
		if len(open) == 0 && !a.cl.audited {
			a.cl.audited, a.cl.auditAt = true, time.Now()
			if note := a.checklistAudit(ctx, v); note != "" {
				return note
			}
			v = a.state.Checklist()
			open = v.Next(1000)
		}
		a.cl.gateAt = time.Now()
		if len(open) == 0 {
			a.state.FinishChecklist(true, "")
			v = a.state.Checklist()
			a.logState()
		}
		if a.state.GoalActive() && v.Counts().Blocked > 0 {
			// A blocked item is never passed: the goal stops with it. Open
			// items go on in the goal's automatic turns.
			a.state.BlockGoal("the locked checklist has blocked items", v.Render(checklist.Block))
		}
	}
	blk := v.Render(checklist.Block)
	if blk != a.cl.block || last.After(a.cl.blockAt) {
		a.cl.pending, a.cl.block, a.cl.blockAt = blk, blk, time.Now()
	}
	return ""
}

// staleHeld are the held commands of items still to prove.
func staleHeld(v *checklist.List) []string {
	var out []string
	for _, it := range v.Next(1000) {
		if it.Held && it.Cmd != "" {
			out = append(out, it.Cmd)
		}
	}
	return out
}

// checklistAudit runs the one fresh audit of a list with nothing open:
// the note to hold the turn with when it reopened items, else "".
func (a *Agent) checklistAudit(ctx context.Context, v *checklist.List) string {
	run := a.clAuditFn
	if run == nil {
		n, why, fixed := a.SubagentsFixed()
		switch {
		case fixed && n == 0:
			a.state.FinishChecklist(false, "not run: "+why)
			return ""
		case !fixed && a.Subagents() == 0:
			a.state.FinishChecklist(false, "not run: subagents are off")
			return ""
		}
		run = a.Judge
	}
	how := strings.Join(tools.ProjectChecks(a.env), "; ")
	task := checklist.AuditTask(tools.ChecklistWords(a.state, strings.Join(a.userWords(), "\n")), v, how)
	check := func(rep string) string {
		got, ok := checklist.ParseAudit(rep, v)
		if covered, asked := checklist.AuditCovers(got, v); ok && covered == asked {
			return ""
		}
		return `End your reply with the JSON object asked for, covering every item listed (each ID once): {"items":[{"id":"<ID>","met":true,"evidence":"<what you saw>"}]}`
	}
	a.ui.Event(Event{Kind: EvNotice, Level: "info", Text: "A fresh auditor is checking the locked checklist against the result."})
	rep, err := run(ctx, task, check)
	if err != nil {
		a.state.FinishChecklist(false, "not run: "+clShort(err.Error()))
		return ""
	}
	got, ok := checklist.ParseAudit(rep, v)
	if !ok {
		a.state.FinishChecklist(false, "not readable")
		a.cfg.Log.Event("checklist_audit", map[string]any{"readable": false})
		return ""
	}
	n, found := a.state.ApplyAudit(a.cfg.Root, got)
	a.cfg.Log.Event("checklist_audit", map[string]any{"readable": true, "reopened": n})
	a.logState()
	if n == 0 {
		return ""
	}
	return tools.OpenNote(a.state.Checklist(), found)
}

func clShort(s string) string {
	if r := []rune(s); len(r) > 100 {
		return string(r[:99]) + "…"
	}
	return s
}

// takeChecklistBlock is the block for this turn's reply, once.
func (a *Agent) takeChecklistBlock() string {
	b := a.cl.pending
	a.cl.pending = ""
	return b
}

// storeRefusal refuses a call that would write Kyro's record of the locked
// checklist (the approvals file, the session log): the list is Kyro's, and
// only a proposal the user approves changes it. "" for any other call.
func (a *Agent) storeRefusal(name string, args map[string]any, v permission.Verdict) string {
	var text string
	switch name {
	case "write_file", "edit":
		text = tools.Resolve(a.cfg.Root, fmt.Sprint(args["file_path"]))
	case "run_shell_command":
		if v.Category == permission.CatRead && len(v.Flags) == 0 {
			return "" // reading it changes nothing
		}
		text = fmt.Sprint(args["command"])
	default:
		return ""
	}
	low := strings.ToLower(filepath.ToSlash(text))
	for _, p := range []string{a.cfg.ApprovalsFile, a.env.SessionPath} {
		if p == "" {
			continue
		}
		full := strings.ToLower(filepath.ToSlash(p))
		base, dir := strings.ToLower(filepath.Base(p)), strings.ToLower(filepath.Base(filepath.Dir(p)))
		if strings.Contains(low, full) || strings.Contains(low, base) && strings.Contains(low, dir) {
			return "Refused: that is Kyro's own record of the plans and the locked checklist, which no tool changes in any mode. To change the checklist, use workflow action propose: only the user can approve it."
		}
	}
	return ""
}
