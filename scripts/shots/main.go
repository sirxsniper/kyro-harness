// Command shots turns a terminal recording into a product shot: it replays
// the log through a virtual terminal and writes the final screen as an HTML
// page inside a window frame, keeping every cell's colours and attributes.
//
//	shots -log run.log -cols 120 -rows 60 -title "kyro — ~/code/app" -fonts fonts.css -out page.html
//
// It prints the page size as WIDTHxHEIGHT so a browser can be sized to it.
package main

import (
	"bytes"
	"flag"
	"fmt"
	"html"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"github.com/hinshun/vt10x"
)

// Layout, in CSS pixels. Geist Mono advances 0.6em, so a 15px font gives
// whole-pixel cells and box lines land on whole device pixels at 2x.
const (
	fontPx   = 15
	cellW    = 9  // 0.6em
	cellH    = 20 // line height 1.33
	padX     = 26
	padTop   = 18
	padBot   = 16
	titleH   = 40
	marginX  = 64
	marginY  = 56
	termBG   = "#0B1020"
	termFG   = "#DCE4F5"
	titleCol = "#8B9AB8"
)

func main() {
	logPath := flag.String("log", "", "terminal recording (the pty output)")
	cols := flag.Int("cols", 120, "terminal columns the recording was made at")
	rows := flag.Int("rows", 60, "terminal rows the recording was made at")
	title := flag.String("title", "kyro", "window title")
	fonts := flag.String("fonts", "", "stylesheet with the Geist and Geist Mono @font-face rules")
	out := flag.String("out", "", "HTML file to write (default: standard output)")
	top := flag.Int("top", 0, "rows to drop from the top of the screen")
	text := flag.Bool("text", false, "print the screen as plain text instead")
	timing := flag.String("timing", "", "timing file written by script -T, for -at")
	at := flag.Float64("at", 0, "with -timing: show the screen as it was this many seconds in")
	from := flag.String("from", "", "start at the last row that contains this text")
	until := flag.String("until", "", "with -timing: show the screen just after this text was first drawn")
	wait := flag.Float64("wait", 0.5, "with -until: seconds to wait after the text was drawn")
	cursor := flag.Bool("cursor", false, "with -timing: end on the last frame that showed the input cursor")
	flag.Parse()
	if *logPath == "" {
		flag.Usage()
		os.Exit(2)
	}
	raw, err := os.ReadFile(*logPath)
	if err != nil {
		fail(err)
	}
	var ws []write
	if *timing != "" {
		if ws, err = readTiming(*timing); err != nil {
			fail(err)
		}
	}
	if ws != nil && *until != "" {
		i := bytes.Index(raw, []byte(*until))
		if i < 0 {
			fail(fmt.Errorf("%q is not in the recording", *until))
		}
		*at = writeOf(ws, i+len(*until)-1).at + *wait // at least let the frame that drew it finish
	}
	if ws != nil && *at > 0 {
		raw = raw[:min(lengthAt(ws, *at), len(raw))]
	}
	if ws != nil && *cursor {
		// The input box draws its blinking cursor in reverse video.
		if i := bytes.LastIndex(raw, []byte("\x1b[7m")); i >= 0 {
			raw = raw[:min(writeOf(ws, i).end, len(raw))]
		}
	}
	// Kyro clears the screen and scrollback when it starts and when it
	// redraws everything; what follows the last clear is the whole screen.
	if i := bytes.LastIndex(raw, []byte("\x1b[3J")); i >= 0 {
		raw = raw[i+4:]
	}
	grid := replay(prepare(raw), *cols, *rows)
	if *from != "" {
		*top = 0
		for y, row := range grid {
			if strings.Contains(rowText(row), *from) {
				*top = y
			}
		}
	}
	grid = trim(grid, *top)
	if *text {
		for _, row := range grid {
			fmt.Println(strings.TrimRight(rowText(row), " "))
		}
		return
	}
	page, w, h := render(grid, *cols, *title, *fonts)
	if *out == "" {
		os.Stdout.WriteString(page)
		fmt.Fprintf(os.Stderr, "%dx%d\n", w, h)
		return
	}
	if err := os.WriteFile(*out, []byte(page), 0o644); err != nil {
		fail(err)
	}
	fmt.Printf("%dx%d\n", w, h)
}

