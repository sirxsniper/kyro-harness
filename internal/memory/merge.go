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
// memory it shares with Kyro Code, once): a note whose id is taken there by
// another text gets the next free id (-2, -3…); machines not recorded
// there are copied too. The originals stay. It works under to's lock, so
// a Kyro Code writing there meanwhile is never half merged, and writes
// from/.shared when it is done. It returns how many notes it copied.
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
	var errs []error
	for _, d := range list {
		name := d.Name()
		if !d.IsDir() || strings.HasPrefix(name, ".") {
			continue
		}
		if name == hostsDir {
			errs = append(errs, mergeHosts(filepath.Join(from, name), filepath.Join(to, name)))
			continue
		}
		if name != userDir && !validSlug(name) {
			continue
		}
		n, err := mergeNotes(filepath.Join(from, name), filepath.Join(to, name))
		copied += n
		errs = append(errs, err)
	}
	if err := errors.Join(errs...); err != nil {
		return copied, err
	}
	mark := fmt.Sprintf("Merged into %s on %s (%d notes).\n", to, time.Now().Format(time.RFC3339), copied)
	return copied, os.WriteFile(filepath.Join(from, ".shared"), []byte(mark), 0o600)
}

// mergeNotes copies one folder's notes whose text the other folder does not
// hold, and its .project when that has none.
func mergeNotes(from, to string) (int, error) {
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
		// The id is when the note was first saved: kept, unless a note of
		// another text has it there.
		base := id
		if i := strings.LastIndex(id, "-"); i > len("20060102-150405")-1 {
			base = id[:i]
		}
		free := id
		if _, err := os.Stat(filepath.Join(to, id+".md")); err == nil {
			free = freeID(to, base)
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
func mergeHosts(from, to string) error {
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
