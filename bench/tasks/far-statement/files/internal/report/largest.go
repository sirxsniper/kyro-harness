package report

import (
	"fmt"
	"io"
	"strconv"
	"time"

	"ledger/internal/format"
	"ledger/internal/query"
	"ledger/internal/store"
)

// Largest lists the biggest open invoices, 5 unless arg says how many.
func Largest(w io.Writer, st *store.Store, _ time.Time, arg string) error {
	n := 5
	if arg != "" {
		var err error
		if n, err = strconv.Atoi(arg); err != nil || n < 1 {
			return fmt.Errorf("largest: %q is not a number of invoices", arg)
		}
	}
	fmt.Fprintf(w, "LARGEST %d open\n", n)
	left := n
	for _, i := range query.BySize(st.All()) {
		if i.Paid {
			continue
		}
		if left == 0 {
			break
		}
		left--
		fmt.Fprintf(w, "%s  %-7s  %9s\n", i.ID, i.Customer, format.Money(i.Cents))
	}
	return nil
}
