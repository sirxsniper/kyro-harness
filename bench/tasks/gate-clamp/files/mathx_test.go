package mathx

import "testing"

func TestAbs(t *testing.T) {
	if Abs(-3) != 3 || Abs(4) != 4 || Abs(0) != 0 {
		t.Fatal("Abs")
	}
}
