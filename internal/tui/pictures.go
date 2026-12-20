package tui

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif" // pictures attached as GIF
	_ "image/jpeg"
	"image/png"
	"math/rand/v2"
	"strings"
	"sync"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// Pictures in the conversation: the screenshot tool's pictures and the
// pictures the user attaches show as small pictures under their line, in
// terminals that can draw them. Elsewhere the line stays as it is.
//
// The full window draws them with the Kitty graphics protocol's Unicode
// placeholders: the picture is sent to the terminal once, and the rows that
// show it are ordinary cells (one placeholder character each, coloured
// with the picture's number, with marks for its row and column). So a
// picture is part of the cell grid: it scrolls, is cut by the window's
// edge and drawn again with the text, and never covers the sidebar or a
// box. The classic screen uses the same cells where the terminal has them;
// it prints its lines into the terminal's own scrollback, which no frame
// redraws, so it may also draw a picture with iTerm2's inline images or
// sixel, into rows kept for it.
//
// What the terminal can draw is told from its environment (TERM,
// TERM_PROGRAM and the variables each terminal sets), never by asking it:
// the answer would come in with the keys typed.

// picKind is how a picture is drawn on one screen.
type picKind int

const (
	picNone  picKind = iota
	picKitty         // Kitty graphics, Unicode placeholders
	picITerm         // iTerm2 inline images (the classic screen only)
	picSixel         // sixel (the classic screen only)
)

// picTerm is what the terminal draws pictures with, on each screen.
type picTerm struct {
	full, classic picKind
	name          string // the terminal, for /settings ("" when not known)
	never         bool   // no pictures at all: not a terminal, a dumb one, or tmux or screen between
}

// detectPictures tells from the environment what the terminal can draw
// pictures with. Kitty and Ghostty draw Unicode placeholders on both
// screens. WezTerm and iTerm2 draw iTerm2's inline images, which cannot be
// cut or drawn again with a frame, so only on the classic screen (WezTerm's
// Kitty graphics do not take placeholders). Windows Terminal draws sixel.
// A multiplexer between Kyro and the terminal passes none of these on.
func detectPictures(goos string, env func(string) string, tty bool) picTerm {
	termName := strings.ToLower(env("TERM"))
	prog := strings.ToLower(env("TERM_PROGRAM"))
	switch {
	case !tty || termName == "dumb":
		return picTerm{never: true}
	case env("TMUX") != "" || env("STY") != "" || env("ZELLIJ") != "" ||
		strings.HasPrefix(termName, "tmux") || strings.HasPrefix(termName, "screen"):
		return picTerm{never: true, name: "a terminal multiplexer"}
	}
	kittyT := picTerm{full: picKitty, classic: picKitty}
	// The program the terminal names itself first: a variable such as
	// KITTY_WINDOW_ID can be left from a terminal this one was started in.
	switch prog {
	case "ghostty":
		kittyT.name = "Ghostty"
		return kittyT
	case "kitty":
		kittyT.name = "kitty"
		return kittyT
	case "wezterm":
		return picTerm{classic: picITerm, name: "WezTerm"}
	case "iterm.app":
		return picTerm{classic: picITerm, name: "iTerm2"}
	}
	if name, ok := noPictures[prog]; ok {
		return picTerm{name: name}
	}
	switch {
	case termName == "xterm-ghostty" || env("GHOSTTY_RESOURCES_DIR") != "":
		kittyT.name = "Ghostty"
		return kittyT
	case termName == "xterm-kitty" || env("KITTY_WINDOW_ID") != "":
		kittyT.name = "kitty"
		return kittyT
	case env("WEZTERM_PANE") != "":
		return picTerm{classic: picITerm, name: "WezTerm"}
	case env("LC_TERMINAL") == "iTerm2" || env("ITERM_SESSION_ID") != "":
		return picTerm{classic: picITerm, name: "iTerm2"}
	case env("WT_SESSION") != "":
		return picTerm{classic: picSixel, name: "Windows Terminal"}
	}
	return picTerm{}
}

// noPictures names the terminals known to draw none, by TERM_PROGRAM.
var noPictures = map[string]string{"apple_terminal": "macOS Terminal", "vscode": "VS Code", "tabby": "Tabby", "hyper": "Hyper", "zed": "Zed"}

