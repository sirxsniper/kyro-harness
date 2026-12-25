package tools

import (
	"context"
	"path/filepath"
	"strings"
	"time"
)

// The final checks only verify, so done needs the files as they were when
// they began. Kyro compares the files' content, not when they changed: a
// file made and deleted again in them, whatever made it (a command, a
// background job, a server), or put back as it was, is no change, and
// neither is the project's data a command wrote (dataFiles) or what the
// checks themselves wrote as they ran, as their last passing run left it.

// finalChanged is what the final checks failed with when files changed in
// them; the files and what changed them follow it.
const finalChanged = "files changed in the final checks, which only verify"

// finalChange says what changed in the running workflow's final checks
// ("" when nothing did): the files whose content now differs from how it
// was as the phase began (finalFiles), each with the call that changed
// it. With nothing changed, a change recorded in the phase was no change,
// and the work is proven as the phase's last passing verify left it.
// Where the content cannot be compared, any change recorded in the phase
// counts.
func finalChange(ctx context.Context, env *Env, wf *Workflow) string {
	s := env.State
	start := wf.PhaseStart["final_checks"]
	now := ""
	if env.Tree != nil && wf.FinalBase != "" {
		now = env.Tree()
	}
	if now == "" {
		if s.ChangedSince(start) {
			return finalChanged
		}
		return ""
	}
	if now != wf.FinalBase {
		passed := ""
		if s.PassedSince(start) {
			passed = s.VerifiedTree()
		}
		files, ok := finalFiles(ctx, env, wf.FinalBase, passed, start)
		switch {
		case !ok:
			return finalChanged
		case len(files) > 0:
			return finalChanged + ": " + strings.Join(files, "; ")
		}
	}
	s.provenSince(start)
	return ""
}

// finalFiles lists the files changed in the final checks, which began at
// start, whose content differs from base (as they began). A file Kyro
// keeps for itself, a picture and the project's data are left out (data
// a call changed as a change of the work, write_file, edit or a command
// that wrote it by name, is not), and so is a file only the phase's
// checks wrote, as they ran, while it is as their last passing run left it
// (passed, "" when none passed). Each is named with what was done to it
// and by what. ok is false when the change cannot be read.
func finalFiles(ctx context.Context, env *Env, base, passed string, start time.Time) (files []string, ok bool) {
	read := ChangesOf(env)
	if read == nil {
		return nil, false
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	from, err := read(c, base)
	if err != nil {
		return nil, false
	}
	var since map[string]bool // changed since the last passing verify
	if passed != "" {
		p, err := read(c, passed)
		if err != nil {
			return nil, false
		}
		since = map[string]bool{}
		for _, f := range patchFiles(p) {
			since[f.path] = true
		}
	}
	changed := patchFiles(from)
	var rels []string
	for _, f := range changed {
		rels = append(rels, f.path)
	}
	s := env.State
	data := s.projectData(env.Root, rels)
	for _, f := range changed {
		abs := filepath.Join(env.Root, filepath.FromSlash(f.path))
		byTool := s.ChangedAfter(abs, start)
		checks := !byTool && since != nil && !since[f.path] && s.checksWroteAfter(abs, start)
		if notWork(env.Root, abs, f.path) || data[f.path] && !byTool || checks {
			continue
		}
		what := "changed"
		switch {
		case f.delta.Made:
			what = "made"
		case f.gone:
			what = "deleted"
		}
		by := "by no call of yours (a background job, a server or an agent)"
		if b := s.ChangedBy(abs); byTool && b != "" {
			by = "last by " + b
		}
		files = append(files, f.path+" ("+what+", "+by+")")
	}
	return files, true
}

// noteCheckWrites notes the files a verify's checks changed as they ran,
// from the files before them (before) to the files now.
func noteCheckWrites(ctx context.Context, env *Env, before string) {
	read := ChangesOf(env)
	if read == nil {
		return
	}
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	patch, err := read(c, before)
	cancel()
	if err != nil {
		return
	}
	s := env.State
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.checksWrote == nil {
		s.checksWrote = map[string]time.Time{}
	}
	t := s.now()
	for _, f := range patchFiles(patch) {
		s.checksWrote[filepath.Join(env.Root, filepath.FromSlash(f.path))] = t
	}
}

// checksWroteAfter reports whether a verify's checks changed the file at
// path after t. The caller does not hold s.mu.
func (s *State) checksWroteAfter(path string, t time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.checksWrote[path].After(t)
}

// finalChecksChanged stops the workflow whose final checks changed files
// (what names them): the model tells the user which, and what changed
// them.
func finalChecksChanged(env *Env, what string) Result {
	return stopFinalChecks(env, what, "Tell the user each file that changed and what changed it, as named above, in a few lines (a file put back as it was before done, or made and deleted again, would have been no change).")
}

// provenSince notes that the files show no change since start, the start
// of the final checks, after a verify passed in them: a change recorded
// since that verify went back or touched the project's data alone, so the
// work is proven as it left it.
func (s *State) provenSince(start time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.unverified && s.kept != nil && !s.kept.testsOK.Before(start) {
		s.backToProofLocked()
	}
}