func rowText(row []cell) string {
	var b strings.Builder
	for _, c := range row {
		if !c.cont {
			b.WriteRune(c.r)
		}
	}
	return b.String()
}

// A recording's timing, from script -T: each write's end time and the
// recording's length after it. Both the classic format ("delay bytes") and
// the multi-stream one ("O delay bytes") are read.
type write struct {
	at  float64
	end int
}

func readTiming(path string) ([]write, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out []write
	var t float64
	n := 0
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) == 3 && f[0] == "O" {
			f = f[1:]
		} else if len(f) != 2 {
			continue
		}
		d, err1 := strconv.ParseFloat(f[0], 64)
		k, err2 := strconv.Atoi(f[1])
		if err1 != nil || err2 != nil {
			continue
		}
		t += d
		n += k
		out = append(out, write{t, n})
	}
	return out, nil
}

// lengthAt is how much had been recorded after the given time.
func lengthAt(ws []write, at float64) int {
	n := 0
	for _, w := range ws {
		if w.at > at {
			break
		}
		n = w.end
	}
	return n
}

// writeOf is the write that recorded byte i.
func writeOf(ws []write, i int) write {
	for _, w := range ws {
		if w.end > i {
			return w
		}
	}
	if len(ws) > 0 {
		return ws[len(ws)-1]
	}
	return write{}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "shots:", err)
	os.Exit(1)
}

// ---- recording → cells ---------------------------------------------------

// The virtual terminal keeps no faint or strikethrough, and stores 24-bit
// colours in the same number space as palette indexes. prepare rewrites the
// stream so nothing is lost: characters drawn faint or struck through are
// moved into a private-use plane with the attribute in the offset, wide
// characters are followed by a spacer so they take two cells, and 24-bit
// colours that would read as a palette index are nudged by one step.
const (
	puaBase    = 0xF0000
	puaSlot    = 0x4000
	flagFaint  = 1
	flagStrike = 2
	spacer     = rune(puaBase) // the second cell of a wide character
)

func prepare(in []byte) []byte {
	const (
		ground = iota
		esc
		escArg
		csi
		str
		strEsc
	)
	var out bytes.Buffer
	var seq []byte
	flags, state := 0, ground
	for len(in) > 0 {
		r, n := utf8.DecodeRune(in)
		chunk := in[:n]
		in = in[n:]
		switch state {
		case ground:
			switch {
			case r == 0x1b:
				seq = append(seq[:0], chunk...)
				state = esc
			case r < 0x20 || r == 0x7f:
				out.Write(chunk)
			case r == utf8.RuneError && n == 1:
				// a broken byte: drop it
			default:
				w := ansi.StringWidth(string(r))
				if w == 0 {
					continue // joiners and variation selectors take no cell
				}
				if flags != 0 && r < puaSlot {
					r = rune(puaBase + flags*puaSlot + int(r))
				}
				out.WriteRune(r)
				if w == 2 {
					out.WriteRune(spacer)
				}
			}
		case esc:
			seq = append(seq, chunk...)
			switch r {
			case '[':
				state = csi
			case ']', 'P', '_', '^':
				state = str
			case '(', ')', '*', '+', '#', '%':
				state = escArg
			default:
				out.Write(seq)
				state = ground
			}
		case escArg:
			out.Write(append(seq, chunk...))
			state = ground
		case csi:
			seq = append(seq, chunk...)
			if r >= 0x40 && r <= 0x7e {
				if r == 'm' {
					out.Write(sgr(seq, &flags))
				} else {
					out.Write(seq)
				}
				state = ground
			}
		case str:
			seq = append(seq, chunk...)
			switch r {
			case 0x07:
				out.Write(seq)
				state = ground
			case 0x1b:
				state = strEsc
			}
		case strEsc:
			out.Write(append(seq, chunk...))
			state = ground
		}
	}
	return out.Bytes()
}

