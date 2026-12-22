package query

import (
	"testing"
	"time"

	"ledger/internal/invoice"
)

func day(d int) time.Time { return time.Date(2026, 3, d, 0, 0, 0, 0, time.UTC) }

func list() []invoice.Invoice {
	return []invoice.Invoice{
		{ID: "1", Customer: "B", Cents: 100, Due: day(9)},
		{ID: "2", Customer: "A", Cents: 300, Due: day(3), Paid: true},
		{ID: "3", Customer: "A", Cents: 200, Due: day(1)},
	}
}

func ids(items []invoice.Invoice) string {
	s := ""
	for _, i := range items {
		s += i.ID
	}
	return s
}

func TestPick(t *testing.T) {
	if got := ids(Open(list())); got != "13" {
		t.Errorf("Open: %s", got)
	}
	if got := ids(Of(list(), "A")); got != "23" {
		t.Errorf("Of: %s", got)
	}
	if got := ids(Late(list(), day(5))); got != "3" {
		t.Errorf("Late: %s", got)
	}
}

func TestOrder(t *testing.T) {
	if got := ids(ByDue(list())); got != "321" {
		t.Errorf("ByDue: %s", got)
	}
	if got := ids(BySize(list())); got != "231" {
		t.Errorf("BySize: %s", got)
	}
	if got := ids(ByCustomer(list())); got != "231" {
		t.Errorf("ByCustomer: %s", got)
	}
}
