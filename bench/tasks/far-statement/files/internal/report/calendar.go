package report

import (
	"fmt"
	"io"
	"strings"
	"time"

	"ledger/internal/query"
	"ledger/internal/store"
)

// Calendar lists the open invoices by the month they are due.
func Calendar(w io.Writer, st *store.Store, _ time.Time, _ string) error {
	fmt.Fprintln(w, "CALENDAR of open invoices")
	month, ids := "", []string(nil)
	flush := func() {
		if len(ids) > 0 {
			fmt.Fprintf(w, "%s  %s\n", month, strings.Join(ids, ", "))
		}
	}
	for _, i := range query.ByDue(st.All()) {
		if i.Paid {
			continue
		}
		if m := i.Due.Format("2006-01"); m != month {
			flush()
			month, ids = m, nil
		}
		ids = append(ids, i.ID)
	}
	flush()
	return nil
}
