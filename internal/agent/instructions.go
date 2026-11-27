package agent

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Instruction files: the project's own (KYRO.md and AGENTS.md),
// those of the folders above it up to the top of its repository (a project
// inside a larger repository follows the repository's rules too), and those
// of folders inside it, given to the model when its work first reaches one.
// An edited instruction file is read again at the next message.

// notesNames are the instruction files a folder may have, the first found used.
var notesNames = []string{"KYRO.md", "AGENTS.md"}

const notesMax = 40000

// folderNotes reads a folder's instruction file: its name and text.
func folderNotes(dir string) (string, string) {
	for _, n := range notesNames {
		if b, err := os.ReadFile(filepath.Join(dir, n)); err == nil {
			t := StripNoteComments(string(b))
			if t == "" {
				continue
			}
			if len(t) > notesMax {
				t = t[:notesMax] + "\n[cut]"
			}
			return n, t
		}
	}
	return "", ""
}

// repoTop is the top folder of the repository root is in, or "" outside one.
func repoTop(root string) string {
	for d := filepath.Clean(root); ; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		up := filepath.Dir(d)
		if up == d {
			return ""
		}
		d = up
	}
}

// parentDirs are the folders from the repository's top down to the one
// just above root; none when root is the top or not in a repository.
func parentDirs(root string) []string {
	top := repoTop(root)
	root = filepath.Clean(root)
	if top == "" || top == root {
		return nil
	}
	var dirs []string
	for d := filepath.Dir(root); ; d = filepath.Dir(d) {
		dirs = append([]string{d}, dirs...)
		if d == top || d == filepath.Dir(d) {
			break
		}
	}
	return dirs
}

// ParentNotes is the instruction files of the folders above root, up to
// the top of its repository, outermost first, as one text for the prompt.
func ParentNotes(root string) string {
	var b strings.Builder
	for _, d := range parentDirs(root) {
		name, text := folderNotes(d)
		if text == "" {
			continue
		}
		rel, _ := filepath.Rel(root, filepath.Join(d, name))
		fmt.Fprintf(&b, "## From %s (a folder above this project)\n%s\n\n", filepath.ToSlash(rel), text)
	}
	return strings.TrimSpace(b.String())
}

// InstructionFiles is every path whose change should reload the
// instructions: the project's, its parents', and the user's own.
func InstructionFiles(root, userFile string) []string {
	var out []string
	for _, d := range append(parentDirs(root), root) {
		for _, n := range notesNames {
			out = append(out, filepath.Join(d, n))
		}
	}
	if userFile != "" {
		out = append(out, userFile)
	}
	return out
}

// notesWatch remembers when each instruction file last changed.
type notesWatch struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// changed reports whether any of files changed (or appeared, or went)
// since the last look; the first look only remembers.
func (w *notesWatch) changed(files []string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	first := w.seen == nil
	if first {
		w.seen = map[string]time.Time{}
	}
	diff := false
	for _, f := range files {
		var t time.Time
		if st, err := os.Stat(f); err == nil {
			t = st.ModTime()
		}
		if old, ok := w.seen[f]; !first && (!ok || !old.Equal(t)) {
			diff = true
		}
		w.seen[f] = t
	}
	return diff
}

// refreshInstructions reads the instructions again when a file changed:
// the model is told what changed at its next step.
func (a *Agent) refreshInstructions() {
	if a.sub != "" || a.cfg.InstructionFiles == nil || a.cfg.Rebuild == nil {
		return
	}
	if !a.notes.changed(a.cfg.InstructionFiles()) {
		return
	}
	sys := a.cfg.Rebuild()
	a.mu.Lock()
	a.setSystemLocked(sys + a.hookSystem)
	if checks, ok := projectChecks(a.cfg.Root, sys); ok {
		a.setChecksLocked(checks)
	}
	a.mu.Unlock()
	a.cfg.Log.Event("instructions_changed", nil)
}

// projectChecks are the checks the project's instruction file lists now,
// when that file is the one sys was built with. A folder that is not
// trusted has its file left out of the prompt, and so of the checks too.
func projectChecks(root, sys string) ([]string, bool) {
	_, notes, _ := ProjectNotes(root, "")
	if notes != "" && !strings.Contains(sys, notes) {
		return nil, false
	}
	return ChecksFromNotes(notes), true
}

// nestedNotes gives the instructions of the folders inside the project
// that a tool call reaches, the first time each is reached in this
// conversation, as a note for the end of the tool's result.
func (a *Agent) nestedNotes(name string, args map[string]any) string {
	if a.sub != "" && a.sub != "builder" {
		return ""
	}
	p, _ := args["file_path"].(string)
	if p == "" {
		p, _ = args["path"].(string)
	}
	if p == "" {
		return ""
	}
	root := filepath.Clean(a.cfg.Root)
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(root, abs)
	}
	abs = filepath.Clean(abs)
	dir := abs
	if st, err := os.Stat(abs); err != nil || !st.IsDir() {
		dir = filepath.Dir(abs)
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return ""
	}
	// The folders from just inside the project down to dir.
	var dirs []string
	for d := dir; d != root && d != filepath.Dir(d); d = filepath.Dir(d) {
		dirs = append([]string{d}, dirs...)
	}
	var b strings.Builder
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.nestedSeen == nil {
		a.nestedSeen = map[string]bool{}
	}
	for _, d := range dirs {
		if a.nestedSeen[d] {
			continue
		}
		a.nestedSeen[d] = true
		n, text := folderNotes(d)
		if text == "" || filepath.Join(d, n) == abs {
			continue // none, or the file being read is that one
		}
		r, _ := filepath.Rel(root, d)
		fmt.Fprintf(&b, "\n\n[Kyro] %s/%s has instructions for work in %s/; follow them there:\n%s", filepath.ToSlash(r), n, filepath.ToSlash(r), text)
	}
	return b.String()
}
