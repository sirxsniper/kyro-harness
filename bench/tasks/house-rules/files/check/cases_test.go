package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"parcels/settings"
)

// TestCases runs every case of cases/*.txt.
func TestCases(t *testing.T) {
	files, _ := filepath.Glob("../cases/*.txt")
	n := 0
	for _, name := range files {
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var shipment []string
		for i, line := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
			want, verdict := strings.CutPrefix(line, "> ")
			switch {
			case verdict:
				n++
				if got := Text(strings.Join(shipment, "\n"), settings.Default()); got != want {
					t.Errorf("%s:%d: got %q, want %q", filepath.Base(name), i+1, got, want)
				}
				shipment = nil
			case line != "" && line[0] != '#':
				shipment = append(shipment, line)
			}
		}
	}
	if n < 7 {
		t.Errorf("only %d cases", n)
	}
}
