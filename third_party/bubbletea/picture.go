package tea

import (
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// A picture printed above the view on the normal screen is drawn with a
// sequence screenLine would never let through: one that places an image at
// the cursor (iTerm2's inline images, sixel), or one that draws nothing but
// must reach the terminal before the lines that show it (a Kitty image
// sent ahead of its placeholder cells). A printed line can carry such a
// sequence as a mark of its own, made by PictureLine. The renderer writes
// it where the line would go: rows blank rows first, so the terminal has
// scrolled before anything is drawn, then the cursor back up to the first
// of them, saved, the picture drawn, the cursor put back and moved under
// the rows, wherever the picture left it. A picture is drawn only into the
// rows kept for it, so nothing else moves. With rows 0 the sequence is
// written as it is and the cursor stays.
//
// Anywhere else (in a frame, on the alternate screen) the mark is an
// escape sequence screenLine drops, so it draws nothing.

// picturePrefix starts a picture mark; the rows, then the sequence in
// base64 (which holds no BEL, ESC or new line), follow it.
const picturePrefix = "\x1b]8889;picture;"

// PictureLine is a printed line that draws seq into rows rows of their own
// (none: seq draws nothing), for Println.
func PictureLine(seq string, rows int) string {
	return picturePrefix + strconv.Itoa(max(rows, 0)) + ";" + base64.StdEncoding.EncodeToString([]byte(seq)) + "\x07"
}

// pictureLine reads a mark made by PictureLine; ok is false for any other
// line.
func pictureLine(line string) (seq string, rows int, ok bool) {
	rows, data, ok := pictureHead(line)
	if !ok {
		return "", 0, false
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", 0, false
	}
	return string(b), rows, true
}

// pictureHead reads a mark's rows and its sequence as base64, without
// decoding it.
func pictureHead(line string) (rows int, data string, ok bool) {
	if !strings.HasPrefix(line, picturePrefix) || !strings.HasSuffix(line, "\x07") {
		return 0, "", false
	}
	body := line[len(picturePrefix) : len(line)-1]
	i := strings.IndexByte(body, ';')
	if i < 0 {
		return 0, "", false
	}
	rows, err := strconv.Atoi(body[:i])
	if err != nil || rows < 0 {
		return 0, "", false
	}
	return rows, body[i+1:], true
}

// pictureRows is what the renderer writes for a picture mark, from the
// first column of the row it would print the line on, in a window height
// rows high. It ends on the first column of the row under the picture's
// rows, as a printed line ends.
func pictureRows(seq string, rows, height int) string {
	rows = fitRows(rows, height)
	if rows <= 0 {
		return seq
	}
	var b strings.Builder
	b.Grow(len(seq) + rows*5 + 16)
	for range rows {
		b.WriteString(ansi.EraseLineRight + "\r\n")
	}
	b.WriteString(ansi.CursorUp(rows) + ansi.SaveCursor + seq + ansi.RestoreCursor + ansi.CursorDown(rows))
	return b.String()
}

// fitRows is the rows kept for a picture in a window height rows high: all
// but one at most, so the first of them is still on the screen when the
// cursor goes back up to it. The program sizes its pictures to fit; one
// that does not still starts on the first row kept for it.
func fitRows(rows, height int) int {
	if height > 1 {
		return min(rows, height-1)
	}
	return rows
}

// lineRows is how many rows a printed line takes in a window w by h: a
// picture mark the rows kept for it.
func lineRows(line string, w, h int) int {
	if rows, _, ok := pictureHead(line); ok {
		return fitRows(rows, h)
	}
	return rowsOf(line, w)
}

// PictureRows reports whether line is a picture mark made by PictureLine,
// and the rows it takes.
func PictureRows(line string) (rows int, ok bool) {
	rows, _, ok = pictureHead(line)
	return rows, ok
}

// On the alternate screen a frame can carry picture marks too, with rows
// 0: sequences that draw nothing but must reach the terminal before the
// frame that shows them (a Kitty picture sent ahead of its placeholder
// cells). They are taken out of the frame when it is handed over, and
// written ahead of the next frame drawn on the alternate screen, never
// before: a view may come before the command that enters it, and the
// alternate screen keeps pictures of its own. Leaving it drops them.

// keepPictures takes the picture marks out of a frame and keeps their
// sequences.
func (r *standardRenderer) keepPictures(s string) string {
	for {
		i := strings.Index(s, picturePrefix)
		if i < 0 {
			return s
		}
		n := strings.IndexByte(s[i:], '\x07') + 1
		if n <= 0 {
			return s[:i] // no end: never made by PictureLine
		}
		if seq, _, ok := pictureLine(s[i : i+n]); ok {
			r.pictures = append(r.pictures, seq)
		}
		s = s[:i] + s[i+n:]
	}
}

// framePictures is what frames carried, to write now: on the alternate
// screen only.
func (r *standardRenderer) framePictures() string {
	if !r.altScreenActive || len(r.pictures) == 0 {
		return ""
	}
	s := strings.Join(r.pictures, "")
	r.pictures = nil
	return s
}
