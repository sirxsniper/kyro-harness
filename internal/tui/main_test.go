package tui

import (
	"os"
	"testing"
)

// Tests answer boxes the moment they open; the settle time that keeps a
// person's typing out of a box is tested on its own. The terminal the
// tests run in is told nothing, whether or not their output is one: what
// a terminal is told is tested on its own too. git runs as a fresh install
// would, without the user's own settings.
func TestMain(m *testing.M) {
	boxSettle = 0
	signalCaps = func() termCaps { return termCaps{} }
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Exit(m.Run())
}
