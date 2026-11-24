package roman

import "testing"

func TestToRoman(t *testing.T) {
	cases := map[int]string{
		1: "I", 4: "IV", 9: "IX", 40: "XL", 90: "XC", 400: "CD", 900: "CM",
		1994: "MCMXCIV", 3888: "MMMDCCCLXXXVIII", 3999: "MMMCMXCIX",
		0: "", -1: "", 4000: "",
	}
	for n, want := range cases {
		if got := ToRoman(n); got != want {
			t.Errorf("ToRoman(%d) = %q, want %q", n, got, want)
		}
	}
}
