package report

import (
	"fmt"
	"io"
	"time"

	"ledger/internal/format"
	"ledger/internal/query"
	"ledger/internal/store"
)

// Customers sums up each customer's invoices, paid ones too.
func Customers(w io.Writer, st *store.Store, _ time.Time, _ string) error {
	fmt.Fprintln(w, "CUSTOMERS")
	name, n, sum := "", 0, int64(0)
	flush := func() {
		if n > 0 {
			fmt.Fprintf(w, "%-7s  %2d invoices  %9s\n", name, n, format.Money(sum))
		}
	}
	for _, i := range query.ByCustomer(st.All()) {
		if i.Customer != name {
			flush()
			name, n, sum = i.Customer, 0, 0
		}
		n++
		sum += i.Cents
	}
	flush()
	return nil
}
