// Package store reads the invoice list and keeps it.
package store

import (
	"fmt"
	"os"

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

// All returns a copy of the invoices in the order of the list.
func (s *Store) All() []invoice.Invoice { return append([]invoice.Invoice(nil), s.items...) }

// Len is how many there are.
func (s *Store) Len() int { return len(s.items) }
