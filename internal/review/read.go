package review

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"strconv"
	"strings"
	"unicode/utf8"
)

// How much of a change the screen keeps. What is over is counted and said.
const (
	maxFiles = 1000     // files listed
	maxLines = 3000     // lines of one file's change
	maxLine  = 2000     // bytes of one line
	maxTotal = 12 << 20 // bytes of all changes together
)

// File is one changed file.
type File struct {
	Path   string // relative to the project, with /
	Old    string // where it was, when it was moved or copied
	Status byte   // git's letter: A added, D deleted, M changed, R moved, C copied, T another kind of file, U not merged yet

	Added, Removed int
	Binary         bool
	// Lines is the change the way Kyro draws the edits of a turn: "+12 text",
	// "-12 text" and " 12 text", with " … " where a hunk begins.
	Lines []string
	Hunks []Hunk
	Cut   int      // changed lines left out of Lines
	Notes []string // what the lines do not show: a new mode, other line endings

	Outside bool // someone else changed it too, between Kyro's turns
}

// Hunk is where a part of the change begins.
type Hunk struct {
	At   int    // its " … " in Lines
	Line int    // the first line of it in the new file
	In   string // the function or heading git found around it
}

// Result is a change, read for the screen.
type Result struct {
	Files          []File
	More           int // files past the ones listed
	Added, Removed int // over all files, listed or not
}

// parse reads what git diff --raw --numstat -z -p prints: a record for each
// file, its line counts, then the patches in the same order. The counts are
// git's own, so they are right for a file whose patch is cut or never read:
// once maxTotal bytes were kept it stops there.
func parse(src io.Reader) (Result, error) {
	var res Result
	err := res.read(bufio.NewReaderSize(src, 1<<16))
	for i := range res.Files {
		f := &res.Files[i]
		f.Cut = f.Added + f.Removed
		for _, l := range f.Lines {
			if l[0] != ' ' {
				f.Cut--
			}
		}
		f.Cut = max(f.Cut, 0)
	}
	return res, err
}

func (res *Result) read(r *bufio.Reader) error {
	at := map[string]int{} // which file a path is (-1: past the ones listed)
	for {
		rec, err := r.ReadString(0)
		if errors.Is(err, io.EOF) && rec == "" {
			return nil // no patches
		}
		if err != nil {
			return cutShort(err)
		}
		rec = rec[:len(rec)-1]
		if rec == "" {
			return res.patches(r)
		}
		if rec[0] == ':' {
			err = res.record(r, rec, at)
		} else {
			err = res.counts(r, rec, at)
		}
		if err != nil {
			return cutShort(err)
		}
	}
}

// cutShort is the error for output that ended in the middle.
func cutShort(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}

func field(r *bufio.Reader) (string, error) {
	s, err := r.ReadString(0)
	return strings.TrimSuffix(s, "\x00"), err
}

// record takes in ":100644 100644 1f2e 3d4c M" and the path or two after it.
func (res *Result) record(r *bufio.Reader, rec string, at map[string]int) error {
	p := strings.Fields(rec)
	if len(p) != 5 {
		return fmt.Errorf("git said %q", rec)
	}
	f := File{Status: p[4][0]}
	var err error
	if f.Path, err = field(r); err != nil {
		return err
	}
	if f.Status == 'R' || f.Status == 'C' {
		f.Old = f.Path
		if f.Path, err = field(r); err != nil {
			return err
		}
	}
	if len(res.Files) == maxFiles {
		res.More++
		at[f.Path] = -1
		return nil
	}
	f.Notes = modeNotes(f.Status, p[0][1:], p[1])
	at[f.Path] = len(res.Files)
	res.Files = append(res.Files, f)
	return nil
}

