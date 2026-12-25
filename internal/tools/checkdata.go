package tools

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// What checks write into the project's data (the vote a check posts, the
// message its request saves, the reset it starts with) is test data, not
// the project's: verify and try_checks keep the data files as they were
// before the checks ran and put them back once the call is over, so the
// project keeps its own data, never a check's entries nor the empty list a
// check reset it to. The checks themselves see what each other wrote as
// they run. A data file is one the program keeps as it runs (dataFiles):
// of a kind that holds data and named by the project's own code.

// keptExts are the data files put back: text a program writes whole. A
// database (.db, .sqlite) a running server may hold open, and a log, are
// left as the checks left them.
var keptExts = map[string]bool{".json": true, ".jsonl": true, ".ndjson": true, ".csv": true, ".tsv": true}

// The largest data file kept, and the most of them kept in all: a larger
// one is left as the checks leave it.
const (
	keptFileMax  = 4 << 20
	keptTotalMax = 32 << 20
)

// dataKept is the project's data files as they were before checks ran.
type dataKept struct {
	root  string
	files map[string][]byte // by path relative to root, with forward slashes
	big   map[string]bool   // too large to keep, or unread: never put back
	whole bool              // every folder was read: a file not in files is new
}

// keepData reads the files of the project that may be its data, as they
// are now.
func keepData(root string) *dataKept {
	k := &dataKept{root: root, files: map[string][]byte{}, big: map[string]bool{}}
	rels, whole := keptFiles(root)
	k.whole = whole
	total := 0
	for _, rel := range rels {
		b, err := readKept(filepath.Join(root, filepath.FromSlash(rel)), keptTotalMax-total)
		if err != nil {
			k.big[rel] = true
			continue
		}
		total += len(b)
		k.files[rel] = b
	}
	return k
}

// readKept reads a file of at most keptFileMax bytes and room.
func readKept(p string, room int) ([]byte, error) {
	fi, err := os.Stat(p)
	switch {
	case err != nil:
		return nil, err
	case !fi.Mode().IsRegular() || fi.Size() > keptFileMax || fi.Size() > int64(room):
		return nil, errors.New("not kept")
	}
	return os.ReadFile(p)
}

// keptFiles are the project's files of a kind put back (keptExts) that
// may be its data (dataLike), found where dataNames reads the code: not
// in a dependency's, a build's or a hidden folder. whole is false when
// the walk stopped early (dataScanEntries, dataScanTime).
func keptFiles(root string) (rels []string, whole bool) {
	whole = true
	entries := 0
	until := time.Now().Add(dataScanTime)
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entries++; entries > dataScanEntries || entries%64 == 0 && time.Now().After(until) {
			whole = false
			return fs.SkipAll
		}
		if d.IsDir() {
			if p != root && (SkipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".") || notPages[d.Name()]) {
				return filepath.SkipDir
			}
			return nil
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if keptExts[strings.ToLower(path.Ext(rel))] && dataLike(rel) {
			rels = append(rels, rel)
		}
		return nil
	})
	return rels, whole
}

// putBack puts the project's data files the checks changed, made or
// deleted back as they were before them, and returns those it put back,
// in order. Only the project's data is put back (projectData); any other
// file stays as the checks left it.
func (k *dataKept) putBack(env *Env) []string {
	now, _ := keptFiles(k.root)
	var changed []string
	for _, rel := range now {
		old, had := k.files[rel]
		switch {
		case k.big[rel]:
		case !had:
			if k.whole {
				changed = append(changed, rel) // made by the checks
			}
		default:
			b, err := os.ReadFile(filepath.Join(k.root, filepath.FromSlash(rel)))
			if err != nil || !bytes.Equal(b, old) {
				changed = append(changed, rel)
			}
		}
	}
	for rel := range k.files {
		if _, err := os.Lstat(filepath.Join(k.root, filepath.FromSlash(rel))); errors.Is(err, fs.ErrNotExist) {
			changed = append(changed, rel) // deleted by the checks
		}
	}
	if len(changed) == 0 {
		return nil
	}
	slices.Sort(changed)
	changed = slices.Compact(changed)
	data := env.State.projectData(k.root, changed)
	var back []string
	for _, rel := range changed {
		if !data[rel] {
			continue
		}
		p := filepath.Join(k.root, filepath.FromSlash(rel))
		old, had := k.files[rel]
		var err error
		if had {
			if err = os.MkdirAll(filepath.Dir(p), 0o755); err == nil {
				err = os.WriteFile(p, old, 0o644)
			}
		} else {
			err = os.Remove(p)
		}
		if err == nil {
			back = append(back, rel)
		}
	}
	return back
}

// putBackNote says which data files were put back ("" for none).
func putBackNote(back []string) string {
	if len(back) == 0 {
		return ""
	}
	return "The project's data the checks wrote was put back as it was before them: " + strings.Join(back, ", ") + ".\n"
}
