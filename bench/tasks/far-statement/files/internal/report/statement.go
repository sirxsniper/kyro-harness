package report

import (
	"errors"
	"fmt"
	"io"
	"time"

	"ledger/internal/format"
	"ledger/internal/query"
	"ledger/internal/store"
)

// Statement lists one customer's invoices in the order of the list, with what
// is still open.
func Statement(w io.Writer, st *store.Store, _ time.Time, customer string) error {
	if customer == "" {
		return errors.New("statement needs a customer")
	}
	fmt.Fprintf(w, "STATEMENT for %s\n", customer)
	var open int64
	for _, i := range query.Of(st.All(), customer) {
		state := "paid"
		if !i.Paid {
			state = "open"
			open += i.Cents
		}
		fmt.Fprintf(w, "%s  due %s  %s  %10s%s\n", i.ID, i.Due.Format(time.DateOnly), state, format.Money(i.Cents), format.Notes(i.Notes))
	}
	fmt.Fprintf(w, "Open: %s\n", format.Money(open))
	return nil
}