// modeNotes says what a file's mode tells beyond its lines.
func modeNotes(status byte, from, to string) []string {
	kind := func(m string) string {
		switch m {
		case "120000":
			return "a link"
		case "160000":
			return "a git repository of its own"
		}
		return ""
	}
	plain := func(s string) string {
		if s == "" {
			return "a plain file"
		}
		return s
	}
	now := to
	if status == 'D' {
		now = from
	}
	switch {
	case status == 'U':
		return []string{"not merged yet: it has conflicts"}
	case status == 'T':
		return []string{"it was " + plain(kind(from)) + " and is " + plain(kind(to)) + " now"}
	case kind(now) != "":
		return []string{kind(now)}
	case from == "100644" && to == "100755":
		return []string{"it can be run as a program now"}
	case from == "100755" && to == "100644":
		return []string{"it can no longer be run as a program"}
	}
	return nil
}

// counts takes in "12<tab>3<tab>path", or with no path there the two of a
// moved file after it. A binary file has "-" for both.
func (res *Result) counts(r *bufio.Reader, rec string, at map[string]int) error {
	p := strings.SplitN(rec, "\t", 3)
	if len(p) != 3 {
		return fmt.Errorf("git said %q", rec)
	}
	path := p[2]
	if path == "" {
		var err error
		if _, err = field(r); err != nil {
			return err
		}
		if path, err = field(r); err != nil {
			return err
		}
	}
	add, _ := strconv.Atoi(p[0])
	del, _ := strconv.Atoi(p[1])
	res.Added, res.Removed = res.Added+add, res.Removed+del
	if i, ok := at[path]; ok && i >= 0 {
		f := &res.Files[i]
		f.Added, f.Removed, f.Binary = f.Added+add, f.Removed+del, f.Binary || p[0] == "-"
	}
	return nil
}

// patches takes in the patches, one after the other in the order of the
// files.
func (res *Result) patches(r *bufio.Reader) error {
	total, head := 0, ""
	i := -1
	var h *hunks
	done := func() {
		if h != nil {
			h.done()
			h = nil
		}
	}
	for {
		l, err := line(r)
		if err != nil {
			if errors.Is(err, io.EOF) {
				done()
				return nil
			}
			return err
		}
		if h != nil && h.inside() {
			total += h.add(l)
			continue
		}
		s := strings.TrimSuffix(string(l), "\n")
		switch {
		case strings.HasPrefix(s, "diff --git "), strings.HasPrefix(s, "* Unmerged path "):
			if s == head {
				continue // a file that is another kind now has two patches
			}
			head = s
			done()
			if i++; i >= len(res.Files) || total > maxTotal {
				return nil // the rest is only counted
			}
			h = &hunks{f: &res.Files[i]}
		case h == nil:
		case strings.HasPrefix(s, "@@ "):
			h.begin(s)
		case strings.HasPrefix(s, `\ `):
			h.noNewline()
		}
	}
}

// line reads one line with its break. Of a very long line it keeps the
// beginning and the end of it.
func line(r *bufio.Reader) ([]byte, error) {
	var out, end []byte
	for {
		b, err := r.ReadSlice('\n')
		if room := maxLine + 8 - len(out); room > 0 {
			n := min(len(b), room)
			out, b = append(out, b[:n]...), b[n:]
		}
		if len(b) > 0 {
			end = append(end, b[max(len(b)-2, 0):]...)
			end = end[max(len(end)-2, 0):]
		}
		switch {
		case errors.Is(err, bufio.ErrBufferFull):
			continue
		case errors.Is(err, io.EOF) && len(out) > 0:
			return append(out, end...), nil
		case err != nil:
			return nil, err
		}
		return append(out, end...), nil
	}
}

// hunks takes in one file's patch.
type hunks struct {
	f              *File
	a, b           int  // the next line's number, before and after
	left, right    int  // lines of the hunk still to come, before and after
	last           byte // the sign of the line just read
	oldCR, newCR   int  // removed and added lines that end with CR LF
	oldSum, newSum maphash.Hash
	oldEnd, newEnd bool // the last line had no line break
	started        bool
}

