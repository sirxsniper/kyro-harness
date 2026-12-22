// Package store reads and writes the notes.
package store

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"

	"shelf/internal/fault"
	"shelf/internal/note"
)

// Store is the shelf in one folder.
type Store struct {
	path  string
	Notes []*note.Note `json:"notes"`
}

// Open reads the shelf in dir. One that does not exist yet is empty.
func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "notes.json")}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err == nil {
		err = json.Unmarshal(b, s)
	}
	if err != nil {
		return nil, fault.New(fault.Storage, err)
	}
	return s, nil
}

// Get finds the note with that id.
func (s *Store) Get(id int) (*note.Note, error) {
	for _, n := range s.Notes {
		if n.ID == id {
			return n, nil
		}
	}
	return nil, fault.New(fault.NoNote, id)
}

// Add puts a note on the shelf and gives it the next id.
func (s *Store) Add(n *note.Note) {
	for _, o := range s.Notes {
		n.ID = max(n.ID, o.ID)
	}
	n.ID++
	s.Notes = append(s.Notes, n)
}

// Save writes the shelf.
func (s *Store) Save() error {
	b, err := json.MarshalIndent(s, "", "  ")
	if err == nil {
		err = os.MkdirAll(filepath.Dir(s.path), 0o755)
	}
	if err == nil {
		err = os.WriteFile(s.path, append(b, '\n'), 0o644)
	}
	if err != nil {
		return fault.New(fault.Storage, err)
	}
	return nil
}
