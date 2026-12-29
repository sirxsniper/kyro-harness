package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"
)

// withOrientation is a JPEG with an EXIF APP1 segment saying orientation o
// right after its start.
func withOrientation(t *testing.T, img image.Image, o uint16) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	tiff := []byte("II*\x00\x08\x00\x00\x00")
	ifd := make([]byte, 2+12+4)
	binary.LittleEndian.PutUint16(ifd[0:], 1)
	binary.LittleEndian.PutUint16(ifd[2:], 0x0112)
	binary.LittleEndian.PutUint16(ifd[4:], 3)
	binary.LittleEndian.PutUint32(ifd[6:], 1)
	binary.LittleEndian.PutUint16(ifd[10:], o)
	payload := append(append([]byte("Exif\x00\x00"), tiff...), ifd...)
	seg := []byte{0xFF, 0xE1, 0, 0}
	binary.BigEndian.PutUint16(seg[2:], uint16(len(payload)+2))
	seg = append(seg, payload...)
	data := b.Bytes()
	return append(append(append([]byte{}, data[:2]...), seg...), data[2:]...)
}

// A photo stored lying on its side (orientation 6: turn it a quarter
// clockwise) comes out upright: its sides swapped, its top where the
// stored left was.
func TestFitBoxTurnsAPhotoUpright(t *testing.T) {
	// 200 wide, 100 tall: the left half red, the right half blue. Turned a
	// quarter clockwise it is 100 wide and 200 tall, red on top.
	src := image.NewRGBA(image.Rect(0, 0, 200, 100))
	for y := range 100 {
		for x := range 200 {
			c := color.RGBA{220, 20, 20, 255}
			if x >= 100 {
				c = color.RGBA{20, 20, 220, 255}
			}
			src.Set(x, y, c)
		}
	}
	data := withOrientation(t, src, 6)
	if Orientation(data) != 6 {
		t.Fatalf("orientation read %d", Orientation(data))
	}
	if w, h, ok := Size(data); !ok || w != 100 || h != 200 {
		t.Fatalf("Size: %d×%d %v", w, h, ok)
	}
	out, w, h, note, err := FitBox("image/jpeg", data, 2048, 4<<20)
	if err != nil || w != 100 || h != 200 || note != "turned upright" {
		t.Fatalf("%d×%d %q %v", w, h, note, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 200 {
		t.Fatalf("decoded %v", b)
	}
	if Orientation(out) != 1 {
		t.Fatal("the written picture still says it is turned")
	}
	top, bottom := img.At(50, 20), img.At(50, 180)
	if r, _, bl, _ := top.RGBA(); r>>8 < 150 || bl>>8 > 100 {
		t.Errorf("top is not red: %v", top)
	}
	if r, _, bl, _ := bottom.RGBA(); bl>>8 < 150 || r>>8 > 100 {
		t.Errorf("bottom is not blue: %v", bottom)
	}
	// Scaled too: turned first, then fitted to 120 on the long edge.
	_, w, h, note, err = FitBox("image/jpeg", data, 120, 0)
	if err != nil || w != 60 || h != 120 || note != "turned upright, scaled from 100×200 to 60×120" {
		t.Fatalf("scaled: %d×%d %q %v", w, h, note, err)
	}
}

// A PNG over the limits is scaled within both and keeps its alpha; one
// within them comes back as it is.
func TestFitBoxKeepsAPNGsAlpha(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 4000, 3000))
	for i := 3; i < len(src.Pix); i += 4 {
		src.Pix[i-3], src.Pix[i] = 200, 0 // clear everywhere
	}
	for y := 1000; y < 2000; y++ { // a solid band in the middle
		for x := range 4000 {
			src.SetNRGBA(x, y, color.NRGBA{10, 200, 10, 255})
		}
	}
	var b bytes.Buffer
	png.Encode(&b, src)
	out, w, h, note, err := FitBox("image/png", b.Bytes(), 2048, 4<<20)
	if err != nil || w != 2048 || h != 1536 || note != "scaled from 4000×3000 to 2048×1536" {
		t.Fatalf("%d×%d %q %v", w, h, note, err)
	}
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(10, 10).RGBA(); a != 0 {
		t.Errorf("the clear corner has alpha %d", a)
	}
	if _, g, _, a := img.At(1000, 768).RGBA(); a>>8 != 255 || g>>8 < 150 {
		t.Errorf("the band: %v", img.At(1000, 768))
	}
	// The pixel cap alone: 1 MP for a 4000×3000 picture.
	_, w, h, _, err = FitBox("image/png", b.Bytes(), 0, 1<<20)
	if err != nil || w*h > 1<<20 || w < 1170 || h < 880 {
		t.Fatalf("1 MP: %d×%d %v", w, h, err)
	}
	small := image.NewNRGBA(image.Rect(0, 0, 64, 48))
	b.Reset()
	png.Encode(&b, small)
	if out, w, h, note, err := FitBox("image/png", b.Bytes(), 2048, 4<<20); err != nil || !bytes.Equal(out, b.Bytes()) || w != 64 || h != 48 || note != "" {
		t.Fatalf("a small one was changed: %d×%d %q %v", w, h, note, err)
	}
}

// webp is a lossless WebP header of w by h (the rest of the file is not
// read).
func webp(w, h int) []byte {
	b := make([]byte, 40)
	copy(b, "RIFF")
	copy(b[8:], "WEBPVP8L")
	b[20] = 0x2f
	binary.LittleEndian.PutUint32(b[21:], uint32(w-1)|uint32(h-1)<<14)
	return b
}

// A WebP is never scaled: within the limits it goes as it is, over them it
// is refused; anything else is not a picture.
func TestFitBoxWebP(t *testing.T) {
	small := webp(800, 600)
	if out, w, h, _, err := FitBox("image/webp", small, 2048, 4<<20); err != nil || !bytes.Equal(out, small) || w != 800 || h != 600 {
		t.Fatalf("small: %d×%d %v", w, h, err)
	}
	if _, w, h, _, err := FitBox("image/webp", webp(3000, 2000), 2048, 4<<20); !errors.Is(err, ErrWebPTooBig) || w != 3000 || h != 2000 {
		t.Fatalf("large: %d×%d %v", w, h, err)
	}
	if _, _, _, _, err := FitBox("", []byte("<html>not a picture</html>"), 2048, 0); !errors.Is(err, ErrNotPicture) {
		t.Fatalf("html: %v", err)
	}
	vp8x := make([]byte, 30)
	copy(vp8x, "RIFF")
	copy(vp8x[8:], "WEBPVP8X")
	vp8x[24], vp8x[25], vp8x[27], vp8x[28] = 0xFF, 0x03, 0xFF, 0x01 // 1024 by 512
	if w, h, ok := WebPSize(vp8x); !ok || w != 1024 || h != 512 {
		t.Fatalf("VP8X: %d×%d %v", w, h, ok)
	}
}