// sgr tracks faint and strikethrough and rewrites the rest for vt10x.
func sgr(seq []byte, flags *int) []byte {
	body := string(seq[2 : len(seq)-1])
	if body != "" && strings.ContainsAny(body[:1], "<=>?") {
		return seq
	}
	params := strings.Split(strings.ReplaceAll(body, ":", ";"), ";")
	var keep []string
	for i := 0; i < len(params); i++ {
		p := params[i]
		switch p {
		case "", "0":
			*flags = 0
			keep = append(keep, "0")
		case "2":
			*flags |= flagFaint
		case "22":
			*flags &^= flagFaint
			keep = append(keep, p)
		case "9":
			*flags |= flagStrike
		case "29":
			*flags &^= flagStrike
		case "38", "48", "58":
			switch {
			case i+2 < len(params) && params[i+1] == "5":
				if p != "58" {
					keep = append(keep, p, "5", params[i+2])
				}
				i += 2
			case i+4 < len(params) && params[i+1] == "2":
				r, g, b := params[i+2], params[i+3], params[i+4]
				if r == "" && i+5 < len(params) { // 38:2::r:g:b
					r, g, b = params[i+3], params[i+4], params[i+5]
					i++
				}
				if num(r) == 0 && num(g) == 0 {
					g = "1"
				}
				if p != "58" {
					keep = append(keep, p, "2", r, g, b)
				}
				i += 4
			}
		default:
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		return nil
	}
	return []byte("\x1b[" + strings.Join(keep, ";") + "m")
}

func num(s string) int { n, _ := strconv.Atoi(s); return n }

type style struct {
	fg, bg                             string // CSS colours, "" for the defaults
	bold, faint, italic, under, strike bool
}

type cell struct {
	r    rune
	st   style
	cont bool // the second cell of a wide character
	wide bool
}

// vt10x keeps these attribute bits in Glyph.Mode.
const (
	modeReverse   = 1 << 0
	modeUnderline = 1 << 1
	modeBold      = 1 << 2
	modeItalic    = 1 << 4
)

func replay(data []byte, cols, rows int) [][]cell {
	t := vt10x.New(vt10x.WithSize(cols, rows))
	t.Write(data)
	t.Lock()
	defer t.Unlock()
	grid := make([][]cell, rows)
	for y := 0; y < rows; y++ {
		row := make([]cell, cols)
		for x := 0; x < cols; x++ {
			g := t.Cell(x, y)
			r, flags := g.Char, 0
			if r >= puaBase {
				v := int(r) - puaBase
				if v == 0 {
					row[x] = cell{r: ' ', cont: true, st: colours(g)}
					if x > 0 {
						row[x-1].wide = true
					}
					continue
				}
				flags, r = v/puaSlot, rune(v%puaSlot)
			}
			if r == 0 {
				r = ' '
			}
			st := colours(g)
			st.bold = g.Mode&modeBold != 0
			st.italic = g.Mode&modeItalic != 0
			st.under = g.Mode&modeUnderline != 0
			st.faint = flags&flagFaint != 0
			st.strike = flags&flagStrike != 0
			row[x] = cell{r: r, st: st}
		}
		grid[y] = row
	}
	return grid
}

// colours maps a glyph's colours to CSS. vt10x has already swapped them for
// reverse video, so the defaults can appear on either side.
func colours(g vt10x.Glyph) style {
	return style{fg: colour(g.FG, true), bg: colour(g.BG, false)}
}

func colour(c vt10x.Color, fg bool) string {
	switch {
	case c == vt10x.DefaultFG:
		if fg {
			return ""
		}
		return termFG
	case c == vt10x.DefaultBG:
		if fg {
			return termBG
		}
		return ""
	case c >= vt10x.DefaultCursor:
		return ""
	case c < 16:
		return ansi16[c]
	case c < 256:
		return xterm256(int(c))
	}
	return fmt.Sprintf("#%06X", uint32(c)&0xFFFFFF)
}

// A palette tuned to the navy background.
var ansi16 = [16]string{
	"#1B2235", "#FF6B5E", "#34C77B", "#F5B547", "#4F7DF5", "#B48CFF", "#5ED3E0", "#C9D3E6",
	"#5B6B8C", "#FF8A80", "#5EDB98", "#FFCB6B", "#7FA5FF", "#C9A8FF", "#8BE4EE", "#F5F7FC",
}

func xterm256(i int) string {
	if i < 232 {
		i -= 16
		step := func(v int) int {
			if v == 0 {
				return 0
			}
			return 55 + v*40
		}
		return fmt.Sprintf("#%02X%02X%02X", step(i/36), step(i/6%6), step(i%6))
	}
	v := 8 + (i-232)*10
	return fmt.Sprintf("#%02X%02X%02X", v, v, v)
}

// trim drops rows from the top and the empty rows at both ends, keeping one
// blank row of breathing room above and below.
func trim(grid [][]cell, top int) [][]cell {
	if top > 0 && top < len(grid) {
		grid = grid[top:]
	}
	first, last := -1, -1
	for y, row := range grid {
		if !blank(row) {
			if first < 0 {
				first = y
			}
			last = y
		}
	}
	if first < 0 {
		return grid[:1]
	}
	cols := len(grid[0])
	out := [][]cell{blankRow(cols)}
	out = append(out, grid[first:last+1]...)
	return append(out, blankRow(cols))
}

func blank(row []cell) bool {
	for _, c := range row {
		if c.r != ' ' || c.st.bg != "" {
			return false
		}
	}
	return true
}

func blankRow(cols int) []cell {
	row := make([]cell, cols)
	for i := range row {
		row[i] = cell{r: ' '}
	}
	return row
}

// ---- cells → HTML ----------------------------------------------------------

// Box-drawing and block characters are drawn as shapes, not font glyphs, so
// they join seamlessly across cells and rows whatever the font.
type arms struct{ up, down, left, right int } // 0 none, 1 light, 2 heavy

var boxArms = map[rune]arms{
	'─': {0, 0, 1, 1}, '━': {0, 0, 2, 2}, '│': {1, 1, 0, 0}, '┃': {2, 2, 0, 0},
	'┌': {0, 1, 0, 1}, '┐': {0, 1, 1, 0}, '└': {1, 0, 0, 1}, '┘': {1, 0, 1, 0},
	'┏': {0, 2, 0, 2}, '┓': {0, 2, 2, 0}, '┗': {2, 0, 0, 2}, '┛': {2, 0, 2, 0},
	'├': {1, 1, 0, 1}, '┤': {1, 1, 1, 0}, '┬': {0, 1, 1, 1}, '┴': {1, 0, 1, 1}, '┼': {1, 1, 1, 1},
	'╴': {0, 0, 1, 0}, '╶': {0, 0, 0, 1}, '╵': {1, 0, 0, 0}, '╷': {0, 1, 0, 0},
}

var rounded = map[rune]string{'╭': "tl", '╮': "tr", '╰': "bl", '╯': "br"}

// blocks: the part of the cell each block character fills, as
// left, top, width, height fractions, plus an opacity for the shades.
type fill struct{ x, y, w, h, alpha float64 }

var blocks = map[rune]fill{
	'█': {0, 0, 1, 1, 1}, '▀': {0, 0, 1, .5, 1}, '▄': {0, .5, 1, .5, 1},
	'▌': {0, 0, .5, 1, 1}, '▐': {.5, 0, .5, 1, 1},
	'▏': {0, 0, .125, 1, 1}, '▎': {0, 0, .25, 1, 1}, '▍': {0, 0, .375, 1, 1},
	'▔': {0, 0, 1, .125, 1}, '▁': {0, .875, 1, .125, 1}, '▂': {0, .75, 1, .25, 1}, '▃': {0, .625, 1, .375, 1},
	'░': {0, 0, 1, 1, .28}, '▒': {0, 0, 1, 1, .5}, '▓': {0, 0, 1, 1, .75},
}

// Characters whose drawing is the same across the cell's width can share
// one element over a run of cells.
func stretches(r rune) bool {
	switch r {
	case '─', '━', '█', '▀', '▄', '▔', '▁', '▂', '▃', '░', '▒', '▓':
		return true
	}
	return false
}

func shapeCSS(r rune) (string, bool) {
	if a, ok := boxArms[r]; ok {
		var layers []string
		bar := func(x, y, w, h float64) {
			layers = append(layers, fmt.Sprintf("linear-gradient(currentColor,currentColor) %gpx %gpx/%gpx %gpx no-repeat", x, y, w, h))
		}
		thick := func(k int) float64 { return float64(k) }
		cx, cy := float64(cellW)/2, float64(cellH)/2
		// Horizontal arms run the full width of a run of cells; vertical
		// ones sit in the middle of the cell.
		if a.left > 0 && a.right > 0 && a.up == 0 && a.down == 0 {
			t := thick(a.left)
			return fmt.Sprintf("linear-gradient(currentColor,currentColor) 0 %gpx/100%% %gpx no-repeat", cy-t/2, t), true
		}
		if a.up > 0 {
			t := thick(a.up)
			bar(cx-t/2, 0, t, cy+t/2)
		}
		if a.down > 0 {
			t := thick(a.down)
			bar(cx-t/2, cy-t/2, t, float64(cellH)-cy+t/2)
		}
		if a.left > 0 {
			t := thick(a.left)
			bar(0, cy-t/2, cx+t/2, t)
		}
		if a.right > 0 {
			t := thick(a.right)
			bar(cx-t/2, cy-t/2, float64(cellW)-cx+t/2, t)
		}
		return strings.Join(layers, ","), true
	}
	if f, ok := blocks[r]; ok {
		col := "currentColor"
		if f.alpha < 1 {
			col = fmt.Sprintf("color-mix(in srgb,currentColor %d%%,transparent)", int(f.alpha*100))
		}
		return fmt.Sprintf("linear-gradient(%s,%s) %g%% %g%%/%g%% %g%% no-repeat", col, col,
			pos(f.x, f.w), pos(f.y, f.h), f.w*100, f.h*100), true
	}
	return "", false
}

// pos turns a fraction offset into a CSS background-position percentage.
func pos(off, size float64) float64 {
	if size >= 1 {
		return 0
	}
	return off / (1 - size) * 100
}

type run struct {
	text  string
	n     int // cells
	st    style
	class string
	css   string
}

func render(grid [][]cell, cols int, title, fonts string) (string, int, int) {
	termW := cols * cellW
	termH := len(grid) * cellH
	winW := termW + 2*padX + 2
	winH := titleH + padTop + termH + padBot + 2
	pageW := winW + 2*marginX
	pageH := winH + 2*marginY

	var body strings.Builder
	for _, row := range grid {
		body.WriteString(`<div class="r">`)
		for _, rn := range runs(row) {
			body.WriteString(span(rn))
		}
		body.WriteString("</div>\n")
	}

	link := ""
	if fonts != "" {
		link = `<link rel="stylesheet" href="` + html.EscapeString(fileURL(fonts)) + `">`
	}
	px := func(n int) string { return strconv.Itoa(n) + "px" }
	page := strings.NewReplacer(
		"{{TITLE}}", html.EscapeString(title), "{{FONTS}}", link,
		"{{PAGE_W}}", px(pageW), "{{PAGE_H}}", px(pageH),
		"{{FONT}}", px(fontPx), "{{LINE}}", px(cellH), "{{CELL}}", px(cellW),
		"{{BG}}", termBG, "{{FG}}", termFG, "{{TITLE_H}}", px(titleH), "{{TITLE_FG}}", titleCol,
		"{{PAD}}", px(padTop)+" "+px(padX)+" "+px(padBot), "{{TERM_W}}", px(termW+2*padX),
		"{{SCREEN_W}}", px(termW), "{{SCREEN_H}}", px(termH), "{{ROWS}}", body.String(),
	).Replace(pageTmpl)
	return page, pageW, pageH
}

func fileURL(p string) string {
	if strings.Contains(p, "://") {
		return p
	}
	return "file://" + p
}

// runs groups a row into spans of the same style: plain text together,
// each other character in a cell of its own so the grid never drifts, and
// stretches of the same drawn shape as one element.
func runs(row []cell) []run {
	// Leave out the empty tail of the row.
	end := len(row)
	for end > 0 && row[end-1].r == ' ' && row[end-1].st.bg == "" && !row[end-1].st.under {
		end--
	}
	var out []run
	for x := 0; x < end; x++ {
		c := row[x]
		if c.cont {
			continue
		}
		if css, ok := shapeCSS(c.r); ok {
			n := 1
			if stretches(c.r) {
				for x+n < end && row[x+n].r == c.r && row[x+n].st == c.st {
					n++
				}
			}
			out = append(out, run{n: n, st: c.st, class: "s", css: css})
			x += n - 1
			continue
		}
		if k, ok := rounded[c.r]; ok {
			out = append(out, run{n: 1, st: c.st, class: "c " + k})
			continue
		}
		if c.r > 0x7e {
			w := 1
			if c.wide {
				w = 2
			}
			out = append(out, run{text: string(c.r), n: w, st: c.st, class: "g"})
			continue
		}
		if n := len(out); n > 0 && out[n-1].class == "" && out[n-1].st == c.st {
			out[n-1].text += string(c.r)
			out[n-1].n++
			continue
		}
		out = append(out, run{text: string(c.r), n: 1, st: c.st})
	}
	return out
}

func span(r run) string {
	var css []string
	css = append(css, fmt.Sprintf("width:%dpx", r.n*cellW))
	if r.st.fg != "" {
		css = append(css, "color:"+r.st.fg)
	}
	switch {
	case r.css != "" && r.st.bg != "":
		// A drawn shape is a background layer; the cell colour goes underneath.
		css = append(css, "background:"+r.css+","+r.st.bg)
	case r.css != "":
		css = append(css, "background:"+r.css)
	case r.st.bg != "":
		css = append(css, "background-color:"+r.st.bg)
	}
	if r.st.bold {
		css = append(css, "font-weight:600")
	}
	if r.st.italic {
		css = append(css, "font-style:italic")
	}
	if r.st.faint {
		css = append(css, "opacity:.55")
	}
	var deco []string
	if r.st.under {
		deco = append(deco, "underline")
	}
	if r.st.strike {
		deco = append(deco, "line-through")
	}
	if len(deco) > 0 {
		css = append(css, "text-decoration:"+strings.Join(deco, " "))
	}
	cls := ""
	if r.class != "" {
		cls = ` class="` + r.class + `"`
	}
	inner := html.EscapeString(r.text)
	return `<span` + cls + ` style="` + strings.Join(css, ";") + `">` + inner + `</span>`
}

const pageTmpl = `<!doctype html>
<html><head><meta charset="utf-8"><title>{{TITLE}}</title>
{{FONTS}}
<style>
:root { color-scheme: dark; }
* { box-sizing: border-box; }
html, body { margin: 0; padding: 0; }
body {
  width: {{PAGE_W}}; height: {{PAGE_H}}; overflow: hidden;
  font-size: {{FONT}}; line-height: {{LINE}}; --cw: {{CELL}}; --lh: {{LINE}};
  --term-bg: {{BG}}; --term-fg: {{FG}};
  background:
    radial-gradient(900px 520px at 12% 108%, rgba(30,86,240,.55), transparent 70%),
    radial-gradient(760px 480px at 92% -8%, rgba(127,165,255,.30), transparent 70%),
    radial-gradient(1200px 700px at 50% 50%, #0E1A3F 0%, transparent 75%),
    linear-gradient(160deg, #070B18 0%, #0A1330 55%, #0C1A4A 100%);
  display: flex; align-items: center; justify-content: center;
  -webkit-font-smoothing: antialiased;
}
.win {
  border-radius: 12px; overflow: hidden;
  background: var(--term-bg);
  border: 1px solid rgba(160,185,255,.14);
  box-shadow:
    0 0 0 1px rgba(0,0,0,.35),
    0 1px 0 0 rgba(255,255,255,.04) inset,
    0 24px 48px -12px rgba(2,6,20,.65),
    0 48px 120px -24px rgba(8,22,70,.85),
    0 0 90px -10px rgba(30,86,240,.28);
}
.bar {
  height: {{TITLE_H}}; position: relative;
  display: flex; align-items: center; justify-content: center;
  background: linear-gradient(180deg, #121A30 0%, #0E1528 100%);
  border-bottom: 1px solid rgba(160,185,255,.08);
  font-family: "Geist", system-ui, sans-serif; font-size: 13px; font-weight: 500;
  letter-spacing: .01em; color: {{TITLE_FG}};
}
.dots { position: absolute; left: 16px; top: 0; bottom: 0; display: flex; align-items: center; gap: 8px; }
.dots i { width: 12px; height: 12px; border-radius: 50%; display: block;
  box-shadow: inset 0 0 0 .5px rgba(0,0,0,.25); }
.dots i:nth-child(1) { background: #FF5F57; }
.dots i:nth-child(2) { background: #FEBC2E; }
.dots i:nth-child(3) { background: #28C840; }
.term {
  padding: {{PAD}}; width: {{TERM_W}};
  color: var(--term-fg);
  font-family: "Geist Mono", "DejaVu Sans Mono", "Noto Sans Mono", "DejaVu Sans", "Standard Symbols PS", monospace;
  font-variant-ligatures: none; font-feature-settings: "liga" 0, "calt" 0;
}
.screen { width: {{SCREEN_W}}; height: {{SCREEN_H}}; }
.r { display: flex; height: var(--lh); white-space: pre; }
.r > span { flex: none; display: block; height: 100%; overflow: visible; text-decoration-thickness: 1px; text-underline-offset: 3px; }
.r > .g { display: flex; justify-content: center; }
.r > .c { position: relative; }
.r > .c::before { content: ""; position: absolute; border: 0 solid currentColor; }
.c.tl::before { left: calc(var(--cw)/2 - .5px); top: calc(50% - .5px); right: 0; bottom: 0; border-top-width: 1px; border-left-width: 1px; border-top-left-radius: 7px 8px; }
.c.tr::before { left: 0; top: calc(50% - .5px); right: calc(var(--cw)/2 - .5px); bottom: 0; border-top-width: 1px; border-right-width: 1px; border-top-right-radius: 7px 8px; }
.c.bl::before { left: calc(var(--cw)/2 - .5px); top: 0; right: 0; bottom: calc(50% - .5px); border-bottom-width: 1px; border-left-width: 1px; border-bottom-left-radius: 7px 8px; }
.c.br::before { left: 0; top: 0; right: calc(var(--cw)/2 - .5px); bottom: calc(50% - .5px); border-bottom-width: 1px; border-right-width: 1px; border-bottom-right-radius: 7px 8px; }
</style></head>
<body><div class="win"><div class="bar"><div class="dots"><i></i><i></i><i></i></div><span>{{TITLE}}</span></div>
<div class="term"><div class="screen">
{{ROWS}}</div></div></div></body></html>
`
