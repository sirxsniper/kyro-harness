package memory

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Merge copies the notes of the memory in from into the memory in to whose
// text is not there yet, folder by folder (Kyro Desktop's own into the
// memory it shares with Kyro Code, once); machines not recorded there are
// copied too. The originals stay. It works under to's lock, so a Kyro Code
// writing there meanwhile is never half merged, and writes from/.shared
// when it is done. It returns how many notes it copied.
//
// Kyro Desktop 0.1.2's import ("Your instructions and memory") copied
// Kyro Code's notes into its own memory, ids and all, so from holds copies
// of notes Kyro Code changed or forgot since. A note whose id to has is
// that note: Kyro Code's stays, and no second copy of its old text is
// written, unless both are new notes saved in the same second (the -2, -3…
// rule). A note to does not have that was written in the same batch as
// those copies (the import) is one Kyro Code forgot: it is not brought
// back. A machine record the same.
func Merge(from, to string) (copied int, err error) {
	if filepath.Clean(from) == filepath.Clean(to) {
		return 0, nil
	}
	list, err := os.ReadDir(from)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return 0, nil
		}
		return 0, err
	}
	dst := Open(to, Options{})
	unlock, err := dst.lock()
	if err != nil {
		return 0, err
	}
	defer unlock()
	var copies []time.Time
	for _, d := range list {
		if name := d.Name(); d.IsDir() && (name == userDir || validSlug(name)) {
			copies = append(copies, importCopies(filepath.Join(from, name), filepath.Join(to, name))...)
		}
	}
	var errs []error
	for _, d := range list {
		name := d.Name()
		if !d.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if name == hostsDir {
			errs = append(errs, mergeHosts(filepath.Join(from, name), filepath.Join(to, name), copies))
			continue
		}
		if name != userDir && !validSlug(name) {
			continue
		}
		n, err := mergeNotes(filepath.Join(from, name), filepath.Join(to, name), copies)
		copied += n
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return copied, err
	}
	mark := fmt.Sprintf("Merged into %s on %s (%d notes).\n", to, time.Now().Format(time.RFC3339), copied)
	return copied, os.WriteFile(filepath.Join(from, ".shared"), []byte(mark), 0o600)
}

// copiedLater reports a note file written well after the note was first
// saved (its id): a copy, or a note changed since.
func copiedLater(id string, mod time.Time) bool {
	saved, err := time.ParseInLocation(idLayout, baseID(id), time.Local)
	return err == nil && mod.After(saved.Add(time.Minute))
}

// importCopies are when the notes of from that to holds under the same id
// were written there: the time of the import that copied them.
func importCopies(from, to string) []time.Time {
	var out []time.Time
	list, _ := os.ReadDir(from)
	for _, e := range list {
		id := strings.TrimSuffix(e.Name(), ".md")
		if e.IsDir() || !reID.MatchString(id) {
			continue
		}
		if _, err := os.Stat(filepath.Join(to, e.Name())); err != nil {
			continue
		}
		if fi, err := e.Info(); err == nil && copiedLater(id, fi.ModTime()) {
			out = append(out, fi.ModTime())
		}
	}
	return out
}

// nearCopies reports a file written in the same few seconds as the
// import's copies.
func nearCopies(mod time.Time, copies []time.Time) bool {
	for _, c := range copies {
		if d := mod.Sub(c); d > -5*time.Second && d < 5*time.Second {
			return true
		}
	}
	return false
}

