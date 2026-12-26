// Command drawicon draws Kyro Desktop's icon, the mark of the design spec
// (1a): a rounded dark tile with a thin window rule across its top and the
// pixel K of the KYRO wordmark in Kyro's blue-to-cyan gradient ("Kyro in a
// window"; never the CODE chip). It writes a square PNG of the size asked
// for; the Windows icon is made from it (wails3 generate icons). Run from
// desktop/:
//
//	go run ./build/tools/drawicon -size 1024 -o build/appicon.png
package main

import (
	"flag"
	"image"
	"image/color"
	"image/png"
	"log"
	"math"
	"os"
)

func mix(a, b color.NRGBA, t float64) color.NRGBA {
	t = math.Max(0, math.Min(1, t))
	l := func(x, y uint8) uint8 { return uint8(float64(x) + (float64(y)-float64(x))*t + 0.5) }
	return color.NRGBA{l(a.R, b.R), l(a.G, b.G), l(a.B, b.B), l(a.A, b.A)}
}

func over(dst, src color.NRGBA, cov float64) color.NRGBA {
	a := float64(src.A) / 255 * cov
	da := float64(dst.A) / 255
	oa := a + da*(1-a)
	if oa == 0 {
		return color.NRGBA{}
	}
	c := func(s, d uint8) uint8 {
		return uint8((float64(s)*a+float64(d)*da*(1-a))/oa + 0.5)
	}
	return color.NRGBA{c(src.R, dst.R), c(src.G, dst.G), c(src.B, dst.B), uint8(oa*255 + 0.5)}
}

var (
	tileFill = color.NRGBA{0x0E, 0x1A, 0x36, 0xFF}
	ruleCol  = color.NRGBA{0x5E, 0xD3, 0xE0, 0x59} // #5ED3E0 at 35%
	gradFrom = color.NRGBA{0x7F, 0xA5, 0xFF, 0xFF}
	gradTo   = color.NRGBA{0x5E, 0xD3, 0xE0, 0xFF}
)

// The mark of the design spec (1a), in its 32-unit square: the tile, its
// edge and the window rule across its top, and the pixel K of the KYRO
// wordmark at (10, 13), blue to cyan along (0,0)-(32,20).
var kRects = [][4]float64{
	{0, 0, 4, 2}, {8, 0, 4, 2}, {0, 2, 4, 2}, {7, 2, 4, 2}, {0, 4, 9, 2},
	{0, 6, 9, 2}, {0, 8, 4, 2}, {7, 8, 4, 2}, {0, 10, 4, 2}, {8, 10, 4, 2},
}

// roundRectAt is the distance to the rounded rectangle x0,y0,w,h with
// corner radius r (negative inside).
func roundRectAt(px, py, x0, y0, w, h, r float64) float64 {
	cx, cy := x0+w/2, y0+h/2
	qx := math.Abs(px-cx) - (w/2 - r)
	qy := math.Abs(py-cy) - (h/2 - r)
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

func main() {
	size := flag.Int("size", 1024, "the icon's side, in pixels")
	out := flag.String("o", "appicon.png", "the PNG to write")
	flag.Parse()
	n := *size
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	const ss = 4 // samples per side
	scale := 32 / float64(n)
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var tile, edge, rule, k float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					px := (float64(x) + (float64(sx)+0.5)/ss) * scale
					py := (float64(y) + (float64(sy)+0.5)/ss) * scale
					if roundRectAt(px, py, 0, 0, 32, 32, 8) <= 0 {
						tile++
					}
					// the edge: a 1-unit stroke on the rect 0.5,0.5,31,31 rx 7.5
					if math.Abs(roundRectAt(px, py, 0.5, 0.5, 31, 31, 7.5)) <= 0.5 {
						edge++
					}
					if px >= 5 && px <= 27 && py >= 8 && py <= 9 {
						rule++
					}
					kx, ky := px-10, py-13
					for _, r := range kRects {
						if kx >= r[0] && kx <= r[0]+r[2] && ky >= r[1] && ky <= r[1]+r[3] {
							k++
							break
						}
					}
				}
			}
			tile /= ss * ss
			edge /= ss * ss
			rule /= ss * ss
			k /= ss * ss
			if tile == 0 {
				continue
			}
			c := tileFill
			c.A = uint8(tile*255 + 0.5)
			if edge > 0 {
				c = over(c, ruleCol, edge*tile)
			}
			if rule > 0 {
				c = over(c, ruleCol, rule)
			}
			if k > 0 {
				// the gradient along (0,0)-(32,20), at the pixel's centre
				px, py := (float64(x)+0.5)*scale, (float64(y)+0.5)*scale
				t := (px*32 + py*20) / (32*32 + 20*20)
				c = over(c, mix(gradFrom, gradTo, t), k)
			}
			img.SetNRGBA(x, y, c)
		}
	}
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
