package store

import (
	"encoding/csv"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"ledger/internal/invoice"
)

const fields = 6

func parse(r io.Reader) ([]invoice.Invoice, error) {
	rows, err := csv.NewReader(r).ReadAll()
	if err != nil {
		return nil, err
	}
	var out []invoice.Invoice
	for n, row := range rows {
		if n == 0 {
			continue // the heading
		}
		if len(row) != fields {
			return nil, fmt.Errorf("line %d: %d fields, want %d", n+1, len(row), fields)
		}
		cents, err := strconv.ParseInt(row[2], 10, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: amount %q", n+1, row[2])
		}
		due, err := time.Parse(time.DateOnly, row[3])
		if err != nil {
			return nil, fmt.Errorf("line %d: due date %q", n+1, row[3])
		}
		inv := invoice.Invoice{ID: row[0], Customer: row[1], Cents: cents, Due: due, Paid: row[4] == "yes"}
		if row[5] != "" {
			inv.Notes = strings.Split(row[5], "|")
		}
		out = append(out, inv)
	}
	return out, nil
}
