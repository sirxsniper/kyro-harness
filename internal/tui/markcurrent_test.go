package tui

import "testing"

func TestMarkCurrentSelectsTheFirstMatch(t *testing.T) {
	p := &picker{items: []pickItem{{Label: "low"}, {Label: "medium"}, {Label: "high"}, {Label: "medium"}}}
	p.markCurrent(func(it pickItem) bool { return it.Label == "medium" })
	if p.cur != 2 || p.sel != 1 {
		t.Fatalf("got cur %d sel %d, want 2 and 1", p.cur, p.sel)
	}
	q := &picker{items: []pickItem{{Label: "low"}}, sel: 0}
	q.markCurrent(func(it pickItem) bool { return it.Label == "max" })
	if q.cur != 0 || q.sel != 0 {
		t.Fatalf("no match leaves it unmarked: got cur %d sel %d", q.cur, q.sel)
	}
}
