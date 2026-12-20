package tui

import (
	"os"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// What moves only to look good (the logo's opening, its band and wave, the
// light round the CODE chip, Bypass's flowing border) stays still when the
// user asks for less motion (/settings → Motion: reduced, or
// KYRO_REDUCE_MOTION), and where it cannot be seen as meant: with no colour
// (NO_COLOR) or on a dumb terminal. What says that something runs (the
// working spinner) turns whatever this says.

// motionReduced is the Motion setting: reduced keeps the screen still.
var motionReduced atomic.Bool

// setMotion takes the Motion setting ("" or "full", "reduced").
func setMotion(v string) { motionReduced.Store(strings.EqualFold(strings.TrimSpace(v), "reduced")) }

// motionProfile is the colour profile motion is judged by: the one the
// screen draws with (tests set their own).
var motionProfile = func() termenv.Profile { return lipgloss.ColorProfile() }

// motionOK reports whether decorative motion may run: the Motion setting is
// not reduced, KYRO_REDUCE_MOTION is not set (or is 0), the screen draws
// in colour and the terminal is not a dumb one.
func motionOK() bool {
	if motionReduced.Load() {
		return false
	}
	if v := strings.TrimSpace(os.Getenv("KYRO_REDUCE_MOTION")); v != "" && v != "0" {
		return false
	}
	if os.Getenv("TERM") == "dumb" {
		return false
	}
	return motionProfile() != termenv.Ascii
}

// glyphsSafe reports whether the logo is drawn with the glyphs every
// console font has (▀ ▄ █ ▌ ▐, and · for dust) rather than quadrant blocks,
// eighth blocks and braille: KYRO_GLYPHS=safe, or Windows' own console
// host (no Windows Terminal, VS Code, ConEmu, Alacritty or WezTerm) with a
// font that is not a Cascadia one, as Consolas and Lucida Console have
// none of them. KYRO_GLYPHS=full draws the full logo anywhere.
func glyphsSafe() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("KYRO_GLYPHS"))) {
	case "safe":
		return true
	case "full":
		return false
	}
	if runtime.GOOS != "windows" || !consoleHost() {
		return false
	}
	face := consoleFont()
	return face != "" && !strings.Contains(strings.ToLower(face), "cascadia")
}

// consoleHost reports Windows' own console host: no terminal that says
// it is one.
func consoleHost() bool {
	for _, v := range []string{"WT_SESSION", "TERM_PROGRAM", "ConEmuANSI"} {
		if os.Getenv(v) != "" {
			return false
		}
	}
	for _, e := range os.Environ() {
		if strings.HasPrefix(e, "ALACRITTY_") || strings.HasPrefix(e, "WEZTERM_") {
			return false
		}
	}
	return true
}

var (
	fontOnce sync.Once
	fontFace string
)

// consoleFont is the console's font face, read once ("" when it cannot be
// read, or off Windows).
func consoleFont() string {
	fontOnce.Do(func() { fontFace = consoleFontFace() })
	return fontFace
}

// LogoGlyphs says which glyphs the logo is drawn with here, for kyro
// doctor: safe, and the console's font when it is known.
func LogoGlyphs() (safe bool, face string) {
	safe = glyphsSafe()
	if safe && consoleHost() {
		face = consoleFont()
	}
	return safe, face
}
