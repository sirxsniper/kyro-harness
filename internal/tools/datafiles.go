package tools

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A program's data (the notes a notes app keeps, a poll's votes, a log)
// changes as it runs: its server answers a request, a check posts to it,
// a test resets it. That is the program at work, not a change to it: a
// command that writes the data is no change of the work to prove, and none
// fails the final checks, which only verify. A data file changed with
// write_file or edit is still a change, and so is one a command writes by
// name (printf … > questions.json, cp seed.json poll.json) with something
// in it: only a reset to nothing ([] or {}, emptied, deleted) is not.

// dataExts are the kinds of file a program keeps its data in.
var dataExts = map[string]bool{".json": true, ".jsonl": true, ".ndjson": true, ".csv": true, ".tsv": true,
	".db": true, ".sqlite": true, ".sqlite3": true, ".log": true}

// dataLike reports whether a file (relative to the project, with forward
// slashes) is of a kind that holds data and is no manifest or setting
// (package.json, tsconfig.json, .eslintrc.json, a lock file): what a tool
// reads, never the program as it runs.
func dataLike(rel string) bool {
	name := strings.ToLower(path.Base(rel))
	if !dataExts[path.Ext(name)] || strings.HasPrefix(name, ".") || strings.HasPrefix(strings.ToLower(rel), ".kyro/") {
		return false
	}
	switch name {
	case "package.json", "composer.json", "deno.json", "bower.json", "angular.json", "nx.json", "turbo.json", "lerna.json", "vercel.json", "firebase.json", "app.json":
		return false
	}
	for _, w := range []string{"config", "settings", "manifest", "lock"} {
		if strings.Contains(name, w) {
			return false
		}
	}
	return true
}

// codeExts are the files whose code may name a data file it reads or
// writes.
var codeExts = map[string]bool{".php": true, ".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".tsx": true, ".jsx": true,
	".vue": true, ".svelte": true, ".astro": true, ".html": true, ".htm": true, ".py": true, ".rb": true, ".go": true, ".rs": true,
	".java": true, ".kt": true, ".cs": true, ".swift": true, ".dart": true, ".ex": true, ".exs": true, ".lua": true, ".pl": true,
	".sh": true, ".ps1": true}

// reImport is a line that takes a file into the code itself: an import or
// a require (a bundler builds it in), an embed or an include of its bytes.
var reImport = regexp.MustCompile(`\b(import|require|embed|include_str|include_bytes)\b`)

// The most code files, bytes of them and entries of the project's
// folders dataNames reads, and the longest it reads them: a large project
// read cold would hold up the command that changed its data.
const (
	dataScanFiles   = 2000
	dataScanBytes   = 16 << 20
	dataScanEntries = 20000
	dataScanTime    = 2 * time.Second
)

// dataFiles tells which of the files rels (relative to root, with forward
// slashes) are the project's data: each of a kind that holds data
// (dataLike), named by the project's own code, and imported by none of it
// (an imported one is built into the program, so it is code). The code is
// read once for them all.
func dataFiles(root string, rels []string) map[string]bool {
	data, _ := dataNames(root, dataNamesOf(rels))
	return byName(rels, data)
}

// dataNamesOf are the names of the files rels of a kind that holds data.
func dataNamesOf(rels []string) []string {
	var out []string
	for _, r := range rels {
		if n := path.Base(r); dataLike(r) && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out
}

// byName are the files rels whose name data holds.
func byName(rels []string, data map[string]bool) map[string]bool {
	out := map[string]bool{}
	for _, r := range rels {
		if data[path.Base(r)] {
			out[r] = true
		}
	}
	return out
}

// dataNames tells, for each of the names of data files, whether the
// project's code names it and none of it imports it (dataFiles). whole is
// false when the code was not all read in dataScanTime.
func dataNames(root string, names []string) (data map[string]bool, whole bool) {
	data = map[string]bool{}
	if len(names) == 0 {
		return data, true
	}
	named, imported := map[string]bool{}, map[string]bool{}
	files, read, entries := 0, 0, 0
	until := time.Now().Add(dataScanTime)
	whole = true
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entries++; files >= dataScanFiles || read >= dataScanBytes || entries > dataScanEntries {
			return fs.SkipAll
		}
		if entries%64 == 0 && time.Now().After(until) {
			whole = false
			return fs.SkipAll
		}
		if d.IsDir() {
			if p != root && (SkipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") || notPages[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		if !codeExts[strings.ToLower(filepath.Ext(p))] || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 1<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		files++
		read += len(b)
		for _, n := range names {
			if !bytes.Contains(b, []byte(n)) {
				continue
			}
			named[n] = true
			for _, l := range bytes.Split(b, []byte("\n")) {
				if bytes.Contains(l, []byte(n)) && reImport.Match(l) {
					imported[n] = true
				}
			}
		}
		return nil
	})
	for _, n := range names {
		data[n] = named[n] && !imported[n]
	}
	return data, whole
}

// projectData is dataFiles of the work's files, each name's answer kept
// while no code file changes (codeN) and the turn goes on, so the code is
// read once for it. A change that holds a code file is read afresh, and
// an answer from code not all read in time is not kept.
func (s *State) projectData(root string, rels []string) map[string]bool {
	names := dataNamesOf(rels)
	if len(names) == 0 {
		return nil
	}
	fresh := slices.ContainsFunc(rels, func(r string) bool { return codeExts[strings.ToLower(path.Ext(r))] })
	key := fmt.Sprintf("%s|%d", root, s.codeChanges())
	s.mu.Lock()
	if s.dataKey != key || fresh {
		s.dataMemo, s.dataKey = map[string]bool{}, key
	}
	data := map[string]bool{}
	var ask []string
	for _, n := range names {
		if is, ok := s.dataMemo[n]; ok {
			data[n] = is
		} else {
			ask = append(ask, n)
		}
	}
	s.mu.Unlock()
	if len(ask) > 0 {
		got, whole := dataNames(root, ask)
		s.mu.Lock()
		for n, is := range got {
			data[n] = is
			if whole && s.dataKey == key {
				s.dataMemo[n] = is
			}
		}
		s.mu.Unlock()
	}
	return byName(rels, data)
}

// codeChanges counts the changes of code files the work has had.
func (s *State) codeChanges() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.codeN
}

// commandData tells which of the files rels a command changed are the
// project's data it changed as the program at work (dataFiles): not one
// it wrote by name with something in it ("" for changes no command made).
func commandData(env *Env, rels []string, command string) map[string]bool {
	wrote := writtenNames(command)
	var scan []string
	for _, r := range rels {
		if !wrote[path.Base(r)] || emptyData(filepath.Join(env.Root, filepath.FromSlash(r))) {
			scan = append(scan, r)
		}
	}
	return env.State.projectData(env.Root, scan)
}

// emptyData reports whether a data file holds nothing now, as a reset
// leaves it: it is gone or empty, holds [], {} or null, or only a table's
// header.
func emptyData(p string) bool {
	fi, err := os.Stat(p)
	switch {
	case err != nil:
		return os.IsNotExist(err)
	case fi.Size() > 4<<10: // more than a header
		return false
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return false
	}
	t := strings.TrimSpace(string(b))
	switch t {
	case "", "[]", "{}", "null":
		return true
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".csv", ".tsv":
		return !strings.Contains(t, "\n")
	}
	return false
}
