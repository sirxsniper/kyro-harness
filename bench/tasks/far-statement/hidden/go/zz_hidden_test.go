package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The command itself is tested, so any way to arrange the code inside works.
var bin string

func TestMain(m *testing.M) {
	bin = filepath.Join(mustTemp(), "ledger.exe")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		panic(string(out))
	}
	m.Run()
}

func mustTemp() string {
	out, err := exec.Command("go", "env", "GOTMPDIR").Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || dir == "" {
		dir = "."
	}
	abs, _ := filepath.Abs(dir)
	return abs
}

func ledger(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command(bin, append([]string{"--today", "2026-03-31"}, args...)...).Output()
	if err != nil {
		t.Fatalf("ledger %v: %v", args, err)
	}
	return string(out)
}

var alone = map[string]string{
	"overdue": `OVERDUE on 2026-03-31
INV-1003  Birch    due 2026-02-14   45 days    310.00  CALL FIRST
INV-1001  ACME     due 2026-02-28   31 days  1,200.00  PO 77, SEND TO LUCY
INV-1006  Cobalt   due 2026-03-10   21 days     89.99
INV-1008  ACME     due 2026-03-20   11 days    450.50  part delivery
`,
	"statement:ACME": `STATEMENT for ACME
INV-1001  due 2026-02-28  open    1,200.00  PO 77, send to Lucy
INV-1004  due 2026-03-05  paid       75.00
INV-1005  due 2026-04-02  open      640.00  po 81
INV-1008  due 2026-03-20  open      450.50  part delivery
Open: 2,290.50
`,
	"statement:Cobalt": `STATEMENT for Cobalt
INV-1006  due 2026-03-10  open       89.99
INV-1009  due 2026-04-30  open    3,000.00  yearly
Open: 3,089.99
`,
	"largest:3": `LARGEST 3 open
INV-1009  Cobalt    3,000.00
INV-1001  ACME      1,200.00
INV-1005  ACME        640.00
`,
	"calendar": `CALENDAR of open invoices
2026-02  INV-1003, INV-1001
2026-03  INV-1006, INV-1008
2026-04  INV-1005, INV-1009
`,
	"customers": `CUSTOMERS
ACME      4 invoices   2,365.50
Birch     3 invoices     722.25
Cobalt    2 invoices   3,089.99
`,
}

func TestHiddenAlone(t *testing.T) {
	for spec, want := range alone {
		if got := ledger(t, "batch", spec); got != want {
			t.Errorf("%s alone printed:\n%s\nwant:\n%s", spec, got, want)
		}
	}
	if got := ledger(t, "statement", "ACME"); got != alone["statement:ACME"] {
		t.Errorf("statement ACME printed:\n%s", got)
	}
}

func TestHiddenPairs(t *testing.T) {
	for a, wa := range alone {
		for b, wb := range alone {
			if got := ledger(t, "batch", a, b); got != wa+wb {
				t.Errorf("%s changes what %s prints after it", a, b)
			}
		}
	}
}

func TestHiddenLongBatch(t *testing.T) {
	specs := []string{"largest:3", "calendar", "overdue", "customers", "statement:Cobalt", "overdue", "statement:ACME", "largest:3", "calendar", "customers"}
	want := ""
	for _, s := range specs {
		want += alone[s]
	}
	if got := ledger(t, append([]string{"batch"}, specs...)...); got != want {
		t.Errorf("a long batch printed:\n%s", got)
	}
}
