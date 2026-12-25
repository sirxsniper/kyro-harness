package tools

import (
	"strings"
	"testing"
)

// The final checks are told to picture a seeded state from a copy.
func TestFinalChecksSeedInACopy(t *testing.T) {
	if h := hintFor(newEnv(t), "final_checks"); !strings.Contains(h, "Picture a seeded state (data a page shows) from a copy of the project under $KYRO_TMP") {
		t.Fatal(h)
	}
}
