package tui

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi/kitty"

	"github.com/sirxsniper/kyro-harness/internal/agent"
	"github.com/sirxsniper/kyro-harness/internal/config"
	"github.com/sirxsniper/kyro-harness/internal/tools"
)

// testPNG is a w by h picture: red on the left half, blue on the right.
func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			c := color.NRGBA{255, 0, 0, 255}
			if x >= w/2 {
				c = color.NRGBA{0, 0, 255, 255}
			}
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func picEnv(vars ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i+1 < len(vars); i += 2 {
		m[vars[i]] = vars[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestPicturesAreToldFromTheEnvironment(t *testing.T) {
	for _, c := range []struct {
		name          string
		goos          string
		env           []string
		tty           bool
		full, classic picKind
	}{
		{"kitty", "darwin", []string{"TERM", "xterm-kitty", "KITTY_WINDOW_ID", "1"}, true, picKitty, picKitty},
		{"kitty over ssh", "linux", []string{"TERM", "xterm-kitty"}, true, picKitty, picKitty},
		{"Ghostty", "darwin", []string{"TERM_PROGRAM", "ghostty", "TERM", "xterm-ghostty"}, true, picKitty, picKitty},
		{"Ghostty by its folder", "linux", []string{"GHOSTTY_RESOURCES_DIR", "/usr/share/ghostty", "TERM", "xterm-256color"}, true, picKitty, picKitty},
		{"WezTerm started from kitty", "darwin", []string{"TERM_PROGRAM", "WezTerm", "KITTY_WINDOW_ID", "3"}, true, picNone, picITerm},
		{"WezTerm on Windows", "windows", []string{"WEZTERM_PANE", "0"}, true, picNone, picITerm},
		{"iTerm2", "darwin", []string{"TERM_PROGRAM", "iTerm.app"}, true, picNone, picITerm},
		{"iTerm2 over ssh", "linux", []string{"LC_TERMINAL", "iTerm2", "TERM", "xterm-256color"}, true, picNone, picITerm},
		{"Windows Terminal", "windows", []string{"WT_SESSION", "abc"}, true, picNone, picSixel},
		{"the Windows console", "windows", nil, true, picNone, picNone},
		{"macOS Terminal", "darwin", []string{"TERM_PROGRAM", "Apple_Terminal"}, true, picNone, picNone},
		{"an unknown terminal", "linux", []string{"TERM", "xterm-256color"}, true, picNone, picNone},
		{"tmux in kitty", "linux", []string{"TERM", "tmux-256color", "TMUX", "/tmp/x", "KITTY_WINDOW_ID", "1"}, true, picNone, picNone},
		{"screen", "linux", []string{"TERM", "screen-256color", "TERM_PROGRAM", "ghostty"}, true, picNone, picNone},
		{"not a terminal", "darwin", []string{"TERM_PROGRAM", "ghostty"}, false, picNone, picNone},
		{"a dumb one", "linux", []string{"TERM", "dumb", "KITTY_WINDOW_ID", "1"}, true, picNone, picNone},
	} {
		got := detectPictures(c.goos, picEnv(c.env...), c.tty)
		if got.full != c.full || got.classic != c.classic {
			t.Errorf("%s: full %d, classic %d; want %d, %d", c.name, got.full, got.classic, c.full, c.classic)
		}
	}
}

func TestThePictureSettingDecides(t *testing.T) {
	iterm := picTerm{classic: picITerm, name: "iTerm2"}
	if k := iterm.withSetting(""); k.full != picNone || k.classic != picITerm {
		t.Errorf("auto keeps what was found: %+v", k)
	}
	if k := iterm.withSetting("off"); k.full != picNone || k.classic != picNone {
		t.Errorf("off draws none: %+v", k)
	}
	// On tries Kitty placeholders only in a terminal Kyro does not know: in
	// one it knows to draw none, their characters would show instead.
	for _, env := range [][]string{
		{"TERM_PROGRAM", "iTerm.app"},
		{"TERM_PROGRAM", "WezTerm"},
		{"WT_SESSION", "abc"},
		{"TERM_PROGRAM", "Apple_Terminal"},
		{"TERM_PROGRAM", "vscode"},
	} {
		found := detectPictures("darwin", picEnv(env...), true)
		if k := found.withSetting("on"); k != found || k.name == "" {
			t.Errorf("%v: on keeps what was found: %+v", env, k)
		}
	}
	unknown := detectPictures("linux", picEnv("TERM", "xterm-256color"), true)
	if k := unknown.withSetting("on"); k.full != picKitty || k.classic != picKitty {
		t.Errorf("on tries Kitty placeholders in a terminal Kyro does not know: %+v", k)
	}
	for _, c := range []struct {
		set  string
		t    picTerm
		want string
	}{
		{"on", unknown, "on: drawn with Kitty graphics"},
		{"on", iterm, "on: shown on the classic screen in iTerm2"},
		{"on", picTerm{name: "macOS Terminal"}, "on: macOS Terminal shows a line of text"},
		{"", picTerm{name: "macOS Terminal"}, "auto: macOS Terminal shows a line of text"},
		{"", unknown, "auto: this terminal shows a line of text"},
	} {
		s := &config.Settings{InlinePictures: c.set}
		if got := picturesText(s, newPicStore(c.t, s)); got != c.want {
			t.Errorf("settings shows %q, want %q", got, c.want)
		}
	}
	if k := (picTerm{never: true}).withSetting("on"); k.full != picNone || k.classic != picNone {
		t.Errorf("never under a multiplexer: %+v", k)
	}
	b, _ := json.Marshal(&config.Settings{InlinePictures: "off", PictureRows: 8})
	if !strings.Contains(string(b), `"inline_pictures":"off"`) || !strings.Contains(string(b), `"picture_rows":8`) {
		t.Errorf("the settings file names them: %s", b)
	}
	for set, want := range map[int]int{0: 12, 8: 8, 1: 3, 99: 40} {
		if got := pictureRows(&config.Settings{PictureRows: set}); got != want {
			t.Errorf("picture_rows %d: %d rows, want %d", set, got, want)
		}
	}

	m := memoryModel(t)
	m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty, name: "kitty"}, m.o.Settings)
	m.picturesSetting()
	if m.pick == nil || !strings.Contains(m.pick.title, "Pictures") {
		t.Fatal("the setting opens its choice")
	}
	for i, it := range m.pick.items {
		if it.Value == "off" {
			m.pick.sel = i
		}
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.o.Settings.InlinePictures != "off" || m.pics.on() {
		t.Fatalf("off is kept and turns pictures off: %q, on %v", m.o.Settings.InlinePictures, m.pics.on())
	}
	if got := picturesText(m.o.Settings, m.pics); !strings.HasPrefix(got, "off") {
		t.Errorf("settings shows %q", got)
	}
	m.o.Settings.InlinePictures = ""
	m.pics.setting = ""
	if got := picturesText(m.o.Settings, m.pics); got != "auto: shown in kitty" {
		t.Errorf("settings shows %q", got)
	}
}

func TestPicturesTakeFewCells(t *testing.T) {
	for _, c := range []struct{ w, h, maxCols, maxRows, cols, rows int }{
		{1280, 800, 200, 12, 39, 12},  // a desktop screenshot
		{390, 844, 200, 12, 12, 12},   // a phone one
		{1280, 800, 20, 12, 20, 7},    // a narrow window: fewer rows
		{32, 32, 200, 12, 4, 2},       // an icon, never drawn larger than itself
		{4000, 10, 200, 12, 200, 1},   // a strip
		{1280, 800, 200, 40, 128, 40}, // picture_rows at its most
	} {
		cols, rows := picCells(c.w, c.h, c.maxCols, c.maxRows)
		if cols != c.cols || rows != c.rows {
			t.Errorf("%dx%d in %d by %d: %d by %d cells, want %d by %d", c.w, c.h, c.maxCols, c.maxRows, cols, rows, c.cols, c.rows)
		}
	}
	if c, r := picCells(0, 10, 50, 12); c != 0 || r != 0 {
		t.Error("an empty picture takes nothing")
	}
}

// Each placeholder cell names its picture by colour and its row and column
// by marks, and the screen measures it as the one cell terminals draw.
func TestPlaceholderCells(t *testing.T) {
	id := uint32(0x12a4c6)
	rows := strings.Split(kittyCells(id, 30, 5, 4), "\n")
	if len(rows) != 5 {
		t.Fatalf("%d rows", len(rows))
	}
	for r, row := range rows {
		if !strings.HasPrefix(row, "    \x1b[38;2;18;164;198m") || !strings.HasSuffix(row, "\x1b[39m") {
			t.Fatalf("row %d is not in the picture's colour: %q", r, row)
		}
		if w := cells(row); w != 34 {
			t.Errorf("row %d measures %d cells, want 34", r, w)
		}
		vt := newVT(40, 3)
		vt.Write([]byte(row))
		if vt.wraps > 0 || vt.x != 34 {
			t.Errorf("row %d is drawn %d cells wide", r, vt.x)
		}
		want := string([]rune{kitty.Placeholder, kitty.Diacritic(r), kitty.Diacritic(7)})
		if got := []rune(strings.TrimPrefix(row, "    \x1b[38;2;18;164;198m"))[7*3:][:3]; string(got) != want {
			t.Errorf("row %d, column 7: %+q, want %+q", r, string(got), want)
		}
		// Cut at the window's edge, a row keeps whole cells.
		cut := cutTo(row, 20, "")
		if cells(cut) != 20 || strings.Count(cut, string(kitty.Placeholder)) != 16 || strings.Count(cut, string(kitty.Diacritic(r))) < 16 {
			t.Errorf("row %d cut to 20: %+q", r, cut)
		}
	}
}

func TestPictureEscapes(t *testing.T) {
	data := strings.Repeat("QUJD", 2500) // 10,000 bytes of base64
	s := kittySend(77, data, 39, 12)
	chunks := strings.SplitAfter(s, "\x1b\\")
	chunks = chunks[:len(chunks)-1]
	if len(chunks) != 3 {
		t.Fatalf("%d chunks", len(chunks))
	}
	if !strings.HasPrefix(chunks[0], "\x1b_Ga=T,U=1,f=100,t=d,i=77,c=39,r=12,q=2,m=1;") ||
		!strings.HasPrefix(chunks[1], "\x1b_Gm=1,q=2;") || !strings.HasPrefix(chunks[2], "\x1b_Gm=0,q=2;") {
		t.Fatalf("chunks: %.60q / %.30q / %.30q", chunks[0], chunks[1], chunks[2])
	}
	var joined strings.Builder
	for _, c := range chunks {
		body := c[strings.IndexByte(c, ';')+1 : len(c)-2]
		if len(body) > kitty.MaxChunkSize {
			t.Errorf("a chunk of %d bytes", len(body))
		}
		joined.WriteString(body)
	}
	if joined.String() != data {
		t.Error("the chunks hold the picture")
	}
	if s := kittySend(5, "QUJD", 2, 1); s != "\x1b_Ga=T,U=1,f=100,t=d,i=5,c=2,r=1,q=2,m=0;QUJD\x1b\\" {
		t.Errorf("one chunk: %q", s)
	}
	if s := kittyPlace(5, 20, 7); s != "\x1b_Ga=d,d=i,i=5,q=2\x1b\\\x1b_Ga=p,U=1,i=5,c=20,r=7,q=2\x1b\\" {
		t.Errorf("a new placement: %q", s)
	}
	if s := itermImage("QUJDRA==", 39, 12); s != "\x1b]1337;File=inline=1;size=4;width=39;height=12;preserveAspectRatio=1:QUJDRA==\x07" {
		t.Errorf("iTerm2: %q", s)
	}

	// Sixel: a red column six pixels tall, then a blue one, and a band
	// below of the blue only.
	img := image.NewNRGBA(image.Rect(0, 0, 2, 7))
	for y := range 7 {
		img.SetNRGBA(0, y, color.NRGBA{255, 0, 0, 255})
		img.SetNRGBA(1, y, color.NRGBA{0, 0, 255, 255})
	}
	img.SetNRGBA(0, 6, color.NRGBA{}) // transparent
	six := encodeSixel(img)
	want := "\x1bP0;1;0q\"1;1;2;7#5;2;0;0;100#180;2;100;0;0#180~$#5?~-#5?@\x1b\\"
	if six != want {
		t.Errorf("sixel:\n got %q\nwant %q", six, want)
	}
	long := image.NewNRGBA(image.Rect(0, 0, 50, 1))
	for x := range 50 {
		long.SetNRGBA(x, 0, color.NRGBA{255, 255, 255, 255})
	}
	if six := encodeSixel(long); !strings.Contains(six, "#215!50@") {
		t.Errorf("a run is folded: %q", six)
	}
}

// screenshotEvent is the end of a screenshot call that gave the model pic.
func screenshotEvent(pic []byte) agent.Event {
	return agent.Event{Kind: agent.EvToolEnd, Tool: "screenshot", Summary: "http://localhost:3000", Display: "1280×800",
		Images: []tools.Image{{MIME: "image/png", Data: pic, Note: "screenshot"}}}
}

// Where the terminal draws no pictures, or the setting is off, the
// conversation is what it was: the tool's line and nothing more.
func TestPicturesFallBackToTheLine(t *testing.T) {
	pic := testPNG(t, 640, 400)
	for _, c := range []struct {
		name string
		ps   *picStore
	}{
		{"no store", nil},
		{"an unknown terminal", newPicStore(picTerm{}, &config.Settings{})},
		{"off", newPicStore(picTerm{full: picKitty, classic: picKitty}, &config.Settings{InlinePictures: "off"})},
		{"tmux", newPicStore(picTerm{never: true}, &config.Settings{InlinePictures: "on"})},
	} {
		m := fullModel(t, 120, 40)
		m.pics = c.ps
		before := len(m.printed)
		m.Update(evMsg(screenshotEvent(pic)))
		if n := len(m.printed) - before; n > 2 { // a gap, the line
			t.Errorf("%s: %d blocks for one call", c.name, n)
		}
		v := m.View()
		if !strings.Contains(v, "1280×800") || strings.ContainsRune(v, kitty.Placeholder) || strings.Contains(v, "8889") {
			t.Errorf("%s: the line, and no picture", c.name)
		}
	}

	// iTerm2 draws pictures on the classic screen only: the full window
	// keeps the line.
	m := fullModel(t, 120, 40)
	m.pics = newPicStore(picTerm{classic: picITerm, name: "iTerm2"}, m.o.Settings)
	m.Update(evMsg(screenshotEvent(pic)))
	last := m.printed[len(m.printed)-1]
	if got := last(116); got != hiddenBlock {
		t.Errorf("the full window draws no iTerm2 picture: %.80q", got)
	}
	m.full = false
	got := last(120)
	rows, ok := tea.PictureRows(got)
	if !ok || rows != 12 || !strings.Contains(got, ";") {
		t.Fatalf("the classic screen prints it into 12 rows of its own: %.80q", got)
	}
	if printedHeight("line\n"+got) != 13 {
		t.Error("a printed picture counts its rows")
	}
}

// The classic screen prints a Kitty picture as it prints anything else: the
// picture goes just ahead of its cells, in the same print, so it reaches
// the terminal first, and again when the conversation is printed again.
func TestClassicScreenPrintsKittyPictures(t *testing.T) {
	m := memoryModel(t)
	m.full = false
	m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty}, m.o.Settings)
	m.Update(evMsg(screenshotEvent(testPNG(t, 640, 400))))
	printed := strings.Join(m.pending, "\n")
	lines := strings.Split(printed, "\n")
	at := -1
	for i, l := range lines {
		if rows, ok := tea.PictureRows(l); ok {
			if rows != 0 {
				t.Fatalf("a Kitty picture keeps no rows of its own: %d", rows)
			}
			at = i
		}
	}
	if at < 0 || at+12 >= len(lines)+1 {
		t.Fatalf("no picture printed: %q", printed)
	}
	for _, l := range lines[at+1 : at+13] {
		if !strings.ContainsRune(l, kitty.Placeholder) {
			t.Fatalf("twelve rows of cells follow it: %q", l)
		}
	}
	if !strings.Contains(lines[at-1], "1280×800") {
		t.Errorf("under the tool's line: %q", lines[at-1])
	}
}