// withSetting is t as the inline_pictures setting leaves it: off draws
// none, auto as found, and on as found in a terminal Kyro knows but with
// Kitty placeholders in one it does not, which may have them (a known one
// without them would show their characters).
func (t picTerm) withSetting(s string) picTerm {
	switch {
	case s == "off" || t.never:
		return picTerm{name: t.name, never: t.never}
	case s == "on" && t.name == "":
		t.full, t.classic = picKitty, picKitty
	}
	return t
}

// Picture sizes. A cell is taken as about twice as tall as it is wide;
// the terminal fits the picture into its cells keeping its shape, so a
// guess a little off leaves a margin, never a stretched picture.
const (
	picIndent      = 4  // under the tool's name, or the message
	picRowsDefault = 12 // the most rows a picture takes, unless set
	picCellW       = 10 // a cell in pixels, as Windows Terminal lays out sixel
	picCellH       = 20
	picMarks       = 297 // the rows or columns placeholders can number (kitty.Diacritic)
)

// pictureRows is the most rows a picture takes, from the picture_rows
// setting: 12 unless set, from 3 to 40.
func pictureRows(s *config.Settings) int {
	if s == nil || s.PictureRows <= 0 {
		return picRowsDefault
	}
	return min(max(s.PictureRows, 3), 40)
}

// picCells is the cells a picture w by h pixels takes: as many rows as it
// may, then fewer when the width runs out, and never more than its own
// pixels would fill.
func picCells(w, h, maxCols, maxRows int) (cols, rows int) {
	if w <= 0 || h <= 0 || maxCols < 1 || maxRows < 1 {
		return 0, 0
	}
	rows = min(maxRows, (h+picCellH-1)/picCellH)
	cols = (rows*picCellH*w + picCellW*h - 1) / (picCellW * h)
	if cols > maxCols {
		cols = maxCols
		rows = (cols*picCellW*h + picCellH*w - 1) / (picCellH * w)
	}
	return max(min(cols, maxCols), 1), max(min(rows, maxRows), 1)
}

// shownPicture is one picture of the conversation. Only its PNG is kept, no
// larger than the terminal shows it, twice over: a long session holds many.
type shownPicture struct {
	id   uint32 // its number at the terminal (Kitty graphics)
	w, h int    // its own size in pixels
	b64  string // as sent, a PNG in base64
	mu   sync.Mutex
	six  map[[2]int]string // in sixel, by size
}

// picMaxPixels is the largest picture decoded: a bigger one keeps its
// text line only.
const picMaxPixels = 40 << 20

// newPicture reads a picture (PNG, JPEG or GIF) and keeps it scaled down
// to no more than twice the pixels it is shown at, as PNG; false when it
// cannot be read.
func newPicture(im tools.Image, maxRows int) (*shownPicture, bool) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(im.Data))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > picMaxPixels {
		return nil, false
	}
	src, _, err := image.Decode(bytes.NewReader(im.Data))
	if err != nil {
		return nil, false
	}
	b := src.Bounds()
	cols, rows := picCells(b.Dx(), b.Dy(), picMarks, maxRows) // at its largest
	var buf bytes.Buffer
	if png.Encode(&buf, scaleInto(src, 2*picCellW*cols, 2*picCellH*rows)) != nil {
		return nil, false
	}
	return &shownPicture{id: newPictureID(), w: b.Dx(), h: b.Dy(), b64: base64.StdEncoding.EncodeToString(buf.Bytes())}, true
}

// newPictureID is a number for a picture at the terminal: random and at
// least 2^16, so pictures another program sent the same terminal, or an
// earlier Kyro, are not taken for this one. It fits in 24 bits, the
// colour that names it.
func newPictureID() uint32 { return 1<<16 + rand.Uint32N(1<<24-1<<16) }

