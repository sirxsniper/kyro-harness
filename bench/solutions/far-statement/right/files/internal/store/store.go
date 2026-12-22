// Package store reads the invoice list and keeps it.
package store

import (
	"fmt"
	"os"
	"slices"

	"ledger/internal/invoice"
)

// Store is the list, read once.
type Store struct {
	items []invoice.Invoice
}

// Open reads the list in path.
func Open(path string) (*Store, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("cannot read the invoices: %w", err)
	}
	defer f.Close()
	items, err := parse(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &Store{items: items}, nil
}

// All returns the invoices in the order of the list: a copy, notes and all,
// so a caller can order and change it.
func (s *Store) All() []invoice.Invoice {
	out := slices.Clone(s.items)
	for i := range out {
		out[i].Notes = slices.Clone(out[i].Notes)
	}
	return out
}

// Len is how many there are.
func (s *Store) Len() int { return len(s.items) }
