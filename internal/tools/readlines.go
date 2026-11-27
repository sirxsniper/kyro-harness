package tools

import (
	"bufio"
	"bytes"
	"io"
	"unicode/utf8"
)

// lineShow is how much of a line read_file shows; a longer line is cut.
const lineShow = 2000

// lineReader splits a file into lines of any length, as bufio.ScanLines
// does: a last line without its line end is a line, and a \r right before
// the \n is dropped. Of each line it keeps only the start read_file can
// show, so a line of hundreds of megabytes takes no more memory than a
// short one. A notebook's lines go through its scan as they are read, so
// a long output is left out wherever it is.
type lineReader struct {
	r    *bufio.Reader
	nb   *notebookScan // set for a notebook
	line []byte        // the start of the line just read
	nul  bool          // whether the line just read holds a NUL byte
	cr   bool          // a \r ended the last piece read: dropped if the line ends next
	err  error
}

func newLineReader(r io.Reader, size int, nb *notebookScan) *lineReader {
	return &lineReader{r: bufio.NewReaderSize(r, size), nb: nb}
}

// Scan reads the next line. It is false at the end of the file, or on a
// read error, which Err then gives.
func (l *lineReader) Scan() bool {
	l.line, l.nul = l.line[:0], false
	got := false // whether any of the line was read
	for {
		piece, err := l.r.ReadSlice('\n')
		if err != nil && err != bufio.ErrBufferFull && err != io.EOF {
			l.err = err
			return false
		}
		got = got || len(piece) > 0
		if err == nil {
			piece = piece[:len(piece)-1]
		}
		over := err != bufio.ErrBufferFull // nothing more of this line follows
		if l.cr {
			l.cr = false
			if !over || len(piece) > 0 {
				l.feed([]byte{'\r'})
			}
		}
		if n := len(piece); n > 0 && piece[n-1] == '\r' {
			piece = piece[:n-1]
			l.cr = !over
		}
		l.feed(piece)
		if over {
			if !got {
				return false
			}
			if l.nb != nil {
				l.line = l.nb.end(l.line)
			}
			return true
		}
	}
}

// Err is the read error that stopped Scan, if any.
func (l *lineReader) Err() error { return l.err }

func (l *lineReader) feed(b []byte) {
	if bytes.IndexByte(b, 0) >= 0 {
		l.nul = true
	}
	if l.nb != nil {
		l.line = l.nb.feed(l.line, b)
		return
	}
	l.line = keepStart(l.line, b...)
}

// keepStart appends b to line as far as read_file may show it: a few
// bytes past lineShow, so that a cut still falls between characters.
func keepStart(line []byte, b ...byte) []byte {
	if room := lineShow + utf8.UTFMax - len(line); room > 0 {
		line = append(line, b[:min(room, len(b))]...)
	}
	return line
}
