package tui

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

// gradientBar is a bar width cells wide, filled to fill (0 to 1) with a
// gradient from the accent colour to cyan, a bright head at its end, and a
// light band running along the filled part while it works. With 16 colours
// the filled part is the accent colour and nothing moves.
func gradientBar(width int, fill float64, frame int) string {
	few := !manyColours()
	n := fill * float64(width)
	full := int(n)
	band := -100
	if full > 4 && !few {
		band = (frame * 2) % (full + 16)
	}
	var b strings.Builder
	for i := 0; i < width; i++ {
		t := float64(i) / float64(max(width-1, 1))
		switch {
		case i < full:
			var col lipgloss.TerminalColor = cAccent
			if !few {
				col = gradientColour(cAccent, cCyan, t)
			}
			if d := i - band; d >= 0 && d < 6 {
				col = profileColour(blend(blend(hexOf(cAccent), hexOf(cCyan), t), "#FFFFFF", 0.45-0.06*float64(d)))
			}
			b.WriteString(lipgloss.NewStyle().Foreground(col).Render("━"))
		case i == full && n-float64(full) >= 0.5:
			var col lipgloss.TerminalColor = cAccent
			if !few {
				col = gradientColour(cAccent, cCyan, t)
			}
			b.WriteString(lipgloss.NewStyle().Foreground(col).Render("╸"))
		default:
			b.WriteString(lipgloss.NewStyle().Foreground(cTrack).Render("━"))
		}
	}
	return b.String()
}

// gradientColour is the colour t of the way (0 to 1) from one theme colour
// to another. With 256 colours it mixes the two colours the terminal shows
// and takes the nearest it has; with 16 it is the first colour up to half
// way and the second after.
func gradientColour(from, to lipgloss.CompleteAdaptiveColor, t float64) lipgloss.TerminalColor {
	if !manyColours() {
		if t < 0.5 {
			return from
		}
		return to
	}
	return profileColour(blend(hexOf(from), hexOf(to), t))
}

// manyColours reports whether the terminal shows true colour or 256 colours.
func manyColours() bool {
	p := lipgloss.ColorProfile()
	return p == termenv.TrueColor || p == termenv.ANSI256
}

// hexOf is the #rrggbb a theme colour shows as on this terminal: its own
// value in true colour, the colour of its index with 256 colours.
func hexOf(c lipgloss.CompleteAdaptiveColor) string {
	side := c.Light
	if lipgloss.HasDarkBackground() {
		side = c.Dark
	}
	if lipgloss.ColorProfile() == termenv.ANSI256 {
		if n, err := strconv.Atoi(side.ANSI256); err == nil && n >= 0 && n <= 255 {
			r, g, b, _ := ansi.IndexedColor(n).RGBA()
			return fmt.Sprintf("#%02X%02X%02X", r>>8, g>>8, b>>8)
		}
	}
	return longHex(side.TrueColor)
}

// profileColour is a #rrggbb colour as this terminal can show it: itself in
// true colour, the nearest of the 256 colours otherwise.
func profileColour(hex string) lipgloss.TerminalColor {
	if lipgloss.ColorProfile() == termenv.TrueColor {
		return lipgloss.Color(hex)
	}
	if i := index256("", hex); i != "" {
		return lipgloss.Color(i)
	}
	return lipgloss.Color(hex)
}

// shade is a theme colour's true-colour value on this terminal's background.
func shade(c lipgloss.CompleteAdaptiveColor) string {
	if lipgloss.HasDarkBackground() {
		return c.Dark.TrueColor
	}
	return c.Light.TrueColor
}

// blend mixes two #rrggbb colours: t=0 is a, t=1 is b. A colour that is not
// #rrggbb comes back as a.
func blend(a, b string, t float64) string {
	pa, oka := rgb(a)
	pb, okb := rgb(b)
	if !oka || !okb {
		return a
	}
	t = max(0, min(1, t))
	var out [3]int
	for i := range out {
		out[i] = int(math.Round(float64(pa[i]) + (float64(pb[i])-float64(pa[i]))*t))
	}
	return fmt.Sprintf("#%02X%02X%02X", out[0], out[1], out[2])
}

func rgb(s string) ([3]int, bool) {
	var c [3]int
	if len(s) != 7 || s[0] != '#' {
		return c, false
	}
	for i := range c {
		v, err := strconv.ParseUint(s[1+2*i:3+2*i], 16, 8)
		if err != nil {
			return c, false
		}
		c[i] = int(v)
	}
	return c, true
}
