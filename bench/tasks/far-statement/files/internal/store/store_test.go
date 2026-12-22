package store

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	items, err := parse(strings.NewReader("id,customer,cents,due,paid,notes\nA,X,150,2026-01-02,no,one|two\nB,Y,20,2026-01-03,yes,\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Cents != 150 || items[0].Paid || len(items[0].Notes) != 2 || !items[1].Paid || items[1].Notes != nil {
		t.Fatalf("parsed: %+v", items)
	}
}

func TestParseBadLine(t *testing.T) {
	_, err := parse(strings.NewReader("id,customer,cents,due,paid,notes\nA,X,abc,2026-01-02,no,\n"))
	if err == nil || !strings.Contains(err.Error(), "line 2") {
		t.Fatalf("error: %v", err)
	}
}
