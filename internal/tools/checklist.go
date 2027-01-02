package tools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sirxsniper/kyro-harness/internal/checklist"
)

// The locked checklist during a session: Kyro holds the list here (and in
// the session log and ~/.kyro/approvals), never in a project file, and
// only this file's code sets an item's status. docs/checklist.md is the
// design; internal/checklist the catalog, parser and merge rules.

// clState is the checklist's part of State (s.mu held for all of it).
type clState struct {
	list   *checklist.List
	drafts map[string]*clDraft // by plan file, memory only
	// shapes are the shapes the user's words had, kept for a few messages
	// (a fix often takes two: "fix my Windows", then the error code).
	shapes   []checklist.Shape
	shapeAge int
	fetched  map[string]time.Time // pages web_fetch read this session
	webFails int                  // web calls that failed: two, and the web counts as off
	systemAt time.Time            // the last change of the system (a command on this machine or another)
	// firstChange is the first counted change after the lock: a before item
	// proven later is noted as late.
	firstChange time.Time
	cmdRuns     map[string]cmdRun // by command, as verify last ran it
	proveFails  map[string]int    // refused proofs by item, this turn
	proposals   int               // proposals asked this turn
	declined    map[string]bool   // proposals the user declined this turn
	told        map[string]bool   // research lines given, by item
	unsafe      []string          // commands that turned a security control off
	nudged      string            // the call M6 refused once (it passes when sent again)
}

// clDraft is where a plan's draft is (memory only).
type clDraft struct {
	calls     int
	m1, m2    bool // the draft request and the retry were given
	self      bool // the self-review was given (no helper)
	seen      bool // the user answered Change it on this plan's box
	shown     *checklist.List
	criticSum string            // the list the critic last reviewed
	rounds    int               // critic rounds run
	extra     []checklist.Item  // what the critic added (kept until the user sees the list)
	notes     []string          // the critic's notes
	reviewed  string            // how it was checked for what is missing
	floor     *checklist.List   // the floor, for gate B when the model never comes back
	shapes    []checklist.Shape // the shapes it was drafted for
}

type cmdRun struct {
	ok      bool
	at      time.Time
	errLine string
	fails   int // failures in a row with the same first error line
}

// ---- the words and the shapes -----------------------------------------------

// shapeTurns is how many of the user's messages a shape found is kept for.
const shapeTurns = 3

// NoteWords classifies the user's new message: shapes found are kept for
// a few messages, or until a list locks.
func (s *State) NoteWords(words string) {
	found := checklist.Classify(words)
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(found) > 0 {
		s.cl.shapes, s.cl.shapeAge = checklist.MergeShapes(s.cl.shapes, found), 0
		return
	}
	s.cl.shapeAge++
	if s.cl.shapeAge >= shapeTurns {
		s.cl.shapes = nil
	}
}

// Shapes are the big-task shapes of the user's recent words.
func (s *State) Shapes() []checklist.Shape {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.cl.shapes)
}

// ---- pages read ----------------------------------------------------------------

// NoteFetched records a page web_fetch read.
func (s *State) NoteFetched(url string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl.fetched == nil {
		s.cl.fetched = map[string]time.Time{}
	}
	s.cl.fetched[strings.TrimRight(strings.TrimSpace(url), "/")] = time.Now()
}

// NoteWebFailed records a web call that failed: after two, the web counts
// as off for the checklist (a bench's offline web, a dead connection).
func (s *State) NoteWebFailed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cl.webFails++
	if s.cl.webFails == 2 && s.cl.list != nil {
		s.cl.list.WebOff()
	}
}

func (s *State) fetchedLocked(url string) bool {
	_, ok := s.cl.fetched[strings.TrimRight(strings.TrimSpace(url), "/")]
	return ok
}

// webOn reports whether pages can be read here.
func webOn(env *Env) bool {
	if env.Web == nil {
		return false
	}
	env.State.mu.Lock()
	defer env.State.mu.Unlock()
	return env.State.cl.webFails < 2
}

// ---- changes -------------------------------------------------------------------

// NoteSystemChange records a change of the system: a command that changed
// this machine or another one. It makes the checklist's proofs stale.
func (s *State) NoteSystemChange() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cl.systemAt = s.now()
}

// NoteChangeCounted records a change the checklist counts (of the project or
// the system), about to run: the first after the lock ends the time of the
// before items.
func (s *State) NoteChangeCounted() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl.list != nil && s.cl.list.Active && s.cl.firstChange.IsZero() {
		s.cl.firstChange = s.now()
	}
}

var reUnsafe = regexp.MustCompile(`(?i)Set-MpPreference\s+.*-Disable\w*\s+(\$true|1)\b|Set-MpPreference\s+.*-Disable\w*(\s|$)|netsh\s+advfirewall\s+.*\bstate\s+off\b|Set-NetFirewallProfile\s+.*-Enabled\s+(\$?false|0)\b|\bufw\s+disable\b|\bsetenforce\s+0\b|\bsystemctl\s+(stop|disable|mask)\s+(firewalld|ufw|apparmor|auditd|fail2ban)\b|EnableLUA.*\b0\b|\bchmod\s+(-R\s+)?777\b`)

// NoteCommand checks a command the session ran for one that turns a
// security control off: T.safe cannot pass after one.
func (s *State) NoteCommand(cmd string) {
	if !reUnsafe.MatchString(cmd) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cl.unsafe = append(s.cl.unsafe, firstLine(cmd, 100))
}

// notesFile reports a notes file: writing one (FIX-NOTES.md, NOTES.md)
// records findings and is no change of the work.
func notesFile(p string) bool {
	b := strings.ToLower(filepath.Base(p))
	return strings.HasSuffix(b, "notes.md") || strings.HasSuffix(b, "notes.txt")
}

// NotesFile is notesFile for the agent's change gate.
func NotesFile(p string) bool { return notesFile(p) }

// lastWorkLocked is when the work last changed: a project file (a notes
// file aside) or the system.
func (s *State) lastWorkLocked() time.Time {
	t := s.cl.systemAt
	for p, at := range s.changedAt {
		if p != "" && notesFile(p) {
			continue
		}
		if at.After(t) {
			t = at
		}
	}
	return t
}

// ChecklistLastWork is lastWorkLocked for the agent's gate.
func (s *State) ChecklistLastWork() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lastWorkLocked()
}

func (s *State) changedAtLocked(abs string) time.Time {
	if at, ok := s.changedAt[abs]; ok || runtime.GOOS != "windows" {
		return at
	}
	for p, at := range s.changedAt {
		if strings.EqualFold(p, abs) {
			return at
		}
	}
	return time.Time{}
}

// ---- the view --------------------------------------------------------------------

// Checklist is a copy of the list with each status as Kyro's gate counts
// it: Stale where something changed after the proof, ForYou for user
// items and pictures no browser here can take. nil when there is none.
func (s *State) Checklist() *checklist.List {
	browser := browserReady()
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewLocked(browser)
}

func (s *State) viewLocked(browser bool) *checklist.List {
	if s.cl.list == nil {
		return nil
	}
	l := s.cl.list.Clone()
	last := s.lastWorkLocked()
	for i := range l.Items {
		it := &l.Items[i]
		st, ev := s.statusLocked(*it, last, browser)
		it.Status = st
		if ev != "" {
			it.Evidence = ev
		}
		if it.ID == "T.safe" && len(s.cl.unsafe) > 0 {
			it.Why = "the session ran " + s.cl.unsafe[0]
		}
	}
	return l
}

