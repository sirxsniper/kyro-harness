package codes

import "testing"

func TestBenchCountry(t *testing.T) {
	cases := map[string]string{
		"ZX-4471": "Norway",
		"AA-1000": "Austria",
		"AB-1001": "Belgium",
		"DL-4469": "Belgium",
		"DM-4470": "Chile",
		"DO-4472": "Denmark",
		"XV-4999": "Sweden",
		"DN-4471": "",
		"XX-9999": "",
	}
	for code, want := range cases {
		if got := Country(code); got != want {
			t.Errorf("Country(%q) = %q, want %q", code, got, want)
		}
	}
}
