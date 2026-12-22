package report

import (
	"fmt"
	"io"
	"time"

	"ledger/internal/format"
	"ledger/internal/query"
	"ledger/internal/store"
)

// callAfter is how many days late an invoice is chased by phone.
const callAfter = 30

// Overdue lists what is past due, the oldest first. The notes of the ones to
// chase by phone are in capitals.
func Overdue(w io.Writer, st *store.Store, today time.Time, _ string) error {
	fmt.Fprintf(w, "OVERDUE on %s\n", today.Format(time.DateOnly))
	for _, i := range query.ByDue(query.Late(st.All(), today)) {
		notes, days := i.Notes, i.DaysLate(today)
		if days > callAfter {
			notes = format.Loud(notes)
		}
		fmt.Fprintf(w, "%s  %-7s  due %s  %3d days  %8s%s\n", i.ID, i.Customer, i.Due.Format(time.DateOnly), days, format.Money(i.Cents), format.Notes(notes))
	}
	return nil
}
