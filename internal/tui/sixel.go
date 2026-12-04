package tui

import (
	"image"
	"strconv"
	"strings"
)

// encodeSixel is img as a sixel image: its colours brought to the 216 of a
// six-step cube, which a small picture shows well enough, and pixels that
// are mostly transparent left as the background is (P2 = 1). Each band of
// six pixel rows is written one colour at a time, each a run of sixel
// characters with repeats folded (!n), back to the band's start ($)
// before the next colour and down to the next band (-) after the last.
func encodeSixel(img *image.NRGBA) string {
	w, h := img.Rect.Dx(), img.Rect.Dy()
	var b strings.Builder
	b.WriteString("\x1bP0;1;0q\"1;1;" + strconv.Itoa(w) + ";" + strconv.Itoa(h))
	if w <= 0 || h <= 0 {
		return b.String() + "\x1b\\"
	}
	idx := make([]int16, w*h)
	var used [216]bool
	step := func(v uint8) int { return (int(v)*5 + 127) / 255 }
	for y := range h {
		row := img.Pix[y*img.Stride:]
		for x := range w {
			p := row[x*4 : x*4+4]
			if p[3] < 128 {
				idx[y*w+x] = -1
				continue
			}
			c := step(p[0])*36 + step(p[1])*6 + step(p[2])
			idx[y*w+x] = int16(c)
			used[c] = true
		}
	}
	for c, u := range used {
		if u {
			b.WriteString("#" + strconv.Itoa(c) + ";2;" + strconv.Itoa(c/36*20) + ";" + strconv.Itoa(c/6%6*20) + ";" + strconv.Itoa(c%6*20))
		}
	}
	bands := make([][]byte, 216) // a band's sixels, by colour
	var order []int
	var inBand [216]bool
	for y0 := 0; y0 < h; y0 += 6 {
		for _, c := range order {
			inBand[c] = false
		}
		order = order[:0]
		for k := 0; k < 6 && y0+k < h; k++ {
			for x := range w {
				c := idx[(y0+k)*w+x]
				if c < 0 {
					continue
				}
				if bands[c] == nil {
					bands[c] = make([]byte, w)
				}
				if !inBand[c] {
					inBand[c] = true
					order = append(order, int(c))
					clear(bands[c])
				}
				bands[c][x] |= 1 << k
			}
		}
		for i, c := range order {
			if i > 0 {
				b.WriteByte('$')
			}
			b.WriteString("#" + strconv.Itoa(c))
			sixelRuns(&b, bands[c])
		}
		if y0+6 < h {
			b.WriteByte('-')
		}
	}
	return b.String() + "\x1b\\"
}

// sixelRuns writes one colour's sixels across a band, repeats folded, with
// nothing after its last pixel.
func sixelRuns(b *strings.Builder, bits []byte) {
	end := len(bits)
	for end > 0 && bits[end-1] == 0 {
		end--
	}
	for i := 0; i < end; {
		j := i
		for j < end && bits[j] == bits[i] {
			j++
		}
		ch := byte(63 + bits[i])
		if n := j - i; n > 3 {
			b.WriteString("!" + strconv.Itoa(n))
			b.WriteByte(ch)
		} else {
			for range n {
				b.WriteByte(ch)
			}
		}
		i = j
	}
}