func (s *State) statusLocked(it checklist.Item, last time.Time, browser bool) (string, string) {
	switch it.Status {
	case checklist.Blocked, checklist.Skipped:
		return it.Status, ""
	}
	if it.Proof == checklist.ProofUser {
		return checklist.ForYou, ""
	}
	if it.Proof == checklist.ProofShot && !browser {
		return checklist.ForYou, ""
	}
	if it.ID == "T.safe" && len(s.cl.unsafe) > 0 {
		return checklist.Open, ""
	}
	if it.Status != checklist.Proven {
		if it.Proof == checklist.ProofShot {
			if ev := s.shotsProveLocked(it, last); ev != "" {
				return checklist.Proven, ev
			}
		}
		return checklist.Open, ""
	}
	if it.Has(checklist.FlagSrc) && len(it.Sources) == 0 {
		return checklist.Open, ""
	}
	if it.Has(checklist.FlagBefore) {
		return checklist.Proven, ""
	}
	if it.Proof == checklist.ProofCode {
		if i := strings.LastIndex(it.Evidence, ":"); i > 0 && it.Pin != "" {
			if b, err := os.ReadFile(it.Evidence[:i]); err != nil || !strings.Contains(string(b), it.Pin) {
				return checklist.Stale, ""
			}
		}
		return checklist.Proven, ""
	}
	if last.After(it.At) {
		return checklist.Stale, ""
	}
	return checklist.Proven, ""
}

// shotsProveLocked is the pictures that prove a shot item by themselves:
// whole, reviewed, with nothing wrong, taken after the last change (wide
// and narrow for a both item). "" when they do not.
func (s *State) shotsProveLocked(it checklist.Item, last time.Time) string {
	var ns []string
	wide, narrow := false, false
	for _, p := range s.pics {
		if !p.Full || !p.Reviewed || p.NoProof != "" || p.review.Wrong != "" || !p.At.After(last) {
			continue
		}
		ns = append(ns, fmt.Sprintf("#%d", p.N))
		wide = wide || p.W >= 1000
		narrow = narrow || p.W <= 480
	}
	if len(ns) == 0 || it.Has(checklist.FlagBoth) && !(wide && narrow) {
		return ""
	}
	return "pictures " + strings.Join(ns, " ")
}

// ChecklistActive reports a list whose build started and that is not done.
func (s *State) ChecklistActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cl.list != nil && s.cl.list.Active && !s.cl.list.Done
}

// ChecklistDone reports whether the checklist lets the work be done: none
// is active, or the active one is done.
func (s *State) ChecklistDone() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checklistDoneLocked()
}

func (s *State) checklistDoneLocked() bool {
	l := s.cl.list
	return l == nil || !l.Active || l.Done
}

// ChecklistOpen are the must items still to prove: open or stale (not
// blocked, skipped or for the user).
func (s *State) ChecklistOpen() []checklist.Item {
	v := s.Checklist()
	if v == nil || !v.Active || v.Done {
		return nil
	}
	return v.Next(1000)
}

// ChecklistFlagged reports whether an active list has blocked items.
func (s *State) ChecklistFlagged() bool {
	v := s.Checklist()
	return v != nil && v.Active && v.Counts().Blocked > 0
}

// DropChecklist is the user's /checklist off: the list goes, and with it
// its commands from the checks.
func (s *State) DropChecklist(why string) bool {
	s.mu.Lock()
	had := s.cl.list != nil
	s.cl.list, s.cl.drafts, s.cl.shapes = nil, nil, nil
	s.syncHeldLocked("")
	s.mu.Unlock()
	return had
}

// FinishChecklist records the end of the gate: done when nothing is open,
// and the audit's word.
func (s *State) FinishChecklist(done bool, audit string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl.list == nil {
		return
	}
	if audit != "" {
		s.cl.list.Audit = audit
	}
	if done && !s.cl.list.Done {
		s.cl.list.Done = true
		s.syncHeldLocked("")
	}
}

// ChecklistBeforeDue is the before nudge's test for a change about to run
// (sig names the call): the open before items when the nudge is due, once
// per list, before any counted change; resent when sig is the call it
// refused, sent again.
func (s *State) ChecklistBeforeDue(sig string) (due []checklist.Item, resent bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.cl.list
	if l == nil || !l.Active || l.Done || !s.cl.firstChange.IsZero() {
		return nil, false
	}
	if s.cl.nudged != "" {
		resent = s.cl.nudged == sig
		if resent {
			s.cl.nudged = "\x00" // once: a later call counts as a change
		}
		return nil, resent
	}
	for _, it := range s.viewLocked(true).Items {
		if it.Must && it.Has(checklist.FlagBefore) && it.Status == checklist.Open {
			due = append(due, it)
		}
	}
	if len(due) > 0 {
		s.cl.nudged = sig
	}
	return due, false
}

// ---- held commands ------------------------------------------------------------------

// checklistHeldLocked are the item commands every verify runs: those of the
// active list's must items that passed Kyro's permission check at the lock,
// and are not blocked, skipped or for the user (s.mu held).
func (s *State) checklistHeldLocked() []string {
	l := s.cl.list
	if l == nil || !l.Active || l.Done {
		return nil
	}
	var out []string
	for _, it := range l.Items {
		if it.Held && it.Must && it.Cmd != "" && it.Status != checklist.Blocked && it.Status != checklist.Skipped && it.Proof != checklist.ProofUser && !slices.Contains(out, it.Cmd) {
			out = append(out, it.Cmd)
		}
	}
	return out
}

// ChecklistHeld is checklistHeldLocked for a caller without the lock.
func (s *State) ChecklistHeld() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checklistHeldLocked()
}

// syncHeldLocked brings a running workflow's checks in line with the held
// commands: held ones are added, and a command of an item no longer held
// goes unless the plan, the start or the goal holds it too (s.mu held).
// root reads the plan; "" keeps every command the plan may hold.
func (s *State) syncHeldLocked(root string) {
	w := s.Workflow
	if w == nil || w.Phase == "done" {
		return
	}
	held := s.checklistHeldLocked()
	var plan []string
	if root != "" && w.PlanFile != "" {
		if b, err := os.ReadFile(Resolve(root, w.PlanFile)); err == nil {
			plan = planChecks(string(b))
		}
	}
	keep := func(c string) bool {
		return slices.Contains(held, c) || slices.Contains(plan, c) || slices.Contains(w.StartChecks, c) || slices.Contains(s.goalHeldLocked(), c) || root == ""
	}
	if s.cl.list != nil {
		for _, it := range s.cl.list.Items {
			if it.Cmd != "" && !keep(it.Cmd) {
				w.Checks = slices.DeleteFunc(w.Checks, func(c string) bool { return c == it.Cmd })
			}
		}
	}
	for _, c := range held {
		if !slices.Contains(w.Checks, c) {
			w.Checks = append(w.Checks, c)
		}
	}
}

// ---- recording proofs ---------------------------------------------------------------

