package tui

import (
	"os"
	"testing"
)

// Tests answer boxes the moment they open; the settle time that keeps a
// person's typing out of a box is tested on its own.
func TestMain(m *testing.M) {
	boxSettle = 0
	os.Exit(m.Run())
}
