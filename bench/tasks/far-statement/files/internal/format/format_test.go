package format

import "testing"

func TestMoney(t *testing.T) {
	for cents, want := range map[int64]string{0: "0.00", 5: "0.05", 120000: "1,200.00", 123456789: "1,234,567.89", -450: "-4.50"} {
		if got := Money(cents); got != want {
			t.Errorf("Money(%d) = %s, want %s", cents, got, want)
		}
	}
}

func TestNotes(t *testing.T) {
	if got := Notes(nil); got != "" {
		t.Errorf("no notes: %q", got)
	}
	if got := Notes(Loud([]string{"a", "b c"})); got != "  A, B C" {
		t.Errorf("loud notes: %q", got)
	}
}