// scaleInto is src scaled down to fit in w by h pixels, keeping its shape,
// by the mean of the pixels each new one covers; never scaled up.
func scaleInto(src image.Image, w, h int) *image.NRGBA {
	b := src.Bounds()
	full := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(full, full.Bounds(), src, b.Min, draw.Src)
	sw, sh := b.Dx(), b.Dy()
	if sw <= w && sh <= h || w <= 0 || h <= 0 {
		return full
	}
	tw, th := w, sh*w/sw
	if th > h {
		tw, th = sw*h/sh, h
	}
	tw, th = max(tw, 1), max(th, 1)
	out := image.NewNRGBA(image.Rect(0, 0, tw, th))
	for y := range th {
		y0, y1 := y*sh/th, max((y+1)*sh/th, y*sh/th+1)
		for x := range tw {
			x0, x1 := x*sw/tw, max((x+1)*sw/tw, x*sw/tw+1)
			var r, g, bl, a, n uint32
			for sy := y0; sy < y1; sy++ {
				row := full.Pix[sy*full.Stride:]
				for sx := x0; sx < x1; sx++ {
					p := row[sx*4 : sx*4+4]
					al := uint32(p[3])
					r, g, bl, a = r+uint32(p[0])*al, g+uint32(p[1])*al, bl+uint32(p[2])*al, a+al
					n++
				}
			}
			o := out.Pix[y*out.Stride+x*4:]
			if a > 0 {
				o[0], o[1], o[2] = uint8(r/a), uint8(g/a), uint8(bl/a)
			}
			o[3] = uint8(a / n)
		}
	}
	return out
}

// png64 is the picture as PNG, in base64.
func (p *shownPicture) png64() string { return p.b64 }

// image is the picture as kept, read back.
func (p *shownPicture) image() (image.Image, bool) {
	data, err := base64.StdEncoding.DecodeString(p.b64)
	if err != nil {
		return nil, false
	}
	img, err := png.Decode(bytes.NewReader(data))
	return img, err == nil
}

// sixel is the picture in sixel, fitted into w by h pixels.
func (p *shownPicture) sixel(w, h int) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	k := [2]int{w, h}
	if s, ok := p.six[k]; ok {
		return s
	}
	img, ok := p.image()
	if !ok {
		return ""
	}
	if p.six == nil {
		p.six = map[[2]int]string{}
	}
	s := encodeSixel(scaleInto(img, w, h))
	p.six[k] = s
	return s
}

// kittyCells is the rows of placeholder cells that show picture id, cols
// by rows, each after indent spaces: every cell names its row and column,
// so a row cut at the window's edge or shown from the middle of the
// picture still shows its own part.
func kittyCells(id uint32, cols, rows, indent int) string {
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", id>>16&0xff, id>>8&0xff, id&0xff)
	pad := strings.Repeat(" ", indent)
	var b strings.Builder
	b.Grow(rows * (indent + len(fg) + cols*8 + 6))
	for r := range rows {
		if r > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(pad + fg)
		for c := range cols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(r))
			b.WriteRune(kitty.Diacritic(c))
		}
		b.WriteString("\x1b[39m")
	}
	return b.String()
}

// kittySend sends picture id, PNG data in base64, with a virtual placement
// cols by rows for its placeholder cells; q=2 so the terminal answers
// nothing, which would come in with the keys.
func kittySend(id uint32, data string, cols, rows int) string {
	var b strings.Builder
	b.Grow(len(data) + len(data)/kitty.MaxChunkSize*16 + 64)
	for i := 0; i == 0 || i < len(data); i += kitty.MaxChunkSize {
		chunk := data[i:min(i+kitty.MaxChunkSize, len(data))]
		more := 0
		if i+kitty.MaxChunkSize < len(data) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=T,U=1,f=100,t=d,i=%d,c=%d,r=%d,q=2,m=%d;%s\x1b\\", id, cols, rows, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d,q=2;%s\x1b\\", more, chunk)
		}
	}
	return b.String()
}

// kittyPlace gives picture id, sent before, a new virtual placement cols
// by rows in place of the old ones.
func kittyPlace(id uint32, cols, rows int) string {
	return fmt.Sprintf("\x1b_Ga=d,d=i,i=%d,q=2\x1b\\\x1b_Ga=p,U=1,i=%d,c=%d,r=%d,q=2\x1b\\", id, id, cols, rows)
}

