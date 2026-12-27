//go:build windows

package ui

import (
	"encoding/binary"
	"image/color"
	"testing"
)

// A screen capture's bitmap (32 bits a pixel, bottom row first) reads as
// its picture, the right way up and opaque.
func TestDecodeDIB(t *testing.T) {
	const w, h = 2, 2
	b := make([]byte, 40+w*h*4)
	le := binary.LittleEndian
	le.PutUint32(b[0:], 40)
	le.PutUint32(b[4:], w)
	le.PutUint32(b[8:], h) // bottom-up
	le.PutUint16(b[12:], 1)
	le.PutUint16(b[14:], 32)
	px := func(x, y int, bl, g, r byte) { // y counted from the bottom
		o := 40 + (y*w+x)*4
		b[o], b[o+1], b[o+2], b[o+3] = bl, g, r, 0
	}
	px(0, 1, 0, 0, 255) // top left: red
	px(1, 0, 255, 0, 0) // bottom right: blue
	img, err := decodeDIB(b)
	if err != nil {
		t.Fatal(err)
	}
	if c := img.At(0, 0); c != (color.NRGBA{255, 0, 0, 255}) {
		t.Fatalf("top left %v", c)
	}
	if c := img.At(1, 1); c != (color.NRGBA{0, 0, 255, 255}) {
		t.Fatalf("bottom right %v", c)
	}
	if _, err := decodeDIB(b[:30]); err == nil {
		t.Fatal("a short bitmap was read")
	}
}
