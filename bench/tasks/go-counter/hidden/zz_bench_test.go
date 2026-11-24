package counter

import "testing"

func TestBenchNew(t *testing.T) {
	c := New()
	c.Add("b")
	c.Add("a")
	c.Add("b")
	if c.Count("b") != 2 || c.Count("a") != 1 || c.Count("zzz") != 0 || c.Total() != 3 || c.Top() != "b" {
		t.Fatalf("counts wrong: b=%d a=%d total=%d top=%q", c.Count("b"), c.Count("a"), c.Total(), c.Top())
	}
}

func TestBenchZeroValue(t *testing.T) {
	var c Counter
	if c.Count("x") != 0 || c.Top() != "" || c.Total() != 0 {
		t.Fatal("empty counter wrong")
	}
	c.Add("y")
	c.Add("x")
	if c.Count("x") != 1 || c.Count("y") != 1 || c.Top() != "x" || c.Total() != 2 {
		t.Fatalf("zero value counter wrong: top=%q", c.Top())
	}
}
