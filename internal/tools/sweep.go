package tools

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// scratchKeep is how long scratch is kept after its last change. Two
// sessions in one project share its scratch: what a live session works in
// changes within three days, and the entries it reuses unchanged are kept
// whatever their age (see SweepScratch).
const scratchKeep = 3 * 24 * time.Hour

// profileKeep is how long a headless browser's throwaway profile is kept
// after its last change: far longer than a browser stays open unused.
const profileKeep = 12 * time.Hour

// sweepWalkLimit bounds the walk through one scratch entry. An entry with
// more than this is kept: its newest file is not known.
const sweepWalkLimit = 10000

// sweptFiles are the patterns of Kyro's own temporary files in tmpDir:
// saved output, job logs, screenshots, fetched pages and workflow patches.
var sweptFiles = []string{"output-*.txt", "job-*.log", "shot-*.png", "web-*.md", "workflow-change-*.patch"}

// SweepScratch removes old scratch, once at start: each entry of the
// scratch folder in which nothing changed for three days, Kyro's own
// temporary files in tmpDir as old, and browser profiles left there. Links
// are removed, never followed, and anything that cannot be read is kept.
//
// Two entries stay however old they are, as both are reused unchanged and
// so keep the time of the session that made them: the askpass program,
// which commands of other sessions in the project may be running with, and
// try_checks' copy of the last commit, reused while HEAD stays where it is,
// which another session's checks may be running in. There is one of each
// per project, and the copy is made afresh once HEAD moves. The log of a
// job an earlier Kyro Code left running (SetLeftFile) stays too.
func SweepScratch(tmpDir string) { sweepScratch(tmpDir, time.Now(), sweepWalkLimit) }

// sweepKept are the scratch entries the sweep leaves.
var sweepKept = map[string]bool{askpassName: true, HeadCopyName: true}

func sweepScratch(tmpDir string, now time.Time, limit int) {
	if tmpDir == "" { // never the system's own temporary folder
		return
	}
	before := now.Add(-scratchKeep)
	scratch := ScratchPath(tmpDir)
	if entries, err := os.ReadDir(scratch); err == nil {
		for _, e := range entries {
			if sweepKept[e.Name()] {
				continue
			}
			p := filepath.Join(scratch, e.Name())
			if newest, ok := newestChange(p, limit); ok && newest.Before(before) {
				os.RemoveAll(p)
			}
		}
	}
	entries, err := os.ReadDir(tmpDir)
	if err != nil {
		return
	}
	kept, known := leftLogs() // the logs of jobs an earlier Kyro Code left running
	for _, e := range entries {
		if e.IsDir() {
			// A headless browser's profile goes when the browser does; one
			// still here is from a Kyro that was ended by force.
			p := filepath.Join(tmpDir, e.Name())
			if ok, _ := filepath.Match("browser-*", e.Name()); ok {
				if newest, ok := newestChange(p, limit); ok && newest.Before(now.Add(-profileKeep)) {
					os.RemoveAll(p)
				}
			}
			continue
		}
		if !sweptName(e.Name()) || kept[filepath.Clean(filepath.Join(tmpDir, e.Name()))] {
			continue
		}
		if !known && strings.HasPrefix(e.Name(), "job-") {
			continue // a left file could not be read: its jobs' logs are kept
		}
		if fi, err := e.Info(); err == nil && fi.ModTime().Before(before) {
			os.Remove(filepath.Join(tmpDir, e.Name()))
		}
	}
}

func sweptName(name string) bool {
	for _, pat := range sweptFiles {
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
	}
	return false
}

var errWalkLimit = errors.New("too many entries")

// newestChange is the latest change time of p and everything under it, by
// lstat: a link counts by itself and is not followed. ok is false when the
// walk failed anywhere or met more than limit entries.
func newestChange(p string, limit int) (newest time.Time, ok bool) {
	n := 0
	err := filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if n++; n > limit {
			return errWalkLimit
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		if t := fi.ModTime(); t.After(newest) {
			newest = t
		}
		return nil
	})
	return newest, err == nil
}
