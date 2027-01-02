//go:build darwin

package ui

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"
)

// Part of the screen and the clipboard's picture on a Mac, with macOS's own
// tools by their paths: screencapture (the Cmd Shift 4 one) and osascript.

// captureWait is how long the window waits for the part to be chosen.
const captureWait = 2 * time.Minute

// screencaptureArgs: interactive (-i: drag a part, Space then a click for a
// window, Esc for none), silent (-x), a window without its shadow (-o).
func screencaptureArgs(file string) []string { return []string{"-i", "-x", "-o", file} }

// capturePNG lets the user choose part of the screen and gives it as a PNG
// (nil when none was chosen in time). macOS asks once for Screen Recording
// for Kyro Desktop; until it is allowed, the part shows the desktop only.
func capturePNG() ([]byte, error) {
	f, err := os.CreateTemp("", "kyro-desktop-capture-*.png")
	if err != nil {
		return nil, err
	}
	p := f.Name()
	f.Close()
	defer os.Remove(p)
	ctx, cancel := context.WithTimeout(context.Background(), captureWait)
	defer cancel()
	if err := exec.CommandContext(ctx, "/usr/sbin/screencapture", screencaptureArgs(p)...).Run(); err != nil && ctx.Err() == nil {
		var exit *exec.ExitError
		if !errors.As(err, &exit) {
			return nil, errors.New("macOS's screenshot tool could not start: " + err.Error())
		}
	}
	b, err := os.ReadFile(p)
	if err != nil || len(b) == 0 {
		return nil, nil // Esc, or nothing chosen in time
	}
	return b, nil
}

// clipboardPNG is the picture on the clipboard as a PNG (nil when there is
// none): AppleScript's PNG form of it, which it makes from a TIFF or a PDF
// too, written out as «data PNGf…» hex.
func clipboardPNG() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/osascript", "-e", "the clipboard as «class PNGf»").Output()
	if err != nil {
		return nil, nil // no picture on it (AppleScript cannot make one of it)
	}
	return pngOfAppleScript(out)
}

// pngOfAppleScript reads osascript's «data PNGf89504E47…» (nil for
// anything else).
func pngOfAppleScript(out []byte) ([]byte, error) {
	s := strings.TrimSpace(string(out))
	const pre, post = "«data PNGf", "»"
	if !strings.HasPrefix(s, pre) || !strings.HasSuffix(s, post) {
		return nil, nil
	}
	b, err := hex.DecodeString(s[len(pre) : len(s)-len(post)])
	if err != nil {
		return nil, errors.New("the clipboard's picture could not be read")
	}
	if !bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")) {
		return nil, nil
	}
	return b, nil
}