// itermImage is PNG data in base64 as an iTerm2 inline image fitted into
// cols by rows cells.
func itermImage(data string, cols, rows int) string {
	n := base64.StdEncoding.DecodedLen(len(data)) - strings.Count(data[max(len(data)-2, 0):], "=")
	return fmt.Sprintf("\x1b]1337;File=inline=1;size=%d;width=%d;height=%d;preserveAspectRatio=1:%s\x07", n, cols, rows, data)
}

// picStore holds what the screen knows of pictures: what the terminal can
// draw, and on the full window which pictures the terminal holds now.
type picStore struct {
	mu      sync.Mutex
	term    picTerm // as detected
	setting string  // inline_pictures: auto, on or off
	rows    int     // the most rows a picture takes
	// The alternate screen keeps pictures of its own, which it may drop
	// when it is entered again: screen counts those entries, and sent says
	// in which one each picture was sent, and at what size.
	screen int
	sent   map[uint32]picSent
	want   map[uint32]picWant // drawn since the last frame, not yet sent so
	order  []uint32
}

type picSent struct{ screen, cols, rows int }

type picWant struct {
	p          *shownPicture
	cols, rows int
}

// newPicStore is the store for a terminal found to be t.
func newPicStore(t picTerm, s *config.Settings) *picStore {
	ps := &picStore{term: t, rows: pictureRows(s), sent: map[uint32]picSent{}, want: map[uint32]picWant{}}
	if s != nil {
		ps.setting = s.InlinePictures
	}
	return ps
}