// pictureSends is what the frame v sends the terminal: the picture marks
// it carries.
func pictureSends(t *testing.T, v string) string {
	t.Helper()
	var all strings.Builder
	for s := v; ; {
		i := strings.Index(s, "\x1b]8889;")
		if i < 0 {
			return all.String()
		}
		j := strings.IndexByte(s[i:], '\x07')
		data := s[i : i+j+1]
		parts := strings.SplitN(data[:len(data)-1], ";", 4)
		b, err := base64.StdEncoding.DecodeString(parts[3])
		if err != nil {
			t.Fatal(err)
		}
		all.Write(b)
		s = s[i+j+1:]
	}
}

// The full window sends each picture once, ahead of the frame that first
// shows it; again at another size as a new placement only; and whole
// again on an alternate screen entered anew.
func TestFullWindowSendsEachPictureOnce(t *testing.T) {
	m := fullModel(t, 120, 40)
	m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty}, m.o.Settings)
	m.Update(evMsg(screenshotEvent(testPNG(t, 640, 400))))
	v := m.View()
	sent := pictureSends(t, v)
	if strings.Count(sent, "a=T,U=1") != 1 || !strings.Contains(sent, ",c=39,r=12,") {
		t.Fatalf("the picture is sent with its placement: %.120q", sent)
	}
	if n := strings.Count(v, string(kitty.Placeholder)); n != 39*12 {
		t.Errorf("%d cells shown, want %d", n, 39*12)
	}
	if s := pictureSends(t, m.View()); s != "" {
		t.Errorf("sent once: %.80q", s)
	}
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 40})
	s := pictureSends(t, m.View())
	if strings.Contains(s, "a=T") || !strings.Contains(s, "a=p,U=1") {
		t.Errorf("a narrower window places it again, smaller: %q", s)
	}
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.View()
	m.Update(editorDoneMsg{path: t.TempDir() + "/none"})
	if s := pictureSends(t, m.View()); strings.Count(s, "a=T,U=1") != 1 {
		t.Errorf("after the editor the picture is sent again: %.80q", s)
	}
	// A message with a picture attached shows it under the message.
	before := len(m.printed)
	m.emit(m.pictureBlock(mustPicture(t, testPNG(t, 64, 64))))
	if len(m.printed) != before+1 {
		t.Fatal("one block for the picture")
	}
}

