package picture

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"testing"
)

func pngOf(t *testing.T, w, h int, alpha bool) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{uint8(x), uint8(y), 200, 255}
			if alpha && x < w/2 {
				c.A = 0
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func jpegOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{uint8(x), 90, uint8(y), 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func sizeOf(t *testing.T, data []byte) (int, int, string) {
	t.Helper()
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return cfg.Width, cfg.Height, format
}

func TestFitScalesALargePNGAndKeepsItAPNG(t *testing.T) {
	out, note := Fit("image/png", pngOf(t, 4000, 1000, false))
	w, h, format := sizeOf(t, out)
	if w != 2000 || h != 500 || format != "png" {
		t.Fatalf("got %d×%d %s, want 2000×500 png", w, h, format)
	}
	if note != "scaled from 4000×1000 to 2000×500" {
		t.Fatalf("note %q", note)
	}
}

func TestFitScalesATallJPEGAndKeepsItAJPEG(t *testing.T) {
	out, _ := Fit("image/jpeg", jpegOf(t, 1500, 3000))
	w, h, format := sizeOf(t, out)
	if w != 1000 || h != 2000 || format != "jpeg" {
		t.Fatalf("got %d×%d %s, want 1000×2000 jpeg", w, h, format)
	}
}

func TestFitKeepsTheShapeOfAnOddSize(t *testing.T) {
	out, _ := Fit("image/png", pngOf(t, 2880, 1800, false)) // a Retina screenshot
	if w, h, _ := sizeOf(t, out); w != 2000 || h != 1250 {
		t.Fatalf("got %d×%d, want 2000×1250", w, h)
	}
	out, _ = Fit("image/png", pngOf(t, 2001, 7, false))
	if w, h, _ := sizeOf(t, out); w != 2000 || h != 7 {
		t.Fatalf("got %d×%d, want 2000×7", w, h)
	}
}

func TestFitLeavesSmallPicturesAsTheyAre(t *testing.T) {
	for _, in := range [][]byte{pngOf(t, 800, 600, false), pngOf(t, 2000, 2000, false), jpegOf(t, 1999, 400)} {
		mime := "image/png"
		if _, _, f := sizeOf(t, in); f == "jpeg" {
			mime = "image/jpeg"
		}
		out, note := Fit(mime, in)
		if !bytes.Equal(out, in) || note != "" {
			t.Fatalf("a small picture changed (note %q)", note)
		}
	}
}

func TestFitLeavesOtherFormatsAndBadDataAsTheyAre(t *testing.T) {
	var g bytes.Buffer
	pal := image.NewPaletted(image.Rect(0, 0, 2400, 10), []color.Color{color.Black, color.White})
	if err := gif.Encode(&g, pal, nil); err != nil {
		t.Fatal(err)
	}
	big := pngOf(t, 3000, 10, false)
	for _, c := range []struct {
		mime string
		data []byte
	}{
		{"image/gif", g.Bytes()},
		{"image/webp", []byte("RIFF....WEBP")},
		{"image/jpeg", big}, // a PNG named as a JPEG
		{"image/png", []byte("not a picture")},
	} {
		if out, note := Fit(c.mime, c.data); !bytes.Equal(out, c.data) || note != "" {
			t.Fatalf("%s changed (note %q)", c.mime, note)
		}
	}
}

func TestFitKeepsClearPixelsClear(t *testing.T) {
	out, _ := Fit("image/png", pngOf(t, 4000, 40, true))
	img, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := img.At(100, 10).RGBA(); a != 0 {
		t.Fatalf("a clear pixel has alpha %d", a)
	}
	r, g, b, a := img.At(1900, 10).RGBA()
	if a != 0xffff || b>>8 < 195 || b>>8 > 205 {
		t.Fatalf("an opaque pixel came out as %d %d %d %d", r>>8, g>>8, b>>8, a>>8)
	}
}

func TestFitAveragesTheAreaEachPixelCovers(t *testing.T) {
	// Stripes one pixel wide, black and white, become an even grey.
	img := image.NewGray(image.Rect(0, 0, 4000, 4))
	for x := range 4000 {
		for y := range 4 {
			if x%2 == 0 {
				img.SetGray(x, y, color.Gray{255})
			}
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	out, _ := Fit("image/png", b.Bytes())
	got, err := png.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	if r, _, _, _ := got.At(1000, 1).RGBA(); r>>8 < 126 || r>>8 > 129 {
		t.Fatalf("grey %d, want about 128", r>>8)
	}
}

func TestFitURL(t *testing.T) {
	u := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 3000, 300, false))
	got := FitURL(u)
	data, err := base64.StdEncoding.DecodeString(got[len("data:image/png;base64,"):])
	if err != nil {
		t.Fatal(err)
	}
	if w, h, _ := sizeOf(t, data); w != 2000 || h != 200 {
		t.Fatalf("got %d×%d, want 2000×200", w, h)
	}
	small := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngOf(t, 30, 30, false))
	for _, u := range []string{small, "https://example.invalid/a.png", "data:image/png;base64,***"} {
		if FitURL(u) != u {
			t.Fatalf("%.40s changed", u)
		}
	}
}
