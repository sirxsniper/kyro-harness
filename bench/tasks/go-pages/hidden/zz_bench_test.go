package pages

import "testing"

func TestBenchPages(t *testing.T) {
	cases := []struct{ total, per, want int }{
		{10, 3, 4}, {9, 3, 3}, {1, 3, 1}, {0, 3, 0}, {10, 0, 0}, {10, -2, 0},
		{7, 1, 7}, {100, 7, 15}, {99, 100, 1}, {1000000, 999999, 2},
	}
	for _, c := range cases {
		if got := Pages(c.total, c.per); got != c.want {
			t.Errorf("Pages(%d, %d) = %d, want %d", c.total, c.per, got, c.want)
		}
	}
}
