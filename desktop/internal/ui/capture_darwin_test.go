//go:build darwin

package ui

import (
	"bytes"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

// The attach menu's "Capture part of the screen" on a Mac: macOS's own
// screenshot tool, interactive and silent, into a file of the app's.
func TestMacCaptureArgs(t *testing.T) {
	if got := screencaptureArgs("/tmp/x.png"); !slices.Equal(got, []string{"-i", "-x", "-o", "/tmp/x.png"}) {
		t.Fatalf("screencapture %q", got)
	}
	if _, err := os.Stat("/usr/sbin/screencapture"); err != nil {
		t.Fatal(err)
	}
}

// "Paste from the clipboard" on a Mac: a picture put on the clipboard comes
// back as the same PNG's pixels; text on it is no picture. It writes the
// clipboard, so only where KYRO_TEST_CLIPBOARD=1 says it may.
func TestMacClipboardPicture(t *testing.T) {
	if os.Getenv("KYRO_TEST_CLIPBOARD") != "1" {
		t.Skip("it takes over the clipboard: KYRO_TEST_CLIPBOARD=1 (macos-build.yml sets it)")
	}
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Set(1, 1, color.RGBA{R: 200, G: 10, B: 30, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(t.TempDir(), "p.png")
	if err := os.WriteFile(f, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("/usr/bin/osascript", "-e", `set the clipboard to (read (POSIX file "`+f+`") as «class PNGf»)`).CombinedOutput(); err != nil {
		t.Skipf("no clipboard here: %v %s", err, out)
	}
	b, err := clipboardPNG()
	if err != nil || b == nil {
		t.Fatalf("clipboardPNG: %d bytes, %v", len(b), err)
	}
	got, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds().Dx() != 3 || got.Bounds().Dy() != 2 {
		t.Fatalf("size %v", got.Bounds())
	}
	if r, g, _, _ := got.At(1, 1).RGBA(); r>>8 < 150 || g>>8 > 60 {
		t.Fatalf("pixel %v", got.At(1, 1))
	}
	if err := exec.Command("/usr/bin/osascript", "-e", `set the clipboard to "just text"`).Run(); err != nil {
		t.Fatal(err)
	}
	if b, err := clipboardPNG(); b != nil || err != nil {
		t.Fatalf("text read as a picture: %d bytes, %v", len(b), err)
	}
}

func TestMacAppleScriptPNG(t *testing.T) {
	sig := "89504E470D0A1A0A"
	if b, err := pngOfAppleScript([]byte("«data PNGf" + sig + "0000»\n")); err != nil || hex.EncodeToString(b[:8]) != "89504e470d0a1a0a" {
		t.Fatalf("%x %v", b, err)
	}
	for _, s := range []string{"", "just text", "«data TIFF4D4D»", "«data PNGf00»"} {
		if b, _ := pngOfAppleScript([]byte(s)); b != nil {
			t.Errorf("%q read as a PNG", s)
		}
	}
}