func mustPicture(t *testing.T, data []byte) *shownPicture {
	t.Helper()
	p, ok := newPicture(tools.Image{MIME: "image/png", Data: data}, 12)
	if !ok {
		t.Fatal("the picture reads")
	}
	return p
}

// A picture is kept no larger than it is shown, twice over, and its shape
// and colours stay.
func TestPicturesAreKeptSmall(t *testing.T) {
	p := mustPicture(t, testPNG(t, 2560, 1600))
	if p.w != 2560 || p.h != 1600 {
		t.Errorf("its own size is %dx%d", p.w, p.h)
	}
	img, ok := p.image()
	if !ok {
		t.Fatal("kept as a PNG")
	}
	b := img.Bounds()
	if b.Dy() > 2*picCellH*12 || b.Dx()*1600/2560 != b.Dy() {
		t.Errorf("kept at %dx%d", b.Dx(), b.Dy())
	}
	if r, _, bl, a := img.At(2, 2).RGBA(); r != 0xffff || bl != 0 || a != 0xffff {
		t.Errorf("the left stays red: %v", img.At(2, 2))
	}
	if r, _, bl, _ := img.At(b.Dx()-2, 2).RGBA(); bl != 0xffff || r != 0 {
		t.Errorf("the right stays blue: %v", img.At(b.Dx()-2, 2))
	}
	if _, ok := newPicture(tools.Image{MIME: "image/webp", Data: []byte("RIFF....WEBP")}, 12); ok {
		t.Error("what cannot be read keeps its line only")
	}
	if p.id < 1<<16 || p.id >= 1<<24 {
		t.Errorf("number %d", p.id)
	}
	if strings.ContainsAny(p.png64(), "\n\x1b") || p.sixel(100, 60) == "" {
		t.Error("encoded")
	}
	m := memoryModel(t)
	m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty}, m.o.Settings)
	if cmd := m.emitPictures([]tools.Image{{MIME: "image/png", Data: []byte("not a picture")}}); cmd != nil {
		t.Error("nothing is shown for a picture that does not read")
	}
}

