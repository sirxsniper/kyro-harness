//go:build !windows && !darwin

package ui

import "errors"

// capturePNG: capturing part of the screen is Windows' for now (GNOME's
// screenshot portal comes with the Linux build).
func capturePNG() ([]byte, error) {
	return nil, errors.New("capturing part of the screen is not offered on this system yet")
}

// clipboardPNG: reading a picture from the clipboard is the WebView's
// paste on this system for now.
func clipboardPNG() ([]byte, error) {
	return nil, errors.New("reading a picture from the clipboard is not offered on this system yet")
}
