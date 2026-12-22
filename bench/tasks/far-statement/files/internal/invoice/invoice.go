// Package invoice holds the invoice the other packages work on.
package invoice

import "time"

// Invoice is one line of the list.
type Invoice struct {
	ID       string
	Customer string
	Cents    int64
	Due      time.Time
	Paid     bool
	Notes    []string
}

// DaysLate is how many days past due the invoice is on that day (0 when it
// is paid or not yet due).
func (i Invoice) DaysLate(today time.Time) int {
	if i.Paid || !today.After(i.Due) {
		return 0
	}
	return int(today.Sub(i.Due).Hours() / 24)
}
