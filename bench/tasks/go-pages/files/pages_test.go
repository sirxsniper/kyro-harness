package pages

import "testing"

func TestPagesExact(t *testing.T) {
	if got := Pages(10, 5); got != 2 {
		t.Fatalf("Pages(10, 5) = %d, want 2", got)
	}
}
