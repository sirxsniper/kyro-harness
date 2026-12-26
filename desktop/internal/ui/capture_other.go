//go:build !windows

package ui

import "errors"

// capturePNG: capturing part of the screen is Windows' for now (GNOME's
// screenshot portal comes with the Linux build).
func capturePNG() ([]byte, error) {
	return nil, errors.New("capturing part of the screen is not offered on this system yet")
}
