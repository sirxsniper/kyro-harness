package app

import "testing"

func TestBatch(t *testing.T) {
	if got, want := out(t, "batch", "overdue", "statement:Cobalt"), out(t, "overdue")+out(t, "statement", "Cobalt"); got != want {
		t.Errorf("batch:\n%s", got)
	}
}