// A session with pictures in the full window: every frame lands exactly,
// the pictures' rows measured as the terminal draws them, as the view
// scrolls and the window narrows.
func TestPicturesNeverDrift(t *testing.T) {
	d := newDriftRun(t, 120, 30, false, true)
	d.m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty}, d.m.o.Settings)
	pic := testPNG(t, 640, 400)
	for i := range 3 {
		d.step = fmt.Sprintf("picture %d", i)
		d.ev(agent.Event{Kind: agent.EvToolStart, Tool: "screenshot", Summary: "http://localhost:3000"})
		d.frame()
		d.ev(screenshotEvent(pic))
		d.frame()
		d.reply("The page looks right: the heading, the form and the footer are where they belong.")
	}
	for range 4 {
		d.m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
		d.frame()
	}
	d.resize(70, 24)
	d.m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	d.frame()
	if len(d.found) > 0 {
		t.Errorf("%d frames:%s", d.frames, d.report())
	}
	if !strings.Contains(strings.Join(d.vt.screen(), "\n"), string(kitty.Placeholder)) {
		t.Error("the window shows pictures")
	}
}

// pictureStandIn draws what a picture rows high would, from the cursor:
// P01 on its first row to its last, moving down the screen (and scrolling
// it at the bottom, as a picture taller than its rows would).
func pictureStandIn(rows int) string {
	var b strings.Builder
	for r := range rows {
		if r > 0 {
			b.WriteByte('\n')
		}
		fmt.Fprintf(&b, "\x1b[4GP%02d", r+1)
	}
	return b.String()
}

