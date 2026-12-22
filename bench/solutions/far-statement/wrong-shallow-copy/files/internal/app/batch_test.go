package app

import "testing"

func TestBatch(t *testing.T) {
	if got, want := out(t, "batch", "calendar", "statement:ACME"), out(t, "calendar")+out(t, "statement", "ACME"); got != want {
		t.Errorf("batch:\n%s", got)
	}
}