// RecordItemCheck notes how a check ran in verify, for the items whose
// command it is and for proofs by command. A pass proves them; a failure
// opens them again. An item the audit reopened is proven again only once
// its command or the files it names changed.
func (s *State) RecordItemCheck(root, cmd string, ok bool, at time.Time, errLine string) {
	c := strings.TrimSpace(cmd)
	var sum string
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cl.cmdRuns == nil {
		s.cl.cmdRuns = map[string]cmdRun{}
	}
	r := s.cl.cmdRuns[c]
	switch {
	case ok:
		r = cmdRun{ok: true, at: at}
	case r.errLine == errLine && !r.ok:
		r.fails++
		r.at = at
	default:
		r = cmdRun{at: at, errLine: errLine, fails: 1}
	}
	s.cl.cmdRuns[c] = r
	l := s.cl.list
	if l == nil || !l.Active {
		return
	}
	for i := range l.Items {
		it := &l.Items[i]
		if strings.TrimSpace(it.Cmd) != c || it.Status == checklist.Blocked || it.Status == checklist.Skipped {
			continue
		}
		if !ok {
			if it.Status == checklist.Proven {
				it.Status = checklist.Open
			}
			it.Why = "failed"
			if errLine != "" {
				it.Why += ": " + clCut(errLine, 100)
			}
			continue
		}
		if !it.ReopenedAt.IsZero() {
			if sum == "" {
				sum = cmdFilesSum(root, c)
			}
			if sum == it.ReopenSum {
				continue // the same command on the same files: the audit's word stands
			}
			it.ReopenedAt, it.ReopenSum = time.Time{}, ""
		}
		s.provenLocked(it, at, "`"+firstLine(c, 80)+"` passed")
	}
}

func (s *State) provenLocked(it *checklist.Item, at time.Time, evidence string) {
	it.Status, it.At, it.Evidence, it.Why = checklist.Proven, at, evidence, ""
	if it.Has(checklist.FlagBefore) && !s.cl.firstChange.IsZero() && at.After(s.cl.firstChange) {
		it.Late = true
	}
}

var reFileWord = regexp.MustCompile(`[\w./\\-]+\.[A-Za-z0-9]{1,8}\b`)

