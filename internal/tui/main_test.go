package tui

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/muesli/termenv"

	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Tests answer boxes the moment they open; the settle time that keeps a
// person's typing out of a box is tested on its own. The terminal the
// tests run in is told nothing, whether or not their output is one: what
// a terminal is told is tested on its own too. git runs as a fresh install
// would, without the user's own settings.
func TestMain(m *testing.M) {
	boxSettle = 0
	// The logo moves as on a terminal with colour, whatever the tests'
	// output is, and its opening plays only where a test looks at it.
	motionProfile = func() termenv.Profile { return termenv.TrueColor }
	openingPlays = false
	// Nor do the settings of the person running them still it or change
	// its glyphs: no reduced motion, no dumb terminal (an ssh command has
	// one), the full glyphs, and the console's font never read (Windows'
	// own console host). A test of those sets them itself.
	os.Unsetenv("KYRO_REDUCE_MOTION")
	os.Unsetenv("KYRO_GLYPHS")
	if os.Getenv("TERM") == "dumb" {
		os.Setenv("TERM", "xterm-256color")
	}
	fontOnce.Do(func() {})
	signalCaps = func() termCaps { return termCaps{} }
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	// Nothing opens on the screen of the computer the tests run on.
	openTarget = func(string) error { return nil }
	canOpenHere = func() (bool, string) { return false, "no display" }
	benchPicture = func(ctx context.Context, env *tools.Env, target string, w, h int, wait time.Duration) (tools.Shot, error) {
		return tools.Shot{PNG: []byte("\x89PNG")}, nil
	}
	// Kyro's own folder is the tests' own: a setting a test saves (the
	// pictures choice in /settings) never lands in the user's
	// ~/.kyro/settings.json. A test that wants a folder of its own sets
	// KYRO_HOME itself.
	home, err := os.MkdirTemp("", "kyro-tui-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv("KYRO_HOME", home)
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}