// kinds is what pictures are drawn with now, on each screen.
func (ps *picStore) kinds() picTerm {
	if ps == nil {
		return picTerm{}
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	return ps.term.withSetting(ps.setting)
}

// on reports whether either screen draws pictures.
func (ps *picStore) on() bool {
	k := ps.kinds()
	return k.full != picNone || k.classic != picNone
}

// newScreen notes that the alternate screen was entered again: every
// picture the full window shows is sent again.
func (ps *picStore) newScreen() {
	if ps == nil {
		return
	}
	ps.mu.Lock()
	ps.screen++
	ps.mu.Unlock()
}

// picturesAgain has the full window send its pictures again, on the next
// frame, to an alternate screen entered anew.
func (m *model) picturesAgain() {
	if m.pics.on() {
		m.pics.newScreen()
		m.fullRedraw() // each picture block is drawn, and so asks for its picture
	}
}

// need notes that the full window shows p at cols by rows on this frame.
func (ps *picStore) need(p *shownPicture, cols, rows int) {
	ps.mu.Lock()
	defer ps.mu.Unlock()
	if s, ok := ps.sent[p.id]; ok && s == (picSent{ps.screen, cols, rows}) {
		return
	}
	if _, ok := ps.want[p.id]; !ok {
		ps.order = append(ps.order, p.id)
	}
	ps.want[p.id] = picWant{p, cols, rows}
}

// take is what the terminal must be sent before the frame just drawn, as
// picture marks the frame carries (tea.PictureLine): each picture it shows
// that the terminal does not hold, or holds at another size.
func (ps *picStore) take() string {
	if ps == nil {
		return ""
	}
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var b strings.Builder
	for _, id := range ps.order {
		w := ps.want[id]
		if s, ok := ps.sent[id]; ok && s.screen == ps.screen {
			b.WriteString(kittyPlace(id, w.cols, w.rows))
		} else if data := w.p.png64(); data != "" {
			b.WriteString(kittySend(id, data, w.cols, w.rows))
		}
		ps.sent[id] = picSent{ps.screen, w.cols, w.rows}
	}
	clear(ps.want)
	ps.order = ps.order[:0]
	if b.Len() == 0 {
		return ""
	}
	return tea.PictureLine(b.String(), 0)
}

// emitPictures shows imgs in the conversation, each under the line before
// it, where the terminal draws pictures; nothing where it draws none.
func (m *model) emitPictures(imgs []tools.Image) tea.Cmd {
	m.rc.cover++ // the page has these as items of their own
	defer func() { m.rc.cover-- }()
	if len(imgs) == 0 || !m.pics.on() {
		return nil
	}
	var cmds []tea.Cmd
	for _, im := range imgs {
		if p, ok := newPicture(im, m.pics.rows); ok {
			cmds = append(cmds, m.emit(m.pictureBlock(p)))
		}
	}
	if len(cmds) == 0 {
		return nil
	}
	return tea.Sequence(cmds...)
}

// pictureBlock draws p at the width given, as the screen it is drawn on
// can: hidden where it draws no pictures, so a redraw after the setting
// changes shows or hides it.
func (m *model) pictureBlock(p *shownPicture) block {
	return func(w int) string {
		k := m.pics.kinds()
		kind := k.classic
		if m.full {
			kind = k.full
		}
		maxRows := m.pics.rows
		if (kind == picITerm || kind == picSixel) && m.height > 0 {
			// Drawn over rows kept for it, which must all be on the screen
			// when it is drawn: in a window no taller than the picture the
			// first of them would have scrolled away, and the picture would
			// start below them and run over the line printed under it.
			// The window getting shorter prints it again, smaller.
			maxRows = max(min(maxRows, m.height-2), 1)
		}
		cols, rows := picCells(p.w, p.h, min(w-picIndent-1, picMarks), maxRows)
		if kind == picNone || cols < 1 {
			return hiddenBlock
		}
		switch kind {
		case picKitty:
			cells := kittyCells(p.id, cols, rows, picIndent)
			if m.full {
				m.pics.need(p, cols, rows)
				return cells
			}
			// The classic screen prints the picture once, into the
			// scrollback: it goes just ahead of its cells, and again
			// with them whenever the conversation is printed again.
			data := p.png64()
			if data == "" {
				return hiddenBlock
			}
			return tea.PictureLine(kittySend(p.id, data, cols, rows), 0) + "\n" + cells
		case picITerm:
			data := p.png64()
			if data == "" {
				return hiddenBlock
			}
			return tea.PictureLine(ansi.CursorForward(picIndent)+itermImage(data, cols, rows), rows)
		case picSixel:
			six := p.sixel(cols*picCellW, rows*picCellH)
			if six == "" {
				return hiddenBlock
			}
			return tea.PictureLine(ansi.CursorForward(picIndent)+six, rows)
		}
		return hiddenBlock
	}
}

// printedHeight is the rows a printed block takes: a picture's mark the
// rows kept for it.
func printedHeight(p string) int {
	n := 0
	for _, l := range strings.Split(p, "\n") {
		if rows, ok := tea.PictureRows(l); ok {
			n += rows
		} else {
			n++
		}
	}
	return n
}

// picturesText is the setting as /settings shows it.
func picturesText(s *config.Settings, ps *picStore) string {
	set := "auto"
	if s != nil && s.InlinePictures != "" {
		set = s.InlinePictures
	}
	if set == "off" {
		return "off: a line of text for each"
	}
	k := ps.kinds()
	switch {
	case k.full != picNone && k.name == "":
		return set + ": drawn with Kitty graphics"
	case k.full != picNone && k.classic != picNone:
		return set + ": shown in " + k.name
	case k.classic != picNone:
		return set + ": shown on the classic screen in " + k.name
	case k.name != "":
		return set + ": " + k.name + " shows a line of text"
	}
	return set + ": this terminal shows a line of text"
}

// picturesSetting is the choice of the inline_pictures setting.
func (m *model) picturesSetting() {
	s := m.o.Settings
	m.pick = &picker{title: "Pictures in the conversation", items: []pickItem{
		{"Auto", "drawn where the terminal is known to draw them: kitty, Ghostty, WezTerm, iTerm2, Windows Terminal", "auto"},
		{"On", "also drawn with Kitty graphics in a terminal Kyro does not recognise", "on"},
		{"Off", "a line of text for each picture", "off"},
	}, onPick: func(it pickItem) tea.Cmd {
		v := it.Value.(string)
		if v == "auto" {
			v = ""
		}
		s.InlinePictures = v
		if m.pics == nil {
			m.pics = newPicStore(picTerm{never: true}, s)
		}
		m.pics.mu.Lock()
		m.pics.setting = v
		m.pics.mu.Unlock()
		said := map[string]string{"": "auto", "on": "on", "off": "off"}[v]
		return tea.Batch(m.save(), m.say("Pictures in the conversation: "+said, "ok"), m.reflow(), m.back())
	}}
	m.pick.markCurrent(func(it pickItem) bool {
		return it.Value == s.InlinePictures || s.InlinePictures == "" && it.Value == "auto"
	})
}
