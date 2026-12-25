package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// A subagent's report is its own word on its work. Kyro keeps what it saw
// the subagent's calls do (the project files they changed, the writes and
// commands that were refused) and adds it to the report, so the main
// agent never passes on a change that was not made: a builder told the
// checks were locked once reported them "extended" all the same.

// subWork is what a subagent's calls did, as Kyro saw them.
type subWork struct {
	mu      sync.Mutex
	changed []string               // project files a call changed, in the order first changed
	tried   map[string]*triedWrite // project files a write of did not change, by path
	order   []string               // tried's paths, in the order first refused
	cmds    []string               // commands refused before they ran, with why
}

// triedWrite is a file the subagent's writes of did not change.
type triedWrite struct {
	n    int    // writes of it that did not work
	why  string // what the last one was told
	sum  string // the file's content when the first did not work
	done bool   // a later write of it worked
}

// noteRefused records a call Kyro refused before it ran.
func (a *Agent) noteRefused(name string, args map[string]any, result string) {
	switch a.fileTool(name) {
	case "write_file", "edit":
		a.noteWrite(args, false, result)
	case "run_shell_command":
		if c := strings.TrimSpace(fmt.Sprint(args["command"])); c != "" && args["command"] != nil {
			a.did.mu.Lock()
			a.did.cmds = append(a.did.cmds, fmt.Sprintf("`%s` (%s)", firstLine(c, 80), firstSentence(result)))
			a.did.mu.Unlock()
		}
	}
}

// noteRan records a call that ran: a write, whether it changed its file.
func (a *Agent) noteRan(name string, args map[string]any, res tools.Result, raw string) {
	switch a.fileTool(name) {
	case "write_file", "edit":
		a.noteWrite(args, !res.IsError, raw)
	}
}

// noteWrite records a write of a project file, done or not, with what it
// was told when it was not.
func (a *Agent) noteWrite(args map[string]any, done bool, result string) {
	rel := a.filePathOf(args)
	if rel == "" || filepath.IsAbs(filepath.FromSlash(rel)) || a.env.Remote.Get() != nil {
		return // no file, one outside the project, or one on a host
	}
	w := &a.did
	w.mu.Lock()
	defer w.mu.Unlock()
	t := w.tried[rel]
	if done {
		if t != nil {
			t.done = true
		}
		if !slices.Contains(w.changed, rel) {
			w.changed = append(w.changed, rel)
		}
		return
	}
	if t == nil {
		if w.tried == nil {
			w.tried = map[string]*triedWrite{}
		}
		t = &triedWrite{sum: fileSum(tools.Resolve(a.cfg.Root, rel))}
		w.tried[rel] = t
		w.order = append(w.order, rel)
	}
	t.n++
	t.why = strings.TrimPrefix(strings.TrimPrefix(firstSentence(result), rel+": "), rel+" ")
}

// workNote is Kyro's record of a subagent's calls, for the end of its
// report: the files they changed, the writes and commands refused, and the
// files the report names that are as they were, every write of them
// refused ("" when its calls changed and were refused nothing).
func (a *Agent) workNote(report string) string {
	w := &a.did
	w.mu.Lock()
	defer w.mu.Unlock()
	var parts, untouched []string
	if n := len(w.changed); n > 0 {
		parts = append(parts, "It changed "+andList(cutList(w.changed, 15)))
	}
	var refused []string
	for _, rel := range w.order {
		t := w.tried[rel]
		if t.done {
			continue
		}
		times := ""
		if t.n > 1 {
			times = fmt.Sprintf(", %d times", t.n)
		}
		refused = append(refused, fmt.Sprintf("%s%s (%s)", rel, times, t.why))
		if !slices.Contains(w.changed, rel) && fileSum(tools.Resolve(a.cfg.Root, rel)) == t.sum && mentions(report, rel) {
			untouched = append(untouched, rel)
		}
	}
	if len(refused) > 0 {
		parts = append(parts, "Writes that changed nothing: "+strings.Join(cutList(refused, 8), "; "))
	}
	if len(w.cmds) > 0 {
		parts = append(parts, "Commands refused, never run: "+strings.Join(cutList(w.cmds, 5), "; "))
	}
	if len(parts) == 0 {
		return ""
	}
	note := "[Kyro] What Kyro saw its calls do, beside its words. " + strings.Join(parts, ". ") + "."
	switch len(untouched) {
	case 0:
	case 1:
		note += fmt.Sprintf(" The report speaks of %s, but it is as it was: no write of it went through. Do not pass on what the report says was done to it; say it was not done.", untouched[0])
	default:
		note += fmt.Sprintf(" The report speaks of %s, but each is as it was: no write of them went through. Do not pass on what the report says was done to them; say it was not done.", andList(untouched))
	}
	return note
}

// andList joins items as a sentence lists them: "a", "a and b", "a, b
// and c".
func andList(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

// cutList is at most n of items, with how many more there are.
func cutList(items []string, n int) []string {
	if len(items) <= n {
		return items
	}
	return append(append([]string(nil), items[:n]...), fmt.Sprintf("%d more", len(items)-n))
}

// firstSentence is the first sentence of a result, on one line and cut to
// about 160 characters.
func firstSentence(s string) string {
	s = firstLine(s, 160)
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i]
	}
	return strings.TrimSuffix(s, ".")
}

// fileSum stands for a file's content ("missing" when it is not there).
func fileSum(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "missing"
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// mentions reports whether text names the file rel, by its path or its
// name, as a word of its own ("index.php" is not in "01-index.php").
func mentions(text, rel string) bool {
	part := func(b byte) bool {
		return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '-' || b == '_'
	}
	for _, name := range []string{rel, filepath.Base(filepath.FromSlash(rel))} {
		for i := 0; ; {
			j := strings.Index(text[i:], name)
			if j < 0 {
				break
			}
			at, end := i+j, i+j+len(name)
			if (at == 0 || !part(text[at-1]) && text[at-1] != '.') && (end == len(text) || !part(text[end])) {
				return true
			}
			i = at + 1
		}
	}
	return false
}