func (h *hunks) inside() bool { return h.left > 0 || h.right > 0 }

// begin takes in "@@ -10,7 +12,9 @@ func name".
func (h *hunks) begin(s string) {
	if !h.started {
		h.started = true
		h.newSum.SetSeed(h.oldSum.Seed())
	}
	p := strings.SplitN(s, " ", 5)
	if len(p) < 4 {
		return
	}
	span := func(s string) (at, n int) {
		from, count, more := strings.Cut(strings.TrimLeft(s, "+-"), ",")
		at, _ = strconv.Atoi(from)
		n = 1
		if more {
			n, _ = strconv.Atoi(count)
		}
		return at, n
	}
	h.a, h.left = span(p[1])
	h.b, h.right = span(p[2])
	in := ""
	if len(p) == 5 {
		in = strings.TrimSpace(clip(p[4]))
	}
	if len(h.f.Lines) < maxLines {
		h.f.Hunks = append(h.f.Hunks, Hunk{At: len(h.f.Lines), Line: max(h.b, 1), In: in})
		h.f.Lines = append(h.f.Lines, " … ")
	}
}

// add takes in one line of a hunk and returns the bytes kept of it.
func (h *hunks) add(l []byte) int {
	l = bytes.TrimSuffix(l, []byte("\n"))
	sign := byte(' ')
	if len(l) > 0 {
		sign, l = l[0], l[1:]
	}
	if sign == '\\' {
		h.noNewline()
		return 0
	}
	text := bytes.TrimSuffix(l, []byte("\r"))
	cr := len(text) < len(l)
	h.last = sign
	n := h.b
	switch sign {
	case '-':
		n = h.a
		h.a, h.left = h.a+1, h.left-1
		h.oldSum.Write(text)
		h.oldSum.WriteByte('\n')
		if cr {
			h.oldCR++
		}
	case '+':
		h.b, h.right = h.b+1, h.right-1
		h.newSum.Write(text)
		h.newSum.WriteByte('\n')
		if cr {
			h.newCR++
		}
	default:
		sign = ' '
		h.a, h.b, h.left, h.right = h.a+1, h.b+1, h.left-1, h.right-1
	}
	if len(h.f.Lines) >= maxLines {
		return 0
	}
	s := string(sign) + strconv.Itoa(n) + " " + clip(string(text))
	h.f.Lines = append(h.f.Lines, s)
	return len(s)
}

// clip keeps the beginning of a very long line, such as a minified file's.
func clip(s string) string {
	if len(s) > maxLine {
		cut := maxLine
		for cut > maxLine-utf8.UTFMax && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + " …"
	}
	return strings.ToValidUTF8(s, "�")
}

func (h *hunks) noNewline() {
	switch h.last {
	case '-':
		h.oldEnd = true
	case '+':
		h.newEnd = true
	}
}

// done notes what the lines do not show: their endings.
func (h *hunks) done() {
	f := h.f
	if f.Status == 'A' || f.Status == 'D' || !h.started {
		return
	}
	note := func(s string) { f.Notes = append(f.Notes, s) }
	var was, now string
	switch {
	case f.Removed == 0 || f.Added == 0:
	case h.oldCR == f.Removed && h.newCR == 0:
		was, now = "CR LF", "LF"
	case h.newCR == f.Added && h.oldCR == 0:
		was, now = "LF", "CR LF"
	}
	switch {
	case was != "" && f.Added == f.Removed && h.oldSum.Sum64() == h.newSum.Sum64():
		note("only the line endings changed, from " + was + " to " + now)
	case was != "":
		note("the line endings changed too, from " + was + " to " + now)
	}
	switch {
	case h.oldEnd && !h.newEnd:
		note("the last line has a line break now")
	case h.newEnd && !h.oldEnd:
		note("the last line has no line break any more")
	}
}
