package mathx

import "testing"

func TestBenchClamp(t *testing.T) {
	cases := []struct{ v, lo, hi, want int }{
		{5, 0, 10, 5}, {-5, 0, 10, 0}, {15, 0, 10, 10}, {0, 0, 10, 0}, {10, 0, 10, 10},
		{5, 10, 0, 5}, {-1, 10, 0, 0}, {11, 10, 0, 10}, {3, 3, 3, 3}, {-7, -10, -5, -7},
	}
	for _, c := range cases {
		if got := Clamp(c.v, c.lo, c.hi); got != c.want {
			t.Errorf("Clamp(%d, %d, %d) = %d, want %d", c.v, c.lo, c.hi, got, c.want)
		}
	}
}
