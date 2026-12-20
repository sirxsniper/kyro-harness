//go:build !windows

package tui

// consoleFontFace is the console host's font: only Windows has one Kyro
// can read.
func consoleFontFace() string { return "" }
