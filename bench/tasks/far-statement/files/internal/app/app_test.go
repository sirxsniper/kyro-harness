package app

import (
	"strings"
	"testing"
)

func out(t *testing.T, args ...string) string {
	t.Helper()
	var b strings.Builder
	if err := Run(append([]string{"--today", "2026-03-31"}, args...), "../../data/invoices.csv", &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestStatement(t *testing.T) {
	got := out(t, "statement", "ACME")
	for _, id := range []string{"INV-1001", "INV-1004", "INV-1005", "INV-1008", "Open: 2,290.50"} {
		if !strings.Contains(got, id) {
			t.Errorf("the statement lacks %s:\n%s", id, got)
		}
	}
}

func TestOverdue(t *testing.T) {
	if got := out(t, "overdue"); strings.Count(got, "INV-") != 4 {
		t.Errorf("overdue:\n%s", got)
	}
}

func TestUnknownReport(t *testing.T) {
	err := Run([]string{"nope"}, "../../data/invoices.csv", &strings.Builder{})
	if err == nil || !strings.Contains(err.Error(), "calendar") {
		t.Errorf("error: %v", err)
	}
}
