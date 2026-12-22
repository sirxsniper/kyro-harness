package app

import "testing"

func TestReportsDoNotTouchEachOther(t *testing.T) {
	specs := []string{"overdue", "statement:ACME", "largest:3", "calendar", "customers"}
	for _, a := range specs {
		for _, b := range specs {
			if got, want := out(t, "batch", a, b), out(t, "batch", a)+out(t, "batch", b); got != want {
				t.Errorf("%s then %s:\n%s", a, b, got)
			}
		}
	}
}
