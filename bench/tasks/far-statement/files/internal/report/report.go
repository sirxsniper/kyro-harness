// Package report writes the reports, one file each.
package report

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"ledger/internal/store"
)

// Report writes one report. arg is what follows its name ("" for none).
type Report func(w io.Writer, st *store.Store, today time.Time, arg string) error

var reports = map[string]Report{
	"overdue":   Overdue,
	"statement": Statement,
	"largest":   Largest,
	"calendar":  Calendar,
	"customers": Customers,
}

// Named finds a report.
func Named(name string) (Report, error) {
	if r, ok := reports[name]; ok {
		return r, nil
	}
	return nil, fmt.Errorf("no report named %q (have: %s)", name, strings.Join(Names(), ", "))
}

// Names lists the reports.
func Names() []string {
	var out []string
	for n := range reports {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
