package query

import (
	"sort"

	"ledger/internal/invoice"
)

// ByDue orders the invoices by due date, the oldest first.
func ByDue(items []invoice.Invoice) []invoice.Invoice {
	sort.SliceStable(items, func(a, b int) bool { return items[a].Due.Before(items[b].Due) })
	return items
}

// BySize orders the invoices by amount, the largest first.
func BySize(items []invoice.Invoice) []invoice.Invoice {
	sort.SliceStable(items, func(a, b int) bool { return items[a].Cents > items[b].Cents })
	return items
}

// ByCustomer orders the invoices by customer, then as they were.
func ByCustomer(items []invoice.Invoice) []invoice.Invoice {
	sort.SliceStable(items, func(a, b int) bool { return items[a].Customer < items[b].Customer })
	return items
}