// mergeNotes copies one folder's notes as Merge says, and its .project
// when the other has none.
func mergeNotes(from, to string, copies []time.Time) (int, error) {
	list, err := os.ReadDir(from)
	if err != nil {
		return 0, err
	}
	have := map[string]bool{}
	if there, err := os.ReadDir(to); err == nil {
		for _, e := range there {
			id := strings.TrimSuffix(e.Name(), ".md")
			if b, err := os.ReadFile(filepath.Join(to, e.Name())); err == nil && reID.MatchString(id) {
				have[parseNote(b, id, User, "").Text] = true
			}
		}
	}
	copied := 0
	for _, e := range list {
		id := strings.TrimSuffix(e.Name(), ".md")
		if e.IsDir() {
			continue
		}
		if e.Name() == ".project" {
			if _, err := os.Stat(filepath.Join(to, ".project")); err != nil {
				if b, err := os.ReadFile(filepath.Join(from, ".project")); err == nil {
					writeFile(filepath.Join(to, ".project"), b)
				}
			}
			continue
		}
		if !reID.MatchString(id) || id+".md" != e.Name() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			return copied, err
		}
		text := parseNote(b, id, User, "").Text
		if text == "" || have[text] {
			continue
		}
		var mod time.Time
		if fi, err := e.Info(); err == nil {
			mod = fi.ModTime()
		}
		free := id
		if _, err := os.Stat(filepath.Join(to, id+".md")); err == nil {
			if copiedLater(id, mod) {
				continue // the same note, changed in one app since: Kyro Code's stays
			}
			free = freeID(to, baseID(id)) // two new notes saved in the same second
		} else if copiedLater(id, mod) && nearCopies(mod, copies) {
			continue // copied from Kyro Code by Kyro Desktop 0.1.2, and forgotten there since
		}
		if err := writeFile(filepath.Join(to, free+".md"), b); err != nil {
			return copied, err
		}
		have[text] = true
		copied++
	}
	return copied, nil
}

// mergeHosts copies the machine records the other memory does not have.
func mergeHosts(from, to string, copies []time.Time) error {
	list, err := os.ReadDir(from)
	if err != nil {
		return err
	}
	for _, e := range list {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if _, err := os.Stat(filepath.Join(to, e.Name())); err == nil {
			continue
		}
		if fi, err := e.Info(); err == nil && nearCopies(fi.ModTime(), copies) {
			continue // copied from Kyro Code by Kyro Desktop 0.1.2, and forgotten there since
		}
		b, err := os.ReadFile(filepath.Join(from, e.Name()))
		if err != nil {
			return err
		}
		if _, ok := parseHost(b); !ok {
			continue
		}
		if err := writeFile(filepath.Join(to, e.Name()), b); err != nil {
			return err
		}
	}
	return nil
}

// plainTold marks a memory whose notes from before v0.1.81 were counted
// and the user told.
const plainTold = ".plain-told"

// PlainNotesOnce counts, the first time it is asked for a memory, the
// notes saved by Kyro Code v0.1.80 or Kyro Desktop 0.1.2 (plain text, no
// front matter): those apps put every note in every conversation, this one
// reads a note only when a message names what it is about, so a rule among
// them ("use pnpm") is no longer followed by itself. Each file's first
// bytes are read, nothing parsed; from then on it answers 0 at once.
func PlainNotesOnce(root string) int {
	mark := filepath.Join(root, plainTold)
	if _, err := os.Stat(mark); err == nil {
		return 0
	}
	list, err := os.ReadDir(root)
	if err != nil {
		return 0 // no memory yet: nothing from before
	}
	n := 0
	for _, d := range list {
		name := d.Name()
		if !d.IsDir() || name != userDir && !validSlug(name) {
			continue
		}
		files, _ := os.ReadDir(filepath.Join(root, name))
		for _, e := range files {
			id := strings.TrimSuffix(e.Name(), ".md")
			if e.IsDir() || !reID.MatchString(id) || id+".md" != e.Name() {
				continue
			}
			if plainFile(filepath.Join(root, name, e.Name())) {
				n++
			}
		}
	}
	os.WriteFile(mark, []byte(fmt.Sprintf("%d plain notes counted on %s.\n", n, time.Now().Format(time.RFC3339))), 0o600)
	return n
}

// plainFile reports a note file with no front matter.
func plainFile(p string) bool {
	f, err := os.Open(p)
	if err != nil {
		return false
	}
	defer f.Close()
	b := make([]byte, 8)
	k, _ := f.Read(b)
	head := strings.TrimPrefix(string(b[:k]), string(rune(0xFEFF)))
	return k > 0 && !strings.HasPrefix(head, "---")
}