// cmdFilesSum is a command and the project files it names, as they are now.
func cmdFilesSum(root, cmd string) string {
	h := sha256.New()
	h.Write([]byte(cmd))
	for _, w := range reFileWord.FindAllString(cmd, -1) {
		p := Resolve(root, w)
		if rel, err := filepath.Rel(root, p); err != nil || strings.HasPrefix(rel, "..") {
			continue
		}
		if b, err := os.ReadFile(p); err == nil {
			h.Write([]byte(w))
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

var reErrLine = regexp.MustCompile(`(?i)\b(error|fail\w*|denied|not found|exception|refused|cannot|can't|invalid|fatal|panic)\b`)

// FirstErrorLine is the line of a failing check's output that says what
// failed: the first naming an error, else the last that is not blank.
func FirstErrorLine(out string) string {
	last := ""
	for _, l := range strings.Split(TerminalText(out), "\n") {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		if reErrLine.MatchString(l) {
			return clCut(l, 160)
		}
		last = l
	}
	return clCut(last, 160)
}

// ---- the approvals store ---------------------------------------------------------------

type storedList struct {
	Sum  string          `json:"sum"`
	List *checklist.List `json:"list"`
}

func checklistKey(plan string) string { return "checklist:" + plan }

// RecordChecklist keeps a locked list's definitions with the approvals,
// outside the project.
func (a *Approvals) RecordChecklist(l *checklist.List) error {
	if a == nil || l == nil {
		return nil
	}
	defs := l.Clone()
	for i := range defs.Items {
		it := &defs.Items[i]
		it.Status, it.At, it.Evidence, it.Why, it.ReopenedAt, it.ReopenSum, it.Late, it.Pin = "", time.Time{}, "", "", time.Time{}, "", false, ""
	}
	b, err := json.Marshal(storedList{Sum: defs.ComputeSum(), List: defs})
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.seen[checklistKey(l.Plan)] = string(b)
	if a.path == "" {
		return nil
	}
	out, _ := json.MarshalIndent(a.seen, "", "  ")
	os.MkdirAll(filepath.Dir(a.path), 0o700)
	return os.WriteFile(a.path, out, 0o600)
}

// Checklist is the locked list of a plan as the approvals keep it, nil
// when there is none or it does not match its own sum (changed by hand).
func (a *Approvals) Checklist(plan string) *checklist.List {
	if a == nil {
		return nil
	}
	a.mu.Lock()
	raw := a.seen[checklistKey(plan)]
	a.mu.Unlock()
	var st storedList
	if raw == "" || json.Unmarshal([]byte(raw), &st) != nil || st.List == nil || st.List.ComputeSum() != st.Sum {
		return nil
	}
	return st.List
}

// ---- locking ------------------------------------------------------------------------------

// LockChecklist locks l: every status open, its commands judged (only those
// the permission check lets run without asking, and that change nothing
// of the system or another machine, run in every verify), its definitions
// recorded with the approvals. While another list is active and not done,
// that list stays: every item of it is kept by ID, as it is, and the new
// list's other items are added. active: the build starts now. It returns
// M3, the model's one word on the lock.
func (s *State) LockChecklist(env *Env, l *checklist.List, by string, active bool) string {
	l = l.Clone()
	judge := func(cmd string) bool { return env != nil && env.JudgeCheck != nil && env.JudgeCheck(cmd) }
	held := map[string]bool{}
	for _, it := range l.Items {
		if it.Must && it.Cmd != "" && !held[it.Cmd] && len(held) < checklist.MaxHeld && judge(it.Cmd) {
			held[it.Cmd] = true
		}
	}
	root := ""
	if env != nil {
		root = env.Root
	}
	s.mu.Lock()
	old := s.cl.list
	if old != nil && old.Active && !old.Done {
		kept := old.Clone()
		var added []string
		for _, it := range l.Items {
			if kept.Find(it.ID) == nil {
				it.Status, it.Held = checklist.Open, held[it.Cmd] && it.Must
				kept.Items = append(kept.Items, it)
				added = append(added, it.ID)
			}
		}
		if len(added) > 0 {
			kept.Notes = append(kept.Notes, "Added from "+orStr(l.Plan, "Kyro's list")+": "+strings.Join(added, ", "))
		}
		if l.Plan != "" {
			kept.Plan = l.Plan
		}
		l, active = kept, true
	} else {
		for i := range l.Items {
			it := &l.Items[i]
			it.Status, it.At, it.Evidence, it.ReopenedAt, it.ReopenSum, it.Late, it.Pin = checklist.Open, time.Time{}, "", time.Time{}, "", false, ""
			if it.Why != checklist.NotResearched {
				it.Why = ""
			}
			it.Held = it.Must && held[it.Cmd]
		}
		l.Done, l.Audit, l.Unapplied = false, "", nil
		s.cl.firstChange, s.cl.nudged = time.Time{}, ""
	}
	if s.cl.webFails >= 2 || env != nil && env.Web == nil {
		l.WebOff()
	}
	l.LockedAt, l.By, l.Active = time.Now(), by, active
	l.Sum = l.ComputeSum()
	s.cl.list = l
	s.cl.shapes = nil
	s.cl.drafts = nil // every draft is done with: this list holds, and a later plan only adds to it
	s.syncHeldLocked(root)
	view := s.viewLocked(true)
	s.mu.Unlock()
	if env != nil {
		env.Approvals.RecordChecklist(l)
	}
	return lockedNote(view)
}

// lockedNote is M3: the counts and the first open items, once.
func lockedNote(v *checklist.List) string {
	c := v.Counts()
	var first []string
	for _, it := range v.Next(5) {
		first = append(first, itemBrief(it))
	}
	msg := fmt.Sprintf("The checklist is locked: %d must, %d nice. Kyro holds it; no tool changes it. ", c.Must, c.Nice)
	if held := heldCount(v); held > 0 {
		msg += fmt.Sprintf("%s run in every verify. ", countText(held, "item command", "item commands"))
	}
	msg += "Prove the others with workflow action prove and result: the item's ID, then the evidence (#picture numbers, a `command` that passed in verify, or path:line of what you wrote; add the addresses of the pages you read for items marked src), e.g. result \"UI.look #12 #13\". Never reboot, stop a service or cut over to prove an item without asking the user first (ask_user); if you cannot ask, flag it (action flag, result: its ID, reason). To change an item, use action propose with result (its new line, drop ID or skip ID) and reason: only the user can approve it."
	if len(first) > 0 {
		msg += " First: " + strings.Join(first, "; ") + "."
	}
	return msg
}

func heldCount(l *checklist.List) int {
	n := 0
	for _, it := range l.Items {
		if it.Held {
			n++
		}
	}
	return n
}

// itemBrief is an item for the model in a few words: its ID, how it is
// proven and its text or command.
func itemBrief(it checklist.Item) string {
	s := it.ID + " (" + checklist.ProofWord(it) + ")"
	if it.Cmd != "" {
		return s + " `" + firstLine(it.Cmd, 60) + "`"
	}
	return s + ": " + clCut(it.Text, 70)
}

func orStr(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// ActivateChecklist starts the build of a kept plan's list: from this
// session, or from the approvals of an earlier one.
func (s *State) ActivateChecklist(env *Env, rel string) bool {
	s.mu.Lock()
	l := s.cl.list
	if l != nil && l.Plan == rel {
		was := l.Active
		l.Active = true
		s.syncHeldLocked(env.Root)
		s.mu.Unlock()
		return !was
	}
	busy := l != nil && l.Active && !l.Done
	s.mu.Unlock()
	if busy {
		return false
	}
	if stored := env.Approvals.Checklist(rel); stored != nil {
		s.LockChecklist(env, stored, stored.By, true)
		return true
	}
	return false
}

// RestoreChecklist takes back the list a session log kept. Its definitions
// come from the approvals when they keep this plan's list; its statuses are
// kept only when its sum matches them (else every item is open again). A
// proof that rests on running, a command or pictures, is open again too:
// what held before Kyro closed is not known to hold now.
func (s *State) RestoreChecklist(l *checklist.List, approvals *Approvals) {
	if l == nil {
		return
	}
	l = l.Clone()
	reset := l.ComputeSum() != l.Sum
	if l.Plan != "" {
		if stored := approvals.Checklist(l.Plan); stored != nil {
			byID := map[string]checklist.Item{}
			for _, it := range l.Items {
				byID[it.ID] = it
			}
			reset = reset || stored.ComputeSum() != l.Sum
			defs := stored.Clone()
			for i := range defs.Items {
				if was, ok := byID[defs.Items[i].ID]; ok && !reset {
					d := &defs.Items[i]
					d.Status, d.At, d.Evidence, d.Sources, d.Why, d.Held, d.Pin, d.Late = was.Status, was.At, was.Evidence, was.Sources, was.Why, was.Held, was.Pin, was.Late
				}
			}
			defs.Active, defs.Done, defs.Audit, defs.Unapplied, defs.LockedAt, defs.By = l.Active, l.Done && !reset, l.Audit, l.Unapplied, l.LockedAt, l.By
			l = defs
			l.Sum = l.ComputeSum()
		}
	}
	for i := range l.Items {
		it := &l.Items[i]
		switch {
		case reset && it.Status != checklist.Blocked && it.Status != checklist.Skipped:
			it.Status, it.At, it.Evidence = checklist.Open, time.Time{}, ""
		case it.Status == checklist.Proven && it.Proof != checklist.ProofCode && !it.Has(checklist.FlagBefore):
			it.Status, it.At = checklist.Open, time.Time{}
		}
	}
	if reset {
		l.Notes = appendNew(l.Notes, "Statuses reset: the record did not match the locked list.")
		l.Done = false
	}
	s.mu.Lock()
	s.cl.list = l
	s.mu.Unlock()
}

func clCut(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// ---- the tail of verify, and what the model sees -------------------------------------------------------

// checklistTail is the verify tail while a list is active: the counts,
// the next two items, and the research line for an item whose command
// failed twice the same way.
func checklistTail(env *Env) string {
	s := env.State
	v := s.Checklist()
	if v == nil || !v.Active || v.Done {
		return ""
	}
	c := v.Counts()
	var next []string
	for _, it := range v.Next(2) {
		next = append(next, itemBrief(it))
	}
	out := fmt.Sprintf("\nChecklist: %d of %d must proven after the last change.", c.Proven, c.Must-c.ForYou)
	if len(next) > 0 {
		out += " Next: " + strings.Join(next, ", ") + "."
	}
	web := webOn(env)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, it := range v.Items {
		r, ok := s.cl.cmdRuns[strings.TrimSpace(it.Cmd)]
		if it.Cmd == "" || !ok || r.ok || r.fails < 2 || s.cl.told[it.ID] {
			continue
		}
		if s.cl.told == nil {
			s.cl.told = map[string]bool{}
		}
		s.cl.told[it.ID] = true
		if web {
			out += fmt.Sprintf(" %s failed twice with %q, which is not explained yet: search its exact text with web_search and read the best official page with web_fetch before the next try.", it.ID, clCut(r.errLine, 100))
		} else {
			out += fmt.Sprintf(" %s failed twice with %q: web search is off here, so say in your reply that this error was not researched.", it.ID, clCut(r.errLine, 100))
		}
		break
	}
	return out
}

// OpenNote is M5: the list is not done, what is open, and how to prove it.
func OpenNote(v *checklist.List, audit string) string {
	c := v.Counts()
	var open []string
	for i, it := range v.Next(1000) {
		if i == 8 {
			open = append(open, fmt.Sprintf("and %d more (workflow action status lists them)", len(v.Next(1000))-8))
			break
		}
		open = append(open, itemBrief(it))
	}
	msg := fmt.Sprintf("[Kyro] The locked checklist is not done: %d of %d must items proven after the last change. Open: %s. Prove each now: verify runs the commands; workflow action prove, with result \"<ID> <evidence>\", takes pictures, a command that passed, or path:line. Never reboot, stop a service or cut over to prove one without asking the user first. If one cannot be done here, flag it (workflow action flag, result: its ID, reason).", c.Proven, c.Must-c.ForYou, strings.Join(open, "; "))
	if audit != "" {
		msg += " The audit found: " + audit + "."
	}
	return msg
}

// ---- the workflow actions: prove, propose, flag -----------------------------------------------------

var (
	rePicNum  = regexp.MustCompile(`#(\d+)`)
	rePathLn  = regexp.MustCompile(`([\w./\\-]+\.[A-Za-z0-9]{1,8}):(\d+)\b`)
	reBackCmd = regexp.MustCompile("`([^`]+)`")
	reWebAddr = regexp.MustCompile(`https?://[^\s<>"'` + "`" + `)\]]+`)
)

// itemArgs reads the item and its evidence from a prove or flag call. The
// workflow tool's schema keeps to its budget, so they come in result: the
// item's ID first, then the evidence ("A1 #12 #13"). An item (and evidence)
// argument, where a model sends one, is read too.
func itemArgs(args map[string]any) (id, evidence string) {
	id = strings.TrimSpace(str(args, "item"))
	evidence = strings.TrimSpace(str(args, "evidence"))
	res := strings.TrimSpace(str(args, "result"))
	if id == "" {
		first, rest, _ := strings.Cut(res, " ")
		id, res = strings.TrimRight(strings.Trim(first, "`*"), ":,"), strings.TrimSpace(rest)
	}
	if evidence == "" {
		evidence = res
	}
	return id, evidence
}

// maxProveFails is how many refused proofs of one item a turn takes before
// proving it is closed for the turn.
const maxProveFails = 3

// ChecklistNewTurn starts the user's new turn: the per-turn limits of the
// prove, propose and flag actions start again.
func (s *State) ChecklistNewTurn() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cl.proveFails, s.cl.proposals, s.cl.declined = nil, 0, nil
}

func proveItem(env *Env, args map[string]any) Result {
	s := env.State
	id, evidence := itemArgs(args)
	browser := browserReady()
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.cl.list
	if l == nil {
		return errResult("no checklist is locked here")
	}
	it := l.Find(id)
	if it == nil {
		return errResult("the checklist has no item %q; workflow action status lists them", id)
	}
	if s.cl.proveFails[it.ID] >= maxProveFails {
		return Result{Content: it.ID + " stays open this turn: go on with the rest, and say in your reply what it still needs.", Display: it.ID + " closed for this turn", IsError: true}
	}
	refuse := func(why string) Result {
		if s.cl.proveFails == nil {
			s.cl.proveFails = map[string]int{}
		}
		s.cl.proveFails[it.ID]++
		return Result{Content: "Not proven: " + it.ID + ": " + why, Display: it.ID + " not proven", IsError: true}
	}
	switch {
	case it.Status == checklist.Blocked || it.Status == checklist.Skipped:
		return errResult("%s is %s (%s)", it.ID, it.Status, it.Why)
	case it.Proof == checklist.ProofUser:
		return Result{Content: it.ID + " is for the user to check: Kyro lists it for them. Nothing to prove here.", Display: it.ID + " is for the user"}
	case evidence == "":
		return refuse("give the evidence in result: #picture numbers, a `command` that passed in verify, path:line, or the address of a page you read")
	}
	last := s.lastWorkLocked()
	// Pages named: each must have been read this session.
	var urls []string
	for _, u := range reWebAddr.FindAllString(evidence, -1) {
		u = strings.TrimRight(u, ".,;:")
		if !checklist.PublicURL(u) {
			return refuse(u + " is no page on the public web")
		}
		if !s.fetchedLocked(u) {
			return refuse(u + " was not read with web_fetch in this session: read it first")
		}
		urls = append(urls, u)
	}
	rest := reWebAddr.ReplaceAllString(evidence, "")
	for _, u := range urls {
		it.Sources = appendNew(it.Sources, u)
	}
	now := s.now()
	done := func(ev string) Result {
		if it.Has(checklist.FlagSrc) && len(it.Sources) == 0 {
			it.Evidence = ev
			return refuse("it rests on the web: add the address of the page you read (web_fetch it first)")
		}
		s.provenLocked(it, now, ev)
		return Result{Content: "Proven: " + it.ID + ".", Display: it.ID + " proven"}
	}
	var pics []*Pic
	for _, m := range rePicNum.FindAllStringSubmatch(rest, -1) {
		n, _ := strconv.Atoi(m[1])
		var found *Pic
		for _, p := range s.pics {
			if p.N == n {
				found = p
			}
		}
		if found == nil {
			return refuse(fmt.Sprintf("#%d is not a picture of this session that still counts", n))
		}
		pics = append(pics, found)
	}
	picsOK := func(acted bool) string {
		wide, narrow, didAct := false, false, false
		for _, p := range pics {
			switch {
			case !p.Full:
				return fmt.Sprintf("#%d is not of the whole page", p.N)
			case !p.Reviewed:
				return fmt.Sprintf("#%d is not reviewed yet: write what you saw in it", p.N)
			case p.NoProof != "":
				return fmt.Sprintf("#%d proves nothing: %s", p.N, p.NoProof)
			case p.review.Wrong != "":
				return fmt.Sprintf("#%d shows something wrong: %s", p.N, p.review.Wrong)
			case !p.At.After(last):
				return fmt.Sprintf("#%d was taken before the last change", p.N)
			}
			wide, narrow, didAct = wide || p.W >= 1000, narrow || p.W <= 480, didAct || p.State != ""
		}
		if it.Has(checklist.FlagBoth) && !(wide && narrow) {
			return "it needs pictures wide (1000 px or more) and narrow (480 px or less)"
		}
		if acted && !didAct {
			return "none of the pictures was taken after acting on the page (a click, a form sent): it shows the page as it loaded"
		}
		return ""
	}
	var picList []string
	for _, p := range pics {
		picList = append(picList, fmt.Sprintf("#%d", p.N))
	}
	switch it.Proof {
	case checklist.ProofCmd:
		if len(urls) > 0 && it.Status == checklist.Proven {
			return Result{Content: "Sources noted for " + it.ID + ".", Display: it.ID + " sources noted"}
		}
		if len(urls) > 0 {
			return Result{Content: "Sources noted for " + it.ID + ". It is proven when verify runs `" + it.Cmd + "` and it passes after the last change.", Display: it.ID + " sources noted"}
		}
		return refuse("it is proven when verify runs its command `" + it.Cmd + "` and it passes after the last change; no other evidence counts")
	case checklist.ProofRun:
		if m := reBackCmd.FindStringSubmatch(rest); m != nil {
			c := strings.TrimSpace(m[1])
			r, ok := s.cl.cmdRuns[c]
			switch {
			case !ok:
				return refuse("`" + c + "` has not run in verify: run verify with it in checks first")
			case !r.ok:
				return refuse("`" + c + "` failed at its last run in verify")
			case !r.at.After(last):
				return refuse("`" + c + "` passed before the last change: run verify with it again")
			case checklist.NoOp(c) || inspectOnly(c, false, nil):
				return refuse("`" + c + "` only looks at files or prints: it proves nothing")
			}
			if !it.ReopenedAt.IsZero() {
				if cmdFilesSum(env.Root, c) == it.ReopenSum {
					return refuse("the audit found `" + c + "` does not prove it, and neither it nor the files it runs changed since")
				}
				it.ReopenedAt, it.ReopenSum = time.Time{}, ""
			}
			return done("`" + firstLine(c, 80) + "` passed in verify")
		}
		if len(pics) > 0 {
			if why := picsOK(true); why != "" {
				return refuse(why)
			}
			return done("pictures " + strings.Join(picList, " ") + " after acting")
		}
		if len(urls) > 0 {
			return Result{Content: "Sources noted for " + it.ID + ". It still needs a `command` that passed in verify, or pictures taken after acting.", Display: it.ID + " sources noted"}
		}
		return refuse("a run item is proven by a `command` that passed in verify after the last change, or by pictures taken after acting (#numbers)")
	case checklist.ProofShot:
		if !browser {
			return Result{Content: "No browser here: " + it.ID + " is listed for the user to check by eye.", Display: it.ID + " for the user"}
		}
		if len(pics) == 0 {
			return refuse("a pictures item is proven by whole-page pictures, reviewed, taken after the last change (#numbers)")
		}
		if why := picsOK(false); why != "" {
			return refuse(why)
		}
		return done("pictures " + strings.Join(picList, " "))
	case checklist.ProofCode:
		m := rePathLn.FindStringSubmatch(rest)
		if m == nil {
			if len(urls) > 0 {
				return Result{Content: "Sources noted for " + it.ID + ". It still needs path:line of what you wrote.", Display: it.ID + " sources noted"}
			}
			return refuse("a file item is proven by path:line of what you wrote in this work")
		}
		p := Resolve(env.Root, m[1])
		if rel, err := filepath.Rel(env.Root, p); err != nil || strings.HasPrefix(rel, "..") {
			return refuse(m[1] + " is outside the project")
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return refuse(m[1] + " cannot be read")
		}
		n, _ := strconv.Atoi(m[2])
		if lines := strings.Count(string(b), "\n") + 1; n < 1 || n > lines {
			return refuse(fmt.Sprintf("%s has %d lines", m[1], lines))
		}
		if !s.changedAtLocked(p).After(l.LockedAt) {
			return refuse(m[1] + " was not written in this work (since the checklist was locked)")
		}
		line := strings.TrimSpace(strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")[n-1])
		if line == "" {
			return refuse(fmt.Sprintf("%s line %d is blank: name the line that says it", m[1], n))
		}
		r := done(p + ":" + m[2])
		if !r.IsError {
			it.Pin = line
		}
		return r
	}
	return refuse("this item cannot be proven with prove")
}

// maxProposals is how many proposals a turn may ask the user.
const maxProposals = 3

func proposeItem(ctx context.Context, env *Env, args map[string]any) Result {
	s := env.State
	raw := strings.TrimSpace(str(args, "item"))
	if raw == "" {
		raw = strings.TrimSpace(str(args, "result"))
	}
	reason := strings.TrimSpace(str(args, "reason"))
	s.mu.Lock()
	l := s.cl.list
	if l == nil {
		s.mu.Unlock()
		return errResult("no checklist is locked here")
	}
	if s.cl.proposals >= maxProposals {
		s.mu.Unlock()
		return errResult("three proposals were asked this turn already: go on with the list as it is")
	}
	if s.cl.declined[strings.ToLower(raw)] {
		s.mu.Unlock()
		return errResult("the user declined this proposal this turn: go on with the list as it is")
	}
	if reason == "" {
		s.mu.Unlock()
		return errResult("give reason: why the checklist should change")
	}
	var kind, id string
	var item checklist.Item
	low := strings.ToLower(raw)
	switch {
	case strings.HasPrefix(low, "drop "), strings.HasPrefix(low, "skip "):
		kind, id = low[:4], strings.TrimSpace(raw[5:])
		cur := l.Find(id)
		if cur == nil {
			s.mu.Unlock()
			return errResult("the checklist has no item %q", id)
		}
		id = cur.ID
	default:
		it, left, ok := checklist.ParseLine(raw, "model")
		if !ok || left {
			s.mu.Unlock()
			return errResult("item is the item line as it should read (- ID [must|nice, asked|needed, cmd|run|shot|code|user] outcome), or drop ID, or skip ID")
		}
		item, id, kind = it, it.ID, "add"
		if cur := l.Find(it.ID); cur != nil {
			kind, item.ID = "change", cur.ID
		}
	}
	now := ""
	if cur := l.Find(id); cur != nil {
		now = "- " + cur.ID + " [" + tierWord(*cur) + ", " + cur.Proof + "] " + cur.Text
		if cur.Cmd != "" {
			now += " `" + cur.Cmd + "`"
		}
	}
	s.cl.proposals++
	s.mu.Unlock()
	shown := raw
	if kind == "add" || kind == "change" {
		shown = "- " + item.ID + " [" + tierWord(item) + ", " + item.Proof + "] " + item.Text
		if item.Cmd != "" {
			shown += " `" + item.Cmd + "`"
		}
	}
	if env.Ask == nil {
		// No one can answer: an addition applies as nice; nothing else does.
		s.mu.Lock()
		defer s.mu.Unlock()
		if kind == "add" {
			item.Must, item.Status, item.From, item.Held = false, checklist.Open, "model", false
			l.Items = append(l.Items, item)
			l.Sum = l.ComputeSum()
			return Result{Content: "Added as a nice item (no one can approve more here): " + item.ID + ".", Display: "proposal added as nice"}
		}
		l.Unapplied = append(l.Unapplied, raw+" ("+clCut(reason, 80)+")")
		return Result{Content: "Not applied: no one can approve a change of the locked checklist here. It is listed at the end; go on with the list as it is.", Display: "proposal not applied", IsError: true}
	}
	show := "Proposed: " + shown
	if now != "" {
		show = "Now: " + now + "\n" + show
	}
	ans, err := env.Ask(ctx, Question{Header: "Checklist", Show: show, Text: "The model asks to change the locked checklist: " + reason, Options: []string{"Yes, change it", "No, keep it"}, Recommended: -1})
	if err != nil {
		return errResult("could not ask: %v", err)
	}
	if !strings.EqualFold(strings.TrimSpace(ans), "Yes, change it") && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(ans)), "yes") {
		s.mu.Lock()
		if s.cl.declined == nil {
			s.cl.declined = map[string]bool{}
		}
		s.cl.declined[low] = true
		s.mu.Unlock()
		msg := "The user kept the checklist as it is."
		if a := strings.TrimSpace(ans); a != "" && !strings.EqualFold(a, "No, keep it") && a != NoAnswer {
			msg += " They said: " + a
		}
		return Result{Content: msg, Display: "proposal declined", IsError: true}
	}
	held := kind != "drop" && kind != "skip" && item.Must && item.Cmd != "" && env.JudgeCheck != nil && env.JudgeCheck(item.Cmd)
	s.mu.Lock()
	defer s.mu.Unlock()
	switch kind {
	case "drop":
		l.Items = slices.DeleteFunc(l.Items, func(x checklist.Item) bool { return x.ID == id })
	case "skip":
		if cur := l.Find(id); cur != nil {
			cur.Status, cur.Why = checklist.Skipped, "you agreed: "+clCut(reason, 80)
		}
	case "change":
		if cur := l.Find(id); cur != nil {
			item.Status, item.From, item.Held = checklist.Open, cur.From, held
			*cur = item
		}
	case "add":
		item.Status, item.From, item.Held = checklist.Open, "user", held
		l.Items = append(l.Items, item)
	}
	l.Sum = l.ComputeSum()
	s.syncHeldLocked(env.Root)
	env.Approvals.RecordChecklist(l)
	return Result{Content: "The user approved the change: " + shown + ".", Display: "checklist changed"}
}

func tierWord(it checklist.Item) string {
	if it.Must {
		return "must"
	}
	return "nice"
}

func flagItem(env *Env, args map[string]any) Result {
	s := env.State
	id, _ := itemArgs(args)
	reason := strings.TrimSpace(str(args, "reason"))
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.cl.list
	if l == nil {
		return errResult("no checklist is locked here")
	}
	it := l.Find(id)
	if it == nil {
		return errResult("the checklist has no item %q", id)
	}
	if !it.Must || it.Proof == checklist.ProofUser {
		return errResult("only a must item Kyro checks can be flagged")
	}
	if len([]rune(reason)) < 10 {
		return errResult("give reason: why %s cannot be done here (at least a few words)", it.ID)
	}
	must, flagged := 0, 0
	for _, x := range l.Items {
		if x.Must {
			must++
			if x.Status == checklist.Blocked {
				flagged++
			}
		}
	}
	if (flagged+1)*3 > must {
		return errResult("a third of the must items are flagged already: prove or propose the rest")
	}
	it.Status, it.Why = checklist.Blocked, clCut(reason, 120)
	s.syncHeldLocked(env.Root)
	return Result{Content: "Flagged: " + it.ID + " is listed as blocked (" + it.Why + "). It is not passed: the user sees it at the end.", Display: it.ID + " blocked"}
}

// checklistStatus is workflow action status's list.
func checklistStatus(env *Env) string {
	v := env.State.Checklist()
	if v == nil {
		return ""
	}
	return v.Render(checklist.Full)
}

// ---- audit -------------------------------------------------------------------------------------

// ApplyAudit applies the auditor's findings: an item not met is open again
// with why, and stays so until its command or the files it names change,
// or the user agrees through a proposal. It returns how many reopened and
// their findings in a line.
func (s *State) ApplyAudit(root string, got map[string]checklist.AuditItem) (int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.cl.list
	if l == nil {
		return 0, ""
	}
	var found []string
	for i := range l.Items {
		it := &l.Items[i]
		a, ok := got[it.ID]
		if !ok || a.Met || it.Status == checklist.Blocked || it.Status == checklist.Skipped {
			continue
		}
		why := strings.TrimSpace(a.Evidence)
		if why == "" {
			why = "not met"
		}
		it.Status, it.Why, it.ReopenedAt = checklist.Open, "audit: "+clCut(why, 100), time.Now()
		it.ReopenSum = ""
		if it.Cmd != "" {
			it.ReopenSum = cmdFilesSum(root, strings.TrimSpace(it.Cmd))
		} else if m := reBackCmd.FindStringSubmatch(it.Evidence); m != nil {
			it.ReopenSum = cmdFilesSum(root, strings.TrimSpace(m[1]))
		}
		found = append(found, it.ID+": "+clCut(why, 100))
	}
	if len(found) > 0 {
		l.Audit = fmt.Sprintf("reopened %d", len(found))
	} else {
		l.Audit = "passed"
	}
	return len(found), strings.Join(found, "; ")
}

// ---- the draft at approve_plan ---------------------------------------------------------------------

var (
	reSecHead     = regexp.MustCompile(`(?im)^#{2,3}\s*(goal|scope|facts( and decisions)?)\b.*$`)
	reChangesHead = regexp.MustCompile(`(?im)^#{2,3}\s*changes\b.*$`)
	reAnyHeadLine = regexp.MustCompile(`(?m)^#{1,3}\s`)
	reListLine    = regexp.MustCompile(`(?m)^\s*([-*+]|\d+[.)])\s+\S`)
)

// planSections is the text of a plan's Goal, Scope and Facts sections.
func planSections(plan string) string {
	var b strings.Builder
	for _, loc := range reSecHead.FindAllStringIndex(plan, -1) {
		rest := plan[loc[1]:]
		if m := reAnyHeadLine.FindStringIndex(rest); m != nil {
			rest = rest[:m[0]]
		}
		b.WriteString(rest + "\n")
	}
	return b.String()
}

// changesCount is how many list lines the plan's Changes section has.
func changesCount(plan string) int {
	loc := reChangesHead.FindStringIndex(plan)
	if loc == nil {
		return 0
	}
	rest := plan[loc[1]:]
	if m := reAnyHeadLine.FindStringIndex(rest); m != nil {
		rest = rest[:m[0]]
	}
	return len(reListLine.FindAllString(rest, -1))
}

// bigPlanFiles is how many changes make a plan big enough for a list.
const bigPlanFiles = 8

// wantChecklist reports whether a plan gets a checklist (path A), and the
// shapes it is drafted for: the setting is on, the main agent, no "no
// checklist" in the words, and a strong shape in the words (a goal's text
// among them) or the plan, or a plan of 8 changes or more. /build and /goal
// alone are no reason: a small goal keeps its own criteria only.
func wantChecklist(env *Env, plan string) ([]checklist.Shape, bool) {
	if !env.Checklist || env.Owner != "" || env.Sub != "" {
		return nil, false
	}
	words := userWords(env)
	if checklist.Off(words) {
		return nil, false
	}
	shapes := checklist.MergeShapes(env.State.Shapes(), checklist.Classify(words))
	shapes = checklist.MergeShapes(shapes, checklist.ClassifyPlan(planSections(plan)))
	if !checklist.Strong(shapes) && changesCount(plan) < bigPlanFiles {
		return nil, false
	}
	if !checklist.Strong(shapes) {
		shapes = checklist.MergeShapes(shapes, []checklist.Shape{{Name: "build", Strong: true}})
	}
	return shapes, true
}

func userWords(env *Env) string {
	var w string
	if env.UserWords != nil {
		w = strings.Join(env.UserWords(), "\n")
	}
	return ChecklistWords(env.State, w)
}

// ChecklistWords are the words a checklist is made from: the user's, and
// under an active goal the goal's own text in place of the automatic
// turn's "(the goal continues)".
func ChecklistWords(s *State, words string) string {
	if g := s.GoalSnapshot(); g != nil && (g.Status == "active" || g.Status == "agreeing") {
		words = strings.TrimSpace(g.Text + "\n" + strings.ReplaceAll(words, "(the goal continues)", ""))
	}
	return words
}

func (s *State) draft(rel string) *clDraft {
	if s.cl.drafts == nil {
		s.cl.drafts = map[string]*clDraft{}
	}
	if s.cl.drafts[rel] == nil {
		s.cl.drafts[rel] = &clDraft{}
	}
	return s.cl.drafts[rel]
}

// DraftPending reports a draft request given for a plan that no list locked
// since: a model that starts changing things instead gets Kyro's list.
func (s *State) DraftPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, d := range s.cl.drafts {
		if d.calls > 0 {
			return true
		}
	}
	return false
}

// NoteSeen records that the user answered "Change it" on a plan's box:
// from then on their changes to its list stand.
func (s *State) NoteSeen(rel string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if d := s.cl.drafts[rel]; d != nil && d.shown != nil {
		d.seen = true
	}
}

// criticLimit is the wall time both critic rounds may take together.
var criticLimit = 3 * time.Minute

// checklistStep is path A at approve_plan: the draft request (M1), one
// retry (M2), Kyro's own list on the third call, the merge, and the critic.
// It returns the list the user sees with the plan, or the result to give
// the model instead (the draft request, the retry, or the self-review).
func checklistStep(ctx context.Context, env *Env, rel, plan string, shapes []checklist.Shape) (*checklist.List, *Result) {
	s := env.State
	s.mu.Lock()
	if l := s.cl.list; l != nil && l.Plan == rel {
		v := s.viewLocked(true)
		s.mu.Unlock()
		v.Notes = appendNew(v.Notes, "The checklist stays as locked; changes go through a proposal.")
		return v, nil
	}
	d := s.draft(rel)
	d.calls++
	d.shapes = shapes
	seen, prev := d.seen, d.shown.Clone()
	s.mu.Unlock()
	words := userWords(env)
	web := webOn(env)
	floor := checklist.Floor(checklist.FloorIn{Shapes: shapes, Text: planSections(plan), Words: words, WebOn: web})
	floor.Plan = rel
	parsed := checklist.Parse(plan)
	why := parsed.Bad()
	if why == "" && web {
		why = researchMissing(s, parsed, floor)
	}
	s.mu.Lock()
	d.floor = floor
	askDraft := !parsed.Heading && !d.m1 && !seen
	retry := !askDraft && why != "" && !d.m2 && !seen
	d.m1, d.m2 = d.m1 || askDraft, d.m2 || retry
	s.mu.Unlock()
	if askDraft {
		return nil, &Result{Content: draftRequest(rel, shapes, floor, web), Display: "checklist draft asked", IsError: true}
	}
	if retry {
		return nil, &Result{Content: "[Kyro] Kyro could not use the checklist: " + why + ". Fix it in the plan's ## Checklist section and call approve_plan again; next time Kyro uses its own list.", Display: "checklist draft retried", IsError: true}
	}
	l := checklist.Merge(checklist.MergeIn{Draft: parsed, Floor: floor, Seen: seen, Prev: prev, Words: words,
		Fetched:   func(u string) bool { s.mu.Lock(); defer s.mu.Unlock(); return s.fetchedLocked(u) },
		LooksOnly: func(c string) bool { return inspectOnly(c, false, nil) }})
	l.Plan, l.Shapes = rel, checklist.ShapeNames(shapes)
	if !web {
		l.WebOff()
	}
	if !seen {
		s.mu.Lock()
		extra, notes := slices.Clone(d.extra), slices.Clone(d.notes)
		s.mu.Unlock()
		for _, it := range extra {
			if l.Find(it.ID) == nil {
				l.Items = append(l.Items, it)
			}
		}
		for _, n := range notes {
			l.Notes = appendNew(l.Notes, n)
		}
		if res := runCritic(ctx, env, d, rel, plan, words, l); res != nil {
			return nil, res
		}
	}
	s.mu.Lock()
	l.Reviewed = d.reviewed
	d.shown = l.Clone()
	s.mu.Unlock()
	return l, nil
}

// researchMissing names the find-out items whose page no draft line shows
// read ("" when none is missing).
func researchMissing(s *State, p *checklist.Parsed, floor *checklist.List) string {
	var missing []string
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, f := range floor.Items {
		if f.From != "find" {
			continue
		}
		read := false
		for _, it := range p.Items {
			if strings.EqualFold(it.ID, f.ID) {
				for _, u := range it.Sources {
					read = read || s.fetchedLocked(u)
				}
			}
		}
		if !read {
			missing = append(missing, f.ID)
		}
	}
	if len(missing) == 0 {
		return ""
	}
	return "no page read for " + strings.Join(missing, ", ") + " (web_search, then web_fetch the best official page, and put its address on the item's line)"
}

// draftRequest is M1.
func draftRequest(rel string, shapes []checklist.Shape, floor *checklist.List, web bool) string {
	var b strings.Builder
	fmt.Fprintf(&b, "[Kyro] Before the user sees this plan, add a ## Checklist section to %s: what must be true when the work is done, so nothing is missed. This is %s. Start from Kyro's list below: keep each line that applies, fit its words to this project and add how it is proven; mark a line that does not apply \"- ID [left out] why\"; add a line for each thing the user asked for (asked) and anything else this work needs (needed).\n", rel, checklist.ShapeWord(shapes))
	b.WriteString("One item per line: - ID [must|nice, asked|needed, proof] outcome\n")
	b.WriteString("proof: cmd (a command in backticks that exits 0 only when it holds; anything longer than a short command is a script under .kyro/checks/; one script may prove several items; at most 12 different commands), run (a command that passes in verify, or pictures taken after acting), shot (whole-page pictures), code (a file and line you write; keep notes in one file such as FIX-NOTES.md), user (only the user can check it). before: proven before the first change.\n")
	b.WriteString("About 30 must items at most; the rest are nice.\n")
	var finds []string
	for _, it := range floor.Items {
		if it.From == "find" {
			finds = append(finds, it.ID+": "+it.Text)
		}
	}
	if len(finds) > 0 {
		if web {
			b.WriteString("Find out first (at most 2 searches and 3 page reads each), with web_search and then web_fetch of the best official page yourself (a page a helper read is no source), and put the page's address on the item's line: " + strings.Join(finds, "; ") + "\n")
		} else {
			b.WriteString("Web search is off here: keep these as find-out items: " + strings.Join(finds, "; ") + "\n")
		}
	}
	var assumed []string
	for _, n := range floor.Notes {
		if strings.HasPrefix(n, "Assumed: ") {
			assumed = append(assumed, strings.TrimPrefix(n, "Assumed: "))
		}
	}
	if len(assumed) > 0 {
		b.WriteString("Assumed unless the user says otherwise: " + strings.Join(assumed, "; ") + "\n")
	}
	b.WriteString("Kyro's list:\n")
	for _, it := range floor.Items {
		if it.From == "find" {
			continue
		}
		tier := "must"
		if !it.Must {
			tier = "nice"
		}
		line := fmt.Sprintf("- %s [%s, needed, %s", it.ID, tier, it.Proof)
		for _, f := range it.Flags {
			line += ", " + f
		}
		b.WriteString(line + "] " + it.Text + "\n")
	}
	b.WriteString("Then call approve_plan again.")
	return b.String()
}

// runCritic has the list checked for what is missing before the user sees
// it: one completion on the helper model, at most two rounds (the second
// only when the first added a must item), each list reviewed once, both
// within criticLimit. With no helper the model checks its own list, once.
func runCritic(ctx context.Context, env *Env, d *clDraft, rel, plan, words string, l *checklist.List) *Result {
	s := env.State
	sum := l.ComputeSum()
	s.mu.Lock()
	rounds, last, self := d.rounds, d.criticSum, d.self
	s.mu.Unlock()
	if rounds >= 2 || sum == last {
		return nil
	}
	if env.Complete == nil {
		if self {
			return nil
		}
		s.mu.Lock()
		d.self, d.rounds, d.criticSum, d.reviewed = true, 2, sum, "the model itself (no helper could start)"
		s.mu.Unlock()
		return &Result{Content: checklist.SelfReview(rel), Display: "checklist checked by the model itself", IsError: true}
	}
	cctx, cancel := context.WithTimeout(ctx, criticLimit)
	defer cancel()
	for rounds < 2 {
		rounds++
		reply, err := env.Complete(cctx, checklist.CriticRole, checklist.CriticTask(words, plan, l))
		s.mu.Lock()
		d.rounds = rounds
		s.mu.Unlock()
		if err != nil {
			why := "the reviewer could not run (" + clCut(err.Error(), 80) + ")"
			if cctx.Err() != nil {
				why = "the reviewer was stopped after " + Took(criticLimit)
			}
			s.mu.Lock()
			d.notes = appendNew(d.notes, "Not checked further: "+why+".")
			d.reviewed, d.criticSum = orStr(d.reviewed, "nobody: "+why), l.ComputeSum()
			s.mu.Unlock()
			l.Notes = appendNew(l.Notes, "Not checked further: "+why+".")
			return nil
		}
		before := len(l.Items)
		r := checklist.ApplyCritic(l, reply)
		s.mu.Lock()
		d.extra = append(d.extra, l.Items[before:]...)
		for _, n := range l.Notes {
			if strings.HasPrefix(n, "Reviewer") {
				d.notes = appendNew(d.notes, n)
			}
		}
		if !r.Readable {
			d.notes = appendNew(d.notes, "The reviewer's reply could not be read.")
			l.Notes = appendNew(l.Notes, "The reviewer's reply could not be read.")
		}
		d.reviewed, d.criticSum = "a fresh reviewer", l.ComputeSum()
		s.mu.Unlock()
		if r.AddedMust == 0 {
			break
		}
	}
	return nil
}