// On the classic screen a picture drawn over the text (iTerm2's inline
// images, sixel) keeps fewer rows than the window has: every one of them
// is on the screen when it is drawn, so it starts on the first, under its
// line, and the line after it is printed under its last row, however short
// the window and however many rows picture_rows allows.
func TestClassicPicturesFitTheWindow(t *testing.T) {
	pic := testPNG(t, 1280, 800) // tall enough for 40 rows
	for _, kind := range []picKind{picITerm, picSixel} {
		for _, c := range []struct{ set, h, rows int }{
			{30, 40, 30},
			{30, 24, 22},
			{12, 20, 12},
			{12, 12, 10},
			{12, 10, 8},
			{12, 5, 3},
			{12, 2, 1},
		} {
			m := memoryModel(t)
			m.full = false
			m.o.Settings.PictureRows = c.set
			m.pics = newPicStore(picTerm{classic: kind}, m.o.Settings)
			m.Update(teaSize(120, c.h))
			p, ok := newPicture(tools.Image{MIME: "image/png", Data: pic}, m.pics.rows)
			if !ok {
				t.Fatal("the picture reads")
			}
			mark := m.pictureBlock(p)(120)
			rows, ok := tea.PictureRows(mark)
			if !ok || rows != c.rows {
				t.Fatalf("kind %d, picture_rows %d in a window of %d rows: %d rows kept, want %d", kind, c.set, c.h, rows, c.rows)
			}

			// Printed above the view, it lands in its rows and nothing of it
			// is lost under the next line.
			f, vt := inlineScreen(60, c.h, false)
			f.Do(tea.Println(strings.Repeat("earlier line\n", c.h))())
			f.Draw("input")
			f.Do(tea.Println("tool line\n" + tea.PictureLine(pictureStandIn(rows), rows) + "\nafter line")())
			f.Draw("input")
			all := append(append([]string(nil), vt.history...), vt.screen()...)
			at := -1
			for i, row := range all {
				if strings.TrimRight(row, " ") == "tool line" {
					at = i
				}
			}
			if at < 0 || at+rows+1 >= len(all) {
				t.Fatalf("window of %d rows: the tool line is lost:\n%s", c.h, strings.Join(all, "\n"))
			}
			for r := range rows {
				if got, want := strings.TrimSpace(all[at+1+r]), fmt.Sprintf("P%02d", r+1); got != want {
					t.Fatalf("window of %d rows: row %d of the picture is %q, want %q:\n%s", c.h, r+1, got, want, strings.Join(all[at:], "\n"))
				}
			}
			if got := strings.TrimRight(all[at+rows+1], " "); got != "after line" {
				t.Fatalf("window of %d rows: under the picture %q, want the next line:\n%s", c.h, got, strings.Join(all[at:], "\n"))
			}
		}
	}

	// A shorter window draws its pictures again at the size that fits.
	m := memoryModel(t)
	m.full = false
	m.o.Settings.PictureRows = 30
	m.pics = newPicStore(picTerm{classic: picITerm}, m.o.Settings)
	m.Update(teaSize(120, 40))
	p := mustPicture(t, pic)
	m.emit(m.pictureBlock(p))
	m.Update(teaSize(120, 10))
	m.Update(resizeDoneMsg{seq: m.resizeSeq})
	if rows, _ := tea.PictureRows(m.printed[len(m.printed)-1](120)); rows != 8 {
		t.Errorf("after the window got shorter: %d rows", rows)
	}
}

// A message told while Kyro worked is printed then as text only; when the
// turn ends before Kyro read it, the turn that sends it shows its pictures,
// as a message sent at once does.
func TestToldMessagesShowTheirPictures(t *testing.T) {
	for _, shown := range []bool{false, true} {
		m := fullModel(t, 120, 40)
		m.pics = newPicStore(picTerm{full: picKitty, classic: picKitty, name: "kitty"}, m.o.Settings)
		if err := os.WriteFile(filepath.Join(m.o.Root, "shot.png"), testPNG(t, 640, 400), 0o644); err != nil {
			t.Fatal(err)
		}
		before := len(m.printed)
		m.startTurnShown("look at @shot.png", shown)
		pictures := 0
		for _, b := range m.printed[before:] {
			if strings.ContainsRune(b(116), kitty.Placeholder) {
				pictures++
			}
		}
		if len(m.sentInput.Images) != 1 || pictures != 1 {
			t.Errorf("shown %v: %d pictures sent to the model, %d in the conversation", shown, len(m.sentInput.Images), pictures)
		}
		if m.cancel != nil {
			m.cancel()
		}
	}
}
