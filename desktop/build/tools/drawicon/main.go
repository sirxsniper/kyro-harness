// Command drawicon draws Kyro Desktop's icon, its own KYRO mark: a K of
// light, cyan to blue, on a deep navy tile, with a spark where its strokes
// meet. It writes a square PNG of the size asked for; the Windows icon is
// made from it (wails3 generate icons). Run from desktop/:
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

type pt struct{ x, y float64 }

// capsule is a stroke: a segment with round ends.
type capsule struct {
	a, b pt
	r    float64
}

func (c capsule) dist(p pt) float64 {
	vx, vy := c.b.x-c.a.x, c.b.y-c.a.y
	wx, wy := p.x-c.a.x, p.y-c.a.y
	t := (wx*vx + wy*vy) / (vx*vx + vy*vy)
	t = math.Max(0, math.Min(1, t))
	dx, dy := p.x-(c.a.x+t*vx), p.y-(c.a.y+t*vy)
	return math.Hypot(dx, dy) - c.r
}

// roundRect is the distance to a rounded square of side 1, corner radius r,
// centred at 0.5,0.5 (negative inside).
func roundRect(p pt, r float64) float64 {
	qx := math.Abs(p.x-0.5) - (0.5 - r)
	qy := math.Abs(p.y-0.5) - (0.5 - r)
	ox, oy := math.Max(qx, 0), math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - r
}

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
	navyTop = color.NRGBA{0x13, 0x22, 0x3A, 0xFF}
	navyBot = color.NRGBA{0x07, 0x0D, 0x18, 0xFF}
	cyan    = color.NRGBA{0x36, 0xD1, 0xDC, 0xFF}
	blue    = color.NRGBA{0x5B, 0x86, 0xE5, 0xFF}
	white   = color.NRGBA{0xF4, 0xFB, 0xFF, 0xFF}
)

func main() {
	size := flag.Int("size", 1024, "the icon's side, in pixels")
	out := flag.String("o", "appicon.png", "the PNG to write")
	flag.Parse()
	n := *size
	img := image.NewNRGBA(image.Rect(0, 0, n, n))
	// The K: a stem and two arms meeting at the spark, in a tile's units.
	stroke := 0.072
	stem := capsule{pt{0.335, 0.255}, pt{0.335, 0.745}, stroke}
	upper := capsule{pt{0.43, 0.505}, pt{0.665, 0.255}, stroke}
	lower := capsule{pt{0.47, 0.545}, pt{0.665, 0.745}, stroke}
	spark := pt{0.455, 0.52}
	const ss = 4 // samples per side
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			var tile, glyph, glow float64
			for sy := 0; sy < ss; sy++ {
				for sx := 0; sx < ss; sx++ {
					p := pt{(float64(x) + (float64(sx)+0.5)/ss) / float64(n), (float64(y) + (float64(sy)+0.5)/ss) / float64(n)}
					if roundRect(p, 0.225) <= 0 {
						tile++
					}
					d := math.Min(stem.dist(p), math.Min(upper.dist(p), lower.dist(p)))
					if d <= 0 {
						glyph++
					}
					if s := math.Hypot(p.x-spark.x, p.y-spark.y); s < 0.05 {
						glow++
					}
				}
			}
			tile /= ss * ss
			glyph /= ss * ss
			glow /= ss * ss
			if tile == 0 {
				continue
			}
			u, v := float64(x)/float64(n), float64(y)/float64(n)
			c := mix(navyTop, navyBot, (u+v)/2)
			// A soft light behind the K.
			halo := math.Max(0, 1-math.Hypot(u-0.47, v-0.5)/0.42)
			c = mix(c, color.NRGBA{0x17, 0x3A, 0x5C, 0xFF}, halo*halo*0.75)
			c.A = uint8(tile*255 + 0.5)
			if glyph > 0 {
				g := mix(cyan, blue, (u-0.3)/0.4*0.6+(v-0.25)/0.5*0.4)
				c = over(c, g, glyph*tile)
			}
			if glow > 0 {
				c = over(c, white, glow*0.95*tile)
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
