package tools

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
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
		s.Workflow.CheckFiles[p] = checkSum(filepath.Join(root, p))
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

// lockedCheckFile says whether a check script may not be changed now: the
// plan is approved and one of the workflow's checks runs it.
func lockedCheckFile(env *Env, path string) bool {
	_, wf := env.State.Snapshot()
	if wf == nil || wf.Phase == "plan" || wf.Phase == "done" || !IsCheckFile(env.Root, path) {
		return false
	}
	rel := filepath.ToSlash(Rel(env.Root, path))
	for _, p := range checkFilesIn(wf.Checks) {
		if p == rel {
			return true
		}
	}
	return false
}

var reCheckLabel = regexp.MustCompile("^\\s*[-*]\\s+`([^`]+)`\\s*(?:[—–:-]+\\s*)?(.*)$")

// planCheckLabels reads what each check under a plan's ## Checks heading
// proves, written after it: "- `sh .kyro/checks/x.sh` — no filler words".
func planCheckLabels(plan string) map[string]string {
	out := map[string]string{}
	in := false
	for _, l := range strings.Split(plan, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "## ") {
			in = strings.EqualFold(strings.TrimSpace(t[3:]), "checks")
			continue
		}
		if !in {
			continue
		}
		if m := reCheckLabel.FindStringSubmatch(l); m != nil {
			if label := strings.TrimSpace(strings.Trim(m[2], "*_ ")); label != "" {
				out[strings.TrimSpace(m[1])] = label
			}
		}
	}
	return out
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
