// Package query picks, orders and cuts lists of invoices.
package query

import (
	"time"

	"ledger/internal/invoice"
)

// Where keeps the invoices that pass the test.
func Where(items []invoice.Invoice, keep func(invoice.Invoice) bool) []invoice.Invoice {
	out := items[:0]
	for _, i := range items {
		if keep(i) {
			out = append(out, i)
		}
	}
	return out
}

// Open keeps the unpaid ones.
func Open(items []invoice.Invoice) []invoice.Invoice {
	return Where(items, func(i invoice.Invoice) bool { return !i.Paid })
}

// Of keeps one customer's.
func Of(items []invoice.Invoice, customer string) []invoice.Invoice {
	return Where(items, func(i invoice.Invoice) bool { return i.Customer == customer })
}

// Late keeps the ones past due on that day.
func Late(items []invoice.Invoice, today time.Time) []invoice.Invoice {
	return Where(items, func(i invoice.Invoice) bool { return i.DaysLate(today) > 0 })
}
