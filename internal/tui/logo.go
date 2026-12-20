package tui

import (
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// The logo is KYRO in quarter-cell pixels: each letter is 12 pixels wide and
// 6 high, two pixels to a cell each way, so the word is 30 cells wide. Its
// colours run from the accent colour to cyan on a slight slant. Beside it,
// as in the banner (docs/brand/banner.svg, option e), CODE is written top
// to bottom in a chip as tall as KYRO: four letters need four rows, so with
// the chip KYRO sits half a row lower, its 6 pixel rows centred in 8, and
// the logo is 35 cells wide and 4 rows tall; without it, KYRO alone is 3
// rows. The chip is the first thing to give way when a row is short of
// room. The logo has four states:
//
//   - start: braille dust drifts in, condenses into dotted letters, and each
//     cell turns solid behind a soft bright front running left to right;
//     the chip grows from its top, its letters come top to bottom, and a
//     light runs once round its edge;
//   - idle: still;
//   - working: a slanted band of light crosses the letters every 4.8 s, and
//     the light runs round the chip after it;
//   - done: the letters turn to dots and resolve again in a quick wave, and
//     CODE's letters flash top to bottom.
//
// A frame is worked out from its state and t, the milliseconds since the
// state began, and nothing else: the same t always draws the same frame.

type logoState int

const (
	logoIdle logoState = iota
	logoStart
	logoWorking
	logoDone
)

const (
	logoWidth     = 30 // cells: four letters of 6 with gaps of 2
	logoChipCells = 5  // two blank cells, the left rail, the letter, the right rail
	logoWidth4    = logoWidth + logoChipCells
	logoIntro     = 2700 // ms the start state lasts; the chip's light has run round by then
	logoIntroKyro = 2300 // ms KYRO alone takes to settle
	logoDoneFor   = 800  // ms the done state lasts
	logoPeriod    = 4800 // ms from one band of light to the next
	logoBandFor   = 2200 // ms a band takes to cross
	logoWorkFor   = 2600 // ms of each period something moves: the band, then the chip's light
)

// The chip's moments: each row of it appears 100 ms after the one above
// from chipRowAt, each letter from chipLetterAt, and the light runs round
// it, one cell a frame, from chipLightAt in the opening and from
// chipWorkLight in each working period. After a turn its letters flash
// from chipDoneAt.
const (
	chipRowAt     = 1100
	chipLetterAt  = 1400
	chipLightAt   = 1700
	chipWorkLight = 1600
	chipDoneAt    = 400
)

// chipWord is the product's second word, one letter to a row.
var chipWord = [4]rune{'C', 'O', 'D', 'E'}

// chipRound is the chip's edge, clockwise from the top left, as (row,
// column of the chip): the way its light runs.
var chipRound = [10][2]int{{0, 2}, {0, 3}, {0, 4}, {1, 4}, {2, 4}, {3, 4}, {3, 3}, {3, 2}, {2, 2}, {1, 2}}

// The chip's rails: left and right one-eighth blocks.
const (
	chipLeft  = '▏'
	chipRight = '▕'
)

// logoLetters are K, Y, R and O, a row of pixels to a string.
var logoLetters = [4][6]string{
	{"####....####", "####...####.", "#########...", "#########...", "####...####.", "####....####"},
	{"####....####", ".####..####.", "..########..", "....####....", "....####....", "....####...."},
	{"###########.", "####....####", "####....####", "###########.", "####...####.", "####....####"},
	{".##########.", "####....####", "####....####", "####....####", "####....####", ".##########."},
}

// logoQuad is the quadrant block for each set of a cell's four pixels: top
// left 8, top right 4, bottom left 2, bottom right 1.
var logoQuad = []rune(" ▗▖▄▝▐▞▟▘▚▌▙▀▜▛█")

// logoSafeQuad is the same set drawn with the blocks every console font
// has: three or four pixels and the diagonals a full block, the top or
// bottom half, the left or right half, and a single pixel the half it is
// in.
var logoSafeQuad = []rune(" ▄▄▄▀▐██▀█▌█▀███")

// logoDotBit is the braille dot of each of a cell's four dot rows and two
// dot columns.
var logoDotBit = [4][2]int{{0x01, 0x08}, {0x02, 0x10}, {0x04, 0x20}, {0x40, 0x80}}

// logoTone is a cell's colour: k of the way from one theme colour to
// another, or one theme colour when to is nil. A blank cell has none.
type logoTone struct {
	from, to *lipgloss.CompleteAdaptiveColor
	k        float64
}

// logoCell is one cell of a frame: its glyph, its colour, its background
// (none when bg.from is nil), and whether it is bold and in reverse.
type logoCell struct {
	ch        rune
	tone      logoTone
	bg        logoTone
	bold, rev bool
}

// logoPlan is everything about KYRO that never changes, for a logo of
// rows rows: each cell's glyph, whether it has ink, its dotted twin, its
// place in the gradient and its moments in the start and done states, and
// every ink dot at braille size with where it drifts in from.
type logoPlan struct {
	rows   int
	px     [8][logoWidth * 2]bool
	quad   [4][logoWidth]int // the cell's pixels, as logoQuad counts them
	glyph  [4][logoWidth]rune
	ink    [4][logoWidth]bool
	dots   [4][logoWidth]int     // the braille dots of the cell's pixels
	f      [4][logoWidth]float64 // its place in the gradient, 0 to 1
	dust   [4][logoWidth]float64 // ms: when its dust begins
	lock   [4][logoWidth]float64 // ms: when it turns solid
	wave   [4][logoWidth]float64 // ms: when the done wave reaches it
	specks []logoSpeck
}

// logoSpeck is one ink dot at braille size and how it drifts in.
type logoSpeck struct {
	dc, dr int     // its dot column (0 to 59) and dot row
	h      float64 // how late it shows as the dust thickens
	ox, oy float64 // how far from its place it starts
}

// logoTab is KYRO alone, 3 rows; logoTab4 is KYRO half a row lower in 4
// rows, beside the chip.
var logoTab, logoTab4 = planLogo(3), planLogo(4)

func planLogo(rows int) *logoPlan {
	p := &logoPlan{rows: rows}
	top := rows - 3 // pixel rows above the letters: none, or one when they are centred in 8
	for i, letter := range logoLetters {
		for y, row := range letter {
			for c := 0; c < len(row); c++ {
				if row[c] == '#' {
					p.px[top+y][i*(6+2)*2+c] = true
				}
			}
		}
	}
	on := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	// The slant: the lower rows sit further along the gradient, across the
	// same span in 3 rows and in 4.
	slant := 1.2
	if rows == 4 {
		slant = 0.8
	}
	span := float64(logoWidth-1) + 2.4
	for r := 0; r < rows; r++ {
		a, b := p.px[r*2], p.px[r*2+1]
		for x := 0; x < logoWidth; x++ {
			q := on(a[x*2])*8 + on(a[x*2+1])*4 + on(b[x*2])*2 + on(b[x*2+1])
			dots := 0
			for dr := 0; dr < 4; dr++ {
				for dc := 0; dc < 2; dc++ {
					if p.px[r*2+dr/2][x*2+dc] {
						dots |= logoDotBit[dr][dc]
					}
				}
			}
			p.quad[r][x], p.glyph[r][x], p.ink[r][x], p.dots[r][x] = q, logoQuad[q], q > 0, dots
			p.f[r][x] = clamp01((float64(x) + slant*float64(r)) / span)
			p.dust[r][x] = logoHash(x, r, 7) * 240
			p.lock[r][x] = float64(850+x*32) + logoHash(x, r, 9)*120
			p.wave[r][x] = float64(x*13) + logoHash(x, r, 11)*60
		}
	}
	for dr := 0; dr < rows*4; dr++ {
		for dc := 0; dc < logoWidth*2; dc++ {
			if p.px[dr/2][dc] {
				p.specks = append(p.specks, logoSpeck{dc: dc, dr: dr, h: logoHash(dc, dr, 1),
					ox: (logoHash(dc, dr, 2) - 0.5) * 18, oy: (logoHash(dc, dr, 3) - 0.5) * 7})
			}
		}
	}
	return p
}

// Logo returns the three lines of KYRO, still.
func Logo() []string { return logoRows(logoIdle, 0) }

// logoRows is KYRO's three lines in state s, t ms after it began.
func logoRows(s logoState, t int) []string {
	cells := logoCells(s, t)
	rows := make([]string, len(cells))
	for r := range cells {
		rows[r] = drawLogo(cells[r][:])
	}
	return rows
}

// logoRows4 is the logo with the chip, four lines 35 cells wide, in state
// s, t ms after it began.
func logoRows4(s logoState, t int) []string {
	cells := logoCells4(s, t)
	rows := make([]string, len(cells))
	for r := range cells {
		rows[r] = drawLogo(cells[r][:])
	}
	return rows
}

// logoCells is KYRO alone in state s, t ms after it began.
func logoCells(s logoState, t int) (out [3][logoWidth]logoCell) {
	all := logoTab.cells(s, t)
	copy(out[:], all[:3])
	return out
}

// logoCells4 is the logo with the chip in state s, t ms after it began.
func logoCells4(s logoState, t int) (out [4][logoWidth4]logoCell) {
	kyro := logoTab4.cells(s, t)
	chip := chipCells(s, t)
	for r := range out {
		copy(out[r][:logoWidth], kyro[r][:])
		copy(out[r][logoWidth:], chip[r][:])
	}
	return out
}

// cells is KYRO's frame in state s, t ms after it began.
func (p *logoPlan) cells(s logoState, t int) [4][logoWidth]logoCell {
	t = max(t, 0)
	switch s {
	case logoStart:
		return p.start(float64(t))
	case logoWorking:
		return p.working(t)
	case logoDone:
		return p.done(float64(t))
	}
	return p.settled()
}

// settled is the still logo.
func (p *logoPlan) settled() (out [4][logoWidth]logoCell) {
	for r := 0; r < p.rows; r++ {
		for x := range out[r] {
			out[r][x] = logoCell{ch: ' '}
			if p.ink[r][x] {
				out[r][x] = logoCell{ch: p.glyph[r][x], tone: logoGrad(p.f[r][x])}
			}
		}
	}
	return out
}

// start: each cell's dust drifts in from its own moment and thickens as it
// nears its place, until the cell locks solid with a bright head.
func (p *logoPlan) start(t float64) (out [4][logoWidth]logoCell) {
	if t >= logoIntroKyro {
		return p.settled()
	}
	var bits [4][logoWidth]int
	for _, d := range p.specks {
		cx, cr := d.dc/2, d.dr/4
		ds, lk := p.dust[cr][cx], p.lock[cr][cx]
		if t < ds || t >= lk {
			continue
		}
		q := (t - ds) / (lk - ds)
		if d.h > 0.1+0.9*smooth(q/0.65) {
			continue // the dust thickens as it nears its place
		}
		s := (1 - q) * (1 - q)
		rx, ry := roundHalfUp(float64(d.dc)+d.ox*s), roundHalfUp(float64(d.dr)+d.oy*s)
		if rx < 0 || rx >= logoWidth*2 || ry < 0 || ry >= p.rows*4 {
			continue
		}
		tx, tr := rx/2, ry/4
		if p.ink[tr][tx] && t >= p.lock[tr][tx] {
			continue // behind a cell that is solid already
		}
		bits[tr][tx] |= logoDotBit[ry%4][rx%2]
	}
	for r := 0; r < p.rows; r++ {
		for x := range out[r] {
			switch {
			case p.ink[r][x] && t >= p.lock[r][x]:
				out[r][x] = logoCell{ch: p.glyph[r][x], tone: logoFlash(p.f[r][x], t-p.lock[r][x])}
			case bits[r][x] != 0:
				tone := logoTone{from: &cFaint}
				if p.ink[r][x] {
					q := clamp01((t - p.dust[r][x]) / (p.lock[r][x] - p.dust[r][x]))
					tone = logoDust(p.f[r][x], 0.15+0.55*q)
				}
				out[r][x] = logoCell{ch: braille(bits[r][x]), tone: tone}
			default:
				out[r][x] = logoCell{ch: ' '}
			}
		}
	}
	return out
}

// working: a slanted band of light crosses the word, then it rests.
func (p *logoPlan) working(t int) (out [4][logoWidth]logoCell) {
	ph := t % logoPeriod
	if ph >= logoBandFor {
		return p.settled()
	}
	c := -4 + float64(logoWidth+8)*(float64(ph)/logoBandFor)
	for r := 0; r < p.rows; r++ {
		for x := range out[r] {
			if !p.ink[r][x] {
				out[r][x] = logoCell{ch: ' '}
				continue
			}
			d := float64(x) - (c + float64(1-r)*1.0)
			out[r][x] = logoCell{ch: p.glyph[r][x], tone: logoLift(p.f[r][x], 0.8*smooth(1-math.Abs(d)/2.6))}
		}
	}
	return out
}

// done: each cell turns to dots for one frame and resolves again, left to
// right.
func (p *logoPlan) done(t float64) (out [4][logoWidth]logoCell) {
	if t >= logoDoneFor {
		return p.settled()
	}
	for r := 0; r < p.rows; r++ {
		for x := range out[r] {
			if !p.ink[r][x] {
				out[r][x] = logoCell{ch: ' '}
				continue
			}
			at := p.wave[r][x]
			switch {
			case t < at-100:
				out[r][x] = logoCell{ch: p.glyph[r][x], tone: logoGrad(p.f[r][x])}
			case t < at:
				out[r][x] = logoCell{ch: braille(p.dots[r][x]), tone: logoTone{from: &cLight}}
			default:
				out[r][x] = logoCell{ch: p.glyph[r][x], tone: logoFlash(p.f[r][x], t-at)}
			}
		}
	}
	return out
}

// chipCells is the chip in state s, t ms after it began: two blank cells,
// then on each row the left rail, the letter and the right rail on the
// chip's fill. With 16 colours or none each row is " C " in the accent
// colour in reverse, as the chip used to be.
func chipCells(s logoState, t int) (out [4][logoChipCells]logoCell) {
	t = max(t, 0)
	few := !manyColours()
	fill := logoTone{from: &cInfoBG}
	for r := range out {
		for c := range out[r] {
			out[r][c] = logoCell{ch: ' '}
		}
		if s == logoStart && t < chipRowAt+100*r {
			continue // the chip grows from its top
		}
		letter := s != logoStart || t >= chipLetterAt+100*r
		var at int // how long the letter has been there, or since its flash
		switch s {
		case logoStart:
			at = t - (chipLetterAt + 100*r)
		case logoDone:
			at = t - (chipDoneAt + 100*r)
		default:
			at = 1000
		}
		if s == logoDone && at < 0 {
			at = 1000
		}
		if few {
			c := logoCell{ch: ' ', tone: logoTone{from: &cAccent}, bold: true, rev: true}
			out[r][2], out[r][3], out[r][4] = c, c, c
			if letter {
				out[r][3].ch = chipWord[r]
			}
			continue
		}
		rail := logoTone{&cAccent, &cCyan, round2(float64(r) / 3)}
		out[r][2] = logoCell{ch: chipLeft, tone: rail, bg: fill}
		out[r][4] = logoCell{ch: chipRight, tone: rail, bg: fill}
		out[r][3] = logoCell{ch: ' ', bg: fill}
		if letter {
			tone := logoTone{from: &cLight}
			if at < 100 {
				tone = logoTone{from: &cText} // its first frame
			}
			out[r][3] = logoCell{ch: chipWord[r], tone: tone, bg: fill, bold: true}
		}
	}
	head := -1
	switch ph := t % logoPeriod; {
	case s == logoStart && t >= chipLightAt && t < logoIntro:
		head = (t - chipLightAt) / 100
	case s == logoWorking && ph >= chipWorkLight && ph < logoWorkFor:
		head = (ph - chipWorkLight) / 100
	}
	if head < 0 || head >= len(chipRound) {
		return out
	}
	at := chipRound[head]
	cell := &out[at[0]][at[1]]
	switch {
	case few:
		cell.tone, cell.rev, cell.bold = logoTone{from: &cText}, true, true
	case at[1] == 3: // on a letter: the letter stays, in the text colour, on a lit fill
		cell.tone, cell.bg = logoTone{from: &cText}, logoTone{&cInfoBG, &cAccent, 0.35}
	default:
		cell.tone, cell.bg = logoTone{from: &cText}, logoTone{&cInfoBG, &cLight, 0.5}
	}
	if head > 0 && !few {
		tr := chipRound[head-1]
		if tr[1] != 3 { // the rail it just left, half lit
			trail := &out[tr[0]][tr[1]]
			trail.tone = logoTone{logoEnd(float64(tr[0]) / 3), &cText, 0.5}
		}
	}
	return out
}

// logoLine is the logo in one line, for a narrow or short window: KYRO in
// bold, in the same gradient letter by letter.
func logoLine(s logoState, t int) string {
	cells := logoLineCells(s, t)
	return drawLogo(cells[:])
}

// logoLineCells is the one-line logo in state s, t ms after it began.
func logoLineCells(s logoState, t int) [4]logoCell {
	t = max(t, 0)
	word := []rune("KYRO")
	var out [4]logoCell
	at := float64(t)
	for i := range out {
		f := float64(i) / float64(len(word)-1)
		out[i] = logoCell{ch: word[i], tone: logoGrad(f), bold: true}
		switch {
		case s == logoStart && t < 1200:
			lk := float64(300 + i*160)
			if at >= lk {
				out[i].tone = logoFlash(f, at-lk)
				continue
			}
			p := at / lk
			b := 0
			for k := 0; k < 8; k++ {
				if logoHash(t/100, i, 20+k) < 0.2+0.6*p {
					b |= 1 << k
				}
			}
			out[i] = logoCell{ch: ' '}
			if b != 0 {
				out[i] = logoCell{ch: braille(b), tone: logoDust(f, 0.2+0.5*p)}
			}
		case s == logoWorking && t%logoPeriod < logoBandFor:
			c := -2 + 7*(float64(t%logoPeriod)/logoBandFor)
			out[i].tone = logoLift(f, 0.8*smooth(1-math.Abs(float64(i)-c)/1.5))
		case s == logoDone && t < 600:
			if wave := float64(i * 80); at >= wave {
				out[i].tone = logoFlash(f, at-wave)
			}
		}
	}
	return out
}

// safeGlyph is r as drawn with the glyphs every console font has: a
// quadrant block as the nearest half or full block, braille dust as a
// middle dot, a rail as a blank cell on the chip's fill.
func safeGlyph(r rune) rune {
	switch {
	case r >= 0x2800 && r <= 0x28FF:
		if r == 0x2800 {
			return ' '
		}
		return '·'
	case r == chipLeft, r == chipRight:
		return ' '
	}
	for q, g := range logoQuad {
		if g == r {
			return logoSafeQuad[q]
		}
	}
	return r
}

// drawLogo draws a row of cells, a run of cells in one look at a time.
func drawLogo(row []logoCell) string {
	safe := glyphsSafe()
	var b strings.Builder
	for i := 0; i < len(row); {
		j := i + 1
		for j < len(row) && row[j].tone == row[i].tone && row[j].bg == row[i].bg && row[j].bold == row[i].bold && row[j].rev == row[i].rev {
			j++
		}
		var run strings.Builder
		for _, c := range row[i:j] {
			ch := c.ch
			if safe {
				ch = safeGlyph(ch)
			}
			run.WriteRune(ch)
		}
		c := row[i]
		if c.rev && lipgloss.ColorProfile() == termenv.Ascii {
			// With no colour the chip keeps its reverse and bold, which
			// lipgloss drops with the colours.
			b.WriteString("\x1b[1;7m" + run.String() + "\x1b[0m")
			i = j
			continue
		}
		if c.tone.from == nil && c.bg.from == nil && !c.bold && !c.rev {
			b.WriteString(run.String())
		} else {
			st := lipgloss.NewStyle().Bold(c.bold).Reverse(c.rev)
			if c.tone.from != nil {
				st = st.Foreground(c.tone.colour())
			}
			if c.bg.from != nil {
				st = st.Background(c.bg.colour())
			}
			b.WriteString(st.Render(run.String()))
		}
		i = j
	}
	return b.String()
}

// colour is the tone on this terminal. With 16 colours a mix of two theme
// colours is the nearer of them.
func (c logoTone) colour() lipgloss.TerminalColor {
	if c.to == nil {
		return *c.from
	}
	return gradientColour(*c.from, *c.to, c.k)
}

// logoGrad is the settled colour f of the way along the gradient.
func logoGrad(f float64) logoTone { return logoTone{&cAccent, &cCyan, round2(f)} }

// logoEnd is the end of the gradient f is nearer.
func logoEnd(f float64) *lipgloss.CompleteAdaptiveColor {
	if f < 0.5 {
		return &cAccent
	}
	return &cCyan
}

// logoLift is the gradient lifted k of the way to the light colour. Below a
// fifth of the way a cell keeps its gradient colour, so the band always
// reads as a clear lift and never as a shift in hue.
func logoLift(f, k float64) logoTone {
	if k < 0.2 {
		return logoGrad(f)
	}
	return logoTone{logoEnd(f), &cLight, round2(k)}
}

// logoDust is dust k of the way from the faint colour to its letter's.
func logoDust(f, k float64) logoTone { return logoTone{&cFaint, logoEnd(f), round2(k)} }

// logoFlash is a cell a ms after it turns solid: a soft bright head, then
// it settles.
func logoFlash(f, a float64) logoTone {
	switch {
	case a < 100:
		return logoTone{from: &cText}
	case a < 200:
		return logoTone{from: &cLight}
	case a < 300:
		return logoLift(f, 0.5)
	}
	return logoGrad(f)
}

// logoHash is a number from 0 up to 1 that depends on a, b and c alone: the
// dust looks scattered but falls the same way every time.
func logoHash(a, b, c int) float64 {
	h := uint32(a)*0x27d4eb2d ^ (uint32(b)+0x9e37)*0x165667b1 ^ (uint32(c)+0x7f4a)*0x61c88647
	h = (h ^ h>>15) * 0x2c1b3c6d
	h = (h ^ h>>12) * 0x297a2d39
	h ^= h >> 15
	return float64(h) / 4294967296
}

func braille(bits int) rune { return rune(0x2800 + bits) }

func clamp01(v float64) float64 { return min(1, max(0, v)) }

// smooth eases v (0 to 1) in and out.
func smooth(v float64) float64 {
	v = clamp01(v)
	return v * v * (3 - 2*v)
}

// roundHalfUp rounds to the nearest whole number, a half up.
func roundHalfUp(v float64) int {
	f := math.Floor(v)
	if v-f >= 0.5 {
		f++
	}
	return int(f)
}

// round2 is v (0 to 1) to two decimal places.
func round2(v float64) float64 { return float64(roundHalfUp(clamp01(v)*100)) / 100 }

// logoTimes are when the logo's intro and its last done wave began, and the
// clock the logo reads (nil: time.Now; tests set it).
type logoTimes struct {
	opened, done time.Time
	clock        func() time.Time
}

// logoClock is the time the logo is drawn at.
func (m *model) logoClock() time.Time {
	if m.logo.clock != nil {
		return m.logo.clock()
	}
	return time.Now()
}

// logoNow is the state the logo shows and t, the time since that state
// began in whole 100 ms frames: start for its first 2.7 s from the first
// frame drawn, working while the main conversation's turn runs, done for
// 0.8 s after it ends, idle otherwise. A permission box or a question
// waits for the user, so the logo rests while one is open; t still counts
// from the turn's start, so the band comes back in step once it closes.
// Where motion is off (motionOK) it is always still.
func (m *model) logoNow() (logoState, int) {
	if !motionOK() {
		return logoIdle, 0
	}
	now := m.logoClock()
	frames := func(since time.Time) int { return int(now.Sub(since)/(100*time.Millisecond)) * 100 }
	switch {
	case !m.logo.opened.IsZero() && now.Sub(m.logo.opened) < logoIntro*time.Millisecond:
		return logoStart, frames(m.logo.opened)
	case m.running && m.agentTurn && m.perm == nil && m.ask == nil && !m.logo.done.After(m.turnStart):
		return logoWorking, frames(m.turnStart)
	case !m.logo.done.IsZero() && now.Sub(m.logo.done) < logoDoneFor*time.Millisecond:
		return logoDone, frames(m.logo.done)
	}
	return logoIdle, 0
}

// logoMoving reports whether the logo needs the screen timer: its intro or
// its done wave has not settled, and it is drawn afresh: in the full
// window, the work view's head, or the start banner while it plays in the
// inline screen. Idle never moves, and a turn keeps the timer running
// anyway.
func (m *model) logoMoving() bool {
	if !motionOK() || !(m.full || m.workShown() || m.intro != nil) {
		return false
	}
	s, _ := m.logoNow()
	return s == logoStart || s == logoDone
}

// logoKey is what the logo's frame now depends on, the same for every frame
// that is the still logo, so the header is drawn again when it moves.
type logoKey struct {
	s logoState
	t int
}

func logoKeyOf(s logoState, t int) logoKey {
	switch {
	case s == logoStart && t < logoIntro, s == logoDone && t < logoDoneFor, s == logoWorking && t%logoPeriod < logoWorkFor:
		return logoKey{s, t}
	}
	return logoKey{}
}
