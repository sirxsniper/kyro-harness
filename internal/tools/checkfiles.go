package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// A check longer than a simple command is a script under .kyro/checks/,
// written with the plan and run by its line under Checks: readable, free of
// nested quoting, and the same on every verify. Once the plan is approved,
// the scripts its checks run are part of what was agreed: they are locked,
// so a check is never quietly weakened by editing its script.

// ChecksDir holds a project's check scripts.
const ChecksDir = ".kyro/checks"

// IsCheckFile reports whether path is a check script.
func IsCheckFile(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return false
	}
	return strings.HasPrefix(filepath.ToSlash(rel), ChecksDir+"/")
}

var reCheckFile = regexp.MustCompile(`\.kyro/checks/[^\s'"|;&<>()]+`)

// checkFilesIn lists the check scripts a list of check commands runs.
func checkFilesIn(checks []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range checks {
		for _, p := range reCheckFile.FindAllString(c, -1) {
			if !seen[p] {
				seen[p] = true
				out = append(out, p)
			}
		}
	}
	sort.Strings(out)
	return out
}

func checkSum(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// lockCheckFiles records the scripts the workflow's checks run as they are
// now, as agreed (s.mu held).
func (s *State) lockCheckFilesLocked(root string) {
	if s.Workflow == nil {
		return
	}
	s.Workflow.CheckFiles = map[string]string{}
	for _, p := range checkFilesIn(s.Workflow.Checks) {
		// A script the plan only names is written by the builder in build:
		// it is locked once the build ends (lockNewCheckFilesLocked).
		if sum := checkSum(filepath.Join(root, p)); sum != "missing" {
			s.Workflow.CheckFiles[p] = sum
		}
	}
}

// lockNewCheckFilesLocked locks the scripts the checks run that were not
// there when the plan was approved and are there now: the builder wrote
// them in build (or in a fix), and from review on they stay as written
// (s.mu held).
func (s *State) lockNewCheckFilesLocked(root string) {
	if s.Workflow == nil {
		return
	}
	if s.Workflow.CheckFiles == nil {
		s.Workflow.CheckFiles = map[string]string{}
	}
	for _, p := range checkFilesIn(s.Workflow.Checks) {
		if _, ok := s.Workflow.CheckFiles[p]; ok {
			continue
		}
		if sum := checkSum(filepath.Join(root, p)); sum != "missing" {
			s.Workflow.CheckFiles[p] = sum
		}
	}
}

// LockCheckFiles is lockCheckFilesLocked for a caller without the lock.
func (s *State) LockCheckFiles(root string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.lockCheckFilesLocked(root)
}

// changedCheckFiles lists the locked check scripts that no longer are as
// they were agreed.
func changedCheckFiles(root string, wf *Workflow) []string {
	var out []string
	for p, sum := range wf.CheckFiles {
		if checkSum(filepath.Join(root, p)) != sum {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out
}

// checkStem is a check script's path without its extension and without
// the "-N" that a corrected copy of a script ends with (nextCheckName), and
// that N: 0 when it has none.
func checkStem(rel string) (stem, ext string, n int) {
	ext = filepath.Ext(rel)
	stem = strings.TrimSuffix(rel, ext)
	if i := strings.LastIndex(stem, "-"); i > 0 {
		if v, err := strconv.Atoi(stem[i+1:]); err == nil {
			return stem[:i], ext, v
		}
	}
	return stem, ext, 0
}

// correctedOf finds the check script a check runs a corrected copy of
// (greeting-2.sh of greeting.sh), among the scripts the checks in now run,
// and the check that runs that script; "" when it runs none.
func correctedOf(check string, now []string) (script, of string) {
	for _, p := range checkFilesIn([]string{check}) {
		stem, ext, n := checkStem(p)
		if n < 2 {
			continue
		}
		for _, c := range now {
			for _, q := range checkFilesIn([]string{c}) {
				if s, e, m := checkStem(q); s == stem && e == ext && m < n {
					return q, c
				}
			}
		}
	}
	return "", ""
}

// UnusedCheckFiles lists the corrected checks a step agent wrote between
// from and to, which only the user can switch to: the files under
// .kyro/checks/ named as a corrected copy of a script the workflow's checks
// run (greeting-2.sh for greeting.sh) that no check runs yet. What the
// checks write as they run (a __pycache__ folder, a data file) is not one.
func UnusedCheckFiles(root string, wf *Workflow, from, to time.Time) []string {
	named := map[string]bool{}
	stems := map[string]bool{}
	for _, p := range checkFilesIn(append(append([]string(nil), wf.Checks...), wf.StartChecks...)) {
		named[p] = true
		stem, ext, _ := checkStem(p)
		stems[stem+ext] = true
	}
	top := filepath.Join(root, ChecksDir)
	var out []string
	filepath.WalkDir(top, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != top && SkipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if stem, ext, n := checkStem(rel); named[rel] || n < 2 || !stems[stem+ext] {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.ModTime().Before(from) || info.ModTime().After(to) {
			return nil
		}
		out = append(out, rel)
		return nil
	})
	return out
}

// lockedCheckFile says whether a check script may not be changed now: the
// plan is approved and the script is locked as agreed, because it was there
// at approval or the builder wrote it in build. A script the checks name
// that is not written yet is the builder's to write. A script an item of
// the active locked checklist runs is locked too (lockedByChecklist).
func lockedCheckFile(env *Env, path string) bool {
	if !IsCheckFile(env.Root, path) {
		return false
	}
	if lockedByChecklist(env, path) {
		return true
	}
	s := env.State
	s.mu.Lock()
	defer s.mu.Unlock()
	wf := s.Workflow
	if wf == nil || wf.Phase == "done" {
		return false
	}
	_, ok := wf.CheckFiles[filepath.ToSlash(Rel(env.Root, path))]
	return ok
}

// lockedByChecklist reports a check script an item of the active locked
// checklist runs, held as it was at the lock or at its first pass.
func lockedByChecklist(env *Env, path string) bool {
	return IsCheckFile(env.Root, path) && env.State.checklistScript(Rel(env.Root, path))
}

// reCheckItem is one check under a plan's Checks heading: a list item whose
// first code span is the command, and what it proves after it.
var reCheckItem = regexp.MustCompile("^\\s*(?:[-*+]|\\d+[.)])\\s+`([^`]+)`\\s*(?:[—–:-]+\\s*)?(.*)$")

// planCheck is one check a plan lists: the command and what it proves.
type planCheck struct{ cmd, label string }

// checksHeading reports whether a line is a plan's Checks heading: ## or
// ### with text that starts with "checks" ("## Checks (run on every
// verify)" is one).
func checksHeading(t string) bool {
	level := len(t) - len(strings.TrimLeft(t, "#"))
	if level != 2 && level != 3 || !strings.HasPrefix(t[level:], " ") {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(t[level:])), "checks")
}

// planCheckSection reads a plan's Checks section: whether it has one, and
// the checks it lists. The section runs from its heading to the next line
// that starts with # (outside a code block). In each item the first code
// span is the command, so code in what it proves is never taken for part
// of it.
func planCheckSection(plan string) (heading bool, items []planCheck) {
	in, fence := false, ""
	for _, l := range strings.Split(plan, "\n") {
		t := strings.TrimSpace(l)
		if fence != "" {
			if strings.HasPrefix(t, fence) {
				fence = ""
			}
			continue
		}
		if strings.HasPrefix(t, "```") || strings.HasPrefix(t, "~~~") {
			fence = t[:3]
			continue
		}
		if strings.HasPrefix(t, "#") {
			in = checksHeading(t)
			heading = heading || in
			continue
		}
		if !in {
			continue
		}
		if m := reCheckItem.FindStringSubmatch(l); m != nil {
			if cmd := strings.TrimSpace(m[1]); cmd != "" {
				items = append(items, planCheck{cmd: cmd, label: strings.TrimSpace(strings.Trim(m[2], "*_ "))})
			}
		}
	}
	return heading, items
}

// planCheckItems are the checks a plan lists under its Checks heading.
func planCheckItems(plan string) []planCheck {
	_, items := planCheckSection(plan)
	return items
}

// planChecks reads the commands a plan lists under its Checks heading.
func planChecks(plan string) []string {
	var out []string
	for _, c := range planCheckItems(plan) {
		out = append(out, c.cmd)
	}
	return out
}

// planCheckLabels reads what each check under a plan's Checks heading
// proves, written after it: "- `sh .kyro/checks/x.sh`: no filler words".
func planCheckLabels(plan string) map[string]string {
	out := map[string]string{}
	for _, c := range planCheckItems(plan) {
		if c.label != "" {
			out[c.cmd] = c.label
		}
	}
	return out
}

// noCheckLine refuses a plan whose Checks section Kyro cannot read.
const noCheckLine = "The plan's Checks section has no line Kyro can read as a command: write each check under ## Checks as - `command`: what it proves."

// unreadableChecks reports a plan with a Checks heading but no check under
// it that Kyro can read.
func unreadableChecks(plan string) bool {
	heading, items := planCheckSection(plan)
	return heading && len(items) == 0
}

// withPlanChecks is the list every verify runs once a plan is approved: the
// checks given at the start, then the plan's, each once.
func withPlanChecks(start, plan []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range append(append([]string(nil), start...), plan...) {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// notInPlan lists the checks given at the start that the plan does not list.
func notInPlan(start, plan []string) []string {
	var out []string
	for _, c := range start {
		if !slices.Contains(plan, c) {
			out = append(out, c)
		}
	}
	return out
}

// startChecksNote tells the user, with the plan to approve, which checks
// given at the start run as well, though the plan does not list them.
func startChecksNote(note string, start, plan []string) string {
	extra := notInPlan(start, plan)
	if len(extra) == 0 {
		return note
	}
	line := "Also run on every verify (given at start): `" + strings.Join(extra, "`, `") + "`."
	if note == "" {
		return line
	}
	return note + "\n" + line
}

// goalHeldLocked are the criteria of the goal whose own workflow runs,
// which a plan approved again cannot drop: only an approved change of the
// checks does (s.mu held).
func (s *State) goalHeldLocked() []string {
	g := s.Goal
	if g.Over() || !GoalOwns(g, s.Workflow) {
		return nil
	}
	var out []string
	for _, c := range g.Criteria {
		out = append(out, c.Check)
	}
	return out
}

// heldChecks are the checks the running workflow keeps whatever its plan
// lists: those given at its start, and its goal's criteria.
func (s *State) heldChecks() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Workflow == nil {
		return nil
	}
	return withPlanChecks(s.Workflow.StartChecks, append(s.goalHeldLocked(), s.checklistHeldLocked()...))
}

// adoptPlanChecksLocked makes an approved plan's checks the workflow's, beside
// those given at the start and the criteria of its goal, and locks the
// scripts they run as they are now (s.mu held): when the workflow starts,
// and when a later approval changes the list; a plan approved again with
// the same checks keeps the scripts as they were agreed. It reports whether
// the list changed.
func (s *State) adoptPlanChecksLocked(root, plan string) bool {
	items := planCheckItems(plan)
	var cmds []string
	labels := map[string]string{}
	for _, c := range items {
		cmds = append(cmds, c.cmd)
		if c.label != "" {
			labels[c.cmd] = c.label
		}
	}
	if s.Workflow.Replaced && slices.Equal(cmds, s.Workflow.ReplacedPlan) {
		// The plan approved again as it was when the user replaced its
		// checks: the list they approved stays.
		return false
	}
	if s.Workflow.Replaced && sameChecks(withPlanChecks(s.Workflow.StartChecks, cmds), s.Workflow.Checks) {
		// The plan brought into line with the list the user approved: it
		// is the same agreement, so that list stays the whole list.
		s.Workflow.ReplacedPlan = cmds
		s.Workflow.CheckLabels = labels
		if s.Workflow.CheckFiles == nil {
			s.lockCheckFilesLocked(root)
		}
		return false
	}
	s.Workflow.Replaced, s.Workflow.ReplacedPlan = false, nil
	next := withPlanChecks(s.Workflow.StartChecks, cmds)
	for _, c := range append(s.goalHeldLocked(), s.checklistHeldLocked()...) {
		if !slices.Contains(next, c) {
			next = append(next, c)
		}
	}
	changed := !slices.Equal(next, s.Workflow.Checks)
	s.Workflow.Checks = next
	s.Workflow.CheckLabels = labels
	if changed || s.Workflow.CheckFiles == nil {
		s.lockCheckFilesLocked(root)
	}
	return changed
}

// sameChecks reports whether two lists hold the same commands, in any order.
func sameChecks(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(x, y)
}

// checkLine is how verify names a check: what it proves first, when the plan
// says, then the command.
func checkLine(wf *Workflow, c string) string {
	if wf != nil {
		if l := wf.CheckLabels[c]; l != "" {
			return shortLabel(l, 70) + " — " + c
		}
	}
	return c
}

// shortLabel keeps a check's description to a line: up to max runes, cut at
// a word, without a trailing full stop.
func shortLabel(s string, max int) string {
	s = strings.TrimRight(strings.TrimSpace(s), ".")
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexByte(cut, ' '); i > max/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:—-") + "…"
}
