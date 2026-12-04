// Package picture makes pictures small enough to send to a model. A
// picture larger than MaxEdge pixels on its long edge costs thousands of
// prompt tokens and a slow read on a local model, and shows a layout no
// better: it is scaled down, keeping its shape and its format.
package picture

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"image/png"
	"math"
	"strings"
)

// MaxEdge is the most pixels a picture sent to a model has on its long edge.
const MaxEdge = 2000

// jpegQuality is the quality a scaled JPEG is written at.
const jpegQuality = 85

// maxPixels is the largest picture read to be scaled: one larger is left
// as it is rather than filling the memory to decode it.
const maxPixels = 64 << 20

// Fit returns the picture scaled down to at most MaxEdge pixels on its long
// edge, in the same format: a PNG stays a PNG, a JPEG a JPEG. A picture
// small enough, of another format (GIF, WebP), not of the format its type
// names, or that cannot be read comes back as it is. note says what was
// done ("scaled from 4000×3000 to 2000×1500"), or is "" when nothing was.
func Fit(mime string, data []byte) (out []byte, note string) {
	format := map[string]string{"image/png": "png", "image/jpeg": "jpeg", "image/jpg": "jpeg"}[strings.ToLower(mime)]
	if format == "" {
		return data, ""
	}
	cfg, got, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || got != format {
		return data, ""
	}
	w, h := cfg.Width, cfg.Height
	long := max(w, h)
	if long <= MaxEdge || w <= 0 || h <= 0 || int64(w)*int64(h) > maxPixels {
		return data, ""
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data, ""
	}
	dw, dh := size(w, h)
	dst := scale(src, dw, dh)
	var b bytes.Buffer
	if format == "png" {
		err = png.Encode(&b, dst)
	} else {
		err = jpeg.Encode(&b, dst, &jpeg.Options{Quality: jpegQuality})
	}
	if err != nil {
		return data, ""
	}
	return b.Bytes(), fmt.Sprintf("scaled from %d×%d to %d×%d", w, h, dw, dh)
}

// FitURL is Fit for a picture written as a base64 data URL; another URL
// comes back as it is.
func FitURL(u string) string {
	head, body, ok := strings.Cut(u, ",")
	if !ok || !strings.HasPrefix(head, "data:") || !strings.HasSuffix(head, ";base64") {
		return u
	}
	mime := strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64")
	data, err := base64.StdEncoding.DecodeString(body)
	if err != nil {
		return u
	}
	out, note := Fit(mime, data)
	if note == "" {
		return u
	}
	return head + "," + base64.StdEncoding.EncodeToString(out)
}

// size is w by h scaled so the long edge is MaxEdge, the shape kept.
func size(w, h int) (int, int) {
	if w >= h {
		return MaxEdge, max(1, int(math.Round(float64(h)*MaxEdge/float64(w))))
	}
	return max(1, int(math.Round(float64(w)*MaxEdge/float64(h)))), MaxEdge
}

// tap is one source pixel's share of a pixel scaled down.
type tap struct {
	at int
	w  float32
}

// taps gives each of m pixels the n source pixels it covers, each weighted
// by how much of it is covered (the shares of one pixel add up to 1).
func taps(n, m int) [][]tap {
	s := float64(n) / float64(m)
	out := make([][]tap, m)
	for x := range m {
		lo, hi := float64(x)*s, float64(x+1)*s
		for i := int(lo); i < n && float64(i) < hi; i++ {
			if c := math.Min(hi, float64(i+1)) - math.Max(lo, float64(i)); c > 0 {
				out[x] = append(out[x], tap{i, float32(c / s)})
			}
		}
	}
	return out
}

// scale scales src down to dw by dh, each pixel the average of the source
// area it covers. The colours are averaged with their alpha applied, so a
// clear pixel lends no colour to its neighbours.
func scale(src image.Image, dw, dh int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	xt, yt := taps(sw, dw), taps(sh, dh)
	row := image.NewRGBA(image.Rect(0, 0, sw, 1))
	// across is one source row scaled across, kept for the next output row,
	// which may start on the same source row.
	across := func(j int, into []float32) {
		draw.Draw(row, row.Rect, src, image.Pt(b.Min.X, b.Min.Y+j), draw.Src)
		for x, ts := range xt {
			var r, g, bl, a float32
			for _, t := range ts {
				p := row.Pix[t.at*4 : t.at*4+4 : t.at*4+4]
				r += float32(p[0]) * t.w
				g += float32(p[1]) * t.w
				bl += float32(p[2]) * t.w
				a += float32(p[3]) * t.w
			}
			into[x*4], into[x*4+1], into[x*4+2], into[x*4+3] = r, g, bl, a
		}
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	line, acc := make([]float32, dw*4), make([]float32, dw*4)
	last := -1
	for y, ts := range yt {
		clear(acc)
		for _, t := range ts {
			if t.at != last {
				across(t.at, line)
				last = t.at
			}
			for i, v := range line {
				acc[i] += v * t.w
			}
		}
		out := dst.Pix[y*dst.Stride : y*dst.Stride+dw*4]
		for i, v := range acc {
			out[i] = uint8(min(max(v+0.5, 0), 255))
		}
	}
	return dst
}
